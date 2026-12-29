package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSiteConnectionLifetime(t *testing.T) {
	for _, private := range []bool{false, true} {
		client, server := net.Pipe()
		cookie := bytes.Repeat([]byte{4}, 32)
		command := make(chan string, 1)
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			defer server.Close()
			_ = server.SetDeadline(time.Now().Add(5 * time.Second))
			r := bufio.NewReader(server)
			line, _ := r.ReadString('\n')
			nonce, _ := hex.DecodeString(strings.TrimSpace(strings.TrimPrefix(line, "AUTHCHALLENGE SAFECOOKIE ")))
			salt := bytes.Repeat([]byte{7}, 32)
			fmt.Fprintf(server, "250 AUTHCHALLENGE SERVERHASH=%x SERVERNONCE=%x\r\n", cookieProof("server-to-controller", cookie, nonce, salt), salt)
			line, _ = r.ReadString('\n')
			if line != fmt.Sprintf("AUTHENTICATE %x\r\n", cookieProof("controller-to-server", cookie, nonce, salt)) {
				return
			}
			fmt.Fprint(server, "250 OK\r\n")
			line, _ = r.ReadString('\n')
			command <- line
			fmt.Fprintf(server, "250-ServiceID=%s\r\n250 OK\r\n", strings.Repeat("a", 56))
			_, _ = r.ReadByte()
		}()
		o, key, err := claimOnion(client, cookie, 48762, private)
		if err != nil {
			t.Fatal(err)
		}
		cmd := <-command
		if strings.Contains(cmd, "Detach") || !strings.Contains(cmd, "Port=80,127.0.0.1:48762") || !strings.Contains(cmd, "DiscardPK") ||
			strings.Contains(cmd, "ClientAuthV3=") != private || strings.Contains(cmd, "V3Auth") != private || (private && (len(key) != 52 || strings.Contains(cmd, key))) || (!private && key != "") {
			t.Fatal("wrong Tor request")
		}
		select {
		case <-ended:
			t.Fatal("service unintentionally released")
		case <-time.After(20 * time.Millisecond):
		}
		o.close()
		select {
		case <-ended:
		case <-time.After(time.Second):
			t.Fatal("service still attached")
		}
	}
}

func TestShareInputs(t *testing.T) {
	dir := t.TempDir()
	good := []shareSpec{{Mode: "receive", Paths: []string{dir}, Limit: 100}, {Mode: "chat"}, {Mode: "website", Paths: []string{dir}}, {Mode: "share", Paths: []string{filepath.Join(dir, "one")}}}
	for _, q := range good {
		if !q.valid() {
			t.Fatal(q.Mode)
		}
	}
	for _, q := range []shareSpec{{Mode: "chat", Paths: []string{dir}}, {Mode: "share"}, {Mode: "receive", Paths: []string{dir}}, {Mode: "website", Paths: []string{"."}}, {Mode: "other"}} {
		if q.valid() {
			t.Fatal(q.Mode)
		}
	}
	s := &Session{}
	if s.startSharing(&good[1]) != "connect" {
		t.Fatal("disconnected")
	}
	s.node = true
	s.tor = &exec.Cmd{}
	s.tun = &exec.Cmd{}
	if s.startSharing(&good[1]) != "connect" {
		t.Fatal("node")
	}
	if s.chatMessage("text") == nil {
		t.Fatal("chat without service")
	}
}

// The owner monitors its own connection. Mirror its reads in this test to
// verify that Tor still lists the service after the registration returns.
type observedConn struct {
	net.Conn
	reads chan string
}

func (c *observedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 {
		c.reads <- string(b[:n])
	}
	return n, err
}

// Optional offline check against a real Tor executable. No relays or exits.
func TestRealTorOffline(t *testing.T) {
	bin := os.Getenv("PRIVACIER_TEST_TOR")
	if bin == "" {
		t.Skip("set PRIVACIER_TEST_TOR to run offline controller test")
	}
	dir := t.TempDir()
	endpoint := filepath.Join(dir, "endpoint")
	cmd := exec.Command(bin, "-f", filepath.Join(dir, "empty"), "--ignore-missing-torrc", "--DataDirectory", dir, "--SocksPort", "0", "--DisableNetwork", "1", "--VirtualAddrNetworkIPv4", onionNetwork, "--ControlPort", "auto", "--CookieAuthentication", "1", "--ControlPortWriteToFile", endpoint)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	var cookie []byte
	var addr string
	for i := 0; i < 150; i++ {
		data, _ := os.ReadFile(endpoint)
		addr = strings.TrimPrefix(strings.TrimSpace(string(data)), "PORT=")
		cookie, _ = os.ReadFile(filepath.Join(dir, "control_auth_cookie"))
		if len(cookie) == 32 && addr != "" {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	dial := func() net.Conn {
		c, err := net.DialTimeout("tcp4", addr, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Run("VirtualAddress",func(t *testing.T){
		conn:=dial()
		defer conn.Close()
		if _,err:=requestOnionMapping(conn,cookie,onionProbeHost);err!=nil {t.Fatal(err)}
	})
	for _, private := range []bool{false, true} {
		c := &observedConn{dial(), make(chan string, 64)}
		o, key, err := claimOnion(c, cookie, 41520, private)
		if err != nil {
			t.Fatal(err)
		}
		if (key != "") != private {
			t.Fatal("client key")
		}
		for len(c.reads) > 0 {
			<-c.reads
		}
		_ = c.SetWriteDeadline(time.Now().Add(time.Second))
		if _, err := fmt.Fprint(c, "GETINFO onions/current\r\n"); err != nil {
			t.Fatal(err)
		}
		got := ""
		deadline := time.After(time.Second)
		for !strings.Contains(got, strings.TrimSuffix(o.host, ".onion")) {
			select {
			case <-o.lost:
				t.Fatal("lost controller")
			case data := <-c.reads:
				got += data
			case <-deadline:
				t.Fatal("service no longer registered")
			}
		}
		o.close()
		select {
		case <-o.lost:
		case <-time.After(time.Second):
			t.Fatal("close timeout")
		}
	}

	if python := os.Getenv("PRIVACIER_TEST_PYTHON"); python != "" {
		t.Run("OnionShareIPC", func(t *testing.T) {
			script, err := filepath.Abs("../onionshare/worker.py")
			if err != nil {
				t.Fatal(err)
			}
			var events, logs bytes.Buffer
			oldWriter, oldEncoder := log.Writer(), enc
			defer func() { enc = oldEncoder; log.SetOutput(oldWriter) }()
			enc = json.NewEncoder(&events)
			log.SetOutput(&logs)
			page := t.TempDir()
			if err := os.WriteFile(filepath.Join(page, "index.html"), []byte("local-only"), 0600); err != nil {
				t.Fatal(err)
			}
			q := shareSpec{Mode: "website", Paths: []string{page}, Limit: 256}
			s := &Session{}
			if status := s.runWorker(exec.Command(python, "-I", "-B", "-u", script), &q, (*exec.Cmd).Start); status != "" {
				t.Fatal(status)
			}
			defer s.stopSharing()
			p := s.sharing
			port := 0
			register := func(boundPort int, private bool) (*onionOwner, string, error) {
				port = boundPort
				return claimOnion(dial(), cookie, port, private)
			}
			deadline := time.After(12 * time.Second)
			for !p.ready {
				select {
				case e, ok := <-s.shareEvents:
					s.shareEvent(e, ok, register)
					if s.sharing == nil {
						t.Fatal("worker ended before ready")
					}
				case <-deadline:
					t.Fatal("worker startup timeout")
				}
			}
			var notice map[string]string
			if json.Unmarshal(events.Bytes(), &notice) != nil || notice["state"] != "share_ready" {
				t.Fatal("invalid UI event")
			}
			data := strings.Split(notice["detail"], "\n")
			if len(data) != 2 || len(data[1]) != 52 || data[0] != "http://"+p.owner.host+"/" || logs.Len() > 0 {
				t.Fatal("bad or logged access details")
			}
			req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/", port), nil)
			req.Host = p.owner.host
			resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || resp.StatusCode != 200 || string(b) != "local-only" {
				t.Fatal("web response")
			}
			s.stopSharing()
			select {
			case <-p.owner.lost:
			case <-time.After(time.Second):
				t.Fatal("service not closed")
			}
			select {
			case <-p.done:
			case <-time.After(5 * time.Second):
				t.Fatal("worker not stopped")
			}
			if !p.cmd.ProcessState.Success() {
				t.Fatal("worker did not shut down cleanly")
			}
		})
	}
}
