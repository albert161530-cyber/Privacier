package main

import (
    "context"
    "errors"
    "fmt"
    "net"
    "net/netip"
    "os"
    "path/filepath"
    "regexp"
    "strings"
    "time"
)

// Save the normalized host only. A URL path cannot be matched by IP routing.
type udpRule struct {
    Profile, App, Host string
    Port int
}
type udpPermit struct {
    IP netip.Addr
    Port int
    App string
}
const maxUDPRules=12

func validProfile(name string) bool {
    switch name {
    case "custom","stream","music","game","calls": return true
    }
    return false
}

var nonPublicUDP=[]netip.Prefix{
    netip.MustParsePrefix("0.0.0.0/8"),netip.MustParsePrefix("100.64.0.0/10"),
    netip.MustParsePrefix("192.0.0.0/24"),netip.MustParsePrefix("192.0.2.0/24"),
    netip.MustParsePrefix("192.88.99.0/24"),netip.MustParsePrefix("198.18.0.0/15"),
    netip.MustParsePrefix("198.51.100.0/24"),netip.MustParsePrefix("203.0.113.0/24"),
    netip.MustParsePrefix("240.0.0.0/4"),
}
func publicUDP(ip netip.Addr) bool {
    if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate(){return false}
    for _,p:=range nonPublicUDP {if p.Contains(ip){return false}}
    return true
}
var hostLabel=regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
func validUDPHost(host string) bool {
    if ip,e:=netip.ParseAddr(host); e==nil{return publicUDP(ip)}
    if len(host)>253{return false}
    labels:=strings.Split(host,".")
    if len(labels)<2{return false}
    for _,s:=range labels {if !hostLabel.MatchString(s){return false}}
    last:=labels[len(labels)-1]
    switch last {
    case "onion","localhost","local","internal","invalid","test","example","arpa","lan","home":return false
    }
    return len(last)>=2 && last[0]>='a' && last[0]<='z'
}
func validAppPath(path string) bool {
    return len(path)>6 && len(path)<=1024 && path[1:3]==":\\" && filepath.IsAbs(path) &&
        !strings.ContainsAny(path[2:],"\x00\r\n*?\"<>|:/") && filepath.Clean(path)==path &&
        strings.EqualFold(filepath.Ext(path),".exe")
}

func validateUDP(s Settings) error {
    if s.UDPProfile!="" && s.UDPProfile!="off" && !validProfile(s.UDPProfile){return errors.New("unknown UDP profile")}
    if len(s.UDPRules)>5*maxUDPRules || (len(s.UDPRules)>0 && (s.UDPProfile=="" || s.UDP!="")){
        return errors.New("invalid or mixed UDP configuration")
    }
    counts:=map[string]int{}
    for _,r:=range s.UDPRules{
        counts[r.Profile]++
        if !validProfile(r.Profile) || counts[r.Profile]>maxUDPRules{return errors.New("invalid UDP profile or more than 12 rules")}
        if !validUDPHost(r.Host) || r.Port<1 || r.Port>65535 || r.Port==53 || r.Port==853 {
            return errors.New("invalid public UDP destination or port")
        }
        if r.App!="" && !validAppPath(r.App){return errors.New("select a local application for UDP")}
        if r.Port==443 && r.App=="" {return errors.New("UDP 443 requires an application")}
        if r.Profile!=s.UDPProfile {continue}
        if guardMode(s)=="auto" || (r.App!="" && guardMode(s)!="scoped"){
            return errors.New("select automatic protection with UDP rules for application exceptions")
        }
        if r.App!=""{
            info,err:=os.Stat(r.App)
            if err!=nil || !info.Mode().IsRegular(){return errors.New("UDP application missing. Select the executable again")}
        }
    }
    return nil
}

type udpLookup func(context.Context,string)([]netip.Addr,error)

// A fixed loopback resolver directs new lookups to Tor's DNSPort. An absolute
// host prevents search suffix expansion. Never retry through the system resolver.
func torLookup(ctx context.Context,host string)([]netip.Addr,error){
    ctx,cancel:=context.WithTimeout(ctx,12*time.Second)
    defer cancel()
    r:=net.Resolver{PreferGo:true,StrictErrors:true,Dial:func(c context.Context,network,_ string)(net.Conn,error){
        if network!="udp" && network!="udp4"{return nil,errors.New("Tor DNS requires UDP")}
        return (&net.Dialer{}).DialContext(c,"udp4","127.0.0.1:9053")
    }}
    return r.LookupNetIP(ctx,"ip4",host+".")
}

func planUDP(ctx context.Context,s Settings,peers []string,lookup udpLookup)(map[string][]int,[]udpPermit,error){
    if err:=validateUDP(s);err!=nil{return nil,nil,err}
    direct,err:=exceptions(s.UDP)
    if err!=nil{return nil,nil,err}
    if len(direct)>0 || s.UDPProfile=="" || s.UDPProfile=="off" {return direct,nil,nil}
    ctx,cancel:=context.WithTimeout(ctx,35*time.Second)
    defer cancel()
    protected:=map[string]bool{}
    for _,peer:=range peers{protected[peer]=true}
    cache:=map[string][]netip.Addr{}
    var permits []udpPermit
    for i,r:=range s.UDPRules {
        if r.Profile!=s.UDPProfile {continue}
        ips:=cache[r.Host]
        if len(ips)==0{
            if ip,e:=netip.ParseAddr(r.Host);e==nil{ips=[]netip.Addr{ip}}else{
                ips,err=lookup(ctx,r.Host)
                if err!=nil || len(ips)==0 {return nil,nil,fmt.Errorf("Tor DNS could not resolve UDP rule %d",i+1)}
            }
            cache[r.Host]=ips
        }
        for _,ip:=range ips {
            ip=ip.Unmap()
            addr:=ip.String()
            if !publicUDP(ip) || protected[addr]{return nil,nil,errors.New("unsafe UDP address or Tor peer collision")}
            duplicate:=false
            for _,p:=range permits{
                if p.IP==ip && p.Port==r.Port {
                    if strings.EqualFold(p.App,r.App){duplicate=true;break}
                    if p.App=="" || r.App=="" {return nil,nil,errors.New("a UDP rule overlaps an all-apps rule")}
                }
            }
            if duplicate{continue}
            direct[addr]=append(direct[addr],r.Port)
            permits=append(permits,udpPermit{ip,r.Port,r.App})
            if len(direct)>maxUDPRules || len(permits)>48 {return nil,nil,errors.New("too many resolved UDP destinations. Narrow the profile")}
        }
    }
    return direct,permits,nil
}
