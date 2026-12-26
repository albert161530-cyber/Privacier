package main

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (fn transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func mockHTTP(t *testing.T, fn transportFunc) {
	t.Helper()
	old := http.DefaultTransport
	http.DefaultTransport = fn
	t.Cleanup(func() { http.DefaultTransport = old })
}
func TestSeparateTunnelPins(t *testing.T) {
	pins := map[string]bool{}
	for _, s := range []string{tunArchiveHash, tunExeHash, wintunHash, wintunDLLHash} {
		if !digest.MatchString(s) || pins[s] {
			t.Fatalf("missing or reused pin %q", s)
		}
		pins[s] = true
	}
	if tunArchiveHash != "c5d46e9452f6c9cc7c15ab9158d6d6a0169ceecd6bca019ce476b49337d2be43" {
		t.Fatal("check v2.7.0 generic Windows amd64 archive pin")
	}
}

func TestNoReleaseNonFatal(t *testing.T) {
	testRoot(t)
	old := log.Writer()
	var b bytes.Buffer
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(old) })
	mockHTTP(t, func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/releases/latest") {
			return nil, errors.New("unexpected request")
		}
		return &http.Response{StatusCode: 404, Status: "404 Not Found", Body: http.NoBody}, nil
	})
	checkAppUpdate()
	if !strings.Contains(b.String(), "skipped (404)") || fileExists(path("pending-app.json")) || notFound(errors.New("random 404 in body")) {
		t.Fatal(b.String())
	}
}

func TestRejectTunTamper(t *testing.T) {
	testRoot(t)
	if err := os.MkdirAll(path("cache"), 0700); err != nil {
		t.Fatal(err)
	}
	dest := path("tun2socks.exe")
	if err := os.WriteFile(path("cache", "tun2socks.zip"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	mockHTTP(t, func(r *http.Request) (*http.Response, error) {
		return &http.Response{Status: "200 OK", StatusCode: 200, Body: io.NopCloser(strings.NewReader("invalid"))}, nil
	})
	if err := installTun(dest); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") || fileExists(dest) || fileExists(path("cache", "tun2socks.zip.part")) {
		t.Fatal("corrupt download was not handled correctly", err)
	}
}

// Exercise the actual release ZIP files offline. No binary is launched and
// the host's networking is not changed. See VERIFICATION.md for fixture paths.
func TestOfficialTunnelPackages(t *testing.T) {
	tun, win := os.Getenv("PRIVACIER_TEST_TUN_ZIP"), os.Getenv("PRIVACIER_TEST_WINTUN_ZIP")
	if tun == "" || win == "" {
		t.Skip("optional release archives not configured")
	}
	testRoot(t)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(os.MkdirAll(path("cache"), 0700))
	bundles := map[string]string{tunRelease + "tun2socks-windows-amd64.zip": tun, "https://www.wintun.net/builds/wintun-0.14.1.zip": win}
	requests := 0
	mockHTTP(t, func(r *http.Request) (*http.Response, error) {
		requests++
		f, e := os.Open(bundles[r.URL.String()])
		if e != nil {
			return nil, e
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Body: f}, nil
	})
	if err := unzipBinary(tun, path("wrong.exe"), tunArchiveHash); err == nil || fileExists(path("wrong.exe")) {
		t.Fatal("regression fixture is invalid")
	}
	must(os.WriteFile(path("cache", "tun2socks.zip"), []byte("broken ZIP"), 0600))
	must(installTunnel())
	exe := path("components", "tun2socks", "tun2socks.exe")
	dll := path("components", "tun2socks", "wintun.dll")
	if requests != 2 || hash(exe) != tunExeHash || hash(dll) != wintunDLLHash {
		t.Fatal("incorrect release extraction", requests)
	}
	must(validatePE(exe, false))
	must(validatePE(dll, true))
	must(os.WriteFile(exe, []byte("tampered"), 0600))
	must(os.WriteFile(dll, []byte("tampered"), 0600))
	must(installTunnel())
	must(installTunnel())
	if requests != 2 || hash(exe) != tunExeHash || hash(dll) != wintunDLLHash {
		t.Fatal("cache recovery failed", requests)
	}
	must(os.MkdirAll(path("components", "tor"), 0700))
	must(os.WriteFile(path("components", "tor", "tor.exe"), []byte("fixture"), 0600))
	must(recordComponents(baseBundle))
	var lock map[string]componentRecord
	must(read(path("components.lock.json"), &lock))
	if lock["tun2socks"].Archive != tunArchiveHash || lock["tun2socks"].SHA256 != tunExeHash || lock["wintun"].Archive != wintunHash || lock["wintun"].SHA256 != wintunDLLHash {
		t.Fatal(lock)
	}
	must(os.WriteFile(dll, []byte("changed after extraction"), 0600))
	if recordComponents(baseBundle) == nil {
		t.Fatal("modified DLL accepted")
	}
}
