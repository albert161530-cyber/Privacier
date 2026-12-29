package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// curl rejects .onion before calling Windows' resolver. socks5h passes the
// original hostname to the existing Tor SOCKS endpoint, including redirects.
const curlDefaults = "proxy = \"socks5h://127.0.0.1:9050\"\r\nnoproxy = \"localhost,127.0.0.1,::1\"\r\n"

var curlMarker = regexp.MustCompile("^Privacier-DNS-[0-9a-f]{32}$")

func curlContents(marker string) []byte {
	return []byte("# " + marker + "\r\n" + curlDefaults)
}

// Refuse to shadow an existing curl config, even one with lower priority.
// No directory inferred from an environment variable is a write target.
func curlProfileAvailable(profile string) bool {
	for _, key := range []string{"HOME", "CURL_HOME", "XDG_CONFIG_HOME", "APPDATA", "USERPROFILE"} {
		dir := os.Getenv(key)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) || strings.HasPrefix(dir, "\\\\") {
			return false
		}
		if key == "USERPROFILE" && !strings.EqualFold(filepath.Clean(dir), filepath.Clean(profile)) {
			return false
		}
		if !curlDirectoryEmpty(dir) {
			return false
		}
	}
	return curlDirectoryEmpty(profile) && curlDirectoryEmpty(filepath.Dir(system("curl.exe")))
}

func curlDirectoryEmpty(dir string) bool {
	for _, name := range []string{".curlrc", "_curlrc", "curlrc"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

func createCurlFile(root *os.Root, marker string) error {
	if !curlMarker.MatchString(marker) {
		return os.ErrInvalid
	}
	for _, name := range []string{"_curlrc", ".curlrc"} {
		if _, err := root.Lstat(name); !os.IsNotExist(err) {
			return os.ErrExist
		}
	}
	f, err := root.OpenFile(".curlrc", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(curlContents(marker))
	return errors.Join(err, f.Close())
}

// Never unlink by name after a check. Pin the actual file and set deletion
// disposition on that same handle only if every byte is still ours.
func removeCurlFile(profile, marker string) error {
	if !curlMarker.MatchString(marker) {
		return os.ErrInvalid
	}
	name, err := syscall.UTF16PtrFromString(filepath.Join(profile, ".curlrc"))
	if err != nil {
		return err
	}
	const deleteAccess = 0x10000
	const openReparsePoint = 0x00200000
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|deleteAccess, syscall.FILE_SHARE_READ,
		nil, syscall.OPEN_EXISTING, openReparsePoint, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer syscall.CloseHandle(h)
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	want := curlContents(marker)
	if info.FileAttributes&(syscall.FILE_ATTRIBUTE_DIRECTORY|syscall.FILE_ATTRIBUTE_REPARSE_POINT) != 0 ||
		info.NumberOfLinks != 1 || info.FileSizeHigh != 0 || int(info.FileSizeLow) != len(want) {
		return nil
	}
	data := make([]byte, len(want))
	var n uint32
	if err := syscall.ReadFile(h, data, &n, nil); err != nil {
		return err
	}
	if int(n) != len(want) || !bytes.Equal(data, want) {
		return nil
	}
	const fileDispositionInfo = 4
	remove := uint32(1)
	result, _, callErr := syscall.NewLazyDLL("kernel32.dll").NewProc("SetFileInformationByHandle").Call(
		uintptr(h), fileDispositionInfo, uintptr(unsafe.Pointer(&remove)), unsafe.Sizeof(remove))
	if result == 0 {
		return callErr
	}
	return nil
}

// The helper runs with the linked non-elevated token. An EOF also means the
// controller died. The snapshot permits a second attempt after a power loss.
func curlWorker(marker string, recoverOnly bool) error {
	if err := requireStandardUser(); err != nil {
		return err
	}
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return err
	}
	defer token.Close()
	dir, err := token.GetUserProfileDirectory()
	if err != nil || !filepath.IsAbs(dir) || strings.HasPrefix(dir, "\\\\") || !curlMarker.MatchString(marker) {
		return os.ErrInvalid
	}
	root, err := checkedRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if !recoverOnly {
		if !curlProfileAvailable(dir) {
			return os.ErrExist
		}
		if err := createCurlFile(root, marker); err != nil {
			return err
		}
		if _, err = io.WriteString(os.Stdout, "+"); err == nil {
			_, _ = io.Copy(io.Discard, os.Stdin)
		}
	}
	for attempt := 0; attempt < 20; attempt++ {
		if err = removeCurlFile(dir, marker); err == nil {
			return nil
		}
		time.Sleep(100*time.Millisecond)
	}
	return err
}

type curlLease struct {
	input io.WriteCloser
	cmd *exec.Cmd
}

func (lease *curlLease) close() error {
	lease.input.Close()
	expire := time.AfterFunc(7*time.Second, func(){ _ = lease.cmd.Process.Kill() })
	defer expire.Stop()
	return lease.cmd.Wait()
}

func beginCurl(marker string, recovery bool) (*curlLease, error) {
	exe, err := os.Executable()
	if err != nil || !curlMarker.MatchString(marker) {
		return nil, os.ErrInvalid
	}
	mode := "--curl-session"
	if recovery {
		mode = "--curl-cleanup"
	}
	cmd := exec.Command(exe, mode, marker)
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err = startWorker(cmd); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	lease := &curlLease{input, cmd}
	if recovery {
		return nil, lease.close()
	}
	timer := time.AfterFunc(8*time.Second, func(){ _ = output.Close() })
	var ready [1]byte
	_, err = io.ReadFull(output, ready[:])
	timer.Stop()
	if err != nil || ready[0] != '+' {
		_ = lease.close()
		return nil, fmt.Errorf("curl.exe session configuration unavailable")
	}
	return lease, nil
}

func (s *Session) stopCurl() error {
	if s.curl == nil {
		return nil
	}
	lease := s.curl
	s.curl = nil
	return lease.close()
}
