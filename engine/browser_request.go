package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

type browserRequest struct {
	Name string
	Address string
}

var onionHost = regexp.MustCompile(`^([a-z0-9-]+\.)*[a-z2-7]{56}\.onion$`)

func (r browserRequest) valid() bool {
	switch r.Name {
	case "BraveTor","BraveProxy","Firefox":
	case "Chrome","Edge","Brave":
		return r.Address==""
	default:
		return false
	}
	if r.Address=="" {return true}
	if len(r.Address)>4096 || strings.ContainsAny(r.Address,"\r\n\t\\") {return false}
	u,err:=url.Parse(r.Address)
	return err==nil && u.User==nil && (u.Scheme=="http" || u.Scheme=="https") &&
		onionHost.MatchString(strings.ToLower(u.Hostname()))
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

// Tor windows on builds supporting a custom proxy can use Privacier directly.
// Older builds ignore the Local State preference and use Brave's own Tor.
func braveLocalState() map[string]any {
	return map[string]any{"tor": map[string]any{"custom_proxy": map[string]any{"address":"127.0.0.1","port":9050}}}
}

// Older Brave versions registered this per-profile preference. Set it only
// when explicitly selected, under a disposable, SOCKS-only user-data-dir.
func browserPreferences(cookies int,legacy bool) map[string]any {
	p:=map[string]any{"profile": map[string]any{"default_content_setting_values": map[string]int{"cookies":cookies}}}
	if legacy {
		p["tor"]=map[string]bool{"onion_only_in_tor_windows":false}
	}
	return p
}
