// Package payload implements the same file policy in the packager and the
// installer. The signed-in user's data is never part of the file manifest.
package payload

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
	"regexp"
)

const Uninstaller = "Uninstall.exe"
const Marker = "Privacier.install"

type Manifest struct {
	Archive string
	Version string
	Size    int64
	Files   map[string]string
}

func Digest(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func Hash(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return Digest(f)
}

var shortAlias = regexp.MustCompile("~[0-9]+(\\.|$)")

func SafePath(raw string) (string, error) {
	s := raw
	if !utf8.ValidString(s) || strings.Contains(s, "\\") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", errors.New("non-canonical archive path")
	}
	if s == "" || strings.HasPrefix(s, "/") || strings.ContainsAny(s, "<>:\"|?*\x00\n\r") || len(s) > 205 {
		return "", errors.New("invalid path")
	}
	for _, segment := range strings.Split(s, "/") {
		if segment == "" || shortAlias.MatchString(segment) || strings.TrimRight(segment, ". ") != segment {
			return "", errors.New("unsafe segment")
		}
		base := strings.ToUpper(strings.TrimSpace(strings.SplitN(segment, ".", 2)[0]))
		if len(base) >= 3 && (base[:3] == "COM" || base[:3] == "LPT") &&
			(base[3:] == "¹" || base[3:] == "²" || base[3:] == "³") {
			return "", errors.New("reserved path")
		}
		if base == "CON" || base == "PRN" || base == "NUL" || base == "AUX" || base == "CONOUT$" || base == "CONIN$" || (len(base) == 4 && (base[:3] == "LPT" || base[:3] == "COM") && base[3] >= '0' && base[3] <= '9') {
			return "", errors.New("reserved path")
		}
	}
	if !filepath.IsLocal(filepath.FromSlash(s)) || strings.EqualFold(s, Uninstaller) || strings.EqualFold(s, Marker) {
		return "", errors.New("reserved installer file")
	}
	return s, nil
}

func Inspect(name string) (Manifest, error) {
	var m Manifest
	archive, err := Hash(name)
	if err != nil {
		return m, err
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		return m, err
	}
	defer z.Close()
	m.Archive = archive
	m.Files = make(map[string]string)
	seen := map[string]bool{}
	for _, f := range z.File {
		key, err := SafePath(strings.TrimSuffix(f.Name, "/"))
		if err != nil || f.Mode()&os.ModeSymlink != 0 || seen[strings.ToLower(key)] || f.UncompressedSize64 > 550<<20 || len(z.File) > 3000 {
			return m, fmt.Errorf("invalid entry %q", f.Name)
		}
		seen[strings.ToLower(key)] = true
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() {
			return m, fmt.Errorf("invalid entry %q", f.Name)
		}
		m.Size += int64(f.UncompressedSize64)
		if len(seen) > 3000 || m.Size > 550<<20 {
			return m, errors.New("archive exceeds Privacier release limits")
		}
		r, err := f.Open()
		if err != nil {
			return m, err
		}
		if key == "version.txt" {
			b, err := io.ReadAll(io.LimitReader(r, 80))
			r.Close()
			if err != nil {
				return m, err
			}
			m.Version = strings.TrimSpace(string(b))
			r, err = f.Open()
			if err != nil {
				return m, err
			}
		}
		digest, err := Digest(r)
		r.Close()
		if err != nil {
			return m, err
		}
		m.Files[key] = digest
	}
	for _, required := range []string{"Privacier.exe", "tsc-engine.exe", "privacier-wfp.dll", "Privacier-Recovery.exe", "data/directory.json", "onionshare/python.exe", "onionshare/worker.py", "onionshare/path_policy.py", "onionshare/brave_reader.py", "locales/languages.json", "USER_GUIDE.md", "version.txt"} {
		if m.Files[required] == "" {
			return m, fmt.Errorf("missing %s", required)
		}
	}
	return m, nil
}

func (m Manifest) Extract(name, dir string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	hash, err := Digest(f)
	if err != nil || hash != m.Archive {
		return errors.New("archive digest mismatch")
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, st.Size())
	if err != nil {
		return err
	}
	selected, err := os.Lstat(dir)
	if err != nil || !selected.IsDir() || selected.Mode()&os.ModeSymlink != 0 {
		return os.ErrPermission
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(selected, current) {
		return os.ErrPermission
	}
	seen := map[string]bool{}
	for _, entry := range z.File {
		key, err := SafePath(strings.TrimSuffix(entry.Name, "/"))
		if err != nil || entry.Mode()&os.ModeSymlink != 0 {
			return errors.New("invalid archive path")
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if m.Files[key] == "" || !entry.Mode().IsRegular() || seen[key] {
			return errors.New("unexpected file")
		}
		dest := filepath.FromSlash(key)
		if parent := filepath.Dir(dest); parent != "." {
			if err = root.MkdirAll(parent, 0700); err != nil {
				return err
			}
		}
		if err = extractOne(root, entry, dest, m.Files[key]); err != nil {
			return err
		}
		seen[key] = true
	}
	if len(seen) != len(m.Files) {
		return errors.New("incomplete installation")
	}
	return nil
}

func extractOne(root *os.Root, entry *zip.File, dest, digest string) error {
	r, err := entry.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := root.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	verify, err := root.Open(dest)
	if err != nil {
		return err
	}
	defer verify.Close()
	got, err := Digest(verify)
	if err != nil || got != digest {
		return errors.New("installed file verification failed")
	}
	return nil
}

type Receipt struct{ Archive, Uninstaller string }

// Install only into a new, protected sibling. An error leaves the previous
// folder untouched. A rename publishes the entire installation at once.
func (m Manifest) Install(name, root, uninstaller string, secure func(string) error) error {
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		return os.ErrExist
	}
	stage, err := os.MkdirTemp(filepath.Dir(root), "Privacier-staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = secure(stage); err != nil {
		return err
	}
	if err = m.Extract(name, stage); err != nil {
		return err
	}
	raw, err := os.ReadFile(uninstaller)
	if err != nil || len(raw) < 1024 || string(raw[:2]) != "MZ" {
		return errors.New("invalid uninstall payload")
	}
	dest := filepath.Join(stage, Uninstaller)
	if err = os.WriteFile(dest, raw, 0600); err != nil {
		return err
	}
	digest, err := Hash(dest)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(Receipt{m.Archive, digest})
	if err = os.WriteFile(filepath.Join(stage, Marker), b, 0600); err != nil {
		return err
	}
	if _, err = os.Lstat(root); !os.IsNotExist(err) {
		return os.ErrExist
	}
	return os.Rename(stage, root)
}

func (m Manifest) Receipt(root string) (Receipt, error) {
	var receipt Receipt
	raw, err := os.ReadFile(filepath.Join(root, Marker))
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Archive != m.Archive || len(receipt.Uninstaller) != 64 {
		return receipt, errors.New("unrecognized installation")
	}
	return receipt, nil
}

// Never recursively delete the application's working tree. A changed file,
// a junction or an unknown item stays in the renamed, protected directory.
func (m Manifest) Retire(root, backup string, foreign func(os.FileInfo) bool) (bool, error) {
	receipt, err := m.Receipt(root)
	if err != nil {
		return false, err
	}
	if _, e := os.Lstat(backup); !os.IsNotExist(e) {
		return false, os.ErrExist
	}
	if err = os.Rename(root, backup); err != nil {
		return false, err
	}
	dirs := map[string]bool{}
	remove := func(key, digest string) {
		file := backup
		parts := strings.Split(key, "/")
		for i, s := range parts {
			file = filepath.Join(file, s)
			st, e := os.Lstat(file)
			if e != nil || foreign(st) {
				return
			}
			if st.IsDir() {
				if i == len(parts)-1 {
					return
				}
				dirs[file] = true
				continue
			}
			if !st.Mode().IsRegular() {
				return
			}
		}
		if got, e := Hash(file); e == nil && got == digest {
			_ = os.Remove(file)
		}
	}
	for key, sum := range m.Files {
		remove(key, sum)
	}
	remove(Uninstaller, receipt.Uninstaller)
	// Only discard the empty placeholder created by setup.
	empty := sha256.Sum256(nil)
	remove("logs/controller.log", hex.EncodeToString(empty[:]))
	_ = os.Remove(filepath.Join(backup, Marker))
	paths := make([]string, 0, len(dirs))
	for dir := range dirs {
		paths = append(paths, dir)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, dir := range paths {
		_ = os.Remove(dir)
	}
	return os.Remove(backup) != nil, nil
}
