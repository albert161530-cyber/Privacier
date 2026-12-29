package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var localProxy, _ = url.Parse("socks5://127.0.0.1:9050")

const dist = "https://dist.torproject.org/torbrowser/"
const repo = "AlbertoRosarioRochitts/Privacier"
const assetName = "Privacier-Windows-x64.zip"
const wintunHash = "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51"
const wintunDLLHash = "e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce"
const tunExeHash = "076b3c3d6a372bae3f49f2b415a4105f70c30a3ed3caaed7979390e649892559"
const tunArchiveHash = "c5d46e9452f6c9cc7c15ab9158d6d6a0169ceecd6bca019ce476b49337d2be43"

type Bundle struct{ Version, Hash, File string }

var baseBundle = Bundle{"16.0.4", "a604c095282582fb7a466a47c945715f0ea148cbe8bbfe71a070970c702dbbd9", "tor-expert-bundle-windows-x86_64-16.0.4.tar.gz"}
var semver = regexp.MustCompile(`^[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
var digest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var filename = regexp.MustCompile(`^[A-Za-z0-9_.-]+\.tar\.gz$`)

func newer(a, b string) bool {
	if !semver.MatchString(a) || !semver.MatchString(b) {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

type httpStatusError struct {
	url, status string
	code        int
}

func (e *httpStatusError) Error() string { return e.url + ": " + e.status }
func notFound(err error) bool {
	var e *httpStatusError
	return errors.As(err, &e) && e.code == http.StatusNotFound
}

func request(address string) (io.ReadCloser, error) {
	client := http.Client{Timeout: 120 * time.Second, CheckRedirect: func(r *http.Request, previous []*http.Request) error {
		if r.URL.Scheme != "https" || len(previous) > 6 {
			return errors.New("invalid redirect")
		}
		return nil
	}}
	response, e := client.Get(address)
	if e != nil {
		return nil, e
	}
	if response.StatusCode != 200 {
		response.Body.Close()
		return nil, &httpStatusError{address, response.Status, response.StatusCode}
	}
	return response.Body, nil
}
func text(address string) (string, error) {
	r, e := request(address)
	if e != nil {
		return "", e
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, 4<<20))
	return string(b), e
}
func latest(current Bundle) (Bundle, error) {
	page, err := text(dist)
	if err != nil {
		return current, err
	}
	v := current.Version
	for _, m := range regexp.MustCompile(`href="([0-9.]+)/"`).FindAllStringSubmatch(page, -1) {
		if newer(m[1], v) {
			v = m[1]
		}
	}
	if v == current.Version {
		return current, nil
	}
	sums, e := text(dist + v + "/sha256sums-signed-build.txt")
	if e != nil {
		return current, e
	}
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		name := strings.TrimPrefix(f[1], "*")
		if digest.MatchString(f[0]) && filename.MatchString(name) && strings.Contains(name, "expert-bundle") && strings.Contains(name, "windows") && strings.Contains(name, v) && (strings.Contains(name, "x86_64") || strings.Contains(name, "amd64")) {
			return Bundle{v, f[0], name}, nil
		}
	}
	return current, errors.New("Tor archive digest unavailable")
}
func hash(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
// Never reuse or remove a stale part file belonging to another download.
func writeTemp(destination string, src io.Reader, limit int64) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(destination), ".privacier-*.part")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(src, limit+1))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > limit {
		err = errors.New("file too large")
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func download(address, file, sum string) error {
	if sum != "" && hash(file) == sum {
		return nil
	}
	r, e := request(address)
	if e != nil {
		return e
	}
	defer r.Close()
	tmp, e := writeTemp(file, r, 200<<20)
	if e != nil {
		return e
	}
	defer os.Remove(tmp)
	if sum != "" && hash(tmp) != sum {
		return errors.New("SHA-256 mismatch: " + filepath.Base(file))
	}
	return os.Rename(tmp, file)
}
func unzipBinary(zipPath, destination, expected string) error {
	if !digest.MatchString(expected) {
		return errors.New("missing binary SHA-256")
	}
	dll := strings.EqualFold(filepath.Ext(destination), ".dll")
	reader, e := zip.OpenReader(zipPath)
	if e != nil {
		return e
	}
	defer reader.Close()
	for _, item := range reader.File {
		name := strings.ToLower(strings.ReplaceAll(item.Name, "\\", "/"))
		if !dll && !strings.HasSuffix(name, ".exe") {
			continue
		}
		if dll && !strings.HasSuffix("/"+name, "/amd64/wintun.dll") {
			continue
		}
		stream, err := item.Open()
		if err != nil {
			return err
		}
		tmp, err := writeTemp(destination, stream, 80<<20)
		stream.Close()
		if err != nil {
			return err
		}
		if hash(tmp) != expected {
			os.Remove(tmp)
			continue
		}
		if err = validatePE(tmp, dll); err == nil {
			err = os.Rename(tmp, destination)
		}
		if err != nil {
			_ = os.Remove(tmp)
		}
		return err
	}
	return fmt.Errorf("%s: binary missing or SHA-256 mismatch in %s", filepath.Base(destination), filepath.Base(zipPath))
}
func extractTor(archive, folder string) error {
	f, e := os.Open(archive)
	if e != nil {
		return e
	}
	defer f.Close()
	z, e := gzip.NewReader(f)
	if e != nil {
		return e
	}
	defer z.Close()
	root, e := checkedRoot(folder)
	if e != nil {
		return e
	}
	defer root.Close()
	reader := tar.NewReader(z)
	seen := map[string]bool{}
	for {
		h, e := reader.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := strings.ToLower(filepath.Base(h.Name))
		if name != "tor.exe" && name != "geoip" && name != "geoip6" && name != "lyrebird.exe" && !strings.HasSuffix(name, ".dll") {
			continue
		}
		if _, e = relativeName(strings.TrimPrefix(h.Name, "./"), false); e != nil || h.Size < 0 || h.Size > 100<<20 {
			return errors.New("invalid Tor bundle member")
		}
		if seen[name] {
			continue
		}
		if e = createConfined(root, name, reader, h.Size); e != nil {
			return e
		}
		seen[name] = true
	}
	if !seen["tor.exe"] || !seen["geoip"] || !seen["geoip6"] {
		return errors.New("Tor, GeoIP or GeoIPv6 missing from the Expert Bundle")
	}
	return nil
}

// installTor installs only the Tor Expert Bundle. It is used by relay-only mode,
// which must not depend on the VPN tunnel driver or Wintun.
func installTor(update bool) (Bundle, bool, error) {
	b := baseBundle
	if e := read(path("known-good.json"), &b); e != nil && !os.IsNotExist(e) {
		return b, false, e
	}
	for _, dir := range []string{"cache", "components/tor", "tor-node-data"} {
		if e := os.MkdirAll(path(dir), 0700); e != nil {
			return b, false, e
		}
	}
	trial := false
	if update {
		next, e := latest(b)
		if e != nil {
			log.Print(e)
		} else if newer(next.Version, b.Version) && next.Version != pausedVersion() {
			b = next
			trial = true
		}
	}
	if !semver.MatchString(b.Version) || !digest.MatchString(b.Hash) || !filename.MatchString(b.File) {
		return b, trial, errors.New("invalid Tor component record")
	}
	cache := path("cache", "tor-"+b.Version+".tar.gz")
	suffix := b.Version + "/" + b.File
	if e := download(dist+suffix, cache, b.Hash); e != nil {
		if !notFound(e) {
			return b, trial, e
		}
		if e = download("https://archive.torproject.org/tor-package-archive/torbrowser/"+suffix, cache, b.Hash); e != nil {
			return b, trial, e
		}
	}
	if e := replaceTor(cache); e != nil {
		return b, trial, e
	}
	return b, trial, nil
}

func install(update bool) (Bundle, bool, error) {
	b, trial, err := installTor(update)
	if err != nil {
		return b, trial, err
	}
	return b, trial, installTunnel()
}

func installTunnel() error {
	if err := os.MkdirAll(path("components", "tun2socks"), 0700); err != nil {
		return err
	}
	if err := installTun(path("components", "tun2socks", "tun2socks.exe")); err != nil {
		return err
	}
	win := path("cache", "wintun.zip")
	if err := download("https://www.wintun.net/builds/wintun-0.14.1.zip", win, wintunHash); err != nil {
		return err
	}
	return unzipBinary(win, path("components", "tun2socks", "wintun.dll"), wintunDLLHash)
}
