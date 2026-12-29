package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testRoot(t *testing.T) {
	t.Helper()
	previous := home
	home = t.TempDir()
	t.Cleanup(func() { home = previous })
}

func TestControlProgress(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(4 * time.Second))
	server.SetDeadline(time.Now().Add(4 * time.Second))
	cookie := bytes.Repeat([]byte{9}, 32)
	go func() {
		defer server.Close()
		input := bufio.NewReader(server)
		line, err := input.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "AUTHCHALLENGE SAFECOOKIE ") {
			return
		}
		nonce, err := hex.DecodeString(strings.TrimSpace(strings.TrimPrefix(line, "AUTHCHALLENGE SAFECOOKIE ")))
		if err != nil || len(nonce) != 32 {
			return
		}
		challenge := bytes.Repeat([]byte{7}, 32)
		proof := cookieProof("server-to-controller", cookie, nonce, challenge)
		fmt.Fprintf(server, "250 AUTHCHALLENGE SERVERHASH=%x SERVERNONCE=%x\r\n", proof, challenge)
		line, err = input.ReadString('\n')
		if err != nil || line != fmt.Sprintf("AUTHENTICATE %x\r\n", cookieProof("controller-to-server", cookie, nonce, challenge)) {
			return
		}
		fmt.Fprint(server, "250 OK\r\n")
		line, err = input.ReadString('\n')
		if err != nil || line != "GETINFO status/bootstrap-phase\r\n" {
			return
		}
		fmt.Fprint(server, "250-status/bootstrap-phase=NOTICE BOOTSTRAP PROGRESS=83 TAG=handshake\r\n250 OK\r\n")
	}()
	value, err := progress(client, cookie)
	if err != nil || value != 83 {
		t.Fatal(value, err)
	}
}
func TestRejectControlErrors(t *testing.T) {
	for _, s := range []string{"515 denied\r\n", "250-broken\r\n", "250+bad\r\n", "250 OK\n"} {
		if _, err := reply(bufio.NewReader(strings.NewReader(s))); err == nil {
			t.Fatal(s)
		}
	}
	if _, err := progress(&bytes.Buffer{}, make([]byte, 31)); err == nil {
		t.Fatal("short cookie")
	}
}
func TestStableWintunGUID(t *testing.T) {
	testRoot(t)
	a, err := tunnelID()
	if err != nil || !guidFormat.MatchString(a) {
		t.Fatal(a, err)
	}
	b, err := tunnelID()
	if err != nil || b != a {
		t.Fatal("GUID changed")
	}
}
func TestReleasePause(t *testing.T) {
	testRoot(t)
	if pausedVersion() != "" {
		t.Fatal("unexpected pause")
	}
	if err := atomic(path("failed-tor.json"), FailedBundle{"16.0.5", time.Now()}); err != nil {
		t.Fatal(err)
	}
	if pausedVersion() != "16.0.5" {
		t.Fatal("pause not persistent")
	}
	if err := os.Remove(path("failed-tor.json")); err != nil || pausedVersion() != "" {
		t.Fatal("retry failed")
	}
}
func TestSelectionDuringRecovery(t *testing.T) {
	testRoot(t)
	if !activationAllowed(false, true) || activationAllowed(true, true) || activationAllowed(false, false) {
		t.Fatal("selection policy")
	}
	if err := atomic(path("snapshot.json"), Snapshot{}); err != nil {
		t.Fatal(err)
	}
	if activationAllowed(false, true) {
		t.Fatal("updated during pending recovery")
	}
}
func TestPinnedFallback(t *testing.T) {
	info := releaseInfo{Tag: "v2.7.0", Assets: []releaseAsset{
		{Name: "tun2socks-windows-amd64.zip", URL: "https://example.org/bad.zip"},
		{Name: "renamed_windows_x86_64.zip", URL: tunRelease + "renamed_windows_x86_64.zip"},
	}}
	raw, _ := json.Marshal(info)
	found, e := tunCandidates(string(raw))
	if e != nil || len(found) != 1 || found[0].Name != info.Assets[1].Name {
		t.Fatal(found, e)
	}
	if _, e := tunCandidates(strings.ReplaceAll(string(raw), "2.7.0", "9.0.0")); e == nil {
		t.Fatal("changed pin")
	}
}
func TestAppAsset(t *testing.T) {
	tag := "v99.0.7"
	address := "https://github.com/" + repo + "/releases/download/" + tag + "/" + assetName
	info := releaseInfo{Tag: tag, Assets: []releaseAsset{{Name: assetName, Digest: "sha256:" + strings.Repeat("a", 64), URL: address}}}
	raw, _ := json.Marshal(info)
	r, url, err := fromGitHub(string(raw))
	if err != nil || url != address || r.Version != "99.0.7" {
		t.Fatal(r, url, err)
	}
	for _, bad := range []string{strings.ReplaceAll(string(raw), repo, "other/project"), strings.ReplaceAll(string(raw), "sha256:", "wrong:")} {
		if _, _, err = fromGitHub(bad); err == nil {
			t.Fatal("accepted invalid asset")
		}
	}
}
func makeZip(t *testing.T, names ...string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "update.zip")
	f, e := os.Create(name)
	if e != nil {
		t.Fatal(e)
	}
	writer := zip.NewWriter(f)
	for _, n := range names {
		out, e := writer.Create(n)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = out.Write([]byte("example")); e != nil {
			t.Fatal(e)
		}
	}
	if e = writer.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	return name
}
func TestAppExtraction(t *testing.T) {
	z := makeZip(t, "version.txt", "locales/en.json")
	dir := t.TempDir()
	if err := unpackApp(z, dir); err != nil {
		t.Fatal(err)
	}
	if err := verifyExtracted(z, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "version.txt"), []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyExtracted(z, dir); err == nil {
		t.Fatal("missed a modified file")
	}
	for _, n := range []string{"../unsafe", "C:/unsafe", "file:stream", "..\\unsafe"} {
		if err := unpackApp(makeZip(t, n), t.TempDir()); err == nil {
			t.Fatal(n)
		}
	}
	if err := unpackApp(makeZip(t, "first.exe", "FIRST.exe"), t.TempDir()); err == nil {
		t.Fatal("duplicate name")
	}
}
func TestBinaryPin(t *testing.T) {
	z := makeZip(t, "bin/tool.exe")
	dir := t.TempDir()
	if err := unzipBinary(z, filepath.Join(dir, "tool.exe"), tunExeHash); err == nil {
		t.Fatal("wrong binary accepted")
	}
	if err := validatePE(z, false); err == nil {
		t.Fatal("ZIP cannot be a Windows executable")
	}
}
func TestComponentRecord(t *testing.T) {
	testRoot(t)
	if err := recordComponents(baseBundle); err == nil {
		t.Fatal("marked missing files as healthy")
	}
	if _, err := os.Stat(path("known-good.json")); !os.IsNotExist(err) {
		t.Fatal("premature commit")
	}
}

func TestLocalDNSBothTransports(t *testing.T) {
	upstream, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	upstream.SetDeadline(time.Now().Add(6 * time.Second))
	go func() {
		for i := 0; i < 3; i++ {
			data := make([]byte, 512)
			n, peer, e := upstream.ReadFrom(data)
			if e != nil {
				return
			}
			data[2], data[3] = 128, 128
			data[7] = 1
			record := []byte{192, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 192, 0, 2, 7}
			upstream.WriteTo(append(data[:n], record...), peer)
		}
	}()
	proxy, err := listenDNS("127.0.0.1:0", upstream.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.close()
	udpAddress := proxy.udp.LocalAddr().String()
	tcpAddress := proxy.tcp.Addr().String()
	query := wireDNSRequest("example.com", 1)
	if response, err := exchange(udpAddress, query); err != nil || len(response) != len(query)+16 ||
		response[7] != 1 || !bytes.Equal(response[len(response)-4:], []byte{192, 0, 2, 7}) {
		t.Fatalf("UDP %s did not answer from upstream: %x, %v", udpAddress, response, err)
	}
	conn, err := net.DialTimeout("tcp4", tcpAddress, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	for id := byte(1); id <= 2; id++ {
		packet := append([]byte{0, byte(len(query))}, query...)
		packet[2] = id
		if _, err = conn.Write(packet); err != nil {
			t.Fatal(err)
		}
		packet = make([]byte, 2+len(query)+16)
		if _, err = io.ReadFull(conn, packet); err != nil {
			t.Fatal(err)
		}
		if packet[2] != id || packet[4] != 128 || int(packet[1]) != len(packet)-2 ||
			!bytes.Equal(packet[len(packet)-4:], []byte{192, 0, 2, 7}) {
			t.Fatal("wrong DNS reply")
		}
	}
}
