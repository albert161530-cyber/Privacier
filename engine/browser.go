package main

import (
	"errors"
	"context"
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
	braveTor:=name=="BraveTor"
	braveProxy:=name=="BraveProxy"
	if braveTor || braveProxy {name="Brave"}
	if address=="" {address="https://check.torproject.org/"}
	if err:=requireStandardUser();err!=nil{return err}
	if _, err := os.Stat(path("snapshot.json")); err != nil {
		return errors.New("Connect first")
	}
	if _, err := checkSocks(context.Background()); err != nil {
		return err
	}
	paths := map[string]string{"Firefox": "Mozilla Firefox/firefox.exe", "Chrome": "Google/Chrome/Application/chrome.exe", "Edge": "Microsoft/Edge/Application/msedge.exe", "Brave": "BraveSoftware/Brave-Browser/Application/brave.exe"}
	relative, ok := paths[name]
	if !ok {
		return errors.New("unsupported browser")
	}
	exe := ""
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		base := os.Getenv(key)
		if base == "" {
			continue
		}
		candidate := filepath.Join(base, relative)
		if _, err := os.Stat(candidate); err == nil {
			exe = candidate
			break
		}
	}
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
	if name == "Firefox" {
		values := map[string]any{"network.proxy.type": 1, "network.proxy.socks": "127.0.0.1", "network.proxy.socks_port": 9050, "network.proxy.socks_version": 5, "network.proxy.socks_remote_dns": true, "network.proxy.no_proxies_on": "", "network.trr.mode": 5, "network.dns.blockDotOnion": false, "media.peerconnection.enabled": false, "network.http.http3.enable": false, "browser.privatebrowsing.autostart": true, "privacy.resistFingerprinting": prefs.Fingerprint, "privacy.resistFingerprinting.letterboxing": prefs.Fingerprint, "webgl.disabled": prefs.Fingerprint, "dom.storage.enabled": !prefs.Storage}
		if prefs.Cookies {
			values["network.cookie.cookieBehavior"] = 2
		}
		if prefs.Fingerprint {
			values["intl.accept_languages"] = "en-US, en"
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
		if e = atomic(filepath.Join(dir, "Default", "Preferences"), browserPreferences(cookies,braveProxy)); e != nil {
			return e
		}
		mode := "--incognito"
		if name == "Edge" {
			mode = "--inprivate"
		}
		flags = []string{"--user-data-dir=" + dir, mode, "--no-first-run", "--disable-background-mode", "--disable-quic", "--proxy-server=socks5://127.0.0.1:9050", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp"}
		if braveTor {
			if e=atomic(filepath.Join(dir,"Local State"),braveLocalState());e!=nil { return e }
			// Do not force a regular --incognito profile or override the Tor
			// profile's own proxy resolution. Only this temporary profile changes.
			flags=[]string{"--user-data-dir="+dir,"--tor","--no-first-run","--no-default-browser-check","--disable-background-mode","--disable-quic","--force-webrtc-ip-handling-policy=disable_non_proxied_udp"}
		}
		if prefs.Fingerprint {
			flags = append(flags, "--lang=en-US", "--disable-webgl", "--window-size=1200,800")
		}
	}
	if _,err:=os.Stat(path("snapshot.json"));err!=nil{return errors.New("Tor session ended")}
	return exec.Command(exe, append(flags, address)...).Run()
}
