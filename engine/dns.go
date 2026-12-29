package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"time"
)

const listener = "127.0.0.1:53"

type DNSProxy struct {
	udp net.PacketConn
	tcp net.Listener
	stats *onionDNSStats
}

func (d *DNSProxy) close() { d.udp.Close(); d.tcp.Close() }
func exchange(destination string, query []byte) ([]byte, error) {
	return exchangeTimeout(destination, query, 10*time.Second)
}

func exchangeTimeout(destination string, query []byte, timeout time.Duration) ([]byte, error) {
	if destination==xrayDNS{return xrayExchange(query)}
	if len(query) < 12 {
		return nil, errors.New("short DNS query")
	}
	c, err := net.DialTimeout("udp4", destination, time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	if _, err = c.Write(query); err != nil {
		return nil, err
	}
	answer := make([]byte, 65535)
	n, err := c.Read(answer)
	if err != nil {
		return nil, err
	}
	if n < 12 || !bytes.Equal(query[:2], answer[:2]) || answer[2]&128 == 0 {
		return nil, errors.New("invalid DNS reply")
	}
	return answer[:n], nil
}

const dnsPortAttempts = 16

func bindDNS(bind string, listenTCP func(string, string) (net.Listener, error),
	listenUDP func(string, string) (net.PacketConn, error)) (*DNSProxy, error) {
	// For loopback tests, ask the OS for each transport's own port. Windows
	// can allow an ephemeral port on TCP while excluding that number on UDP.
	if bind == "127.0.0.1:0" {
		var last error
		for i := 0; i < dnsPortAttempts; i++ {
			tcp, err := listenTCP("tcp4", bind)
			if err != nil {
				last = err
				continue
			}
			udp, err := listenUDP("udp4", bind)
			if err == nil {
				return &DNSProxy{udp:udp, tcp:tcp}, nil
			}
			tcp.Close()
			last = err
		}
		return nil, fmt.Errorf("DNS loopback: cannot bind ephemeral listeners after %d attempts: %w", dnsPortAttempts, last)
	}

	// A fixed DNS endpoint must either bind both transports or fail.
	udp, err := listenUDP("udp4", bind)
	if err != nil {
		return nil, err
	}
	tcp, err := listenTCP("tcp4", udp.LocalAddr().String())
	if err != nil {
		udp.Close()
		return nil, err
	}
	return &DNSProxy{udp:udp, tcp:tcp}, nil
}

func listenDNS(bind, upstream string) (*DNSProxy, error) {
	return listenDNSWithExchange(bind, upstream, exchange)
}

func listenDNSWithExchange(bind, upstream string, send dnsExchange) (*DNSProxy, error) {
	proxy, err := bindDNS(bind, net.Listen, net.ListenPacket)
	if err != nil {
		return nil, err
	}
	udp, tcp := proxy.udp, proxy.tcp
	slots := make(chan struct{}, 32)
	go func() {
		for {
			q := make([]byte, 65535)
			n, a, e := udp.ReadFrom(q)
			if e != nil {
				return
			}
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				if reply := systemDNSReply(upstream, q[:n], false, send); reply != nil {
					if _, err := udp.WriteTo(reply, a); err != nil {
						log.Print("DNS UDP write: ", err)
					}
				}
			}()
		}
	}()
	go func() {
		for {
			c, e := tcp.Accept()
			if e != nil {
				return
			}
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				defer c.Close()
				for {
					c.SetDeadline(time.Now().Add(15 * time.Second))
					var size uint16
					if err := binary.Read(c, binary.BigEndian, &size); err != nil {
						if err != io.EOF {
							log.Print("DNS TCP header: ", err)
						}
						return
					}
					if size < 12 {
						log.Print("DNS TCP short query")
						return
					}
					query := make([]byte, size)
					if _, err := io.ReadFull(c, query); err != nil {
						log.Print("DNS TCP read: ", err)
						return
					}
					answer := systemDNSReply(upstream, query, true, send)
					if answer == nil {
						return
					}
					if err := binary.Write(c, binary.BigEndian, uint16(len(answer))); err != nil {
						log.Print("DNS TCP size: ", err)
						return
					}
					if _, err := c.Write(answer); err != nil {
						log.Print("DNS TCP write: ", err)
						return
					}
				}
			}()
		}
	}()
	return proxy, nil
}
func probeDNS() error {
	q := []byte("\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x07example\x03com\x00\x00\x01\x00\x01")
	b, e := exchange(listener, q)
	if e != nil {
		return e
	}
	if b[3]&15 == 2 {return &temporaryProbe{errors.New("DNSPort SERVFAIL")}}
	if b[3]&15 != 0 || binary.BigEndian.Uint16(b[6:8]) == 0 {
		return errors.New("DNSPort probe failed")
	}
	return nil
}
