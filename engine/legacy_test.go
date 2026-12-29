package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestPythonSettings(t *testing.T) {
	data := []byte(`{"physical_interface":"Wi-Fi 3","language":"en","country":"do","auto_start":true,"auto_connect":false,"check_updates":false,"app_updates":true,"translate":true,"cookies":false,"storage":true,"fingerprint":false,"isolate":true,"udp":"129.6.15.28:123,","failed_version":"16.0.4"}`)
	s, v, e := pythonSettings(data)
	expected := Settings{Adapter: "Wi-Fi 3", Language: "en", Country: "DO", AutoStart: true, AppUpdates: true, Translate: true, Storage: true, Isolate: true, UDP: "129.6.15.28:123"}
	if e != nil || !reflect.DeepEqual(s,expected) || v != "16.0.4" {
		t.Fatal(s, v, e)
	}
	if _, _, e = pythonSettings([]byte(`{"physical_interface":"AUTO","udp":"1.1.1.1:53"}`)); e == nil {
		t.Fatal("DNS bypass accepted")
	}
}

func TestPythonSnapshot(t *testing.T) {
	const original = `{"schema":2,"active":true,"physicalInterface":{"interfaceGuid":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","gateway":"192.168.2.254"},"tunnelInterface":{"interfaceGuid":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"},"prefixes":["0.0.0.0/0"],"dns":[{"guid":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","static":"1.1.1.1,8.8.8.8"}],"managed":[{"guid":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","prefix":"0.0.0.0/1","hop":"0.0.0.0"},{"guid":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","prefix":"128.0.0.0/1","hop":"0.0.0.0"},{"guid":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","prefix":"4.3.2.1/32","hop":"192.168.2.254"}],"dns_changed":true,"firewall_changed":true}`
	var b pythonBackup
	if e := json.Unmarshal([]byte(original), &b); e != nil {
		t.Fatal(e)
	}
	p, e := legacyRecovery(b)
	if e != nil || !p.Legacy || !p.Firewall || len(p.DNS) != 1 || len(p.Routes) != 3 {
		t.Fatal(p, e)
	}
	for _, change := range [][2]string{{"4.3.2.1/32", "0.0.0.0/0"}, {"8.8.8.8", "bad"}, {"aaaaaaaa-", "cccccccc-"}, {"192.168.2.254", "192.168.2.1"}, {`"schema":2`, `"schema":1`}, {`"active":true`, `"active":false`}} {
		var broken pythonBackup
		if e := json.Unmarshal([]byte(strings.Replace(original, change[0], change[1], 1)), &broken); e != nil {
			t.Fatal(e)
		}
		if _, e := legacyRecovery(broken); e == nil {
			t.Fatal("Invalid backup accepted", change)
		}
	}
}
func TestPendingPythonPreventsActivation(t *testing.T) {
	testRoot(t)
	if e := atomic(path("pending-python.json"), pythonBackup{}); e != nil {
		t.Fatal(e)
	}
	if activationAllowed(false, true) {
		t.Fatal("update during recovery")
	}
}
func TestAdapterSelectionShared(t *testing.T) {
	for _, k := range []string{"snapshot", "verify"} {
		if !strings.Contains(scripts[k], chooseAdapter) {
			t.Fatal(k)
		}
	}
}
