package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfinedSiteNamesAndIndex(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "mi sitio"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"index.html", "mi sitio/index.html", "mi sitio/guía.txt"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("selected"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h := staticSiteHandler(dir)
	defer h.close()
	if h.rootErr != nil {
		t.Fatal(h.rootErr)
	}
	request := func(name string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://site.onion"+name, nil))
		if w.Code != status || (status == 200) != (w.Body.String() == "selected") {
			t.Errorf("%s returned %d, want %d", name, w.Code, status)
		}
	}
	for _, path := range []string{"/", "/mi%20sitio", "/mi%20sitio/", "/mi%20sitio/gu%C3%ADa.txt?lang=es"} {
		request(path, http.StatusOK)
	}
	for _, path := range []string{"/../index.html", "/a/../index.html", "/./index.html",
		"/%2e%2E/index.html", "/%252e%252e/index.html", "/mi%20sitio%2Findex.html",
		"//index.html", "/x%5cindex.html", "/index.html%00", "/.env", "/name%20/", "/x.",
		"/CON.txt", "/mi%20sitio/aux.js", "/PrN%20.txt", "/LPT%C2%B2.data", "/COM1", "/LPT1", "/index.html:stream", "/FILE~1.TXT"} {
		request(path, http.StatusForbidden)
	}
}

func TestConfinedSiteRejectsHardLinks(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(dir, "index.html")); err != nil {
		t.Skip(err)
	}
	h := staticSiteHandler(dir)
	defer h.close()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "private") {
		t.Fatal("hard link must not be served")
	}
}

func TestConfinedArchiveChecksIndexBeforeWriting(t *testing.T) {
	for _, bad := range []string{"data/../file", "file:stream", "aux.txt", "dir/COn.txt.bak", "LPT³.txt/sub", "a//b",
		"data\\name", "../bad", "data/.", "data/name.", "data/name ", "X~1.exe", "A/B/../../file"} {
		dir := t.TempDir()
		z := makeZip(t, "valid.txt", bad)
		if err := unpackApp(z, dir); err == nil {
			t.Error("accepted", bad)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal("wrote files before validating the archive")
		}
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(name, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := unpackApp(makeZip(t, "keep.txt"), dir); err == nil {
		t.Fatal("unexpected overwrite")
	}
	if got, err := os.ReadFile(name); err != nil || string(got) != "original" {
		t.Fatal("existing contents changed")
	}
}

func TestConfinedArchiveRejectsLinkedDirectory(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	if err := os.Symlink(other, filepath.Join(dir, "data")); err != nil {
		t.Skip(err)
	}
	if err := unpackApp(makeZip(t, "data/item.txt"), dir); err == nil {
		t.Fatal("accepted a linked destination")
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
		t.Fatal("changed an unrelated directory")
	}
}

func TestReservedDevicesInEveryComponent(t *testing.T) {
	for _, public := range []bool{true, false} {
		for _, bad := range []string{"CON.txt", "a/aux.txt", "PrN .cfg.tar", "nul.css", "COM0",
			"Com9.data", "lpt1.tmp/more", "COM¹.log", "LPT².b", "cOnIn$.txt", "CONOUT$"} {
			if _, err := relativeName(bad, public); !os.IsPermission(err) {
				t.Errorf("expected permission error for %q (public=%v), got %v", bad, public, err)
			}
		}
		for _, good := range []string{"content.html", "assets/auxiliary.js", "com10.json", "lpt12/data", "x.con.txt"} {
			if _, err := relativeName(good, public); err != nil {
				t.Errorf("valid name %q rejected: %v", good, err)
			}
		}
	}
}
