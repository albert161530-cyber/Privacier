package main

import (
	"strings"
	"testing"
)

func TestValidateNodeSettings(t *testing.T) {
	valid := Settings{NodeMode: "relay", ORPort: 11443, Obfs4Port: 11444, NodeNickname: "PrivacierRelay", NodeContact: "operator@example.org"}
	if err := validateNodeSettings(valid); err != nil {
		t.Fatal(err)
	}
	bridge := valid
	bridge.NodeMode = "bridge"
	if err := validateNodeSettings(bridge); err != nil {
		t.Fatal(err)
	}
	commonPorts := Settings{NodeMode: "bridge", ORPort: 9001, Obfs4Port: 443}
	if err := validateNodeSettings(commonPorts); err != nil {
		t.Fatalf("valid Tor relay ports were rejected: %v", err)
	}
	bad := []Settings{
		{NodeMode: "relay", ORPort: 0},
		{NodeMode: "bridge", ORPort: 11443, Obfs4Port: 11443},
		{NodeMode: "relay", ORPort: 11443, NodeNickname: "bad nickname"},
		{NodeMode: "relay", ORPort: 11443, NodeContact: "operator@example.org\nExitPolicy accept *:*"},
		{NodeMode: "exit", ORPort: 11443},
	}
	for _, value := range bad {
		if err := validateNodeSettings(value); err == nil {
			t.Fatalf("accepted invalid node settings: %#v", value)
		}
	}
}

func TestNodeTorrcIsNonExitAndBridgePortsAreExplicit(t *testing.T) {
	relay := nodeConfig(Settings{NodeMode: "relay", ORPort: 11443, NodeNickname: "PrivacierRelay"})
	for _, key := range []string{"ORPort 11443", "ExitPolicy reject *:*", "ClientOnly 0", "BridgeRelay 0", "SocksPort 0", "DNSPort 0", "ControlPort 127.0.0.1:9052"} {
		if !strings.Contains(relay, key) {
			t.Fatalf("relay torrc missing %q: %s", key, relay)
		}
	}
	if strings.Contains(relay, "ServerTransportPlugin") || strings.Contains(relay, "ExtORPort") {
		t.Fatal("regular relay unexpectedly enabled bridge transport")
	}
	bridge := nodeConfig(Settings{NodeMode: "bridge", ORPort: 11443, Obfs4Port: 11444})
	for _, key := range []string{"BridgeRelay 1", "ServerTransportPlugin obfs4 exec", "ServerTransportListenAddr obfs4 0.0.0.0:11444", "ExtORPort auto", "ExitPolicy reject *:*"} {
		if !strings.Contains(bridge, key) {
			t.Fatalf("bridge torrc missing %q: %s", key, bridge)
		}
	}
}

func TestRelayNeverStartsAutomatically(t *testing.T) {
	for _, mode := range []string{"relay", "bridge"} {
		if shouldConnect(Settings{AutoConnect: true, NodeMode: mode}, "serve", false) {
			t.Fatalf("%s auto-started without confirmation", mode)
		}
	}
}

func TestMoatTransportSelectionRespectsCurrentTunnelCapabilities(t *testing.T) {
	got := moatTransportList("auto")
	for _, want := range []string{"vanilla", "obfs4", "webtunnel", "meek_lite"} {
		found := false
		for _, item := range got {
			if item == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("auto Moat lookup omitted supported transport %s: %#v", want, got)
		}
	}
	for _, item := range got {
		if item == "snowflake" {
			t.Fatalf("auto Moat must not select Snowflake until UDP peer routing is supported: %#v", got)
		}
	}
	if got = moatTransportList("snowflake"); len(got) != 1 || got[0] != "snowflake" {
		t.Fatalf("explicit Snowflake bridge configuration should remain available: %#v", got)
	}
	if got = moatTransportList("meek"); len(got) != 1 || got[0] != "meek_lite" {
		t.Fatalf("Meek alias failed: %#v", got)
	}
}
