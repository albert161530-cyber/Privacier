package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// onionSite is deliberately session-scoped. Tor discards the private key, so
// the address is not reusable after stop/disconnect and no private key is saved.
type onionSite struct {
	server   *http.Server
	listener net.Listener
	owner    *onionOwner
	address  string
	root     string
}

func serviceIDFromReply(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ServiceID=") {
			id := strings.TrimPrefix(line, "ServiceID=")
			if isV3OnionID(id) {
				return id
			}
		}
	}
	return ""
}

func siteRelative(u *url.URL) (string, error) {
	escaped := strings.ToLower(u.EscapedPath())
	if !strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "//") ||
		strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") ||
		strings.Contains(u.Path, "%") {
		return "", os.ErrPermission
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" || strings.HasSuffix(name, "/") {
		name += "index.html"
	}
	return relativeName(name, true)
}

// Resolve the base just once, using the same representation as each candidate.
// In particular, Windows can return an 8.3 alias for the temporary directory.
func resolveSiteRoot(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return "", errors.New("select a website folder")
	}
	if !filepath.IsAbs(folder) || strings.HasPrefix(filepath.ToSlash(folder), "//") ||
		filepath.Clean(folder) == filepath.VolumeName(folder)+string(os.PathSeparator) {
		return "", os.ErrPermission
	}
	root, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	original, err := os.Lstat(root)
	if err != nil || forbiddenEntry(original, false) {
		return "", os.ErrPermission
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || !os.SameFile(original, info) {
		return "", errors.New("the selected website path is not a folder")
	}
	return root, nil
}

type siteFiles struct {
	root    string
	rootErr error
	base *os.Root
}

func staticSiteHandler(folder string) *siteFiles {
	root, err := resolveSiteRoot(folder)
	h := &siteFiles{root: root, rootErr: err}
	if err == nil {
		h.base, h.rootErr = checkedRoot(root)
	}
	return h
}

func (h *siteFiles) close() {
	if h.base != nil {
		_ = h.base.Close()
	}
}

func (h *siteFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.rootErr != nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	name, err := siteRelative(r.URL)
	if err != nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	file, err := readConfined(h.base, name, true)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			http.Error(w, "Forbidden", http.StatusForbidden)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, filepath.Base(file.Name()), info.ModTime(), file)
}

func (s *Session) publishSite(folder string) (string, error) {
	if s.node || s.snapshot.ExpectExit!="" || s.tor == nil || s.tun == nil {
		return "", errors.New("connect Privacier before publishing an onion site")
	}
	if s.onionSite != nil {
		return "", errors.New("an onion site is already running")
	}
	handler := staticSiteHandler(folder)
	if handler.rootErr != nil {
		return "", handler.rootErr
	}
	root := handler.root
	index, err := readConfined(handler.base, "index.html", true)
	if err != nil {
		handler.close()
		return "", errors.New("the selected folder must contain a regular index.html inside the folder")
	}
	_ = index.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		handler.close()
		return "", err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 1 << 20}
	localPort := listener.Addr().(*net.TCPAddr).Port
	owner, _, err := registerOnion(localPort, false)
	if err != nil {
		_ = listener.Close()
		handler.close()
		return "", fmt.Errorf("Tor could not create the onion service: %w", err)
	}
	address := "http://" + owner.host + "/"
	s.onionSite = &onionSite{server: server, listener: listener, owner: owner, address: address, root: root}
	s.siteLost = owner.lost
	go func() {
		defer handler.close()
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			owner.close()
		}
	}()
	return address, nil
}

func (s *Session) stopOnionSite() error {
	site := s.onionSite
	s.onionSite = nil
	s.siteLost = nil
	if site == nil {
		return nil
	}
	// End the control lease first and abort any open HTTP downloads as well.
	site.owner.close()
	err := site.server.Close()
	_ = site.listener.Close()
	return err
}

// Used for parsing directory links entered by the user; never accept non-HTTP schemes.
func isV3OnionID(id string) bool {
	if len(id) != 56 {
		return false
	}
	for _, char := range id {
		if !((char >= 'a' && char <= 'z') || (char >= '2' && char <= '7')) {
			return false
		}
	}
	return true
}

func validOnionURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, ".onion") && isV3OnionID(strings.TrimSuffix(host, ".onion"))
}
