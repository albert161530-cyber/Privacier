package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func wireDNSRequest(name string, kind uint16) []byte {
	q := []byte{0x45, 0x67, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, label := range strings.Split(name, ".") {
		q = append(q, byte(len(label)))
		q = append(q, label...)
	}
	return append(q, 0, byte(kind>>8), byte(kind), 0, 1)
}

func TestSystemDNSLocalResponses(t *testing.T) {
	hidden := strings.Repeat("b", 56) + ".ONION"
	never := func(string, []byte) ([]byte, error) {
		t.Fatal("unexpected upstream request")
		return nil, nil
	}
	for _, tcp := range []bool{false, true} {
		for _, upstream := range []string{"127.0.0.1:9053", xrayDNS} {
			for _, test := range []struct {
				host string
				kind uint16
				code byte
			}{
				{"example.org", 28, 0}, {"example.org", 64, 0}, {"example.org", 65, 0},
				{"localhost", 1, 3}, {"single", 1, 3}, {"a.local", 1, 3},
				{"bad.onion", 1, 3}, {hidden + ".search.example", 1, 3},
				{"3.0.19.198.in-addr.arpa", 12, 3},
			} {
				q := wireDNSRequest(test.host, test.kind)
				got := systemDNSReply(upstream, q, tcp, never)
				if len(got) != len(q) || got[2] != 0x81 || got[3] != (0x80|test.code) ||
					!bytes.Equal(got[:2], q[:2]) || !bytes.Equal(got[4:], q[4:]) {
					t.Fatalf("%s type %d: %x", test.host, test.kind, got)
				}
			}
		}
		for _, host := range []string{hidden, "www." + hidden} {
			got := systemDNSReply(xrayDNS, wireDNSRequest(host, 1), tcp, never)
			if got[3]&15 != 3 {
				t.Fatal("onion lookup allowed for an Xray exit")
			}
			got = systemDNSReply("tor", wireDNSRequest(host, 28), tcp, never)
			if got[3]&15 != 0 || got[7] != 0 {
				t.Fatal("AAAA masked an onion A mapping")
			}
		}
	}
	q := wireDNSRequest("example.org", 1)
	q[12] = 0xc0
	if b := systemDNSReply("tor", q, false, never); len(b) != 12 || b[3]&15 != 1 || b[5] != 0 {
		t.Fatal("invalid query must give FORMERR")
	}
}

func TestSystemDNSOnionMapping(t *testing.T) {
	for _, owner := range []bool{false, true} {
		for _, valid := range []bool{true, false} {
			q := wireDNSRequest("www."+strings.Repeat("a", 56)+".onion", 1)
			sender := func(where string, b []byte) ([]byte, error) {
				if where != "tor" || !bytes.Equal(b, q) {
					t.Fatal("wrong Tor DNS request")
				}
				b[2], b[3], b[7] = 0x81, 0x80, 1
				if owner {
					b = append(b, q[12:len(q)-4]...)
				} else {
					b = append(b, 192, 12)
				}
				b = append(b, 0, 1, 0, 1, 0, 0, 0, 10, 0, 4, 198, 19, 0, 42)
				if !valid {
					b[len(b)-3] = 18
				}
				return b, nil
			}
			reply := systemDNSReply("tor", q, false, sender)
			if valid && (reply[7] != 1 || reply[3]&15 != 0) || !valid && reply[3]&15 != 2 {
				t.Fatalf("incorrect onion mapping (valid=%t): %x", valid, reply)
			}
		}
	}
}

func TestSystemDNSUpstreamFailures(t *testing.T) {
	q := wireDNSRequest("example.org", 1)
	for _, tcp := range []bool{false, true} {
		for _, upstream := range []string{"tor", xrayDNS} {
			for _, bad := range []string{"timeout", "short", "wrong name", "wrong id", "oversize"} {
				calls := 0
				sender := func(where string, b []byte) ([]byte, error) {
					calls++
					if where != upstream || !bytes.Equal(q, b) {
						t.Fatal("DNS fallback or EDNS metadata forwarded")
					}
					b[2] = 0x81
					switch bad {
					case "timeout":
						return nil, errors.New("timeout")
					case "short":
						return b[:6], nil
					case "wrong name":
						b[13]++
					case "wrong id":
						b[0]++
					case "oversize":
						return append(b, make([]byte, 512)...), nil
					}
					return b, nil
				}
				withOPT := append(bytes.Clone(q), 0, 0, 41, 4, 208, 0, 0, 0, 0, 0, 0)
				withOPT[11] = 1
				reply := systemDNSReply(upstream, withOPT, tcp, sender)
				if calls != 1 || !bytes.Equal(reply[:2], q[:2]) {
					t.Fatal("retry, lost ID or dropped response", bad)
				}
				if bad == "oversize" {
					if tcp && len(reply) <= 512 || !tcp && (reply[2]&2 == 0 || len(reply) > 512) {
						t.Fatal("TCP retry behavior")
					}
				} else if reply[3]&15 != 2 || binary.BigEndian.Uint16(reply[6:8]) != 0 {
					t.Fatal("expected SERVFAIL", bad)
				}
			}
		}
	}
}
