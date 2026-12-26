package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var codeDir string

func asset(parts ...string) string { return filepath.Join(append([]string{codeDir}, parts...)...) }

func installRoot(folder string) string {
	parent := filepath.Dir(folder)
	if filepath.Base(parent) == "versions" && semver.MatchString(filepath.Base(folder)) {
		root := filepath.Dir(parent)
		if _, err := os.Stat(filepath.Join(root, "tsc-engine.exe")); err == nil {
			return root
		}
	}
	return folder
}

type appRelease struct {
	Version string
	SHA256  string
}

func fromGitHub(body string) (appRelease, string, error) {
	var release releaseInfo
	if err := json.Unmarshal([]byte(body), &release); err != nil {
		return appRelease{}, "", err
	}
	v := strings.TrimPrefix(release.Tag, "v")
	if !newer(v, version) {
		return appRelease{}, "", nil
	}
	expected := "https://github.com/" + repo + "/releases/download/" + release.Tag + "/" + assetName
	for _, a := range release.Assets {
		if a.Name != assetName || a.URL != expected {
			continue
		}
		sum := strings.TrimPrefix(a.Digest, "sha256:")
		if !digest.MatchString(sum) || a.Digest != "sha256:"+sum {
			return appRelease{}, "", errors.New("missing GitHub SHA-256")
		}
		return appRelease{v, sum}, expected, nil
	}
	return appRelease{}, "", errors.New("compatible update asset not found")
}

func unpackApp(filename, folder string) error {
	z, err := zip.OpenReader(filename)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) > 3000 {
		return errors.New("too many archive entries")
	}
	seen := map[string]bool{}
	remaining := int64(550 << 20)
	for _, entry := range z.File {
		rel := strings.TrimSuffix(strings.ReplaceAll(entry.Name, "\\", "/"), "/")
		clean := filepath.FromSlash(rel)
		key := strings.ToLower(clean)
		if !filepath.IsLocal(clean) || strings.Contains(rel, ":") || strings.Contains(rel, "..") ||
			filepath.Clean(clean) != clean || seen[key] || entry.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe or duplicate update path")
		}
		seen[key] = true
		dest := filepath.Join(folder, clean)
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > uint64(remaining) {
			return errors.New("invalid archive entry")
		}
		remaining -= int64(entry.UncompressedSize64)
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		input, e := entry.Open()
		if e != nil {
			return e
		}
		e = writeFile(dest, input, int64(entry.UncompressedSize64))
		input.Close()
		if e != nil {
			return e
		}
	}
	return nil
}

func checkAppProcess(ctx context.Context, cmd *exec.Cmd) error {
	// Forward failures only for the offline distribution test. Do not put
	// diagnostics from child processes in the updater log.
	if len(os.Args) > 1 && os.Args[1] == "--verify-archive" {
		cmd.Stderr = os.Stderr
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func validateApp(folder, v string) error {
	b, err := os.ReadFile(filepath.Join(folder, "version.txt"))
	if err != nil || strings.TrimSpace(string(b)) != v {
		return errors.New("release version mismatch")
	}
	for _, name := range []string{"tsc-engine.exe"} {
		file := filepath.Join(folder, name)
		if err = validatePE(file, false); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		cmd := hidden(exec.CommandContext(ctx, file, "--self-test"))
		cmd.Dir = folder
		err = checkAppProcess(ctx, cmd)
		cancel()
		if err != nil {
			return fmt.Errorf("%s failed startup test: %w", name, err)
		}
	}
	desktop := filepath.Join(folder, "Privacier.exe")
	if _, e := os.Stat(desktop); os.IsNotExist(e) {
		desktop = filepath.Join(folder, "TorSystemController.exe")
	}
	if err = validatePE(desktop, false); err != nil {
		return fmt.Errorf("desktop executable missing or invalid: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	cmd := hidden(exec.CommandContext(ctx, desktop, "--self-test"))
	cmd.Dir = folder
	err = checkAppProcess(ctx, cmd)
	cancel()
	if err != nil {
		return fmt.Errorf("%s failed startup test: %w", filepath.Base(desktop), err)
	}
	return nil
}

// Run the installer only after the release matches GitHub's exact asset and hash.
// The engine and desktop have separate binary checks. Runtime data stays at home.
func stageRelease(r appRelease, address string) error {
	if !semver.MatchString(r.Version) || !digest.MatchString(r.SHA256) {
		return errors.New("invalid release record")
	}
	if err := os.MkdirAll(path("versions"), 0700); err != nil {
		return err
	}
	archive := path("versions", r.Version+".zip")
	if err := download(address, archive, r.SHA256); err != nil {
		return err
	}
	if hash(archive) != r.SHA256 {
		return errors.New("download verification failed")
	}
	temp, err := os.MkdirTemp(path("versions"), "staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if err = unpackApp(archive, temp); err != nil {
		return err
	}
	if err = validateApp(temp, r.Version); err != nil {
		return err
	}
	target := path("versions", r.Version)
	if _, err = os.Stat(target); err == nil {
		// Never overwrite a release that may still be in use.
		return errors.New("release folder already exists; review the installation log")
	}
	if err = os.Rename(temp, target); err != nil {
		return err
	}
	if err = atomic(path("pending-app.json"), r); err != nil {
		return err
	}
	return nil
}

func checkAppUpdate() {
	body, err := text("https://api.github.com/repos/" + repo + "/releases/latest")
	if notFound(err) {
		log.Print("GitHub update check skipped (404): no public stable release available for " + repo)
		return
	}
	if err != nil {
		log.Print("GitHub update check: ", err)
		return
	}
	r, address, err := fromGitHub(body)
	if err != nil {
		log.Print(err)
		return
	}
	if address == "" {
		return
	}
	var pending appRelease
	if read(path("pending-app.json"), &pending) == nil && pending == r {
		return
	}
	if err = stageRelease(r, address); err != nil {
		log.Print("Application update rejected: ", err)
		updateNotice("update_failed", err.Error())
		return
	}
	log.Print("Application update ready: ", r.Version)
	updateNotice("restart", r.Version)
}

func currentRelease() appRelease {
	var r appRelease
	if read(path("current-app.json"), &r) != nil || !semver.MatchString(r.Version) || !digest.MatchString(r.SHA256) {
		return appRelease{}
	}
	return r
}

func activationAllowed(repair, enabled bool) bool {
	_, err := os.Stat(path("snapshot.json"))
	_, legacy := os.Stat(path("pending-python.json"))
	return !repair && enabled && os.IsNotExist(err) && os.IsNotExist(legacy)
}

func selectApp(repair bool) {
	release, err := lock()
	if err != nil {
		log.Print("Selection skipped: ", err)
		return
	}
	defer release()
	current := currentRelease()
	var pending appRelease
	if activationAllowed(repair, prefs.AppUpdates) && read(path("pending-app.json"), &pending) == nil {
		baseline := version
		if current.Version != "" {
			baseline = current.Version
		}
		if newer(pending.Version, baseline) && digest.MatchString(pending.SHA256) {
			dir := path("versions", pending.Version)
			archive := path("versions", pending.Version+".zip")
			if hash(archive) != pending.SHA256 {
				err = errors.New("staged release digest mismatch")
			} else {
				err = verifyExtracted(archive, dir)
				if err == nil {
					err = validateApp(dir, pending.Version)
				}
			}
			if err == nil {
				err = atomic(path("current-app.json"), pending)
			}
			if err == nil {
				current = pending
				_ = os.Remove(path("pending-app.json"))
				log.Print("Activated app ", pending.Version)
			} else {
				log.Print("Kept current app: ", err)
			}
		}
	}
	if current.Version != "" {
		desktop := path("versions", current.Version, "Privacier.exe")
		if _, err := os.Stat(desktop); os.IsNotExist(err) {
			desktop = path("versions", current.Version, "TorSystemController.exe")
		}
		if _, err := os.Stat(desktop); err == nil {
			fmt.Println(current.Version)
		}
	}
}

// Validate every installed file and reject extra DLLs before switching versions.
func verifyExtracted(archive, dir string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	expected := map[string]bool{}
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		rel := filepath.FromSlash(strings.ReplaceAll(entry.Name, "\\", "/"))
		if !filepath.IsLocal(rel) {
			return errors.New("invalid staged path")
		}
		filename := filepath.Join(dir, rel)
		expected[filename] = true
		f, e := entry.Open()
		if e != nil {
			return e
		}
		h := sha256.New()
		_, e = io.Copy(h, f)
		f.Close()
		if e != nil || hash(filename) != fmt.Sprintf("%x", h.Sum(nil)) {
			return fmt.Errorf("staged files changed: %s", rel)
		}
	}
	return filepath.Walk(dir, func(name string, info os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if !info.IsDir() && (!info.Mode().IsRegular() || !expected[name]) {
			return fmt.Errorf("unexpected staged file: %s",name)
		}
		return nil
	})
}

func dispatchBrowser(name string) bool {
	r := currentRelease()
	if codeDir != home || r.Version == "" {
		return false
	}
	file := path("versions", r.Version, "tsc-engine.exe")
	if err := hidden(exec.Command(file, "browser", name)).Start(); err != nil {
		showError(err)
	}
	return true
}

// Build smoke test for the actual distributable. This is invoked only by Build.cmd.
func verifyPackage(archive string) error {
	temp, err := os.MkdirTemp("", "TSC package test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	temp,err=filepath.EvalSymlinks(temp)
	if err!=nil {return fmt.Errorf("temporary folder: %w",err)}
	if err = unpackApp(archive, temp); err != nil {
		return fmt.Errorf("extract: %w", err)
	}
	if err = verifyExtracted(archive, temp); err != nil {
		return fmt.Errorf("check extracted files: %w", err)
	}
	return validateApp(temp, version)
}
