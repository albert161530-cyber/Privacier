package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha3"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	syncatomic "sync/atomic"
	"time"
)

const torDNSPort = "127.0.0.1:9053"

// The control protocol maps the virtual IPv4 address on the very same Tor
// process that accepts the subsequent SOCKS connection from tun2socks.
// Never pass a DNS label containing arbitrary bytes into a control command.
func validMappingHost(host string) bool {
	if len(host) > 253 || !onionHost.MatchString(host) {
		return false
	}
	parts := strings.Split(host, ".")
	id := parts[len(parts)-2]
	decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(id))
	if err != nil || len(decoded) != 35 || decoded[34] != 3 {
		return false
	}
	input := append([]byte(".onion checksum"), decoded[:32]...)
	sum := sha3.Sum256(append(input, decoded[34]))
	return bytes.Equal(sum[:2], decoded[32:34])
}

var errOnionMapping = errors.New("Tor could not assign a virtual address")

func requestOnionMapping(conn net.Conn, cookie []byte, host string) (netip.Addr, error) {
	if !validMappingHost(host) {
		return netip.Addr{}, errOnionMapping
	}
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return netip.Addr{}, errOnionMapping
	}
	reader, err := authenticateController(conn, cookie)
	if err != nil {
		return netip.Addr{}, errOnionMapping
	}
	if _, err := io.WriteString(conn, "MAPADDRESS 0.0.0.0="+host+"\r\n"); err != nil {
		return netip.Addr{}, errOnionMapping
	}
	result, err := reply(reader)
	address, destination, ok := strings.Cut(strings.TrimSuffix(result, "\n"), "=")
	ip, parseErr := netip.ParseAddr(address)
	if err != nil || !ok || destination != host || parseErr != nil || !netip.MustParsePrefix(onionNetwork).Contains(ip) {
		return netip.Addr{}, errOnionMapping
	}
	return ip, nil
}

// These counters are private to this connection. Keep names out of logs,
// including in the case where Tor rejects a request.
type onionDNSStats struct {
	port, control, failed, requests syncatomic.Uint64
}

// Use DNSPort as in the original transparent tunnel. Only return the IPv4
// address from an exact matching A answer. Never relay additional records.
func dnsPortMapping(host string, send dnsExchange) (netip.Addr, bool) {
	q, err := onionQuestion(host)
	if err != nil {
		return netip.Addr{}, false
	}
	b, err := send(torDNSPort, bytes.Clone(q))
	if err != nil || len(b) < len(q) || !bytes.Equal(b[:2], q[:2]) ||
		b[2]&0xfa != 0x80 || b[3]&0x0f != 0 || !bytes.Equal(b[4:6], q[4:6]) ||
		!bytes.EqualFold(b[12:len(q)], q[12:]) {
		return netip.Addr{}, false
	}
	// Some resolvers include a root OPT pseudo-record after the A record.
	// Check its layout and extended RCODE before discarding it.
	if b[10] == 0 && b[11] == 1 {
		pos := len(q)
		if pos+2 > len(b) { return netip.Addr{}, false }
		if b[pos] == 0xc0 {
			pos += 2
		} else {
			pos += len(q)-16
		}
		pos += 14
		if len(b)<pos+11 || b[pos]!=0 || binary.BigEndian.Uint16(b[pos+1:])!=41 ||
			b[pos+5]!=0 || b[pos+6]!=0 || int(binary.BigEndian.Uint16(b[pos+9:]))!=len(b)-pos-11 {
			return netip.Addr{}, false
		}
		b = bytes.Clone(b[:pos])
		b[11] = 0
	}
	if !virtualOnionAnswer(q,b) {return netip.Addr{}, false}
	return netip.AddrFrom4([4]byte(b[len(b)-4:])), true
}

func onionQuestion(host string) ([]byte,error) {
	if !validMappingHost(host) {return nil,errOnionMapping}
	q:=[]byte{0,0,1,0,0,1,0,0,0,0,0,0}
	if _,err:=rand.Read(q[:2]); err!=nil {return nil,err}
	for _,label:=range strings.Split(host,".") {
		q=append(q,byte(len(label)))
		q=append(q,label...)
	}
	return append(q,0,0,1,0,1),nil
}

type onionMapFunc func(string) (netip.Addr,error)

func preferDNSPort(send dnsExchange, backup onionMapFunc, stats *onionDNSStats) onionMapFunc {
	return func(host string) (netip.Addr,error) {
		if !validMappingHost(host) {return netip.Addr{},errOnionMapping}
		if ip,ok:=dnsPortMapping(host,send);ok {
			stats.port.Add(1)
			return ip,nil
		}
		ip,err:=backup(host)
		if err!=nil || !netip.MustParsePrefix(onionNetwork).Contains(ip) {
			stats.failed.Add(1)
			return netip.Addr{},errOnionMapping
		}
		stats.control.Add(1)
		return ip,nil
	}
}

func openDNS() (*DNSProxy, error) {
	// Reading the cookie is needed only for the authenticated fallback.
	// A missing cookie must not prevent DNSPort from working.
	cookie, cookieErr := os.ReadFile(path("tor-data", "control_auth_cookie"))
	stats := new(onionDNSStats)
	query := func(dest string, q []byte) ([]byte,error) {
		return exchangeTimeout(dest,q,900*time.Millisecond)
	}
	backup := func(host string) (netip.Addr,error) {
		if cookieErr!=nil || len(cookie)!=32 {return netip.Addr{},errOnionMapping}
		conn, err := net.DialTimeout("tcp4", controlAddress, time.Second)
		if err != nil {
			return netip.Addr{}, errOnionMapping
		}
		defer conn.Close()
		return requestOnionMapping(conn, cookie, host)
	}
	resolve:=torDNSExchange(preferDNSPort(query,backup,stats),exchange)
	send:=func(dest string,q []byte)([]byte,error) {
		// Count incoming client A questions even when a mapping is cached.
		// Omit the fixed self-check name and all ordinary DNS lookups.
		if clean,labels:=parseDNSQuestion(q); clean!=nil && len(labels)>1 &&
			labels[len(labels)-1]=="onion" && binary.BigEndian.Uint16(clean[len(clean)-4:])==1 &&
			strings.Join(labels,".")!=onionProbeHost {
			stats.requests.Add(1)
		}
		return resolve(dest,q)
	}
	proxy,err:=listenDNSWithExchange(listener,torDNSPort,send)
	if err==nil {proxy.stats=stats}
	return proxy,err
}

// Coalesce concurrent lookups for one name. A slow DNSPort or control
// connection must not block other names. Bound the table to the Tor session.
func torDNSExchange(assign onionMapFunc, public dnsExchange) dnsExchange {
	type entry struct {
		ready chan struct{}
		ip netip.Addr
	}
	var mu sync.Mutex
	mapped := make(map[string]*entry)
	return func(upstream string, question []byte) ([]byte, error) {
		clean, labels := parseDNSQuestion(question)
		if upstream != torDNSPort || clean == nil {
			return nil, errOnionMapping
		}
		if publicDNSName(labels) {
			return public(upstream, clean)
		}
		host := strings.Join(labels, ".")
		if !validMappingHost(host) || binary.BigEndian.Uint16(clean[len(clean)-4:]) != 1 {
			return nil, errOnionMapping
		}
		mu.Lock()
		item, known := mapped[host]
		if !known {
			if len(mapped) >= 4096 {
				mu.Unlock()
				return nil, errOnionMapping
			}
			item = &entry{ready:make(chan struct{})}
			mapped[host] = item
		}
		mu.Unlock()
		if known {
			<-item.ready
		} else {
			ip, err := assign(host)
			if err == nil && netip.MustParsePrefix(onionNetwork).Contains(ip) {
				item.ip = ip
			} else {
				mu.Lock()
				delete(mapped,host)
				mu.Unlock()
			}
			close(item.ready)
		}
		ip:=item.ip
		if !ip.IsValid() {return nil,errOnionMapping}
		answer := localDNSAnswer(clean, 0)
		answer[7] = 1
		// Owner is the original question. A, IN, 30 seconds, four octets.
		answer = append(answer, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4)
		raw := ip.As4()
		return append(answer, raw[:]...), nil
	}
}
