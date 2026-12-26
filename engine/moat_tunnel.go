package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// These are the current multi-front targets published in Tor Browser's
// default configuration. The target is sent as SOCKS username credentials,
// exactly as Tor Browser's DomainFrontRequestBuilder does for Meek.
const moatDomainFrontTargets = "https://1723079976.rsc.cdn77.org|cdn.zk.mk+www.cdn77.com"
const moatMeekTransport = "meek_lite"

var moatTunnelStartupTimeout = 20 * time.Second

type meekProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	proxy  string
	wait   chan error
	closed bool
}

func ptEscape(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, "=", `\=`)
	value = strings.ReplaceAll(value, ";", `\;`)
	return value
}

func parseManagedMeekOutput(lines []string) (string, error) {
	proxy := ""
	versionSeen, done := false, false
	for _, raw := range lines {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "VERSION":
			versionSeen = len(fields) == 2 && fields[1] == "1"
		case "CMETHOD":
			if len(fields) == 4 && fields[1] == moatMeekTransport && fields[2] == "socks5" {
				if _, _, err := net.SplitHostPort(fields[3]); err == nil {
					proxy = fields[3]
				}
			}
		case "CMETHODS":
			done = len(fields) == 2 && fields[1] == "DONE"
		case "VERSION-ERROR", "ENV-ERROR", "CMETHOD-ERROR", "PROXY-ERROR":
			return "", fmt.Errorf("Meek transport startup failed (%s)", fields[0])
		}
	}
	if !versionSeen || !done || proxy == "" {
		return "", errors.New("Lyrebird did not advertise a Meek SOCKS listener")
	}
	return proxy, nil
}

func startMeekProcess() (*meekProcess, error) {
	if strings.TrimSpace(prefs.LyrebirdPath) != "" {
		if err := prepareLyrebird(prefs.LyrebirdPath); err != nil {
			return nil, fmt.Errorf("prepare selected Lyrebird transport: %w", err)
		}
	}
	binary := path("components", "tor", "lyrebird.exe")
	if err := validatePE(binary, false); err != nil {
		return nil, fmt.Errorf("Moat requires the verified Tor Expert Bundle lyrebird.exe: %w", err)
	}
	stateDir := path("components", "tor", "moat-state")
	profileDir := path("components", "tor", "moat-profile")
	for _, dir := range []string{stateDir, profileDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}

	cmd := hidden(exec.Command(binary))
	cmd.Dir = filepath.Dir(binary)
	cmd.Env = append(os.Environ(),
		"TOR_PT_MANAGED_TRANSPORT_VER=1",
		"TOR_PT_STATE_LOCATION="+stateDir,
		"TOR_PT_EXIT_ON_STDIN_CLOSE=1",
		"TOR_PT_CLIENT_TRANSPORTS="+moatMeekTransport,
		"TOR_BROWSER_MEEK_PROFILE="+profileDir,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("start Lyrebird Meek transport: %w", err)
	}
	process := &meekProcess{cmd: cmd, stdin: stdin, wait: make(chan error, 1)}
	go func() { _, _ = io.Copy(io.Discard, stderr) }()
	go func() { process.wait <- cmd.Wait() }()

	type scanResult struct {
		lines []string
		err   error
	}
	result := make(chan scanResult, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 1024), 16*1024)
		var lines []string
		signaled := false
		for scanner.Scan() {
			if !signaled {
				lines = append(lines, scanner.Text())
				if len(lines) > 64 {
					result <- scanResult{lines: lines, err: errors.New("too many pluggable-transport startup lines")}
					return
				}
				if strings.TrimSpace(scanner.Text()) == "CMETHODS DONE" {
					result <- scanResult{lines: append([]string(nil), lines...)}
					signaled = true
				}
			}
			// Keep draining stdout after the managed-transport handshake. PTs may
			// emit protocol log lines later; leaving the pipe unread can deadlock.
		}
		if !signaled {
			result <- scanResult{lines: lines, err: scanner.Err()}
		}
	}()

	timer := time.NewTimer(moatTunnelStartupTimeout)
	defer timer.Stop()
	select {
	case scanned := <-result:
		if scanned.err != nil {
			_ = process.Close()
			return nil, fmt.Errorf("read Lyrebird startup: %w", scanned.err)
		}
		process.proxy, err = parseManagedMeekOutput(scanned.lines)
		if err != nil {
			_ = process.Close()
			return nil, err
		}
	case waitErr := <-process.wait:
		process.closed = true
		return nil, fmt.Errorf("Lyrebird exited before Moat was ready: %v", waitErr)
	case <-timer.C:
		_ = process.Close()
		return nil, errors.New("timed out while starting the Moat Meek transport")
	}
	return process, nil
}

func (p *meekProcess) Close() error {
	if p == nil || p.closed {
		return nil
	}
	p.closed = true
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	select {
	case err := <-p.wait:
		if err != nil {
			return nil // shutdown commonly ends with a signal/pipe-close status
		}
	case <-time.After(1500 * time.Millisecond):
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		<-p.wait
	}
	return nil
}

func newMeekHTTPClient(process *meekProcess) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialMeekSOCKS(ctx, dialer, process.proxy, address,
				"targets="+ptEscape(moatDomainFrontTargets), "\x00")
		},
		TLSHandshakeTimeout:   12 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          4,
		IdleConnTimeout:       10 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("Moat redirect refused")
		},
	}
}

func dialMeekSOCKS(ctx context.Context, dialer *net.Dialer, proxyAddr, destination, username, password string) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("connect to local Meek proxy: %w", err)
	}
	fail := func(e error) (net.Conn, error) { _ = conn.Close(); return nil, e }
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	// The SOCKS5 username/password method carries Meek's domain-front targets.
	if _, err = conn.Write([]byte{5, 1, 2}); err != nil {
		return fail(err)
	}
	var method [2]byte
	if _, err = io.ReadFull(conn, method[:]); err != nil {
		return fail(err)
	}
	if method[0] != 5 || method[1] != 2 {
		return fail(errors.New("Meek proxy did not accept SOCKS username/password authentication"))
	}
	if len(username) == 0 || len(username) > 255 || len(password) > 255 {
		return fail(errors.New("invalid Meek SOCKS credentials"))
	}
	auth := []byte{1, byte(len(username))}
	auth = append(auth, username...)
	auth = append(auth, byte(len(password)))
	auth = append(auth, password...)
	if _, err = conn.Write(auth); err != nil {
		return fail(err)
	}
	var authReply [2]byte
	if _, err = io.ReadFull(conn, authReply[:]); err != nil {
		return fail(err)
	}
	if authReply[0] != 1 || authReply[1] != 0 {
		return fail(errors.New("Meek SOCKS authentication was rejected"))
	}

	host, portText, err := net.SplitHostPort(destination)
	if err != nil {
		return fail(fmt.Errorf("invalid Moat destination: %w", err))
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fail(errors.New("invalid Moat destination port"))
	}
	request := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			request = append(request, 1)
			request = append(request, v4...)
		} else {
			request = append(request, 4)
			request = append(request, ip.To16()...)
		}
	} else {
		if len(host) == 0 || len(host) > 255 {
			return fail(errors.New("invalid Moat destination hostname"))
		}
		request = append(request, 3, byte(len(host)))
		request = append(request, host...)
	}
	var portBytes [2]byte
	binary.BigEndian.PutUint16(portBytes[:], uint16(port))
	request = append(request, portBytes[:]...)
	if _, err = conn.Write(request); err != nil {
		return fail(err)
	}
	var header [4]byte
	if _, err = io.ReadFull(conn, header[:]); err != nil {
		return fail(err)
	}
	if header[0] != 5 || header[1] != 0 {
		return fail(fmt.Errorf("Meek SOCKS connect failed (reply %d)", header[1]))
	}
	var addressLength int
	switch header[3] {
	case 1:
		addressLength = 4
	case 4:
		addressLength = 16
	case 3:
		var length [1]byte
		if _, err = io.ReadFull(conn, length[:]); err != nil {
			return fail(err)
		}
		addressLength = int(length[0])
	default:
		return fail(errors.New("invalid Meek SOCKS bind address"))
	}
	if _, err = io.CopyN(io.Discard, conn, int64(addressLength+2)); err != nil {
		return fail(err)
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func moatHTTPClient() (*http.Client, func(), error) {
	process, err := startMeekProcess()
	if err != nil {
		return nil, nil, err
	}
	client := newMeekHTTPClient(process)
	cleanup := func() {
		if transport, ok := client.Transport.(*http.Transport); ok {
			transport.CloseIdleConnections()
		}
		_ = process.Close()
	}
	return client, cleanup, nil
}
