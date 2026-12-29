package payload

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func testTree(t *testing.T, archive string) (Manifest, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	if archive == "" {
		archive = filepath.Join(dir, "portable.zip")
		f, err := os.Create(archive)
		check(t, err)
		z := zip.NewWriter(f)
		for _, name := range []string{"Privacier.exe", "tsc-engine.exe", "privacier-wfp.dll", "Privacier-Recovery.exe", "data/directory.json", "onionshare/python.exe", "onionshare/worker.py", "onionshare/path_policy.py", "onionshare/brave_reader.py", "locales/languages.json", "USER_GUIDE.md", "version.txt"} {
			w, err := z.Create(name)
			check(t, err)
			_, err = w.Write([]byte("3.5.1"))
			check(t, err)
		}
		check(t, z.Close())
		check(t, f.Close())
	}
	m, err := Inspect(archive)
	check(t, err)
	u := filepath.Join(dir, "temp.exe")
	check(t, os.WriteFile(u, []byte("MZ"+strings.Repeat("Q", 1200)), 0600))
	return m, archive, filepath.Join(dir, "Privacier"), u
}
func placeholder(dir string) error {
	if err := os.Mkdir(filepath.Join(dir, "logs"), 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "logs", "controller.log"), nil, 0600)
}
func link(fi os.FileInfo) bool { return fi.Mode()&os.ModeSymlink != 0 }
func lifecycle(t *testing.T, archive string) {
	m, z, dir, u := testTree(t, archive)
	check(t, m.Install(z, dir, u, placeholder))
	if !errors.Is(m.Install(z, dir, u, placeholder), os.ErrExist) {
		t.Fatal("reinstall overwrote existing tree")
	}
	for key, expected := range m.Files {
		h, err := Hash(filepath.Join(dir, filepath.FromSlash(key)))
		check(t, err)
		if h != expected {
			t.Fatal(key)
		}
	}
	backup := dir + ".saved"
	kept, err := m.Retire(dir, backup, link)
	check(t, err)
	if kept {
		t.Fatal("unexpected leftovers")
	}
	for _, name := range []string{dir, backup} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatal("unexpected tree", name)
		}
	}
	t.Log(m.Version, len(m.Files), "files checked", m.Archive)
}
func TestLifecycle(t *testing.T) { lifecycle(t, "") }
func TestRealPortable(t *testing.T) {
	archive := os.Getenv("PRIVACIER_TEST_ARCHIVE")
	if archive == "" {
		t.Skip("set PRIVACIER_TEST_ARCHIVE to a built release")
	}
	lifecycle(t, archive)
}
func TestRetainChanges(t *testing.T) {
	m, z, dir, u := testTree(t, "")
	check(t, m.Install(z, dir, u, placeholder))
	for _, name := range []string{"settings.json", "downloads/notes", "data/directory.json", "logs/controller.log", "onionshare/private/content"} {
		file := filepath.Join(dir, filepath.FromSlash(name))
		check(t, os.MkdirAll(filepath.Dir(file), 0700))
		check(t, os.WriteFile(file, []byte("retained"), 0600))
	}
	backup := dir + ".saved"
	kept, err := m.Retire(dir, backup, link)
	check(t, err)
	if !kept {
		t.Fatal("deleted user files")
	}
	for _, name := range []string{"settings.json", "downloads/notes", "data/directory.json", "logs/controller.log", "onionshare/private/content"} {
		b, err := os.ReadFile(filepath.Join(backup, filepath.FromSlash(name)))
		check(t, err)
		if string(b) != "retained" {
			t.Fatal(name)
		}
	}
	if _, err := os.Stat(filepath.Join(backup, "Privacier.exe")); !os.IsNotExist(err) {
		t.Fatal("original app retained")
	}
}
func TestNoFollowLinks(t *testing.T) {
	m, z, dir, u := testTree(t, "")
	check(t, m.Install(z, dir, u, placeholder))
	orig := filepath.Join(dir, "data")
	external := dir + ".external"
	check(t, os.Rename(orig, external))
	if err := os.Symlink(external, orig); err != nil {
		t.Skip(err)
	}
	kept, err := m.Retire(dir, dir+".saved", link)
	check(t, err)
	if !kept {
		t.Fatal("missing preserved junction")
	}
	_, err = os.Stat(filepath.Join(external, "directory.json"))
	check(t, err)
}
func TestRefuseMissingReceipt(t *testing.T) {
	m, z, dir, u := testTree(t, "")
	check(t, m.Install(z, dir, u, placeholder))
	check(t, os.Remove(filepath.Join(dir, Marker)))
	if _, err := m.Retire(dir, dir+".saved", link); err == nil {
		t.Fatal("missing receipt accepted")
	}
	_, err := os.Stat(filepath.Join(dir, "Privacier.exe"))
	check(t, err)
}
func TestSafePath(t *testing.T) {
	for _, n := range []string{"../bad", "C:/x", "x/../y", "x\\..\\y", "/absolute", "abc:stream", "NUL.exe", "com3.txt", "a//b", "trailing.", "uninstall.exe", Marker} {
		if _, err := SafePath(n); err == nil {
			t.Error("invalid path", n)
		}
	}
}
func TestRollback(t *testing.T) {
	m, z, dir, u := testTree(t, "")
	bad := m
	bad.Archive = "fake"
	if bad.Install(z, dir, u, placeholder) == nil {
		t.Fatal("unverified zip installed")
	}
	m.Files["Privacier.exe"] = "bad"
	if m.Install(z, dir, u, placeholder) == nil {
		t.Fatal("unverified file installed")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("incomplete tree visible")
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), "Privacier-staging-*")); len(matches) > 0 {
		t.Fatal(matches)
	}
}
func TestNetworkCheck(t *testing.T) {
	dir := t.TempDir()
	clear := func() (uint32, error) { return 0, nil }
	if Status(dir, clear) != OK || Status(dir, func() (uint32, error) { return 4, nil }) != Pending || Status(dir, func() (uint32, error) { return 0, os.ErrPermission }) != Failure {
		t.Fatal("guard status")
	}
	for _, f := range []string{"snapshot.json", "pending-python.json", "relay-state.json"} {
		n := filepath.Join(dir, f)
		check(t, os.WriteFile(n, nil, 0600))
		if Status(dir, clear) != Pending {
			t.Fatal(f)
		}
		check(t, os.Remove(n))
	}
}

func TestRejectAmbiguousMembers(t *testing.T) {
	for _, name := range []string{"dir\\file", "log:backup", "dir/CONIN$", "com¹.txt", "x\tfile", "longna~1.ini"} {
		if _, err := SafePath(name); err == nil {
			t.Error("allowed", name)
		}
	}
}

func TestConfinedInstall(t *testing.T) {
	m, archive, dir, _ := testTree(t, "")
	check(t, os.Mkdir(dir, 0700))
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(dir, "data")); err != nil {
		t.Skip(err)
	}
	if m.Extract(archive, dir) == nil {
		t.Fatal("extracted through a directory link")
	}
	files, err := os.ReadDir(out)
	check(t, err)
	if len(files) != 0 {
		t.Fatal("wrote outside staging")
	}
}
