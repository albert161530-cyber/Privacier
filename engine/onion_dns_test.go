package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestMappedOnionDNS(t *testing.T) {
	virtual := netip.MustParseAddr("198.19.1.42")
	var hosts []string
	publics := 0
	newExchange := func() dnsExchange {
		return torDNSExchange(func(host string) (netip.Addr, error) {
			hosts = append(hosts, host)
			return virtual, nil
		}, func(upstream string, q []byte) ([]byte, error) {
			publics++
			return localDNSAnswer(q, 0), nil
		})
	}
	send := newExchange()
	for _, tcp := range []bool{false,true} {
		for _, host := range []string{onionProbeHost,strings.ToUpper(onionProbeHost),"www."+onionProbeHost} {
			q := wireDNSRequest(host,1)
			a := systemDNSReply(torDNSPort, q, tcp, send)
			if !virtualOnionAnswer(q,a) || !bytes.Equal(a[len(a)-4:],virtual.AsSlice()) {t.Fatal("wrong mapped reply")}
		}
		for _, test := range []struct{dst,host string; kind uint16; code byte}{
			{xrayDNS,onionProbeHost,1,3}, {torDNSPort,onionProbeHost,28,0},
			{torDNSPort,onionProbeHost+".corp",1,3}, {torDNSPort,strings.Repeat("a",56)+".onion",1,2},
			{torDNSPort,"bad=x."+onionProbeHost,1,2}, {torDNSPort,"bad\r\n."+onionProbeHost,1,1},
		}{
			answer := systemDNSReply(test.dst, wireDNSRequest(test.host,test.kind),tcp,send)
			if len(answer)<12 || answer[3]&15!=test.code || answer[7]!=0 {t.Fatalf("unexpected DNS result for %q",test.host)}
		}
	}
	if publics!=0 || len(hosts)!=2 || hosts[0]!=onionProbeHost || hosts[1]!="www."+onionProbeHost {t.Fatal("onion cache or upstream leak")}
	systemDNSReply(torDNSPort,wireDNSRequest("example.com",1),false,send)
	if publics!=1 {t.Fatal("public DNS routing")}
	other := newExchange()
	got,ok := localOnionProbe(func(dst string,q []byte)([]byte,error){
		if dst!=listener {t.Fatal("not loopback")}
		return systemDNSReply(torDNSPort,q,false,other),nil
	})
	if !ok || got!=virtual || len(hosts)!=3 || !matchesOnionResult(" 198.19.1.42\r\n",got) {t.Fatal("session probe")}
	for _, bad := range []string{"", "not an address","198.19.1.41","198.19.1.42\n1.2.3.4"} {
		if matchesOnionResult(bad,got) {t.Fatal("accepted mismatch")}
	}
	if _,ok:=localOnionProbe(func(_ string,q []byte)([]byte,error){return localDNSAnswer(q,2),nil});ok {t.Fatal("accepted SERVFAIL")}
}

func TestMappingErrorsAreNotCached(t *testing.T) {
	attempt:=0
	send:=torDNSExchange(func(string)(netip.Addr,error){
		attempt++
		if attempt==1 { return netip.Addr{},errOnionMapping }
		if attempt==2 { return netip.MustParseAddr("1.2.3.4"),nil }
		return netip.MustParseAddr("198.19.0.12"),nil
	},nil)
	for _,rc:=range []byte{2,2,0,0} {
		answer:=systemDNSReply(torDNSPort,wireDNSRequest(onionProbeHost,1),false,send)
		if answer[3]&15!=rc {t.Fatal("unexpected result")}
	}
	if attempt!=3 {t.Fatal("wrong cache lifetime")}
}

func TestSafeCookieOnionMapping(t *testing.T) {
	for _,test:=range []struct{response string;valid bool}{
		{"250 198.19.0.7="+onionProbeHost,true},
		{"250 127.1.1.1="+onionProbeHost,false},
		{"250 198.19.0.7=other."+onionProbeHost,false},
		{"512 refused",false},
	}{
		cookie:=bytes.Repeat([]byte{4},32)
		client,server:=net.Pipe()
		done:=make(chan bool,1)
		go func(){
			defer server.Close()
			defer close(done)
			_ = server.SetDeadline(time.Now().Add(4*time.Second))
			r:=bufio.NewReader(server)
			line,_:=r.ReadString('\n')
			nonce,_:=hex.DecodeString(strings.TrimSpace(strings.TrimPrefix(line,"AUTHCHALLENGE SAFECOOKIE ")))
			salt:=bytes.Repeat([]byte{7},32)
			fmt.Fprintf(server,"250 AUTHCHALLENGE SERVERHASH=%x SERVERNONCE=%x\r\n",cookieProof("server-to-controller",cookie,nonce,salt),salt)
			line,_=r.ReadString('\n')
			if line!=fmt.Sprintf("AUTHENTICATE %x\r\n",cookieProof("controller-to-server",cookie,nonce,salt)){return}
			fmt.Fprint(server,"250 OK\r\n")
			line,_=r.ReadString('\n')
			if line!="MAPADDRESS 0.0.0.0="+onionProbeHost+"\r\n" {return}
			fmt.Fprint(server,test.response+"\r\n")
			done<-true
		}()
		ip,err:=requestOnionMapping(client,cookie,onionProbeHost)
		client.Close()
		if !<-done || (err==nil)!=test.valid || (test.valid && ip.String()!="198.19.0.7"){t.Fatal("unexpected MAPADDRESS exchange")}
	}
}
