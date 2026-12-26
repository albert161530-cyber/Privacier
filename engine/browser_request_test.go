package main
import (
	"testing"
	"strings"
	"encoding/json"
)
func TestIsolatedBrowserRequests(t *testing.T) {
	host:=strings.Repeat("a",56)+".onion"
	for _,name:=range []string{"Firefox","BraveTor","BraveProxy"} {
		for _,url:=range []string{"","http://"+host+"/","https://sub."+host+"/path?type=1&key=value#ok"}{
			if !(browserRequest{name,url}).valid(){ t.Error(name,url) }
		}
		for _,url:=range []string{"https://example.com","https://"+host+".example","file:///tmp/one","https://admin@"+host,"--proxy-server=test","http://x.onion","http://"+host+"/\r\n"}{
			if (browserRequest{name,url}).valid(){ t.Error(name,url) }
		}
	}
	for _,name:=range []string{"Edge","Brave","Chrome","cmd.exe"}{
		if (browserRequest{name,"https://"+host}).valid(){ t.Fatal(name) }
	}
	b,err:=json.Marshal(braveLocalState())
	if err!=nil || string(b)!=`{"tor":{"custom_proxy":{"address":"127.0.0.1","port":9050}}}` { t.Fatal(err,string(b)) }
}

func TestLegacyBraveSettingIsScoped(t *testing.T) {
	if _,exists:=browserPreferences(1,false)["tor"];exists { t.Fatal("unexpected preference") }
	b,err:=json.Marshal(browserPreferences(2,true))
	if err!=nil || !strings.Contains(string(b),`"onion_only_in_tor_windows":false`) || !strings.Contains(string(b),`"cookies":2`) { t.Fatal(err,string(b)) }
}
