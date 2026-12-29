package main

import (
    "bytes"
    "context"
    "encoding/base64"
    "encoding/json"
    "errors"
    "os"
    "os/exec"
    "strings"
    syncatomic "sync/atomic"
    "testing"
    "time"
)

func ssExample(method string)string{
    return "ss://"+base64.RawURLEncoding.EncodeToString([]byte(method+":test+/=:pass"))+"@8.8.8.8:1234"
}
func vmExample(tls,host,method string)string{
    raw,_:=json.Marshal(map[string]any{"v":"2","add":"1.1.1.1","port":"443","id":"00000000-0000-4000-8000-000000000001","aid":"0","net":"tcp","type":"none","scy":method,"tls":tls,"sni":host,"authenticated_length":true})
    return "vmess://"+base64.StdEncoding.EncodeToString(raw)
}

func TestXrayEncryptedGroup(t *testing.T){
    ss,vm:=ssExample("aes-256-gcm"),vmExample("","","auto")
    group:=strings.Join([]string{ss,vm,vmExample("tls","vpn.example.org","aes-128-gcm"),exampleVLESS,ss},"\n")
    profiles,e:=parseCatalog(group,"")
    if e!=nil || len(profiles)!=4 || profiles[0].Password!="test+/=:pass"{t.Fatal("profile import failed")}
    for _,bad:=range []string{ssExample("rc4-md5"),ss+"?plugin=x",strings.Replace(ss,"8.8.8.8","127.0.0.1",1),vmExample("","","none"),vmExample("","","zero"),vmExample("reality","","auto"),vmExample("tls","bad.onion","auto"),"vmess://invalid",strings.Repeat(ss+"\n",20000)+ss}{
        if _,err:=parseCatalog(bad,"");err==nil{t.Fatal("unsafe or oversized profile accepted")}
    }
    for _,mode:=range []string{"xray","xray-tor","tor-xray"}{
        for i,x:=range profiles{
            cfg,err:=xrayConfig(Settings{RouteMode:mode},x)
            if err!=nil{t.Fatal(err)}
            var decoded struct{Outbounds []struct{
                Protocol string
                StreamSettings struct{Security string;Sockopt map[string]string}
                Settings struct{Security,Experiments,Password string}
            }}
            if json.Unmarshal(cfg,&decoded)!=nil || len(decoded.Outbounds)<2{t.Fatal("bad generated profile")}
            first:=decoded.Outbounds[0]
            if (first.StreamSettings.Security=="tls")!=(i>=2) || (first.StreamSettings.Sockopt["dialerProxy"]=="tor")!=(mode=="tor-xray"){t.Fatal("stream mismatch",i)}
            if i==0 && (first.Protocol!="shadowsocks" || first.Settings.Password!=x.Password){t.Fatal("SS mapping")}
            if (i==1 || i==2) && (first.Protocol!="vmess" || first.Settings.Security!=x.Method || first.Settings.Experiments!="AuthenticatedLength"){t.Fatal("VMess mapping")}
            trial,err:=xrayConfigOn(Settings{RouteMode:mode},x,31080,"temporary-test-password")
            if err!=nil || !bytes.Contains(trial,[]byte("full:check.torproject.org")) ||
                !bytes.Contains(trial,[]byte("temporary-test-password")) || !bytes.Contains(trial,[]byte("tcp,udp")) ||
                bytes.Contains(cfg,[]byte("temporary-test-password")){t.Fatal("probe isolation")}
            if bin:=os.Getenv("PRIVACIER_TEST_XRAY");bin!=""{
                for _,config:=range [][]byte{cfg,trial}{
                cmd:=exec.Command(bin,"run","-test","-format","json","-config","stdin:")
                cmd.Stdin=bytes.NewReader(config)
                if cmd.Run()!=nil{t.Fatal("offline profile failed",i,mode)}
                }
            }
        }
    }
    large:=strings.Repeat(ss+"\n",1346)+vm
    s:=Settings{RouteMode:"xray",XraySecret:large}
    if prepareMode(&s,Settings{})!=nil || strings.Contains(s.XraySecret,"ss://"){t.Fatal("large vault failed")}
    if loaded,e:=s.endpoints();e!=nil || len(loaded)!=2{t.Fatal("group round trip")}
}

func TestAutoSelectAndExit(t *testing.T){
    ctx:=context.Background()
    profiles,err:=parseCatalog(exampleVLESS+"\n"+ssExample("aes-128-gcm")+"\n"+vmExample("","","auto"),"")
    if err!=nil{t.Fatal(err)}
    s:=Settings{RouteMode:"xray"}
    test:=func(_ context.Context,_ Settings,x xrayEndpoint)(string,time.Duration,error){
        switch x.Protocol{
        case "vmess":return x.IP,2*time.Millisecond,nil
        case "shadowsocks":return "9.9.9.9",time.Millisecond,nil
        default:return x.IP,5*time.Millisecond,nil
        }
    }
    if x,e:=selectProfile(ctx,s,profiles,test);e!=nil || x.Protocol!="vmess"{t.Fatal("unverified exit selected")}
    s.XrayExitIP="auto"
    if x,e:=selectProfile(ctx,s,profiles,test);e!=nil || x.Protocol!="shadowsocks" || x.Expected!="9.9.9.9"{t.Fatal("egress detection")}
    s.XrayExitIP=""
    var calls syncatomic.Int32
    broken:=func(context.Context,Settings,xrayEndpoint)(string,time.Duration,error){
        calls.Add(1)
        return "",0,errors.New("offline")
    }
    if _,e:=selectProfile(ctx,s,profiles[:1],broken);e!=nil || calls.Load()!=0{t.Fatal("manual selection probed")}
    many:=make([]xrayEndpoint,1347)
    if _,e:=selectProfile(ctx,s,many,broken);e==nil || calls.Load()!=autoAttempts{t.Fatal("unbounded probing or silent fallback")}
    calls.Store(0)
    retry:=func(_ context.Context,_ Settings,_ xrayEndpoint)(string,time.Duration,error){
        if calls.Add(1)<=autoBatch{return "",0,errors.New("offline")}
        return "8.8.8.8",time.Millisecond,nil
    }
    if _,e:=selectProfile(ctx,Settings{RouteMode:"xray-tor"},many,retry);e!=nil || calls.Load()!=2*autoBatch{t.Fatal("second batch")}
    stopped,cancel:=context.WithCancel(ctx)
    cancel()
    if _,e:=selectProfile(stopped,s,profiles,test);e==nil{t.Fatal("cancelled")}
}
