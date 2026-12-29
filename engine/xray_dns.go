package main

import (
    "bytes"
    "context"
    "errors"
    "io"
    "net"
    "net/http"
    "net/netip"
    "strings"
    "time"
)

const xrayDNS="xray-doh"

func xrayExchange(q []byte)([]byte,error){
    question,ok:=publicQuestion(q)
    if !ok{
        if question==nil{return nil,errors.New("invalid DNS question")}
        question[2]=0x81
        question[3]=0x83
        return question,nil
    }
    tr:=&http.Transport{Proxy:http.ProxyURL(localProxy),TLSHandshakeTimeout:7*time.Second}
    defer tr.CloseIdleConnections()
    client:=&http.Client{Transport:tr,Timeout:9*time.Second,CheckRedirect:func(*http.Request,[]*http.Request) error{return http.ErrUseLastResponse}}
    req,err:=http.NewRequest("POST","https://1.1.1.1/dns-query",bytes.NewReader(question))
    if err!=nil{return nil,err}
    req.Header.Set("Content-Type","application/dns-message")
    req.Header.Set("Accept","application/dns-message")
    res,err:=client.Do(req)
    if err!=nil{return nil,err}
    defer res.Body.Close()
    data,err:=io.ReadAll(io.LimitReader(res.Body,65536))
    if err!=nil{return nil,err}
    if res.StatusCode!=200 || len(data)<12 || len(data)>65535 || data[2]&128==0 || !bytes.Equal(data[:2],q[:2]){
        return nil,errors.New("bad DNS response through Xray")
    }
    return data,nil
}

func xrayLookup(ctx context.Context,host string)([]netip.Addr,error){
    resolver:=net.Resolver{PreferGo:true,StrictErrors:true,Dial:func(ctx context.Context,network,_ string)(net.Conn,error){
        if strings.HasPrefix(network,"tcp"){return (&net.Dialer{}).DialContext(ctx,"tcp4",listener)}
        return (&net.Dialer{}).DialContext(ctx,"udp4",listener)
    }}
    return resolver.LookupNetIP(ctx,"ip4",host+".")
}
