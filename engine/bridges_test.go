package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBridgeValidationAndTransports(t *testing.T) {
	native := "Bridge 8.8.8.8:443 0123456789abcdef0123456789abcdef01234567"
	vanilla := "Bridge vanilla 8.8.4.4:443 0123456789abcdef0123456789abcdef01234567"
	if _, err := bridgeLines(native); err != nil {
		t.Fatal(err)
	}
	if got, err := bridgeLines(vanilla); err != nil || len(got) != 1 || strings.HasPrefix(got[0], "vanilla ") {
		t.Fatalf("vanilla bridge prefix must normalize to native Tor syntax: %#v, %v", got, err)
	}
	obfs := "Bridge obfs4 192.0.2.10:443 0123456789abcdef0123456789abcdef01234567 cert=YWJj iat-mode=0"
	if _, err := bridgeLines(obfs); err != nil {
		t.Fatal(err)
	}
	snow := "Bridge snowflake 192.0.2.3:80 2B280B23E1107BB62ABFC40DDCC8824814F80A72 url=https://example.org front=example.org"
	if _, err := bridgeLines(snow); err != nil {
		t.Fatal(err)
	}
	web := "Bridge webtunnel 192.0.2.4:443 0123456789abcdef0123456789abcdef01234567 url=https://example.org/path ver=0.0.1"
	meek := "Bridge meek_lite 192.0.2.5:443 0123456789abcdef0123456789abcdef01234567 url=https://example.org/meek front=cdn.example.org"
	if _, err := bridgeLines(web); err != nil {
		t.Fatal(err)
	}
	if _, err := bridgeLines(meek); err != nil {
		t.Fatal(err)
	}
	if _, err := bridgeLines("Bridge [2001:4860:4860::8888]:443 0123456789abcdef0123456789abcdef01234567\nBridge vanilla tor.example.org:443 0123456789abcdef0123456789abcdef01234567"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "127.0.0.1:443", "8.8.8.8:0", "Bridge obfs4 127.0.0.1:443", "Bridge obfs4 host without-port", "ExitPolicy accept *:*", "Bridge snowflake 8.8.8.8:443; rm -rf"} {
		if _, err := bridgeLines(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	cfg, err := bridgeConfig(Settings{BridgeMode: "manual", Bridges: native + "\n" + obfs + "\n" + snow + "\n" + web + "\n" + meek})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"Bridge obfs4", "Bridge snowflake", "Bridge webtunnel", "Bridge meek_lite",
		"ClientTransportPlugin meek_lite,obfs4,snowflake,webtunnel exec ", "lyrebird.exe",
	} {
		if !strings.Contains(cfg, required) {
			t.Fatalf("config missing %q: %s", required, cfg)
		}
	}
	if strings.Contains(cfg, "snowflake-client.exe") || strings.Contains(cfg, "webtunnel-client.exe") {
		t.Fatalf("Windows Tor transport config should use bundled lyrebird.exe: %s", cfg)
	}
}

func TestMoatBridgeDBResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/vnd.api+json" {
			t.Errorf("unexpected Moat request: %s %s %q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		if r.URL.Path != "/moat/circumvention/settings" {
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"country":"ES","settings":[{"bridges":{"source":"bridgedb","type":"obfs4","bridge_strings":["8.8.8.8:443 0123456789abcdef0123456789abcdef01234567 cert=YWJj iat-mode=0"]}}]}`))
	}))
	defer server.Close()
	old, oldFactory := moatEndpoint, moatClientFactory
	moatEndpoint = server.URL + "/moat/"
	moatClientFactory = func() (*http.Client, func(), error) { return server.Client(), func() {}, nil }
	defer func() { moatEndpoint, moatClientFactory = old, oldFactory }()
	lines, err := moatBridges("ES", "obfs4")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "obfs4 8.8.8.8:443 ") {
		t.Fatalf("unexpected Moat bridge result: %#v", lines)
	}
}

func TestMoatFallbackToDefaultsThenBuiltin(t *testing.T) {
	calls := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++
		switch r.URL.Path {
		case "/moat/circumvention/settings":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/moat/circumvention/defaults":
			_, _ = w.Write([]byte(`{"settings":[{"bridges":{"source":"builtin","type":"obfs4"}}]}`))
		case "/moat/circumvention/builtin":
			_, _ = w.Write([]byte(`{"obfs4":["8.8.8.8:443 0123456789abcdef0123456789abcdef01234567 cert=YWJj iat-mode=0"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	old, oldFactory := moatEndpoint, moatClientFactory
	moatEndpoint = server.URL + "/moat/"
	moatClientFactory = func() (*http.Client, func(), error) { return server.Client(), func() {}, nil }
	defer func() { moatEndpoint, moatClientFactory = old, oldFactory }()
	lines, err := moatBridges("", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || calls["/moat/circumvention/defaults"] != 1 || calls["/moat/circumvention/builtin"] != 1 {
		t.Fatalf("fallback chain not followed: lines=%#v calls=%#v", lines, calls)
	}
}

func TestMoatDoesNotUseUnfrontedGuardianMirror(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"settings":[]}`))
	}))
	defer server.Close()
	old, oldFactory := moatEndpoint, moatClientFactory
	moatEndpoint = server.URL + "/moat/"
	moatClientFactory = func() (*http.Client, func(), error) { return server.Client(), func() {}, nil }
	defer func() { moatEndpoint, moatClientFactory = old, oldFactory }()
	var response moatSettingsResponse
	if err := moatRequest("circumvention/settings", map[string]any{"transports": []string{"obfs4"}}, &response); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected exactly one domain-fronted Moat endpoint request, got %d", calls)
	}
}
