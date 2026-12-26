package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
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

func safeSitePath(root, requestPath string) (string, error) {
	// A colon is rejected as well as backslashes: on Windows it can select
	// an NTFS alternate data stream instead of an ordinary website file.
	if strings.ContainsAny(requestPath, "\\:") || strings.ContainsRune(requestPath, 0) {
		return "", os.ErrPermission
	}
	clean := strings.TrimPrefix(pathpkg.Clean("/"+requestPath), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	for _, segment := range strings.Split(clean, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") {
			return "", os.ErrPermission
		}
	}
	candidate := filepath.Join(root, filepath.FromSlash(clean))
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	if !insideDirectory(root, resolved) || containsHiddenPath(root, resolved) {
		return "", os.ErrPermission
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		index := filepath.Join(resolved, "index.html")
		resolved, err = filepath.EvalSymlinks(index)
		if err != nil {
			return "", err
		}
		if !insideDirectory(root, resolved) || containsHiddenPath(root, resolved) {
			return "", os.ErrPermission
		}
		info, err = os.Stat(resolved)
		if err != nil || !info.Mode().IsRegular() {
			return "", os.ErrPermission
		}
	}
	if !info.Mode().IsRegular() {
		return "", os.ErrPermission
	}
	return resolved, nil
}

func insideDirectory(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

func containsHiddenPath(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return true
	}
	for _, segment := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	return false
}

// Resolve the base just once, using the same representation as each candidate.
// In particular, Windows can return an 8.3 alias for the temporary directory.
func resolveSiteRoot(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return "", errors.New("select a website folder")
	}
	root, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("the selected website path is not a folder")
	}
	return root, nil
}

type siteFiles struct {
	root    string
	rootErr error
}

func staticSiteHandler(folder string) *siteFiles {
	root, err := resolveSiteRoot(folder)
	return &siteFiles{root: root, rootErr: err}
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
	name, err := safeSitePath(h.root, r.URL.Path)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			http.Error(w, "Forbidden", http.StatusForbidden)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	file, err := os.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, filepath.Base(name), info.ModTime(), file)
}

func (s *Session) publishSite(folder string) (string, error) {
	if s.node || s.tor == nil || s.tun == nil {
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
	if _, err := safeSitePath(root, "/"); err != nil {
		return "", errors.New("the selected folder must contain a regular index.html inside the folder")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 1 << 20}
	localPort := listener.Addr().(*net.TCPAddr).Port
	owner, _, err := registerOnion(localPort, false)
	if err != nil {
		_ = listener.Close()
		return "", fmt.Errorf("Tor could not create the onion service: %w", err)
	}
	address := "http://" + owner.host + "/"
	s.onionSite = &onionSite{server: server, listener: listener, owner: owner, address: address, root: root}
	s.siteLost = owner.lost
	go func() {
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
