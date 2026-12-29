package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCurlSessionFiles(t *testing.T) {
	dir := t.TempDir()
	root, err := checkedRoot(dir)
	if err != nil { t.Fatal(err) }
	defer root.Close()
	marker, err := newDNSMarker()
	if err != nil { t.Fatal(err) }
	if createCurlFile(root, marker+"\nurl=bad") == nil { t.Fatal("accepted invalid marker") }
	for _, name := range []string{"_curlrc", ".curlrc"} {
		original := filepath.Join(dir, name)
		if err := os.WriteFile(original, []byte("user settings"), 0600); err != nil { t.Fatal(err) }
		if createCurlFile(root, marker) == nil { t.Fatal("overrode", name) }
		if err := removeCurlFile(dir, marker); err != nil { t.Fatal(err) }
		if got, err := os.ReadFile(original); err != nil || string(got)!="user settings" { t.Fatal("changed",name) }
		if err := os.Remove(original); err != nil { t.Fatal(err) }
	}
	if err := createCurlFile(root, marker); err != nil { t.Fatal(err) }
	name := filepath.Join(dir, ".curlrc")
	if err := removeCurlFile(dir, "Privacier-DNS-"+strings.Repeat("e",32)); err != nil { t.Fatal(err) }
	b, err := os.ReadFile(name)
	if err != nil || !bytes.Equal(b, curlContents(marker)) || !bytes.Contains(b, []byte("socks5h://127.0.0.1:9050")) {
		t.Fatal("missing or wrong proxy configuration")
	}
	if err := removeCurlFile(dir, marker); err != nil { t.Fatal(err) }
	if _,err := os.Stat(name); !os.IsNotExist(err) { t.Fatal("temporary config left behind",err) }
	if err := removeCurlFile(dir, marker); err != nil { t.Fatal(err) }
}
