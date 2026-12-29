package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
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

// Use exactly the same path policy before extraction and before activation.
// Finish checking the complete index before creating any file.
func appEntries(files []*zip.File) (map[string]*zip.File, error) {
	if len(files) > 3000 {
		return nil, errors.New("too many archive entries")
	}
	seen := map[string]bool{}
	result := map[string]*zip.File{}
	remaining := uint64(550 << 20)
	for _, entry := range files {
		name := strings.TrimSuffix(entry.Name, "/")
		rel, err := relativeName(name, false)
		key := strings.ToLower(rel)
		if err != nil || len(name) > 205 || seen[key] || entry.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("unsafe or duplicate update path")
		}
		seen[key] = true
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > remaining {
			return nil, errors.New("invalid archive entry")
		}
		remaining -= entry.UncompressedSize64
		result[rel] = entry
	}
	return result, nil
}

func unpackApp(filename, folder string) error {
	z, err := zip.OpenReader(filename)
	if err != nil {
		return err
	}
	defer z.Close()
	files, err := appEntries(z.File)
	if err != nil {
		return err
	}
	root, err := checkedRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	for rel, entry := range files {
		input, err := entry.Open()
		if err != nil {
			return err
		}
		err = createConfined(root, rel, input, int64(entry.UncompressedSize64))
		input.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func startupOptions(archive, desktop bool) (time.Duration, []string) {
	// The build runs the complete UI sweep before packing. The archive and
	// updater must start the extracted app and verify its runtime dependencies.
	args := []string{"--self-test"}
	if desktop {
		args = append(args, "--startup-only")
		if archive {
			return 10 * time.Minute, append(args, "--test-progress")
		}
	}
	return 2 * time.Minute, args
}

func checkAppProcess(folder, file string, archive, desktop bool) error {
	limit, args := startupOptions(archive, desktop)
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := hidden(exec.CommandContext(ctx, file, args...))
	cmd.Dir = folder
	if archive {
		// Inherit the file directly. No output copier can delay Wait.
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	}
	return runStartupProcess(ctx, cmd, archive)
}

func runStartupProcess(ctx context.Context, cmd *exec.Cmd, archive bool) error {
	name := filepath.Base(cmd.Path)
	started := time.Now()
	if archive {
		deadline, _ := ctx.Deadline()
		fmt.Fprintf(os.Stderr, "ZIP: testing %s at %s (limit %s)\n", name, started.UTC().Format(time.RFC3339), deadline.Sub(started).Round(time.Second))
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s failed to start after %s: %w", name, time.Since(started).Round(time.Millisecond), err)
	}
	pid := cmd.Process.Pid
	if archive {
		fmt.Fprintf(os.Stderr, "ZIP: started %s PID %d in %s, waiting for exit\n", name, pid, time.Since(started).Round(time.Millisecond))
	}
	// A log line cannot signal success. Require a real, successful OS exit.
	err := cmd.Wait()
	elapsed := time.Since(started).Round(time.Millisecond)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("%s failed startup test: %w after %s (PID %d, %v)", name, ctx.Err(), elapsed, pid, err)
		}
		return fmt.Errorf("%s failed startup test: %w (PID %d, %s)", name, err, pid, elapsed)
	}
	if archive {
		fmt.Fprintf(os.Stderr, "ZIP: %s passed in %s (PID %d, exit code 0)\n", name, elapsed, pid)
	}
	return nil
}

func validateApp(folder, v string) error {
	b, err := os.ReadFile(filepath.Join(folder, "version.txt"))
	if err != nil || strings.TrimSpace(string(b)) != v {
		return errors.New("release version mismatch")
	}
	archive := len(os.Args) > 1 && os.Args[1] == "--verify-archive"
	engine := filepath.Join(folder, "tsc-engine.exe")
	if err = validatePE(engine, false); err != nil {
		return err
	}
	if err = checkAppProcess(folder, engine, archive, false); err != nil {
		return err
	}
	desktop := filepath.Join(folder, "Privacier.exe")
	if _, e := os.Stat(desktop); os.IsNotExist(e) {
		desktop = filepath.Join(folder, "TorSystemController.exe")
	}
	if err = validatePE(desktop, false); err != nil {
		return fmt.Errorf("desktop executable missing or invalid: %w", err)
	}
	return checkAppProcess(folder, desktop, archive, true)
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
	files, err := appEntries(reader.File)
	if err != nil {
		return err
	}
	root, err := checkedRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for rel, entry := range files {
		f, err := entry.Open()
		if err != nil {
			return err
		}
		expected := sha256.New()
		_, err = io.Copy(expected, f)
		f.Close()
		if err != nil {
			return err
		}
		local, err := readConfined(root, rel, false)
		if err != nil {
			return err
		}
		actual := sha256.New()
		_, err = io.Copy(actual, io.LimitReader(local, int64(entry.UncompressedSize64)+1))
		local.Close()
		if err != nil || !bytes.Equal(expected.Sum(nil), actual.Sum(nil)) {
			return fmt.Errorf("staged files changed: %s", rel)
		}
	}
	return fs.WalkDir(root.FS(), ".", func(name string, de fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		rel := filepath.FromSlash(name)
		info, err := root.Lstat(rel)
		if err != nil || forbiddenEntry(info, false) ||
			(!de.IsDir() && (!info.Mode().IsRegular() || files[rel] == nil)) {
			return fmt.Errorf("unexpected staged file: %s", name)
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
