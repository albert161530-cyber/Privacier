package main

import (
    "context"
    "errors"
    "net/netip"
    "os"
    "path/filepath"
    "strings"
    "testing"
)

func TestUDPHostValidation(t *testing.T){
    for _,host:=range []string{"127.0.0.1","192.168.0.1","169.254.4.2","0.0.0.0","::1","198.19.0.1","100.64.0.1","240.0.0.1","203.0.113.1","example.com/track","bad..host","x.local","host.onion","example.com:443","user@example.com","*.test.org","localhost","one.-invalid.com"} {
        if validUDPHost(host){t.Errorf("unsafe host %s",host)}
    }
    for _,host:=range []string{"media.example.org","1.1.1.1","stun.example.net"}{
        if !validUDPHost(host){t.Error(host)}
    }
}
func TestUDPScopeAndProfileSelection(t *testing.T){
    s:=Settings{KillSwitch:"scoped",UDPProfile:"calls",UDPRules:[]udpRule{
        {"calls","","stun.example.org",3478},{"calls","","stun.example.org",3479},{"game","","game.example.org",27015},
    }}
    lookups:=0
    lookup:=func(ctx context.Context,host string)([]netip.Addr,error){
        lookups++
        if host!="stun.example.org"{t.Fatal("inactive rule was resolved")}
        return []netip.Addr{netip.MustParseAddr("1.1.1.1"),netip.MustParseAddr("1.1.1.1")},nil
    }
    m,p,e:=planUDP(context.Background(),s,nil,lookup)
    if e!=nil || !automaticProtection(s) || lookups!=1 || len(p)!=2 || len(m)!=1 || len(m["1.1.1.1"])!=2{t.Fatal(m,p,e)}
    if _,_,e=planUDP(context.Background(),s,[]string{"1.1.1.1"},lookup);e==nil{t.Fatal("Tor peer collision")}
    s.KillSwitch="auto"
    if guardSettings(s)==nil{t.Fatal("automatic mode must stay strict")}
    s.UDPProfile="off"
    if guardSettings(s)!=nil{t.Fatal("paused rules should be preserved")}
    if m,p,e=planUDP(context.Background(),s,nil,nil);e!=nil || len(m)+len(p)>0 {t.Fatal("inactive rules opened a route")}
}
func TestUDPApplicationAndPort(t *testing.T){
    exe:=filepath.Join(t.TempDir(),"Test Player.exe")
    if err:=os.WriteFile(exe,[]byte("fixture"),0600);err!=nil{t.Fatal(err)}
    s:=Settings{KillSwitch:"scoped",UDPProfile:"music",UDPRules:[]udpRule{{"music",exe,"9.9.9.9",443}}}
    m,p,err:=planUDP(context.Background(),s,nil,nil)
    if err!=nil || len(m)!=1 || len(p)!=1 || p[0].App!=exe || p[0].Port!=443{t.Fatal(m,p,err)}
    s.KillSwitch="urgent"
    if guardSettings(s)==nil{t.Fatal("lost program restriction")}
    s.KillSwitch="scoped"
    s.UDPRules[0].App=""
    for _,port:=range []int{0,53,443,853,65536}{
        s.UDPRules[0].Port=port
        if guardSettings(s)==nil{t.Fatal(port)}
    }
    s.UDPRules[0]=udpRule{"music",exe,"9.9.9.9",3478}
    s.UDPRules=append(s.UDPRules,udpRule{"music","","9.9.9.9",3478})
    if _,_,err=planUDP(context.Background(),s,nil,nil);err==nil{t.Fatal("overlapping programs")}
    for _,path:=range []string{`\\remote\test.exe`,`C:\a\..\b.exe`,`C:\a.cmd`,`player.exe`,`C:\file:other.exe`}{
        if validAppPath(path){t.Fatal(path)}
    }
}
func TestUDPLookupRejectsPartialFailure(t *testing.T){
    s:=Settings{KillSwitch:"scoped",UDPProfile:"game",UDPRules:[]udpRule{{"game","","1.1.1.1",3001},{"game","","media.example.net",3002}}}
    for _,reply:=range []string{"","192.168.1.1","::1","198.19.1.1"}{
        m,p,e:=planUDP(context.Background(),s,nil,func(context.Context,string)([]netip.Addr,error){
            if reply==""{return nil,errors.New("lookup failed")}
            return []netip.Addr{netip.MustParseAddr(reply)},nil
        })
        if e==nil || m!=nil || p!=nil{t.Fatal("partial UDP plan returned",reply)}
    }
}
func TestBrowserChannelValidation(t *testing.T){
    for _,id:=range []string{"","..",strings.Repeat("x",32),strings.Repeat("1",31),"a/../../b"}{
        if readBrowserPipe(id)==nil {t.Fatal(id)}
    }
    if !browserPipeID.MatchString(strings.Repeat("af",16)){t.Fatal("local channel ID")}
    for _,input:=range []string{`{"Name":"cmd.exe"}`,`{"Name":"Edge","Address":"file:///test"}`,`{"Name":"Firefox","Address":"https://example.org"}`}{
        if decodeBrowserRequest(strings.NewReader(input))==nil{t.Fatal("untrusted browser request")}
    }
}
