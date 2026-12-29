package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Exercise both the real folder and its short name when the volume has 8.3
// names enabled. No developer mode, admin privileges or network are needed.
func TestStaticOnionSiteWindowsPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Site with spaces (1)")
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "ok", ".env": "private"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{root}
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	n, err := syscall.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err == nil && n > 0 && n < uint32(len(buf)) {
		short := syscall.UTF16ToString(buf[:n])
		if !strings.EqualFold(root, short) {
			paths = append(paths, short)
		}
	}
	if len(paths) == 1 {
		t.Log("No separate 8.3 alias available. Testing the full path with spaces.")
	}
	for _, base := range paths {
		h := staticSiteHandler(base)
		t.Cleanup(h.close)
		if h.rootErr != nil || !strings.EqualFold(h.root, root) {
			t.Fatalf("base=%q resolved=%q want=%q error=%v", base, h.root, root, h.rootErr)
		}
		for _, tc := range []struct {
			method, path string
			want         int
		}{
			{"GET", "/", 200},
			{"HEAD", "/", 200},
			{"GET", "/docs/", 404},
			{"GET", "/.env", 403},
			{"GET", "/index.html:secret", 403},
			{"PUT", "/index.html", 405},
		} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.want || (tc.method == "GET" && tc.path == "/" && rec.Body.String() != "ok") {
				t.Fatalf("base=%q %s %s got %d, want %d", base, tc.method, tc.path, rec.Code, tc.want)
			}
		}
	}
}

func TestStaticOnionSiteInvalidRootStaysClosed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	h := staticSiteHandler(root)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "private") {
		t.Fatal("failed root initialization must not expose a new folder")
	}
}
