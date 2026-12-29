package main

import (
    "bytes"
    "context"
    cryptorand "crypto/rand"
    "encoding/hex"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    rand "math/rand/v2"
    "net"
    "net/http"
    "net/netip"
    "net/url"
    "os/exec"
    "path/filepath"
    "strconv"
    "time"
)

// Auto runs only after protection has been armed. Keep one final uplink
// for the existing per-peer firewall and tunnel checks.
const autoBatch = 3
const autoAttempts = 9

type routeProbe func(context.Context,Settings,xrayEndpoint)(string,time.Duration,error)

func sampleProfiles(group []xrayEndpoint) []xrayEndpoint {
    // Round-robin by protocol so a long run of one type cannot crowd out
    // other protocols. Shuffle within each family for the next connection.
    families:=make(map[string][]xrayEndpoint)
    var kinds []string
    for _,x:=range group{
        if _,ok:=families[x.Protocol];!ok{kinds=append(kinds,x.Protocol)}
        families[x.Protocol]=append(families[x.Protocol],x)
    }
    var sample []xrayEndpoint
    for len(sample)<min(len(group),autoAttempts){
        for _,kind:=range kinds {
            pool:=families[kind]
            if len(pool)==0{continue}
            i:=rand.IntN(len(pool))
            sample=append(sample,pool[i])
            if len(sample)==autoAttempts{return sample}
            pool[i]=pool[len(pool)-1]
            families[kind]=pool[:len(pool)-1]
        }
    }
    return sample
}

func selectProfile(ctx context.Context,settings Settings,group []xrayEndpoint,probe routeProbe)(xrayEndpoint,error){
    var empty xrayEndpoint
    if ctx.Err()!=nil{return empty,ctx.Err()}
    if len(group)==0{return empty,invalidProfile}
    if len(group)==1 && !(settings.xrayExit() && settings.XrayExitIP=="auto"){return group[0],nil}
    type score struct{endpoint xrayEndpoint; elapsed time.Duration; valid bool}
    for pool:=sampleProfiles(group);len(pool)>0;{
        if ctx.Err()!=nil{return empty,ctx.Err()}
        count:=min(autoBatch,len(pool))
        results:=make(chan score,count)
        trial,cancel:=context.WithTimeout(ctx,12*time.Second)
        for _,candidate:=range pool[:count] {
            go func(x xrayEndpoint){
                ip,elapsed,err:=probe(trial,settings,x)
                addr,e:=netip.ParseAddr(ip)
                ok:=err==nil && e==nil && publicUDP(addr)
                if settings.xrayExit(){
                    if settings.XrayExitIP=="auto"{x.Expected=ip}
                    ok=ok && x.Expected==ip
                }
                results<-score{x,elapsed,ok}
            }(candidate)
        }
        var winner score
        // Drain even on cancellation. Every temporary core must be gone
        // before setting the final peer or beginning network recovery.
        for i:=0;i<count;i++{
            r:=<-results
            if r.valid && (!winner.valid || r.elapsed<winner.elapsed){winner=r}
        }
        cancel()
        if ctx.Err()!=nil{return empty,ctx.Err()}
        if winner.valid{return winner.endpoint,nil}
        pool=pool[count:]
    }
    return empty,errors.New("No sampled Xray route passed the HTTPS check. Check the expected exit IPv4, retry or choose another profile")
}

func probeProfile(parent context.Context,settings Settings,x xrayEndpoint)(string,time.Duration,error){
    if isLatched() || parent.Err()!=nil{return "",0,errors.New("Auto cancelled")}
    nonce:=make([]byte,24)
    if _,err:=cryptorand.Read(nonce);err!=nil{return "",0,err}
    password:=hex.EncodeToString(nonce)
    ln,err:=net.Listen("tcp4","127.0.0.1:0")
    if err!=nil{return "",0,err}
    port:=ln.Addr().(*net.TCPAddr).Port
    cfg,err:=xrayConfigOn(settings,x,port,password)
    ln.Close()
    if err!=nil{return "",0,err}
    defer clear(cfg)
    bin:=path("components","xray","xray.exe")
    ctx,cancel:=context.WithCancel(parent)
    defer cancel()
    cmd:=hidden(exec.CommandContext(ctx,bin,"run","-format","json","-config","stdin:"))
    cmd.Dir=filepath.Dir(bin)
    cmd.Stdin=bytes.NewReader(cfg)
    if err=cmd.Start();err!=nil{return "",0,err}
    done:=make(chan struct{})
    go func(){_ = cmd.Wait();cancel();close(done)}()
    defer func(){cancel();<-done}()
    if err=waitLocalProxy(ctx,cmd,port);err!=nil{return "",0,err}
    if isLatched(){return "",0,errors.New("Auto cancelled")}
    local:=&url.URL{Scheme:"socks5",User:url.UserPassword("probe",password),Host:net.JoinHostPort("127.0.0.1",strconv.Itoa(port))}
    tr:=&http.Transport{Proxy:http.ProxyURL(local),DisableKeepAlives:true}
    defer tr.CloseIdleConnections()
    client:=http.Client{Transport:tr,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
    request,err:=http.NewRequestWithContext(ctx,http.MethodGet,"https://check.torproject.org/api/ip",nil)
    if err!=nil{return "",0,err}
    start:=time.Now()
    res,err:=client.Do(request)
    if err!=nil{return "",0,err}
    defer res.Body.Close()
    data,err:=io.ReadAll(io.LimitReader(res.Body,16384))
    var reply struct{IP string}
    if err!=nil || res.StatusCode!=http.StatusOK || json.Unmarshal(data,&reply)!=nil{return "",0,invalidProfile}
    return reply.IP,time.Since(start),nil
}

func (s *Session) connectProfile(ctx context.Context,group []xrayEndpoint)(xrayEndpoint,error){
    if len(group)>1{emit("prepare",fmt.Sprintf("Xray · Auto (%d)",len(group)))}
    x,err:=selectProfile(ctx,prefs,group,probeProfile)
    if err!=nil{return x,err}
    if isLatched() || ctx.Err()!=nil{return x,errors.New("Xray cancelled")}
    if prefs.xrayExit(){
        s.snapshot.ExpectExit=x.Expected
        if err=atomic(path("snapshot.json"),s.snapshot);err!=nil{return x,err}
    }
    return x,s.startXray(ctx,x)
}
