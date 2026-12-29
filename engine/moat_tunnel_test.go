package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseManagedMeekOutput(t *testing.T) {
	lines := []string{
		"VERSION 1",
		"CMETHOD meek_lite socks5 127.0.0.1:43821",
		"CMETHODS DONE",
	}
	got, err := parseManagedMeekOutput(lines)
	if err != nil || got != "127.0.0.1:43821" {
		t.Fatalf("unexpected managed transport parse: %q, %v", got, err)
	}
	for _, bad := range [][]string{
		{"VERSION 2", "CMETHOD meek_lite socks5 127.0.0.1:43821", "CMETHODS DONE"},
		{"VERSION 1", "CMETHOD meek_lite socks4a 127.0.0.1:43821", "CMETHODS DONE"},
		{"VERSION 1", "CMETHOD meek_lite socks5 not-an-address", "CMETHODS DONE"},
		{"VERSION 1", "CMETHODS DONE"},
		{"VERSION 1", "CMETHOD-ERROR meek_lite failed"},
	} {
		if _, err := parseManagedMeekOutput(bad); err == nil {
			t.Fatalf("accepted invalid managed transport output: %#v", bad)
		}
	}
}

func TestPTArgumentEscaping(t *testing.T) {
	got := ptEscape(`https://cdn.example/a\\b=x;y`)
	want := `https://cdn.example/a\\\\b\=x\;y`
	if got != want {
		t.Fatalf("PT argument escaping mismatch: got %q want %q", got, want)
	}
}

func TestDialMeekSOCKS5CarriesDomainFrontCredentials(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverErr := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverErr <- acceptErr
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		var greeting [3]byte
		if _, e := io.ReadFull(conn, greeting[:]); e != nil {
			serverErr <- e
			return
		}
		if !reflect.DeepEqual(greeting[:], []byte{5, 1, 2}) {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		if _, e := conn.Write([]byte{5, 2}); e != nil {
			serverErr <- e
			return
		}

		var authHeader [2]byte
		if _, e := io.ReadFull(conn, authHeader[:]); e != nil {
			serverErr <- e
			return
		}
		user := make([]byte, int(authHeader[1]))
		if _, e := io.ReadFull(conn, user); e != nil {
			serverErr <- e
			return
		}
		var passLen [1]byte
		if _, e := io.ReadFull(conn, passLen[:]); e != nil {
			serverErr <- e
			return
		}
		pass := make([]byte, int(passLen[0]))
		if _, e := io.ReadFull(conn, pass); e != nil {
			serverErr <- e
			return
		}
		if string(user) != `targets=https://front.example|cdn.example+www.example` || string(pass) != "\x00" {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		if _, e := conn.Write([]byte{1, 0}); e != nil {
			serverErr <- e
			return
		}

		var request [5]byte
		if _, e := io.ReadFull(conn, request[:]); e != nil {
			serverErr <- e
			return
		}
		if !reflect.DeepEqual(request[:4], []byte{5, 1, 0, 3}) {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		host := make([]byte, int(request[4]))
		if _, e := io.ReadFull(conn, host); e != nil {
			serverErr <- e
			return
		}
		var port [2]byte
		if _, e := io.ReadFull(conn, port[:]); e != nil {
			serverErr <- e
			return
		}
		if string(host) != "bridges.torproject.org" || port != [2]byte{1, 187} {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		if _, e := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 1}); e != nil {
			serverErr <- e
			return
		}
		serverErr <- nil
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := dialMeekSOCKS(ctx, &net.Dialer{Timeout: time.Second}, listener.Addr().String(), "bridges.torproject.org:443", `targets=https://front.example|cdn.example+www.example`, "\x00")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if err = <-serverErr; err != nil {
		t.Fatal(err)
	}
}

func TestMoatTunnelDoesNotResolveOrConnectDirectly(t *testing.T) {
	client := newMeekHTTPClient(&meekProcess{proxy: "127.0.0.1:1"})
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.DialContext == nil || transport.Proxy != nil {
		t.Fatal("Moat client must use only its managed local Meek SOCKS proxy")
	}
	if !strings.Contains(moatDomainFrontTargets, "cdn.zk.mk") {
		t.Fatal("expected Tor's published domain-front targets")
	}
}
