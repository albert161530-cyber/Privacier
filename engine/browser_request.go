package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"unicode"
	"strings"
)

type browserRequest struct {
	Name string
	Address string
}

var onionHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z2-7]{56}\.onion$`)

func (r browserRequest) valid() bool {
	switch r.Name {
	case "BraveTor","BraveProxy","TorBrowser","Firefox","Brave","Chrome","Edge":
	case "BraveReader","system":
		if r.Address == "" { return false }
	default:
		return false
	}
	if r.Address=="" {return true}
	if len(r.Address)>4096 || strings.Contains(r.Address,"\\") || strings.IndexFunc(r.Address,unicode.IsControl)>=0 {return false}
	u,err:=url.Parse(r.Address)
	if err!=nil || u.User!=nil || (u.Scheme!="http" && u.Scheme!="https") || strings.HasSuffix(u.Host,":") || strings.ContainsAny(u.Host,"[]") {return false}
	if p:=u.Port();p!="" {
		port,e:=strconv.ParseUint(p,10,16)
		if e!=nil || port==0 {return false}
	}
	if r.Name=="system" && (!validMappingHost(strings.ToLower(u.Hostname())) ||
		strings.ContainsAny(r.Address, "\" <>")) {return false}
	return len(u.Hostname())<=253 && onionHost.MatchString(strings.ToLower(u.Hostname()))
}

// Untrusted URLs go through a private pipe, never PowerShell or the controller log.
// This fallback is used when Explorer is unavailable.
func launchBrowser(req browserRequest) error {
	if !req.valid(){return errors.New("invalid browser request")}
	raw,err:=json.Marshal(req)
	if err!=nil {return err}
	cmd:=exec.Command(asset("tsc-engine.exe"),"browser-request")
	cmd.Dir=codeDir
	cmd.Stdin=bytes.NewReader(raw)
	if err=startWorker(cmd);err!=nil{return err}
	go func(){_ = cmd.Wait()}()
	return nil
}
func runBrowserRequest() error { return decodeBrowserRequest(os.Stdin) }
func decodeBrowserRequest(reader io.Reader) error {
	var req browserRequest
	decoder:=json.NewDecoder(io.LimitReader(reader,32768))
	if err:=decoder.Decode(&req);err==io.EOF {return nil} else if err!=nil || !req.valid(){return errors.New("invalid browser request")}
	if err:=read(path("settings.json"),&prefs);err!=nil && !os.IsNotExist(err){return err}
	return browseAddress(req.Name,req.Address)
}

// The onion navigation throttle and subresource filters are separate.
// tor.tor_disabled belongs in Local State, not Default/Preferences.
// Only our own fresh, SOCKS-bound Brave directory gets this setting.
func braveLocalState(dir string) error {
	return atomic(filepath.Join(dir,"Local State"), map[string]any{
		"tor": map[string]bool{"tor_disabled": true},
	})
}

func isolatedApplication(name string) string {
	switch name {
	case "BraveTor","BraveProxy","BraveReader":
		return "Brave"
	}
	return name
}

// Disable automatic redirects to Brave's built-in Tor windows.
func browserPreferences(cookies int, brave bool) map[string]any {
	p := map[string]any{"profile": map[string]any{"default_content_setting_values": map[string]int{"cookies": cookies}}}
	if brave {
		p["tor"] = map[string]bool{"auto_onion_location": false}
	}
	return p
}
