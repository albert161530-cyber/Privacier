package main

import (
    "bytes"
    "encoding/base64"
    "encoding/json"
    "errors"
    "io"
    "net/netip"
    "net/url"
    "strconv"
    "strings"
    "unicode"
    "unicode/utf8"
)

const maxProfileBytes = 4<<20
var invalidProfile = errors.New("Invalid server profile. Import a compatible profile again")

func parseCatalog(raw,expected string)([]xrayEndpoint,error){
    if expected=="auto"{expected=""} // Probe and pin the actual public exit for this session.
    if len(raw)==0 || len(raw)>maxProfileBytes || strings.Count(raw,"\n")>=20000{return nil,invalidProfile}
    var group []xrayEndpoint
    seen:=make(map[string]bool)
    for _,line:=range strings.Split(raw,"\n"){
        if len(line)==0 || len(line)>4096 || strings.ContainsAny(line,"\r\t\\"){return nil,invalidProfile}
        if seen[line]{continue}
        seen[line]=true
        var x xrayEndpoint
        var err error
        switch {
        case strings.HasPrefix(line,"vless://"): x,err=parseVLESS(line,expected)
        case strings.HasPrefix(line,"ss://"): x,err=parseSS(line)
        case strings.HasPrefix(line,"vmess://"): x,err=parseVMess(line[8:])
        default: return nil,invalidProfile
        }
        if err!=nil{return nil,err}
        if expected!=""{x.Expected=expected}else{x.Expected=x.IP}
        for _,s:=range []string{x.IP,x.Expected}{
            ip,e:=netip.ParseAddr(s)
            if e!=nil || !publicUDP(ip){return nil,invalidProfile}
        }
        if x.Port<1 || x.Port>65535{return nil,invalidProfile}
        group=append(group,x)
    }
    return group,nil
}

// The desktop converts legacy and SIP002 links to this single representation.
func parseSS(raw string)(xrayEndpoint,error){
    var x xrayEndpoint
    u,e:=url.Parse(raw)
    if e!=nil || u.User==nil || u.Path!="" || u.RawQuery!="" || u.ForceQuery || u.Fragment!=""{return x,invalidProfile}
    if _,ok:=u.User.Password();ok{return x,invalidProfile}
    auth,e:=base64.RawURLEncoding.Strict().DecodeString(u.User.Username())
    if e!=nil || !utf8.Valid(auth){return x,invalidProfile}
    defer clear(auth)
    method,password,ok:=strings.Cut(string(auth),":")
    if !ok || password=="" || strings.IndexFunc(password,unicode.IsControl)>=0{return x,invalidProfile}
    switch method{
    case "aes-256-gcm","aes-128-gcm","chacha20-ietf-poly1305","chacha20-poly1305":
    default:return x,invalidProfile
    }
    port,e:=strconv.Atoi(u.Port())
    if e!=nil{return x,invalidProfile}
    return xrayEndpoint{Protocol:"shadowsocks",IP:u.Hostname(),Port:port,Method:method,Password:password},nil
}

// Only the normalized VMess fields can reach the core. Never pass through
// provider-owned JSON as executable settings.
func parseVMess(encoded string)(xrayEndpoint,error){
    var x xrayEndpoint
    data,e:=base64.StdEncoding.Strict().DecodeString(encoded)
    if e!=nil || !utf8.Valid(data){return x,invalidProfile}
    defer clear(data)
    var v struct{
        V,Add,Port,ID,Aid,Scy,Net,Type,TLS,SNI string
        AuthenticatedLength bool `json:"authenticated_length"`
    }
    decoder:=json.NewDecoder(bytes.NewReader(data))
    decoder.DisallowUnknownFields()
    if decoder.Decode(&v)!=nil || decoder.Decode(new(any))!=io.EOF || v.V!="2" || v.Aid!="0" ||
        v.Net!="tcp" || v.Type!="none" || !xrayID.MatchString(v.ID){return x,invalidProfile}
    switch v.Scy{
    case "auto","aes-128-gcm","chacha20-poly1305":
    default:return x,invalidProfile
    }
    switch v.TLS{
    case "tls":
        if !validUDPHost(v.SNI){return x,invalidProfile}
        if _,e:=netip.ParseAddr(v.SNI);e==nil && v.SNI!=v.Add{return x,invalidProfile}
    case "":
        if v.SNI!=""{return x,invalidProfile}
    default:return x,invalidProfile
    }
    port,e:=strconv.Atoi(v.Port)
    if e!=nil{return x,invalidProfile}
    return xrayEndpoint{Protocol:"vmess",IP:v.Add,Port:port,ID:v.ID,Method:v.Scy,SNI:v.SNI,AuthLength:v.AuthenticatedLength},nil
}
