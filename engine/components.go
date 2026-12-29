package main

import (
	"crypto/rand"
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const tunRelease = "https://github.com/xjasonlyu/tun2socks/releases/download/v2.7.0/"
const tunAssets = "https://api.github.com/repos/xjasonlyu/tun2socks/releases/tags/v2.7.0"

func validatePE(file string, dll bool) error {
	binary, err := pe.Open(file)
	if err != nil {
		return err
	}
	defer binary.Close()
	_, is64 := binary.OptionalHeader.(*pe.OptionalHeader64)
	if !is64 || binary.Machine != pe.IMAGE_FILE_MACHINE_AMD64 ||
		(binary.Characteristics&pe.IMAGE_FILE_DLL != 0) != dll {
		return fmt.Errorf("unexpected Windows x64 binary type: %s", filepath.Base(file))
	}
	return nil
}

type releaseAsset struct {
	Name   string
	Digest string
	URL    string `json:"browser_download_url"`
}
type releaseInfo struct {
	Tag    string `json:"tag_name"`
	Assets []releaseAsset
}

func tunCandidates(metadata string) ([]releaseAsset, error) {
	var release releaseInfo
	if json.Unmarshal([]byte(metadata), &release) != nil || release.Tag != "v2.7.0" {
		return nil, errors.New("unexpected tun2socks release")
	}
	var found []releaseAsset
	for _, a := range release.Assets {
		n := strings.ToLower(a.Name)
		if strings.HasPrefix(a.URL, tunRelease) && strings.HasSuffix(n, ".zip") &&
			(strings.Contains(n, "windows") || strings.Contains(n, "win64")) &&
			(strings.Contains(n, "amd64") || strings.Contains(n, "x86_64") || strings.Contains(n, "x64") || strings.Contains(n, "win64")) {
			found = append(found, a)
		}
	}
	if len(found) == 0 {
		return nil, errors.New("no compatible Windows archive in pinned release")
	}
	return found, nil
}

func installTun(destination string) error {
	if hash(destination) == tunExeHash {
		return validatePE(destination, false)
	}
	archive := path("cache", "tun2socks.zip")
	primary := tunRelease + "tun2socks-windows-amd64.zip"
	// download reuses a cached ZIP only if its archive hash is correct.
	// The executable inside has a separate pin and PE architecture check.
	first := download(primary, archive, tunArchiveHash)
	if first != nil {
		// A renamed archive must still be the exact generic x64 build.
		body, err := text(tunAssets)
		if err != nil {
			return fmt.Errorf("tun2socks download: %w", errors.Join(first, err))
		}
		candidates, err := tunCandidates(body)
		if err != nil {
			return fmt.Errorf("tun2socks download: %w", errors.Join(first, err))
		}
		last := first
		for _, a := range candidates {
			if a.URL == primary || (a.Digest != "" && a.Digest != "sha256:"+tunArchiveHash) {
				continue
			}
			last = download(a.URL, archive, tunArchiveHash)
			if last == nil {
				break
			}
		}
		if last != nil {
			return fmt.Errorf("tun2socks v2.7.0 Windows x64 ZIP: %w", last)
		}
	}
	return unzipBinary(archive, destination, tunExeHash)
}

type componentRecord struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Archive string `json:"archive_sha256,omitempty"`
}

func recordComponents(bundle Bundle) error {
	records := map[string]componentRecord{
		"tor": {bundle.Version, hash(path("components", "tor", "tor.exe")), bundle.Hash},
	}
	if bundle.Version==""{delete(records,"tor")}
    if prefs.xrayEnabled(){
        var rec componentRecord
        if err:=read(path("components","xray","release.json"),&rec);err!=nil{return err}
        if rec.Version!=xrayTag || rec.SHA256!=hash(path("components","xray","xray.exe")){return errors.New("Xray integrity changed")}
        records["xray"]=rec
    }
    // Relay-only mode deliberately does not install tun2socks/Wintun. Include
	// their integrity records only when the VPN components are present.
	if fileExists(path("components", "tun2socks", "tun2socks.exe")) {
		records["tun2socks"] = componentRecord{"v2.7.0", hash(path("components", "tun2socks", "tun2socks.exe")), tunArchiveHash}
	}
	if fileExists(path("components", "tun2socks", "wintun.dll")) {
		records["wintun"] = componentRecord{"0.14.1", hash(path("components", "tun2socks", "wintun.dll")), wintunHash}
	}
	for name, r := range records {
		if !digest.MatchString(r.SHA256) {
			return fmt.Errorf("cannot hash %s", name)
		}
	}
	if r, ok := records["tun2socks"]; ok && r.SHA256 != tunExeHash {
		return errors.New("tun2socks integrity changed")
	}
	if r, ok := records["wintun"]; ok && r.SHA256 != wintunDLLHash {
		return errors.New("Wintun integrity changed")
	}
	if err := atomic(path("components.lock.json"), records); err != nil {
		return err
	}
	if bundle.Version==""{return nil}
    return atomic(path("known-good.json"), bundle)
}

func fileExists(name string) bool {
	info, err := os.Stat(name)
	return err == nil && !info.IsDir()
}

type FailedBundle struct {
	Version string
	When    time.Time
}

func pausedVersion() string {
	var failure FailedBundle
	if read(path("failed-tor.json"), &failure) == nil && semver.MatchString(failure.Version) {
		return failure.Version
	}
	return ""
}

var guidFormat = regexp.MustCompile(`^\{[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}\}$`)

func tunnelID() (string, error) {
	name := path("tunnel-guid.json")
	var id string
	if err := read(name, &id); err == nil {
		if !guidFormat.MatchString(id) {
			return "", errors.New("invalid Wintun GUID")
		}
		return id, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	id = fmt.Sprintf("{%x-%x-%x-%x-%x}", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	return id, atomic(name, id)
}

// Never mix DLLs from two bundles. The data directory is separate from the
// replaceable binaries and must survive a candidate rollback.
func replaceTor(cache string) error {
	target := path("components", "tor")
	staging, err := os.MkdirTemp(path("components"), "tor-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err = extractTor(cache, staging); err != nil {
		return err
	}
	if err = validatePE(filepath.Join(staging, "tor.exe"), false); err != nil {
		return err
	}
	previous := path("components", "tor-old")
	if err = os.RemoveAll(previous); err != nil {
		return err
	}
	if err = os.Rename(target, previous); err != nil {
		return err
	}
	if err = os.Rename(staging, target); err != nil {
		if back := os.Rename(previous, target); back != nil {
			return errors.Join(err, back)
		}
		return err
	}
	return os.RemoveAll(previous)
}

func recoveryLog(err error) {
	f, e := os.OpenFile(path("logs", "network-recovery-error.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e == nil {
		defer f.Close()
		fmt.Fprintln(f, time.Now().UTC(), err)
	}
}
