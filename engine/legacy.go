package main

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// Import only the public preferences. Never trust legacy executable paths.
func pythonSettings(data []byte) (Settings, string, error) {
	var old struct {
		Language, Country, UDP                            string
		Adapter                                           string `json:"physical_interface"`
		AutoStart                                         bool   `json:"auto_start"`
		AutoConnect                                       bool   `json:"auto_connect"`
		TorUpdates                                        bool   `json:"check_updates"`
		AppUpdates                                        bool   `json:"app_updates"`
		Failed                                            string `json:"failed_version"`
		Cookies, Storage, Fingerprint, Isolate, Translate bool
	}
	old.Isolate, old.Cookies, old.Storage, old.Fingerprint = true, true, true, true
	old.AppUpdates, old.TorUpdates = true, true
	old.Language = "es"
	if err := json.Unmarshal(data, &old); err != nil {
		return Settings{}, "", err
	}
	if !strings.Contains(string(data), `"physical_interface"`) {
		return Settings{}, "", errors.New("Expected Python settings")
	}
	if old.Adapter == "" {
		old.Adapter = "AUTO"
	}
	s := Settings{Language: old.Language, Country: strings.ToUpper(strings.TrimSpace(old.Country)), Adapter: old.Adapter,
		AutoStart: old.AutoStart, AutoConnect: old.AutoConnect, TorUpdates: old.TorUpdates, AppUpdates: old.AppUpdates,
		Cookies: old.Cookies, Storage: old.Storage, Fingerprint: old.Fingerprint, Isolate: old.Isolate, Translate: old.Translate}
	var entries []string
	for _, v := range strings.Split(old.UDP, ",") {
		if strings.TrimSpace(v) != "" {
			entries = append(entries, strings.TrimSpace(v))
		}
	}
	s.UDP = strings.Join(entries, ",")
	if !language.MatchString(s.Language) || (s.Country != "" && !country.MatchString(s.Country)) {
		return s, "", errors.New("Invalid Python language or country")
	}
	if old.Failed != "" && !regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,3}$`).MatchString(old.Failed) {
		return s, "", errors.New("Invalid paused version")
	}
	_, err := exceptions(s.UDP)
	return s, old.Failed, err
}

type pythonLink struct{ InterfaceGuid, Gateway string }
type pythonBackup struct {
	Schema                             int
	Active                             *bool
	DNS                                []DNSRecord
	Prefixes                           []string
	PhysicalInterface, TunnelInterface pythonLink
	Managed                            []Route
	DNSChanged                         bool `json:"dns_changed"`
	FirewallChanged                    bool `json:"firewall_changed"`
}
type legacyPlan struct {
	Legacy, Firewall bool
	DNS              []DNSRecord
	Routes           []Route
}

var uuidText = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func canonicalID(id string) string {
	id = strings.ToLower(id)
	if strings.HasPrefix(id, "{") && strings.HasSuffix(id, "}") {
		id = id[1 : len(id)-1]
	}
	if !uuidText.MatchString(id) {
		return ""
	}
	return "{" + id + "}"
}
func legacyRecovery(b pythonBackup) (legacyPlan, error) {
	p := legacyPlan{Legacy: true, Firewall: b.FirewallChanged}
	invalid := errors.New("Invalid or unsupported Python recovery record")
	if b.Schema != 2 || b.Active == nil || !*b.Active {
		return p, invalid
	}
	physical := canonicalID(b.PhysicalInterface.InterfaceGuid)
	tunnel := canonicalID(b.TunnelInterface.InterfaceGuid)
	gateway := b.PhysicalInterface.Gateway
	addr, e := netip.ParseAddr(gateway)
	if e != nil || !addr.Is4() || addr.IsUnspecified() || physical == "" || physical == tunnel {
		return p, invalid
	}
	seen := map[string]bool{}
	for _, d := range b.DNS {
		d.Guid = canonicalID(d.Guid)
		if d.Guid == "" || seen[d.Guid] {
			return p, invalid
		}
		seen[d.Guid] = true
		for _, ip := range strings.Fields(strings.NewReplacer(",", " ", ";", " ").Replace(d.Static)) {
			v, e := netip.ParseAddr(ip)
			if e != nil || !v.Is4() {
				return p, invalid
			}
		}
		if b.DNSChanged {
			p.DNS = append(p.DNS, d)
		}
	}
	if !seen[physical] {
		return p, invalid
	}
	used := map[string]bool{}
	for _, prefix := range b.Prefixes {
		used[prefix] = true
	}
	if !used["0.0.0.0/0"] {
		return p, invalid
	}
	for _, r := range b.Managed {
		r.Guid = canonicalID(r.Guid)
		if used[r.Prefix] || r.Guid == "" {
			return p, invalid
		}
		used[r.Prefix] = true
		if r.Prefix == "0.0.0.0/1" || r.Prefix == "128.0.0.0/1" {
			if r.Guid != tunnel || r.Hop != "0.0.0.0" {
				return p, invalid
			}
		} else {
			ip, e := netip.ParsePrefix(r.Prefix)
			if e != nil || !ip.Addr().Is4() || ip.Bits() != 32 || r.Guid != physical || r.Hop != gateway {
				return p, invalid
			}
		}
		p.Routes = append(p.Routes, r)
	}
	if (b.DNSChanged || b.FirewallChanged) && (!usedSplit(p.Routes) || !b.FirewallChanged) {
		return p, invalid
	}
	return p, nil
}
func usedSplit(routes []Route) bool {
	n := 0
	for _, r := range routes {
		if r.Prefix == "0.0.0.0/1" || r.Prefix == "128.0.0.0/1" {
			n++
		}
	}
	return n == 2
}
func finishLegacy() error {
	name := path("pending-python.json")
	var b pythonBackup
	if e := read(name, &b); os.IsNotExist(e) {
		return nil
	} else if e != nil {
		return e
	}
	plan, e := legacyRecovery(b)
	if e != nil {
		return e
	}
	if _, e = ps("restore", plan); e != nil {
		return e
	}
	return os.Rename(name, path("restored-python.json"))
}
func importPython(root string) error {
	if !filepath.IsAbs(root) || strings.HasPrefix(root, `\\`) {
		return errors.New("Select a trusted local Python installation")
	}
	input, e := os.ReadFile(filepath.Join(root, "data", "settings.json"))
	if e != nil {
		return e
	}
	next, failed, e := pythonSettings(input)
	if e != nil {
		return e
	}
	next.KillSwitch = guardMode(prefs)
	if err := guardSettings(next); err != nil {
		return err
	}
	var b pythonBackup
	e = read(filepath.Join(root, "backups", "network_snapshot.json"), &b)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	if e == nil && (b.Active == nil || b.Schema != 2) {
		return errors.New("Expected schema 2 backup")
	}
	if e = atomic(path("before-import.json"), prefs); e != nil {
		return e
	}
	if b.Active != nil && *b.Active {
		if _, e = legacyRecovery(b); e != nil {
			return e
		}
		var previous pythonBackup
		if err := read(path("restored-python.json"), &previous); err != nil || !reflect.DeepEqual(previous, b) {
			torDir := filepath.Join(root, "components", "tor")
			dirs, err := os.ReadDir(torDir)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			matches := []string{filepath.Join(torDir, "tor.exe")}
			for _, entry := range dirs {
				if entry.IsDir() {
					matches = append(matches, filepath.Join(torDir, entry.Name(), "tor.exe"))
				}
			}
			matches = append(matches, filepath.Join(root, "components", "tun2socks", "tun2socks.exe"))
			if _, e = ps("orphans", matches); e != nil {
				return e
			}
			if e = atomic(path("pending-python.json"), b); e != nil {
				return e
			}
			if e = finishLegacy(); e != nil {
				return e
			}
		}
	}
	if failed != "" {
		if e = atomic(path("failed-tor.json"), FailedBundle{failed, time.Now().UTC()}); e != nil {
			return e
		}
	}
	return save(next)
}
