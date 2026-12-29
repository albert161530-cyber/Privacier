package main

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"
)

// Never canonicalize away an untrusted component. The caller supplies a slash
// path, with no leading slash, after exactly one URL decode (for HTTP only).
var shortAlias = regexp.MustCompile("(?i)~[0-9]+(\\.|$)")

// Windows may accept a device alias with an extension as a local path.
// Check every component independently of the machine's DOS device namespace.
var reservedDevice = regexp.MustCompile("(?i)^(CON|PRN|NUL|AUX|CONIN\\$|CONOUT\\$|(COM|LPT)[0-9¹²³])$")

func relativeName(raw string, public bool) (string, error) {
	if raw == "." || !fs.ValidPath(raw) || len(raw) > 4096 ||
		strings.ContainsAny(raw, "\\:<>\"|?*") || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", os.ErrPermission
	}
	for _, part := range strings.Split(raw, "/") {
		stem, _, _ := strings.Cut(part, ".")
		if reservedDevice.MatchString(strings.TrimSpace(stem)) ||
			strings.TrimRight(part, ". ") != part || shortAlias.MatchString(part) ||
			(public && strings.HasPrefix(part, ".")) {
			return "", os.ErrPermission
		}
	}
	local, err := filepath.Localize(raw)
	if err != nil || !filepath.IsLocal(local) {
		return "", os.ErrPermission
	}
	return local, nil
}

func forbiddenEntry(info os.FileInfo, public bool) bool {
	attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
	const private = syscall.FILE_ATTRIBUTE_HIDDEN | syscall.FILE_ATTRIBUTE_SYSTEM
	return !ok || info.Mode()&os.ModeSymlink != 0 ||
		attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(public && attr.FileAttributes&private != 0)
}

// Pin the root itself. Do not let a root directory link select a different tree.
func checkedRoot(dir string) (*os.Root, error) {
	st, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() || forbiddenEntry(st, false) {
		return nil, os.ErrPermission
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	now, err := root.Stat(".")
	if err != nil || !os.SameFile(st, now) {
		root.Close()
		return nil, os.ErrPermission
	}
	return root, nil
}

// Always read from the handle checked here. os.Root confines the actual open
// even if another process swaps a directory after Lstat.
func readConfined(root *os.Root, rel string, public bool) (*os.File, error) {
	var st os.FileInfo
	var err error
	current := ""
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		current = filepath.Join(current, part)
		st, err = root.Lstat(current)
		if err != nil {
			return nil, err
		}
		if forbiddenEntry(st, public) {
			return nil, os.ErrPermission
		}
	}
	if public && st.IsDir() {
		return readIndex(root, rel)
	}
	return openRegular(root, rel, st, public)
}

func readIndex(root *os.Root, dir string) (*os.File, error) {
	rel := filepath.Join(dir, "index.html")
	st, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	return openRegular(root, rel, st, true)
}

func openRegular(root *os.Root, rel string, st os.FileInfo, public bool) (*os.File, error) {
	if !st.Mode().IsRegular() || forbiddenEntry(st, public) {
		return nil, os.ErrPermission
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	var data syscall.ByHandleFileInformation
	if err != nil || !fi.Mode().IsRegular() || forbiddenEntry(fi, public) || !os.SameFile(st, fi) ||
		syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &data) != nil || data.NumberOfLinks != 1 {
		f.Close()
		return nil, os.ErrPermission
	}
	return f, nil
}

// Updates are unpacked into a new private staging directory. Never truncate a
// pre-existing file, including a link or a name alias, even on a failed retry.
func createConfined(root *os.Root, rel string, src io.Reader, size int64) error {
	if parent := filepath.Dir(rel); parent != "." {
		if err := root.MkdirAll(parent, 0700); err != nil {
			return err
		}
	}
	out, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(src, size+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if n != size {
		return os.ErrInvalid
	}
	return closeErr
}
