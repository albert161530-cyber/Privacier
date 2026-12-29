package main

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"strings"
)

// Keep just the first (and only) IN question, with no EDNS subnet, cookies,
// additional records or DNSSEC flags. Upstream receives no client metadata.
func parseDNSQuestion(q []byte) ([]byte, []string) {
	if len(q) < 17 || q[2]&0xf8 != 0 || binary.BigEndian.Uint16(q[4:6]) != 1 ||
		binary.BigEndian.Uint32(q[6:10]) != 0 {
		return nil, nil
	}
	i := 12
	var labels []string
	for {
		if i >= len(q) || i >= 12+255 {
			return nil, nil
		}
		n := int(q[i])
		i++
		if n == 0 {
			break
		}
		if n > 63 || i+n > len(q) {
			return nil, nil
		}
		label := strings.ToLower(string(q[i:i+n]))
		if strings.ContainsAny(label, ".\r\n\x00") {
			return nil, nil
		}
		labels = append(labels, label)
		i += n
	}
	if i+4 > len(q) || binary.BigEndian.Uint16(q[i+2:i+4]) != 1 {
		return nil, nil
	}
	clean := bytes.Clone(q[:i+4])
	clean[2], clean[3] = q[2]&1, 0
	clear(clean[6:12])
	return clean, labels
}

func publicDNSName(labels []string) bool {
	if len(labels) < 2 {
		return false
	}
	// A Windows search suffix can turn address.onion into address.onion.corp.
	for _, label := range labels {
		if label == "onion" {
			return false
		}
	}
	switch labels[len(labels)-1] {
	case "localhost", "internal", "local", "home", "lan", "invalid", "test":
		return false
	}
	name := strings.Join(labels, ".")
	return !strings.HasSuffix(name, ".19.198.in-addr.arpa") &&
		!strings.HasSuffix(name, ".home.arpa")
}

func publicQuestion(q []byte) ([]byte, bool) {
	clean, labels := parseDNSQuestion(q)
	return clean, publicDNSName(labels)
}

func localDNSAnswer(clean []byte, code byte) []byte {
	b := bytes.Clone(clean)
	b[2], b[3] = 0x80|(b[2]&1), 0x80|code
	clear(b[6:12])
	return b
}

// Accept only a single A mapping from Tor for an onion request. DNSPort can
// encode the answer owner as a pointer or as the original uncompressed name.
func virtualOnionAnswer(question, reply []byte) bool {
	if len(reply) < len(question)+2 || binary.BigEndian.Uint16(reply[6:8]) != 1 ||
		binary.BigEndian.Uint32(reply[8:12]) != 0 {
		return false
	}
	body := reply[len(question):]
	name := question[12:len(question)-4]
	if body[0] == 0xc0 && body[1] == 12 {
		body = body[2:]
	} else if len(body) >= len(name) && bytes.EqualFold(body[:len(name)], name) {
		body = body[len(name):]
	} else {
		return false
	}
	if len(body) != 14 || binary.BigEndian.Uint32(body[:4]) != 0x00010001 ||
		binary.BigEndian.Uint16(body[8:10]) != 4 {
		return false
	}
	return netip.MustParsePrefix(onionNetwork).Contains(netip.AddrFrom4([4]byte(body[10:14])))
}

type dnsExchange func(string, []byte) ([]byte, error)

// Apply identical policy to UDP and length-framed TCP queries. In particular,
// never let a failed upstream trigger a second resolver outside the tunnel.
func systemDNSReply(upstream string, q []byte, tcp bool, send dnsExchange) []byte {
	if len(q) < 12 || q[2]&128 != 0 {
		return nil
	}
	question, labels := parseDNSQuestion(q)
	if question == nil {
		b := localDNSAnswer(q[:12], 1) // FORMERR
		clear(b[4:6])
		return b
	}
	tor := upstream != xrayDNS
	onion := len(labels) >= 2 && labels[len(labels)-1] == "onion"
	if onion {
		if !tor || !isV3OnionID(labels[len(labels)-2]) {
			return localDNSAnswer(question, 3)
		}
	} else if !publicDNSName(labels) {
		return localDNSAnswer(question, 3)
	}
	kind := binary.BigEndian.Uint16(question[len(question)-4:])
	// Windows and .NET ask for A and AAAA concurrently. The tunnel only
	// carries IPv4. Return NOERROR/NODATA, not NXDOMAIN for the whole name.
	// Also avoid address hints in HTTPS/SVCB that bypass the A mapping.
	switch kind {
	case 28, 64, 65:
		return localDNSAnswer(question, 0)
	}
	if onion && kind != 1 {
		return localDNSAnswer(question, 0)
	}
	if tor && kind != 1 && kind != 12 {
		return localDNSAnswer(question, 4) // DNSPort does not implement this type.
	}
	answer, err := send(upstream, bytes.Clone(question))
	if err != nil || len(answer) < len(question) || len(answer) > 65535 ||
		!bytes.Equal(answer[:2], question[:2]) || answer[2]&0xf8 != 0x80 ||
		binary.BigEndian.Uint16(answer[4:6]) != 1 ||
		!bytes.EqualFold(answer[12:len(question)], question[12:]) {
		return localDNSAnswer(question, 2) // SERVFAIL
	}
	if !tcp && (len(answer) > 512 || answer[2]&2 != 0) {
		b := localDNSAnswer(question, 0)
		b[2] |= 2 // retry over TCP, never split a resource record
		return b
	}
	if answer[2]&2 != 0 || (onion && answer[3]&15 == 0 && !virtualOnionAnswer(question, answer)) {
		return localDNSAnswer(question, 2)
	}
	return answer
}
