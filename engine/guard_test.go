package main

import (
	"encoding/json"
	"testing"
)

func TestGuardDefaultAndModes(t *testing.T) {
	var old Settings
	if json.Unmarshal([]byte(`{"Language":"es","AutoConnect":true}`), &old) != nil || guardMode(old) != "auto" {
		t.Fatal("old preferences must default to automatic")
	}
	for _, mode := range []string{"auto", "urgent", "silent", "gui"} {
		s := Settings{KillSwitch: mode}
		if guardMode(s) != mode || guardSettings(s) != nil {
			t.Fatal(mode)
		}
		s.UDP = "129.6.15.28:123"
		if (guardSettings(s) != nil) != (mode == "auto") {
			t.Fatal("exception policy", mode)
		}
	}
	if guardSettings(Settings{KillSwitch: "off"}) == nil {
		t.Fatal("unknown mode accepted")
	}
}
func TestGuardGUIDEncoding(t *testing.T) {
	g, e := networkGUID("{00112233-4455-6677-8899-aabbccddeeff}")
	if e != nil || g.Data1 != 0x112233 || g.Data2 != 0x4455 || g.Data3 != 0x6677 || g.Data4[0] != 0x88 || g.Data4[7] != 0xff {
		t.Fatal(g, e)
	}
	if _, e = networkGUID("Wi-Fi 3"); e == nil {
		t.Fatal("adapter name accepted as GUID")
	}
}
func TestGuardIPC(t *testing.T) {
	var q Request
	if e := json.Unmarshal([]byte(`{"action":"save","settings":{"KillSwitch":"silent"}}`), &q); e != nil || q.Settings == nil || guardMode(*q.Settings) != "silent" {
		t.Fatal(q, e)
	}
	for _, action := range []string{"panic", "unlock"} {
		if e := json.Unmarshal([]byte(`{"action":"`+action+`"}`), &q); e != nil || q.Action != action {
			t.Fatal(action)
		}
	}
}
