package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBraveKeepsOnionTarget(t *testing.T) {
	url:="https://sub."+strings.Repeat("a",56)+".onion:8443/some%20page?x=1#point"
	for _, name:=range []string{"Brave","BraveTor","BraveProxy","BraveReader"} {
		if isolatedApplication(name)!="Brave" || !(browserRequest{name,url}).valid() {t.Fatal(name)}
	}
	if (browserRequest{"BraveReader",""}).valid() || (browserRequest{"BraveReader","https://example.org/"}).valid() {
		t.Fatal("reader needs a specific onion origin")
	}
	dir:=t.TempDir()
	if err:=braveLocalState(dir);err!=nil{t.Fatal(err)}
	var state map[string]map[string]bool
	if err:=read(filepath.Join(dir,"Local State"),&state);err!=nil||!state["tor"]["tor_disabled"]||len(state)!=1{
		t.Fatal("incorrect application preference",err)
	}
	for _,name:=range []string{"Firefox","TorBrowser","Chrome","Edge"}{
		if isolatedApplication(name)!=name {t.Fatal(name)}
	}
}

func TestReaderOriginAndFlags(t *testing.T) {
	b:=&braveReader{}
	host:="pv-"+strings.Repeat("d",32)+".localhost"
	for _,bad:=range []string{host+":0",host+":65536","127.0.0.1:10000",host+".test:15001",host+":1234/","-h"}{
		if b.acceptAlias(bad) {t.Fatal("accepted invalid reader host",bad)}
	}
	if !b.acceptAlias(host+":31077") {t.Fatal("expected a local reader")}
	link:="https://"+strings.Repeat("b",56)+".onion:8443/a%2Fb?q=%23b#part"
	if b.localURL(link)!="http://"+host+":31077/a%2Fb?q=%23b#part"{t.Fatal("path or fragment changed")}
	args:=strings.Join(b.browserArgs("test dir"),"|")
	if strings.Count(args,"--proxy-server=")!=1 || !strings.Contains(args,"--proxy-server=http://127.0.0.1:31077") ||
		!strings.Contains(args,"--proxy-bypass-list=<-loopback>") || strings.Contains(args,"--tor") ||
		strings.Contains(args,"--ignore-certificate-errors") || strings.Contains(args,"--disable-web-security"){
		t.Fatal("incorrect reader arguments")
	}
}
