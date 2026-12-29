package main

import (
    "bytes"
    "encoding/base64"
    "encoding/json"
    "os"
    "os/exec"
    "strings"
    "testing"
)

const exampleVLESS="vless://00000000-0000-4000-8000-000000000001@8.8.4.4:443?security=tls&type=tcp&sni=vpn.example.org&encryption=none"

func TestXrayProfileIsRestricted(t *testing.T){
    for _,raw:=range []string{"",exampleVLESS+"&allowInsecure=1",exampleVLESS+"&type=ws",exampleVLESS+"&flow=other",
        strings.Replace(exampleVLESS,"tls","none",1),strings.Replace(exampleVLESS,"8.8.4.4","127.0.0.1",1),
        strings.Replace(exampleVLESS,"8.8.4.4","server.invalid",1),strings.Replace(exampleVLESS,"443","0",1),
        strings.Replace(exampleVLESS,"vpn.example.org","bad.onion",1),strings.Replace(exampleVLESS,"vless","file",1)} {
        if _,err:=parseVLESS(raw,"");err==nil{t.Fatal("accepted invalid profile")}
    }
    if _,err:=parseVLESS(exampleVLESS,"192.168.0.1");err==nil{t.Fatal("unsafe exit")}
    for _,s:=range []Settings{{RouteMode:"other"},{RouteMode:"xray",NodeMode:"relay"},{RouteMode:"xray-tor",BridgeMode:"manual"},{RouteMode:"tor-xray",KillSwitch:"gui"}}{
        if validateMode(s)==nil{t.Fatal(s.RouteMode)}
    }
}

func TestXrayModesAndOfflineConfigs(t *testing.T){
    endpoint,err:=parseVLESS(exampleVLESS,"")
    if err!=nil || endpoint.Expected!="8.8.4.4"{t.Fatal(err)}
    for _,mode:=range []string{"","tor","xray","tor-xray","xray-tor"}{
        s:=Settings{RouteMode:mode}
        if err:=validateMode(s);err!=nil{t.Fatal(err)}
        if s.xrayFirst()!=(mode=="xray" || mode=="xray-tor") || s.torEnabled()!=(mode!="xray") ||
            s.xrayExit()!=(mode=="xray" || mode=="tor-xray"){t.Fatal(mode)}
        tor:=torConfig(s)
        if strings.Contains(tor,"Socks5Proxy 127.0.0.1:19080")!=(mode=="xray-tor"){t.Fatal("bad upstream",mode)}
        if strings.Contains(tor,"SocksPort 127.0.0.1:19150")!=(mode=="tor-xray"){t.Fatal("bad Tor listener",mode)}
        if !s.xrayEnabled(){continue}
        raw,err:=xrayConfig(s,endpoint)
        if err!=nil || !json.Valid(raw){t.Fatal("invalid JSON")}
        data:=string(raw)
        for _,test:=range []string{"\"listen\":\"127.0.0.1\"","\"security\":\"tls\"","\"protocol\":\"vless\"","\"udp\":false","\"serverName\":\"vpn.example.org\""}{
            if !strings.Contains(data,test){t.Fatal(mode,test)}
        }
        if strings.Contains(data,"\"dialerProxy\":\"tor\"")!=(mode=="tor-xray") ||
            strings.Contains(data,"\"port\":19150")!=(mode=="tor-xray") ||
            strings.Contains(data,"\"port\":19080")!=(mode=="xray-tor") ||
            strings.Contains(data,"freedom") || strings.Contains(data,"allowInsecure"){t.Fatal("invalid routing",mode)}
        if bin:=os.Getenv("PRIVACIER_TEST_XRAY");bin!=""{
            cmd:=exec.Command(bin,"run","-test","-format","json","-config","stdin:")
            cmd.Stdin=bytes.NewReader(raw)
            if output,err:=cmd.CombinedOutput();err!=nil{t.Fatalf("offline Xray config %s: %v %s",mode,err,output)}
        }
    }
}

func TestXrayExitAndDNS(t *testing.T){
    data:=[]byte("{\"IsTor\":false,\"IP\":\"1.1.1.1\"}")
    if _,e:=confirmedRoute(data,"");e==nil{t.Fatal("non-Tor result accepted for a Tor exit")}
    if _,e:=confirmedRoute(data,"9.9.9.9");e==nil{t.Fatal("wrong Xray exit")}
    if ip,e:=confirmedRoute(data,"1.1.1.1");e!=nil || ip!="1.1.1.1"{t.Fatal(e)}
    header:="\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x01"
    question,ok:=publicQuestion([]byte(header+"\x07example\x03org\x00\x00\x01\x00\x01extra"))
    if !ok || bytes.Contains(question,[]byte("extra")) || question[11]!=0{t.Fatal("DNS metadata")}
    for _,name:=range []string{"\x03foo\x05onion","\x03foo\x05LOCAL","\x03foo"}{
        answer,err:=xrayExchange([]byte(header+name+"\x00\x00\x01\x00\x01"))
        if err!=nil || answer[3]&15!=3{t.Fatal("local name reached public resolver")}
    }
    for _,q:=range [][]byte{nil,[]byte(header+"\xc0\x0c\x00\x01\x00\x01"),[]byte(header+"\x3fhello")}{
        if _,ok:=publicQuestion(q);ok{t.Fatal("bad DNS accepted")}
    }
}

func TestXrayPinnedAsset(t *testing.T){
    testRoot(t)
    if !digest.MatchString(xraySHA256) || !strings.HasSuffix(xrayDownload,"/"+xrayTag+"/Xray-windows-64.zip"){t.Fatal("xray release")}
    bad:=path("bad.zip")
    if err:=os.WriteFile(bad,[]byte("invalid"),0600);err!=nil{t.Fatal(err)}
    if err:=extractXray(bad);err==nil || !strings.Contains(err.Error(),"digest"){t.Fatal("accepted a changed archive")}
    if archive:=os.Getenv("PRIVACIER_TEST_XRAY_ZIP");archive!=""{
        if err:=extractXray(archive);err!=nil{t.Fatal(err)}
    }
}

func TestXrayProfileVault(t *testing.T){
    s:=Settings{RouteMode:"xray",XraySecret:exampleVLESS}
    if err:=prepareMode(&s,Settings{});err!=nil{t.Fatal(err)}
    if s.XraySecret=="" || strings.Contains(s.XraySecret,"vless://"){t.Fatal("raw profile stored")}
    next:=Settings{RouteMode:"xray-tor"}
    if e:=prepareMode(&next,s);e!=nil || next.XraySecret!=s.XraySecret{t.Fatal("profile lost")}
    empty:=Settings{RouteMode:"tor",XraySecret:"forget"}
    if e:=prepareMode(&empty,next);e!=nil || empty.XraySecret!=""{t.Fatal("could not forget profile")}
}

// Regression guard for the old native Tor launcher.
func TestNativeBraveTorFlags(t *testing.T){
    for _,name:=range []string{"Brave","Chrome","Edge"}{
        args:=chromiumArgs(name,"temporary directory")
        flags:=map[string]bool{}
        for _,flag:=range args{flags[flag]=true}
        if flags["--tor"] || flags["--incognito"]!=(name=="Chrome") || flags["--inprivate"]!=(name=="Edge") ||
            !flags["--user-data-dir=temporary directory"] || !flags["--proxy-server=socks5://127.0.0.1:9050"] ||
            !flags["--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"] || !flags["--disable-quic"] {
            t.Fatal("incorrect browser mode",name)
        }
    }
}

func TestProfileImportReality(t *testing.T){
    key:=base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1},32))
    base:=strings.Replace(exampleVLESS,"security=tls","security=reality",1)
    raw:=base+"&pbk="+key+"&sid=0102abcd&fp=chrome&flow=xtls-rprx-vision"
    for _,invalid:=range []string{base,base+"&pbk=a",base+"&pbk="+key+"&sid=0",raw+"&sid=ff",raw+"&allowInsecure=1",
        raw+"&alpn=h2",exampleVLESS+"&pbk="+key,exampleVLESS+"&sid=10",base+"&pbk="+key+"&sid=abcdefabcdefabcdef",
        base+"&pbk="+key+"&fp=unknown",base+"&pbk="+key+"&sid=zz",base+"&pbk="+strings.Repeat("A",43)}{
        if _,err:=parseVLESS(invalid,"");err==nil || strings.Contains(err.Error(),key){t.Fatal("accepted or disclosed invalid profile")}
    }
    for _,fp:=range []string{"chrome","firefox","random","safari"}{
        endpoint,err:=parseVLESS(strings.Replace(raw,"fp=chrome","fp="+fp,1),"1.1.1.1")
        if err!=nil || endpoint.Expected!="1.1.1.1" || endpoint.Fingerprint!=fp{t.Fatal("profile mapping")}
    }
    endpoint,err:=parseVLESS(raw,"")
    if err!=nil{t.Fatal(err)}
    for _,mode:=range []string{"xray","tor-xray","xray-tor"}{
        config,err:=xrayConfig(Settings{RouteMode:mode},endpoint)
        if err!=nil{t.Fatal(err)}
        var result struct{Outbounds []struct{StreamSettings struct{
            Security string
            RealitySettings map[string]string
            TLSSettings any
            Sockopt map[string]string
        }}}
        if json.Unmarshal(config,&result)!=nil || len(result.Outbounds)<2 {t.Fatal("empty config")}
        tr:=result.Outbounds[0].StreamSettings
        r:=tr.RealitySettings
        if tr.Security!="reality" || tr.TLSSettings!=nil || r["password"]!=key || r["fingerprint"]!="chrome" ||
            r["shortId"]!="0102abcd" || r["serverName"]!="vpn.example.org" ||
            (tr.Sockopt["dialerProxy"]=="tor")!=(mode=="tor-xray"){t.Fatal("REALITY configuration",mode)}
        if bin:=os.Getenv("PRIVACIER_TEST_XRAY");bin!=""{
            cmd:=exec.Command(bin,"run","-test","-format","json","-config","stdin:")
            cmd.Stdin=bytes.NewReader(config)
            if err:=cmd.Run();err!=nil{t.Fatal("offline REALITY validation failed",mode,err)}
        }
    }
}
