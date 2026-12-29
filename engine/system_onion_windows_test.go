package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func fixtureVirtualA(q []byte, octet byte) []byte {
	b := localDNSAnswer(q,0)
	b[7] = 1
	return append(b, 192,12,0,1,0,1,0,0,0,30,0,4,198,19,2,octet)
}

func TestSystemBrowserURL(t *testing.T) {
	for _, addr := range []string{"http://"+onionProbeHost+"/", "https://www."+onionProbeHost+"/a?q=1&b=2#x"} {
		if !(browserRequest{"system",addr}).valid() {t.Fatal("valid system URL refused")}
	}
	for _, addr := range []string{"", "file:///c:/", "https://example.com", "http://"+onionProbeHost+".example", "http://user@"+onionProbeHost, "http://"+strings.Repeat("a",56)+".onion/", "http://"+onionProbeHost+"/\"bad"} {
		if (browserRequest{"system",addr}).valid() {t.Fatal("invalid system URL accepted")}
	}
}

func TestSystemOnionUsesDNSPortBeforeControl(t *testing.T) {
	for _,mode:=range []string{"normal","uncompressed","opt","timeout","wrong-id","wrong-name","outside","truncated","bad-opt","bad-owner"} {
		primary,backup:=0,0
		stats:=new(onionDNSStats)
		lookup:=preferDNSPort(func(dst string,q []byte)([]byte,error){
			primary++
			if dst!=torDNSPort || !bytes.Equal(q[2:],wireDNSRequest(onionProbeHost,1)[2:]) {t.Fatal("unexpected upstream")}
			b:=fixtureVirtualA(q,41)
			switch mode {
			case "timeout":return nil,errOnionMapping
			case "wrong-id":b[1]++
			case "wrong-name":b[13]++
			case "outside":b[len(b)-4]=8
			case "truncated":b[2]|=2
			case "bad-owner":b[len(q)+1]++
			case "uncompressed":
				b=append(append(bytes.Clone(b[:len(q)]),q[12:len(q)-4]...),b[len(q)+2:]...)
			case "opt","bad-opt":
				b[11]=1
				b=append(b,0,0,41,4,208,0,0,0,0,0,0)
				if mode=="bad-opt"{b[len(b)-1]++}
			}
			return b,nil
		},func(host string)(netip.Addr,error){
			backup++
			if host!=onionProbeHost {t.Fatal("unexpected fallback host")}
			return netip.MustParseAddr("198.19.2.42"),nil
		},stats)
		never:=func(string,[]byte)([]byte,error){t.Fatal("unexpected public query");return nil,nil}
		send:=torDNSExchange(lookup,never)
		want:=byte(42)
		if mode=="normal" || mode=="opt" || mode=="uncompressed" {want=41}
		for _,tcp:=range []bool{false,true}{
			q:=wireDNSRequest(strings.ToUpper(onionProbeHost),1)
			edns:=append(bytes.Clone(q),0,0,41,4,208,0,0,0,0,0,0)
			edns[11]=1
			got:=systemDNSReply(torDNSPort,edns,tcp,send)
			if !bytes.Equal(got,fixtureVirtualA(q,want)){t.Fatalf("%s unexpected A",mode)}
		}
		if primary!=1 || backup!=int(want-41) || stats.port.Load()+stats.control.Load()!=1 {t.Fatalf("%s incorrect order or cache",mode)}
	}
}

// The local client exists before activation. It never uses a Privacier browser
// helper, browser flags, the control port or a proxy. No live Tor or network.
func TestPreexistingClientOnionUDPAndTCP(t *testing.T) {
	client,err:=net.ListenPacket("udp4","127.0.0.1:0")
	if err!=nil {t.Fatal(err)}
	defer client.Close()
	bad:=func(string,[]byte)([]byte,error){return nil,errOnionMapping}
	ask:=func(dst string,q []byte)([]byte,error){
		if dst!=torDNSPort {return nil,errOnionMapping}
		return fixtureVirtualA(q,7),nil
	}
	backup:=func(string)(netip.Addr,error){return netip.Addr{},errOnionMapping}
	send:=torDNSExchange(preferDNSPort(ask,backup,new(onionDNSStats)),bad)
	proxy,err:=listenDNSWithExchange("127.0.0.1:0",torDNSPort,send)
	if err!=nil {t.Fatal(err)}
	defer proxy.close()
	q:=wireDNSRequest("blog."+onionProbeHost,1)
	client.SetDeadline(time.Now().Add(5*time.Second))
	if _,err=client.WriteTo(q,proxy.udp.LocalAddr());err!=nil {t.Fatal(err)}
	buf:=make([]byte,512)
	n,_,err:=client.ReadFrom(buf)
	if err!=nil || !bytes.Equal(buf[:n],fixtureVirtualA(q,7)) {t.Fatal("UDP mapping",err)}
	c,err:=net.DialTimeout("tcp4",proxy.tcp.Addr().String(),3*time.Second)
	if err!=nil {t.Fatal(err)}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5*time.Second))
	q[0]++
	if _,err=c.Write(append([]byte{0,byte(len(q))},q...));err!=nil {t.Fatal(err)}
	if _,err=io.ReadFull(c,buf[:2]);err!=nil {t.Fatal(err)}
	size:=int(binary.BigEndian.Uint16(buf[:2]))
	if size>len(buf){t.Fatal("oversize TCP frame")}
	if _,err=io.ReadFull(c,buf[:size]);err!=nil || !bytes.Equal(buf[:size],fixtureVirtualA(q,7)){t.Fatal("TCP mapping",err)}
}
