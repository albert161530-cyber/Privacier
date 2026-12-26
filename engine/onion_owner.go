package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// Tor removes an attached service as soon as its creating control connection
// closes. Keep one authenticated connection per service, including during
// automatic guard checks. Closing it also handles an abrupt engine exit.
type onionOwner struct {
	conn net.Conn
	host string
	lost chan struct{}
}

func (o *onionOwner) close() {
	if o != nil {
		_ = o.conn.Close()
	}
}

func registerOnion(port int, private bool) (*onionOwner, string, error) {
	cookie, err := os.ReadFile(path("tor-data", "control_auth_cookie"))
	if err != nil {
		return nil, "", errors.New("Tor control cookie unavailable")
	}
	conn, err := net.DialTimeout("tcp4", controlAddress, 2*time.Second)
	if err != nil {
		return nil, "", err
	}
	return claimOnion(conn, cookie, port, private)
}

func claimOnion(conn net.Conn, cookie []byte, port int, private bool) (*onionOwner, string, error) {
	keep := false
	defer func() {
		if !keep {
			_ = conn.Close()
		}
	}()
	if port < 1024 || port > 65535 {
		return nil, "", errors.New("invalid local port")
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, "", err
	}
	reader, err := authenticateController(conn, cookie)
	if err != nil {
		return nil, "", err
	}
	flags, auth, secret := "DiscardPK", "", ""
	if private {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return nil, "", err
		}
		encoding := base32.StdEncoding.WithPadding(base32.NoPadding)
		flags += ",V3Auth"
		auth = " ClientAuthV3=" + encoding.EncodeToString(key.PublicKey().Bytes())
		secret = encoding.EncodeToString(key.Bytes())
	}
	if _, err = fmt.Fprintf(conn, "ADD_ONION NEW:ED25519-V3 Flags=%s Port=80,127.0.0.1:%d%s\r\n", flags, port, auth); err != nil {
		return nil, "", err
	}
	result, err := reply(reader)
	if err != nil {
		return nil, "", err
	}
	id := serviceIDFromReply(result)
	if id == "" {
		return nil, "", errors.New("missing v3 service ID")
	}
	if err = conn.SetDeadline(time.Time{}); err != nil {
		return nil, "", err
	}
	o := &onionOwner{conn: conn, host: id + ".onion", lost: make(chan struct{})}
	keep = true
	go func() {
		// No event subscriptions or further commands on this connection.
		_, _ = io.Copy(io.Discard, reader)
		o.close()
		close(o.lost)
	}()
	return o, secret, nil
}
