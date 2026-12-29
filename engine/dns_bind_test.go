package main

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

// Use fake sockets for deterministic conflicts without reserving any OS ports.
type dnsTestTCP struct {
	net.Listener
	port   int
	closed bool
}

func (s *dnsTestTCP) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.port} }
func (s *dnsTestTCP) Close() error   { s.closed = true; return nil }

type dnsTestUDP struct {
	net.PacketConn
	port   int
	closed bool
}

func (s *dnsTestUDP) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.port}
}
func (s *dnsTestUDP) Close() error { s.closed = true; return nil }

func TestDNSDynamicPortRecovery(t *testing.T) {
	const dynamic = "127.0.0.1:0"
	denied := syscall.Errno(10013) // WSAEACCES
	busy := &dnsTestTCP{port: 50152}
	ready := &dnsTestTCP{port: 50153}
	packet := &dnsTestUDP{port: 55001}
	calls := 0
	tcp := func(network, address string) (net.Listener, error) {
		if network != "tcp4" || address != dynamic {
			t.Fatalf("unexpected TCP bind %s %s", network, address)
		}
		calls++
		switch calls {
		case 1:
			return nil, denied
		case 2:
			return busy, nil
		}
		if !busy.closed {
			t.Fatal("previous TCP listener still open on retry")
		}
		return ready, nil
	}
	udp := func(network, address string) (net.PacketConn, error) {
		if network != "udp4" || address != dynamic {
			t.Fatalf("unexpected UDP bind %s %s", network, address)
		}
		if calls == 2 && !busy.closed {
			return nil, syscall.Errno(10048) // WSAEADDRINUSE
		}
		if calls != 3 || ready.closed {
			t.Fatalf("unexpected UDP bind %s on attempt %d", address, calls)
		}
		return packet, nil
	}
	p, err := bindDNS(dynamic, tcp, udp)
	if err != nil || p == nil || p.udp != packet || p.tcp != ready {
		t.Fatalf("failed to bind independent ports: %v", err)
	}
	p.close()
	if !ready.closed || !packet.closed {
		t.Fatal("proxy did not close both sockets")
	}
}

func TestDNSIndependentLoopbackPorts(t *testing.T) {
	const dynamic = "127.0.0.1:0"
	stream := &dnsTestTCP{port: 62990}
	packet := &dnsTestUDP{port: 50152}
	tcp := func(network, address string) (net.Listener, error) {
		if network != "tcp4" || address != dynamic {
			t.Fatalf("unexpected TCP bind %s %s", network, address)
		}
		return stream, nil
	}
	calls := 0
	udp := func(network, address string) (net.PacketConn, error) {
		calls++
		if address == stream.Addr().String() {
			return nil, syscall.Errno(10013) // TCP port excluded for UDP
		}
		if network != "udp4" || address != dynamic {
			t.Fatalf("unexpected UDP bind %s %s", network, address)
		}
		return packet, nil
	}
	p, err := bindDNS(dynamic, tcp, udp)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if calls != 1 || p.udp != packet || p.tcp != stream || stream.closed || packet.closed {
		t.Fatal("expected both independent listeners on the first attempt")
	}
}

func TestDNSDynamicPortExhaustion(t *testing.T) {
	denied := syscall.Errno(10013)
	var opened []*dnsTestTCP
	tcp := func(_, _ string) (net.Listener, error) {
		s := &dnsTestTCP{port: 50152 + len(opened)}
		opened = append(opened, s)
		return s, nil
	}
	udp := func(_, _ string) (net.PacketConn, error) { return nil, denied }
	p, err := bindDNS("127.0.0.1:0", tcp, udp)
	if p != nil || !errors.Is(err, denied) || len(opened) != dnsPortAttempts {
		t.Fatalf("unexpected result after %d attempts: %v", len(opened), err)
	}
	for _, s := range opened {
		if !s.closed {
			t.Fatalf("leaked TCP listener on %d", s.port)
		}
	}
}

func TestDNSFixedPortFailsClosed(t *testing.T) {
	packet := &dnsTestUDP{port: 53}
	denied := syscall.Errno(10013)
	calls := 0
	tcp := func(_, address string) (net.Listener, error) {
		calls++
		if address != listener {
			t.Fatalf("unexpected TCP fallback %s", address)
		}
		return nil, denied
	}
	udp := func(_, address string) (net.PacketConn, error) {
		if address != listener {
			t.Fatalf("unexpected UDP fallback %s", address)
		}
		return packet, nil
	}
	p, err := bindDNS(listener, tcp, udp)
	if p != nil || !errors.Is(err, denied) || calls != 1 || !packet.closed {
		t.Fatalf("fixed bind must clean up and fail immediately: %v", err)
	}
}

func TestDNSFixedPortBothTransports(t *testing.T) {
	const expected = "127.0.0.1:53"
	stream, packet := &dnsTestTCP{port: 53}, &dnsTestUDP{port: 53}
	tcp := func(network, address string) (net.Listener, error) {
		if network != "tcp4" || address != expected {
			t.Fatalf("unexpected fixed TCP bind %s %s", network, address)
		}
		return stream, nil
	}
	udp := func(network, address string) (net.PacketConn, error) {
		if network != "udp4" || address != expected {
			t.Fatalf("unexpected fixed UDP bind %s %s", network, address)
		}
		return packet, nil
	}
	p, err := bindDNS(listener, tcp, udp)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if p.udp != packet || p.tcp != stream || packet.closed || stream.closed {
		t.Fatal("expected both fixed listeners to remain open")
	}
}
