package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupMatrix(t *testing.T) {
	for _, registered := range []bool{false, true} {
		for _, connect := range []bool{false, true} {
			s := Settings{AutoStart: registered, AutoConnect: connect}
			if shouldConnect(s, "serve", false) != connect || shouldConnect(s, "manual", false) || shouldConnect(s, "repair", false) || shouldConnect(s, "serve", true) {
				t.Fatal(s)
			}
		}
	}
}
func TestExceptionPolicy(t *testing.T) {
	for _, item := range []string{"1.1.1.1:53", "1.2.3.4:443", "1.1.1.1:853", "127.0.0.1:123", "192.168.1.3:123", "bad input", "1.2.3.4:0"} {
		if _, e := exceptions(item); e == nil {
			t.Error(item)
		}
	}
	v, e := exceptions("129.6.15.28:123")
	if e != nil || v["129.6.15.28"][0] != 123 {
		t.Fatal(v, e)
	}
}
func TestRoutesAndFirewall(t *testing.T) {
	s := Snapshot{Physical: Adapter{Guid: "a", Gateway: "192.168.2.254"}, Tunnel: "b", Prefixes: []string{"0.0.0.0/0"}}
	r, e := plan(&s, []string{"4.3.2.1"}, map[string][]int{"129.6.15.28": {123}})
	if e != nil || len(s.Routes) != 4 || len(r) != 5 {
		t.Fatal(s, r, e)
	}
	if strings.Join(r[4].Ports, ",") != "1-122,124-65535" {
		t.Fatal(r[4])
	}
	for _, route := range s.Routes {
		if route.Prefix == "0.0.0.0/0" {
			t.Fatal("default route changed")
		}
	}
}
func TestExistingRoute(t *testing.T) {
	s := Snapshot{Prefixes: []string{"128.0.0.0/1"}}
	if _, e := plan(&s, []string{"1.1.1.1"}, nil); e == nil || len(s.Routes) != 0 {
		t.Fatal("collision")
	}
}
func TestConfig(t *testing.T) {
	cfg := torConfig(Settings{Isolate: true, Country: "CA"})
	for _, key := range []string{"ExitNodes {ca}", "IsolateDestAddr", "AutomapHostsSuffixes .onion", "127.0.0.1:9050"} {
		if !strings.Contains(cfg, key) {
			t.Fatal(key)
		}
	}
}
func TestDNSResponse(t *testing.T) {
	sock, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer sock.Close()
	sock.SetDeadline(time.Now().Add(3 * time.Second))
	go func() {
		for i := 0; i < 2; i++ {
			b := make([]byte, 64)
			n, client, err := sock.ReadFrom(b)
			if err != nil {
				return
			}
			b[2] = 128
			b[0] = byte(i)
			sock.WriteTo(b[:n], client)
		}
	}()
	q := make([]byte, 12)
	if _, e = exchange(sock.LocalAddr().String(), q); e != nil {
		t.Fatal(e)
	}
	if _, e = exchange(sock.LocalAddr().String(), q); e == nil {
		t.Fatal("mismatched DNS ID accepted")
	}
}
func TestSnapshotRoundTrip(t *testing.T) {
	name := filepath.Join(t.TempDir(), "file with spaces.json")
	if err := atomic(name, Settings{Language: "es"}); err != nil {
		t.Fatal(err)
	}
	if err := atomic(name, Settings{Language: "zh"}); err != nil {
		t.Fatal(err)
	}
	var s Settings
	if read(name, &s) != nil || s.Language != "zh" {
		t.Fatal(s)
	}
}
func TestVersion(t *testing.T) {
	if !newer("16.0.10", "16.0.9") || newer("17.0a2", "16.0.9") || newer("../x", "16.0.4") {
		t.Fatal("version selection")
	}
}
func TestIPC(t *testing.T) {
	var q Request
	if json.Unmarshal([]byte(`{"action":"save","settings":{"Language":"en","AutoStart":true}}`), &q) != nil || !q.Settings.AutoStart {
		t.Fatal(q)
	}
	data, _ := json.Marshal(Event{"connected", "1.2.3.4", q.Settings, ""})
	if !bytes.Contains(data, []byte(`"state":"connected"`)) {
		t.Fatal(string(data))
	}
}
func TestPowerShellSyntax(t *testing.T) {
	for name, script := range scripts {
		cmd := hidden(execForTest(script))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Error(name, string(out), err)
		}
	}
}
func execForTest(script string) *exec.Cmd {
	c := exec.Command(system("WindowsPowerShell/v1.0/powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", `$tokens=$null;$errors=$null;[void][System.Management.Automation.Language.Parser]::ParseInput($env:TSC_PARSE,[ref]$tokens,[ref]$errors);if($errors.Count){$errors;exit 1}`)
	c.Env = append(os.Environ(), "TSC_PARSE="+script)
	return c
}
