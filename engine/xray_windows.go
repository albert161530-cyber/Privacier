package main

import (
    "archive/zip"
    "bytes"
    "context"
    "encoding/base64"
    "encoding/json"
    "errors"
    "fmt"
    "net"
    "net/netip"
    "net/url"
    "os"
    "os/exec"
    "path/filepath"
    "regexp"
    "runtime"
    "strconv"
    "strings"
    "syscall"
    "time"
    "unsafe"
)

// Windows x64 ZIP fingerprint from the ScoopInstaller/Main Xray manifest.
const xraySHA256 = "911102b2e68f91e38c44a54081657c25c586a1f4119a809b68e24c2e382a369d"
const xrayTag = "v26.12.22"
const xrayArchive = "Xray-windows-64.zip"
const xrayDownload = "https://github.com/XTLS/Xray-core/releases/download/"+xrayTag+"/"+xrayArchive

type xrayEndpoint struct {
    IP, SNI, ID, Flow, Expected string
    Protocol, Method, Password string
    AuthLength bool
    Port int
    Fingerprint, RealityKey, ShortID string
    ALPN []string
}
type configMap = map[string]any
func (s Settings) xrayEnabled() bool {return s.RouteMode=="xray" || s.RouteMode=="tor-xray" || s.RouteMode=="xray-tor"}
func (s Settings) xrayFirst() bool {return s.RouteMode=="xray" || s.RouteMode=="xray-tor"}
func (s Settings) xrayExit() bool {return s.RouteMode=="xray" || s.RouteMode=="tor-xray"}
func (s Settings) torEnabled() bool {return s.RouteMode!="xray"}
func (s Settings) xrayPort() int {if s.RouteMode=="xray-tor"{return 19080};return 9050}
func (s Settings) torPort() int {if s.RouteMode=="tor-xray"{return 19150};return 9050}

func validateMode(s Settings) error {
    if s.RouteMode=="" || s.RouteMode=="tor"{return nil}
    if !s.xrayEnabled(){return errors.New("Unknown connection mode")}
    if s.NodeMode!="" && s.NodeMode!="off"{return errors.New("Select Tor alone for relay or bridge hosting")}
    if s.BridgeMode!="" && s.BridgeMode!="direct"{return errors.New("Select direct bridges mode before using Xray")}
    if !automaticProtection(s){return errors.New("Xray requires automatic protection or automatic protection with UDP rules")}
    return nil
}

var xrayShortID = regexp.MustCompile("^([a-fA-F0-9]{2}){0,8}$")
var xrayID = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
func parseVLESS(link,expected string)(xrayEndpoint,error){
    bad:=errors.New("Use a VLESS TCP/RAW link with a public IPv4 address, port, SNI and TLS or REALITY. Check the key, fingerprint and short ID")
    var x xrayEndpoint
    if len(link)>4096 || strings.ContainsAny(link,"\r\n\t\\"){return x,bad}
    u,err:=url.Parse(link)
    if err!=nil || u.Scheme!="vless" || u.User==nil || !xrayID.MatchString(u.User.Username()) ||
        (u.Path!="" && u.Path!="/"){return x,bad}
    if _,ok:=u.User.Password();ok{return x,bad}
    ip,err:=netip.ParseAddr(u.Hostname())
    if err!=nil || !publicUDP(ip){return x,bad}
    port,err:=strconv.Atoi(u.Port())
    if err!=nil || port<1 || port>65535{return x,bad}
    q,err:=url.ParseQuery(u.RawQuery)
    if err!=nil{return x,bad}
    for key,values:=range q {
        if len(values)!=1{return x,bad}
        switch key{
        case "security","type","encryption","flow","sni","headerType","fp","pbk","sid","alpn":
        default:return x,errors.New("Unsupported VLESS option. Use TCP/RAW with TLS or REALITY")
        }
    }
    security:=q.Get("security")
    if (security!="tls" && security!="reality") || (q.Get("type")!="" && q.Get("type")!="tcp" && q.Get("type")!="raw") ||
        (q.Get("headerType")!="" && q.Get("headerType")!="none") ||
        (q.Get("encryption")!="" && q.Get("encryption")!="none") ||
        (q.Get("flow")!="" && q.Get("flow")!="xtls-rprx-vision"){return x,bad}
    sni:=strings.ToLower(q.Get("sni"))
    if !validUDPHost(sni) || net.ParseIP(sni)!=nil{return x,bad}
    if q.Has("fp"){
        switch q.Get("fp"){case "chrome","firefox","safari","random":default:return x,bad}
    }
    if security=="reality"{
        key:=q.Get("pbk")
        decoded,e:=base64.RawURLEncoding.Strict().DecodeString(key)
        if len(key)!=43 || e!=nil || len(decoded)!=32 || bytes.Equal(decoded,make([]byte,32)) ||
            !xrayShortID.MatchString(q.Get("sid")) || q.Has("alpn"){return x,bad}
    }else if q.Has("pbk") || q.Has("sid"){return x,bad}
    if q.Has("alpn"){
        x.ALPN=strings.Split(q.Get("alpn"),",")
        if len(x.ALPN)>2{return xrayEndpoint{},bad}
        for _,protocol:=range x.ALPN{
            if protocol!="h2" && protocol!="http/1.1"{return xrayEndpoint{},bad}
        }
    }
    if expected==""{expected=ip.String()}
    exit,err:=netip.ParseAddr(expected)
    if err!=nil || !publicUDP(exit){return x,errors.New("Enter a public IPv4 address for the expected Xray exit")}
    x.IP,x.Port,x.SNI,x.ID,x.Flow,x.Expected=ip.String(),port,sni,u.User.Username(),q.Get("flow"),exit.String()
    x.Fingerprint,x.RealityKey,x.ShortID=q.Get("fp"),q.Get("pbk"),q.Get("sid")
    if security=="reality" && x.Fingerprint==""{x.Fingerprint="chrome"}
    return x,nil
}

// The user-scoped Windows Data Protection API supplies protection for the entire normalized profile.
// It never appears in the command line, diagnostics, or a temporary JSON file.
type pvBlob struct {Size uint32; Data *byte}
func xrayVault(in []byte,seal bool)([]byte,error){
    if len(in)==0 || len(in)>maxProfileBytes+65536{return nil,errors.New("Invalid Xray profile length")}
    method:="CryptUnprotectData"
    if seal{method="CryptProtectData"}
    src:=pvBlob{uint32(len(in)),&in[0]}
    var dst pvBlob
    ok,_,_:=syscall.NewLazyDLL(system("crypt32.dll")).NewProc(method).Call(
        uintptr(unsafe.Pointer(&src)),0,0,0,0,1,uintptr(unsafe.Pointer(&dst)))
    runtime.KeepAlive(in)
    if ok==0 || dst.Data==nil{return nil,errors.New("Windows could not access the Xray profile. Paste it again under this account")}
    defer syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree").Call(uintptr(unsafe.Pointer(dst.Data)))
    data:=unsafe.Slice(dst.Data,int(dst.Size))
    defer clear(data)
    return bytes.Clone(data),nil
}
func (s Settings) endpoints()([]xrayEndpoint,error){
    var none []xrayEndpoint
    if s.XraySecret==""{return none,errors.New("Import and save an Xray profile before connecting")}
    protected,err:=base64.StdEncoding.DecodeString(s.XraySecret)
    if err!=nil{return none,errors.New("Invalid stored Xray profile")}
    raw,err:=xrayVault(protected,false)
    if err!=nil{return none,err}
    defer clear(raw)
    return parseCatalog(string(raw),s.XrayExitIP)
}
func prepareMode(s *Settings,previous Settings) error {
    if err:=validateMode(*s);err!=nil{return err}
    switch s.XraySecret {
    case "": s.XraySecret=previous.XraySecret
    case "forget": s.XraySecret="";s.XrayExitIP=""
    default:
        if _,err:=parseCatalog(s.XraySecret,s.XrayExitIP);err!=nil{return err}
        encrypted,err:=xrayVault([]byte(s.XraySecret),true)
        if err!=nil{return err}
        s.XraySecret=base64.StdEncoding.EncodeToString(encrypted)
    }
    if s.xrayEnabled(){_,err:=s.endpoints();return err}
    return nil
}

func xrayConfig(s Settings,x xrayEndpoint)([]byte,error){
    return xrayConfigOn(s,x,s.xrayPort(),"")
}
func xrayConfigOn(s Settings,x xrayEndpoint,port int,probePassword string)([]byte,error){
    transport:=configMap{"network":"raw"}
    if x.RealityKey!=""{
        transport["security"]="reality"
        transport["realitySettings"]=configMap{
            "serverName":x.SNI, "fingerprint":x.Fingerprint, "password":x.RealityKey, "shortId":x.ShortID,
        }
    }else if x.SNI=="" && (x.Protocol=="vmess" || x.Protocol=="shadowsocks"){
        transport["security"]="none" // The selected protocol supplies AEAD.
    }else{
        tls:=configMap{"serverName":x.SNI}
        if x.Fingerprint!=""{tls["fingerprint"]=x.Fingerprint}
        if x.ALPN!=nil{tls["alpn"]=x.ALPN}
        transport["security"]="tls"
        transport["tlsSettings"]=tls
    }
    if s.RouteMode=="tor-xray"{transport["sockopt"]=configMap{"dialerProxy":"tor"}}
    settings:=configMap{"address":x.IP,"port":x.Port}
    protocol:=x.Protocol
    switch protocol {
    case "", "vless":
        protocol="vless"
        settings["id"]=x.ID
        settings["encryption"]="none"
        if x.Flow!=""{settings["flow"]=x.Flow}
    case "vmess":
        settings["id"]=x.ID
        settings["security"]=x.Method
        if x.AuthLength{settings["experiments"]="AuthenticatedLength"}
    case "shadowsocks":
        settings["method"]=x.Method
        settings["password"]=x.Password
    default:return nil,invalidProfile
    }
    out:=[]configMap{{"tag":"uplink","protocol":protocol,"settings":settings,"streamSettings":transport}}
    if s.RouteMode=="tor-xray"{
        out=append(out,configMap{"tag":"tor","protocol":"socks","settings":configMap{"address":"127.0.0.1","port":s.torPort()}})
    }
    out=append(out,configMap{"tag":"reject","protocol":"blackhole","settings":configMap{}})
    local:=configMap{"auth":"noauth","udp":false}
    rules:=[]configMap{
        {"type":"field","domain":[]string{"domain:onion","domain:localhost","domain:local"},"outboundTag":"reject"},
        {"type":"field","network":"udp","outboundTag":"reject"},
    }
    if probePassword!=""{
        // A temporary listener is never a general-purpose path out of the machine.
        local["auth"]="password"
        local["users"]=[]configMap{{"user":"probe","pass":probePassword}}
        rules=[]configMap{
            {"type":"field","network":"tcp","port":"443","domain":[]string{"full:check.torproject.org"},"outboundTag":"uplink"},
            {"type":"field","network":"tcp,udp","outboundTag":"reject"},
        }
    }
    return json.Marshal(configMap{
        "log":configMap{"loglevel":"none"},
        "inbounds":[]configMap{{"tag":"local","listen":"127.0.0.1","port":port,"protocol":"socks","settings":local}},
        "outbounds":out,
        "routing":configMap{"domainStrategy":"AsIs","rules":rules},
    })
}

func installXray() error {
    if err:=os.MkdirAll(path("cache"),0700);err!=nil{return err}
    archive:=path("cache","xray-"+xrayTag+".zip")
    if err:=download(xrayDownload,archive,xraySHA256);err!=nil{return fmt.Errorf("Xray archive: %w",err)}
    return extractXray(archive)
}

func extractXray(archive string) error {
    folder:=path("components","xray")
    bin:=filepath.Join(folder,"xray.exe")
    file:=filepath.Join(folder,"release.json")
    if err:=os.MkdirAll(folder,0700);err!=nil{return err}
    // A mutable installation record alone cannot authorize an executable.
    if hash(archive)!=xraySHA256{return errors.New("Xray archive digest mismatch")}
    z,err:=zip.OpenReader(archive)
    if err!=nil{return err}
    defer z.Close()
    var item *zip.File
    for _,f:=range z.File{
        if strings.EqualFold(f.Name,"xray.exe") && f.Mode().IsRegular(){
            if item!=nil{return errors.New("Duplicate Xray executable")}
            item=f
        }
    }
    if item==nil{return errors.New("Xray executable missing")}
    fileIn,err:=item.Open()
    if err!=nil{return err}
    defer fileIn.Close()
    tmp,err:=writeTemp(bin,fileIn,150<<20)
    if err!=nil{return err}
    defer os.Remove(tmp)
    if err=validatePE(tmp,false);err!=nil{return err}
    lock:=componentRecord{xrayTag,hash(tmp),xraySHA256}
    if !digest.MatchString(lock.SHA256){return errors.New("Cannot hash Xray")}
    if err=os.Rename(tmp,bin);err!=nil{return err}
    return atomic(file,lock)
}

func (s *Session) startXray(ctx context.Context, endpoint xrayEndpoint) error {
    cfg,err:=xrayConfig(prefs,endpoint)
    if err!=nil{return err}
    defer clear(cfg)
    bin:=path("components","xray","xray.exe")
    for _,test:=range []bool{true,false}{
        args:=[]string{"run","-format","json","-config","stdin:"}
        if test{args=append(args,"-test")}
        // The long-lived core must outlive the cancellable setup context.
        command:=exec.Command(bin,args...)
        if test{
            check,cancel:=context.WithTimeout(ctx,20*time.Second)
            defer cancel()
            command=exec.CommandContext(check,bin,args...)
        }
        cmd:=hidden(command)
        cmd.Dir=filepath.Dir(bin)
        cmd.Stdin=bytes.NewReader(cfg)
        if test{
            if err=cmd.Run();err!=nil{return errors.New("Xray rejected the client configuration")}
            continue
        }
        if err=cmd.Start();err!=nil{return fmt.Errorf("Xray start: %w",err)}
        s.xray=cmd
    }
    return waitLocalProxy(ctx,s.xray,prefs.xrayPort())
}
func waitLocalProxy(ctx context.Context,cmd *exec.Cmd,port int) error {
    where:=net.JoinHostPort("127.0.0.1",strconv.Itoa(port))
    wait,cancel:=context.WithTimeout(ctx,15*time.Second)
    defer cancel()
    for wait.Err()==nil && !isLatched(){
        conn,err:=net.DialTimeout("tcp4",where,250*time.Millisecond)
        if err==nil{
            conn.Close()
            _,err=psContext(wait,"proxy-owner",map[string]int{"Port":port,"Process":cmd.Process.Pid})
            return err
        }
        select{case <-wait.Done():return wait.Err();case <-time.After(150*time.Millisecond):}
    }
    return errors.New("Local SOCKS listener unavailable")
}
