package main
import (
	"testing"
	"strings"
	"encoding/json"
)
func TestIsolatedBrowserRequests(t *testing.T) {
	host:=strings.Repeat("a",56)+".onion"
	for _,name:=range []string{"Firefox","TorBrowser","BraveTor","BraveProxy","Brave","Chrome","Edge"} {
		for _,url:=range []string{"","http://"+host+"/","https://sub."+host+"/path?type=1&key=value#ok"}{
			if !(browserRequest{name,url}).valid(){ t.Error(name,url) }
		}
		for _,url:=range []string{"https://example.com","https://"+host+".example","file:///tmp/one","https://admin@"+host,"--proxy-server=test","http://x.onion","http://"+host+":65536/","http://"+host+":0/","http://-"+host+"/","http://"+host+"/\r\n"}{
			if (browserRequest{name,url}).valid(){ t.Error(name,url) }
		}
	}
	for _,name:=range []string{"explorer.exe","cmd.exe"}{
		if (browserRequest{name,"https://"+host}).valid(){ t.Fatal(name) }
	}
}

func TestTorBrowserExternalProvider(t *testing.T) {
	parent := []string{"Path=x","tor_provider=control","TOR_CONTROL_PASSWD=private","TOR_SOCKS_PORT=9150"}
	child := strings.Join(externalTorEnvironment(parent), "|")
	if child != "Path=x|TOR_PROVIDER=none|TOR_SKIP_LAUNCH=1|TOR_SOCKS_HOST=127.0.0.1|TOR_SOCKS_PORT=9050" ||
		parent[1]!="tor_provider=control" { t.Fatal("inherited settings or changed parent") }
}

func TestLegacyBraveSettingIsScoped(t *testing.T) {
	if _, exists := browserPreferences(1, false)["tor"]; exists {
		t.Fatal("unexpected Tor preference outside Brave")
	}
	b, err := json.Marshal(browserPreferences(2, true))
	p := string(b)
	if err != nil || strings.Contains(p, "onion_only_in_tor_windows") ||
		!strings.Contains(p, `"auto_onion_location":false`) || !strings.Contains(p, `"cookies":2`) {
		t.Fatal(err, p)
	}
}

func TestBraveUsesExternalProxyOnly(t *testing.T) {
	proxy := false
	for _, arg := range chromiumArgs("Brave", "temporary profile") {
		if arg == "--proxy-server=socks5://127.0.0.1:9050" {
			proxy = true
		}
		if strings.HasPrefix(arg, "--tor") || arg == "--disable-web-security" {
			t.Fatal(arg)
		}
	}
	if !proxy {
		t.Fatal("missing proxy")
	}
}
