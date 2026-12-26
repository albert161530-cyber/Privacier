package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"time"
)

const listener = "127.0.0.1:53"

type DNSProxy struct {
	udp net.PacketConn
	tcp net.Listener
}

func (d *DNSProxy) close() { d.udp.Close(); d.tcp.Close() }
func exchange(destination string, query []byte) ([]byte, error) {
	if len(query) < 12 {
		return nil, errors.New("short DNS query")
	}
	c, err := net.DialTimeout("udp4", destination, time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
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
func openDNS() (*DNSProxy, error) { return listenDNS(listener, "127.0.0.1:9053") }
func listenDNS(bind, tor string) (*DNSProxy, error) {
	udp, err := net.ListenPacket("udp4", bind)
	if err != nil {
		return nil, err
	}
	tcp, err := net.Listen("tcp4", udp.LocalAddr().String())
	if err != nil {
		udp.Close()
		return nil, err
	}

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
				if reply, e := exchange(tor, q[:n]); e == nil {
					if _, err := udp.WriteTo(reply, a); err != nil {
						log.Print("DNS UDP write: ", err)
					}
				} else {
					log.Print("DNS UDP forwarding: ", e)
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
					answer, err := exchange(tor, query)
					if err != nil {
						log.Print("DNS TCP forwarding: ", err)
						return
					}
					if err := binary.Write(c, binary.BigEndian, uint16(len(answer))); err != nil {
						log.Print("DNS TCP size: ", err)
						return
					}
					if _, err = c.Write(answer); err != nil {
						log.Print("DNS TCP write: ", err)
						return
					}
				}
			}()
		}
	}()
	return &DNSProxy{udp, tcp}, nil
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
