package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func browse(name string) error { return browseAddress(name,"") }
func browseAddress(name,address string) error {
	if !(browserRequest{Name:name,Address:address}).valid(){return errors.New("invalid browser request")}
	reader := name == "BraveReader"
	name = isolatedApplication(name)
	wantsOnion := address!=""
    var snapshot Snapshot
    if err:=read(path("snapshot.json"),&snapshot);err!=nil{return errors.New("Connect first")}
    if (snapshot.ExpectExit!="" || snapshot.XrayOnly) && (wantsOnion || name=="TorBrowser"){return errors.New("Select Tor or Xray to Tor for onion services")}
	if address=="" {address="https://check.torproject.org/";if snapshot.ExpectExit!=""{address+="api/ip"}}
	if err:=requireStandardUser();err!=nil{return err}
	if _, err := os.Stat(path("snapshot.json")); err != nil {
		return errors.New("Connect first")
	}
	if _, err := checkSocks(context.Background(),snapshot.ExpectExit); err != nil {
		return err
	}
	if name=="system" {
		// The user explicitly selected their registered browser. Use its
		// ordinary http(s) handler without creating a second profile.
		var active Snapshot
		if !snapshot.TorDNS || snapshot.DNSMarker=="" || prefs.OnionBrowser!="system" ||
			read(path("snapshot.json"),&active)!=nil || active.DNSMarker!=snapshot.DNSMarker ||
			!active.TorDNS {return errors.New("Tor session changed")}
		return openSystemOnion(address)
	}
	exe := browserExecutable(name)
	if exe == "" {
		return errors.New(name + " not found")
	}
	dir, e := os.MkdirTemp("", "TSC-")
	if e != nil {
		return e
	}
	defer func() {
		for attempt := 0; attempt < 5; attempt++ {
			if err := os.RemoveAll(dir); err == nil {
				return
			}
			time.Sleep(time.Second)
		}
		err := fmt.Errorf("Temporary browser profile remains at %s", dir)
		log.Print(err)
		showError(err)
	}()
	var flags []string
	if name == "Firefox" || name == "TorBrowser" {
		// Both Firefox builds use remote DNS and the verified loopback proxy.
		values := map[string]any{
			"network.proxy.type": 1, "network.proxy.socks": "127.0.0.1",
			"network.proxy.socks_port": 9050, "network.proxy.socks_version": 5,
			"network.proxy.socks5_remote_dns": true, "network.proxy.socks_remote_dns": true,
			"network.proxy.no_proxies_on": "", "network.dns.disablePrefetch": true, "network.prefetch-next": false,
			"network.proxy.failover_direct": false, "network.dns.blockDotOnion": snapshot.ExpectExit != "",
		}
		// Keep Tor Browser's own privacy defaults, including session cookies.
		if name == "Firefox" {
			values["network.trr.mode"] = 5
			values["media.peerconnection.enabled"] = false
			values["network.http.http3.enable"] = false
			values["browser.privatebrowsing.autostart"] = true
			values["privacy.resistFingerprinting"] = prefs.Fingerprint
			values["privacy.resistFingerprinting.letterboxing"] = prefs.Fingerprint
			values["webgl.disabled"] = prefs.Fingerprint
			values["dom.storage.enabled"] = !prefs.Storage
			if prefs.Cookies { values["network.cookie.cookieBehavior"] = 2 }
			if prefs.Fingerprint { values["intl.accept_languages"] = "en-US, en" }
		}
		var js strings.Builder
		for key, value := range values {
			fmt.Fprintf(&js, "user_pref(%q, %#v);\n", key, value)
		}
		if e = os.WriteFile(filepath.Join(dir, "user.js"), []byte(js.String()), 0600); e != nil {
			return e
		}
		flags = []string{"-no-remote", "-profile", dir, "-private-window"}
	} else {
		if e = os.MkdirAll(filepath.Join(dir, "Default"), 0700); e != nil {
			return e
		}
		cookies := 1
		if prefs.Cookies || prefs.Storage {
			cookies = 2
		}
		if e = atomic(filepath.Join(dir, "Default", "Preferences"), browserPreferences(cookies, name == "Brave")); e != nil {
			return e
		}
		flags = chromiumArgs(name, dir)
		if name == "Brave" && snapshot.ExpectExit=="" && !snapshot.XrayOnly {
			if e = braveLocalState(dir); e != nil { return e }
			if reader {
				srv, err := startBraveReader(address)
				if err != nil {return err}
				defer srv.stop()
				flags = srv.browserArgs(dir)
				address = srv.localURL(address)
			}
		}
		if prefs.Fingerprint {
			flags = append(flags, "--lang=en-US", "--disable-webgl", "--window-size=1200,800")
		}
	}
	if _,err:=os.Stat(path("snapshot.json"));err!=nil{return errors.New("Tor session ended")}
	cmd := exec.Command(exe, append(flags, address)...)
	if name == "TorBrowser" {
		cmd.Dir = filepath.Dir(exe)
		cmd.Env = externalTorEnvironment(os.Environ())
	}
	return cmd.Run()
}

func chromiumArgs(name, dir string) []string {
	args := []string{
		"--user-data-dir=" + dir, "--no-first-run", "--no-default-browser-check",
		"--disable-background-mode", "--disable-quic", "--proxy-server=socks5://127.0.0.1:9050",
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
	}
	switch name {
	case "Edge": args = append(args, "--inprivate")
	case "Chrome": args = append(args, "--incognito")
	}
	return args
}

// Child-only overrides. No control port, credentials or inherited Tor launcher settings.
func externalTorEnvironment(parent []string) []string {
	env := make([]string, 0, len(parent)+4)
	for _, item := range parent {
		if !strings.HasPrefix(strings.ToUpper(item), "TOR_") { env = append(env, item) }
	}
	return append(env, "TOR_PROVIDER=none", "TOR_SKIP_LAUNCH=1",
		"TOR_SOCKS_HOST=127.0.0.1", "TOR_SOCKS_PORT=9050")
}

func browserExecutable(name string) string {
	relative := map[string]string{
		"Firefox": "Mozilla Firefox/firefox.exe", "Chrome": "Google/Chrome/Application/chrome.exe",
		"Edge": "Microsoft/Edge/Application/msedge.exe", "Brave": "BraveSoftware/Brave-Browser/Application/brave.exe",
		"TorBrowser": "Tor Browser/Browser/firefox.exe",
	}[name]
	if relative == "" { return "" }
	bases := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")}
	if name == "TorBrowser" {
		for _, key := range []string{"USERPROFILE", "OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
			if root := os.Getenv(key); root != "" { bases = append(bases, filepath.Join(root, "Desktop")) }
		}
		bases = append(bases, os.Getenv("USERPROFILE"), home)
	}
	for _, base := range bases {
		if !filepath.IsAbs(base) { continue }
		candidate := filepath.Join(base, relative)
		if file, err := os.Stat(candidate); err != nil || !file.Mode().IsRegular() { continue }
		if name == "TorBrowser" {
			marker := filepath.Join(filepath.Dir(candidate), "TorBrowser", "Tor", "tor.exe")
			if file, err := os.Stat(marker); err != nil || !file.Mode().IsRegular() { continue }
		}
		return candidate
	}
	return ""
}
