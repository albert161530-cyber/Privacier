package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStaticOnionSiteServesIndexAndBlocksHiddenFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<h1>Privacier onion</h1>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=value"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := staticSiteHandler(root)
	defer handler.close()

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://site.onion/", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Privacier onion") {
		t.Fatalf("root page not served: code=%d body=%q", response.Code, response.Body.String())
	}
	if response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing safe response headers")
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://site.onion/.env", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("hidden file should be forbidden, got %d", response.Code)
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://site.onion/index.html:secret", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("alternate data stream syntax should be forbidden, got %d", response.Code)
	}
}

func TestStaticOnionSiteDoesNotListDirectoriesOrAcceptWrites(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("home"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := staticSiteHandler(root)
	defer handler.close()

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://site.onion/docs/", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("directory without an index should not be listed, got %d", response.Code)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "http://site.onion/index.html", strings.NewReader("overwrite")))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("write method should be rejected, got %d", response.Code)
	}
}

func TestServiceIDFromControlReply(t *testing.T) {
	id := strings.Repeat("a", 56)
	got := serviceIDFromReply("ServiceID=" + id + "\nOK\n")
	if got != id {
		t.Fatalf("service id parse mismatch: got %q", got)
	}
	if serviceIDFromReply("ServiceID=short\nOK\n") != "" {
		t.Fatal("accepted invalid onion service id")
	}
}

func TestValidOnionURL(t *testing.T) {
	valid := []string{"http://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.onion/", "https://bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.onion/"}
	for _, value := range valid {
		if !validOnionURL(value) {
			t.Errorf("expected onion URL accepted: %s", value)
		}
	}
	invalid := []string{"https://example.com/", "file:///etc/passwd", "javascript:alert(1)", "https://user:pass@abc.onion/"}
	for _, value := range invalid {
		if validOnionURL(value) {
			t.Errorf("expected onion URL rejected: %s", value)
		}
	}
}

func TestStaticOnionSiteBlocksSymlinksOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("home"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "private.txt"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "leak")); err != nil {
		t.Skipf("symlink creation is unavailable on this system: %v", err)
	}
	response := httptest.NewRecorder()
	handler := staticSiteHandler(root)
	defer handler.close()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://site.onion/leak/private.txt", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("symlink outside selected folder should be forbidden, got %d", response.Code)
	}
}
