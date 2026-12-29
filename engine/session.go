package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Adapter struct {
	Guid, Name, Gateway string
	Index               int
}
type DNSRecord struct{ Guid, Static string }
type Route struct{ Guid, Prefix, Hop string }

// Recovery data is flushed before any change to the physical network.
type Snapshot struct {
    NeedsXray, XrayOnly bool
    ExpectExit string
	Physical  Adapter
	DNS       []DNSRecord
	DNSMarker string
	TorDNS    bool
	CurlOnion bool
	Prefixes  []string
	Routes    []Route
	Tunnel    string
	RuleCount int
	Requested string
}
type Rule struct {
	Protocol      string
	Remote, Ports []string
}
type Session struct {
	armed            bool
	tor, tun, xray   *exec.Cmd
	dns              *DNSProxy
	curl             *curlLease
	onionStatus      string
	snapshot         Snapshot
	trial            bool
	candidate        string
	node             bool
	onionSite        *onionSite
	siteLost         <-chan struct{}
	sharing          *shareProcess
	shareEvents      <-chan workerEvent
	shareLost        <-chan struct{}
	nodeMode         string
	orPort, obfsPort int
}

// A Windows Firewall block takes precedence over an allow. Build non-overlapping
// blocked ranges instead of trying to override a catch-all rule.
func complement(values []int, first, last int, format func(int) string) []string {
	keys := append([]int{}, values...)
	sort.Ints(keys)
	var result []string
	for _, key := range append(keys, last+1) {
		if key < first || key > last+1 {
			continue
		}
		if key > first {
			text := format(first)
			if key > first+1 {
				text += "-" + format(key-1)
			}
			result = append(result, text)
		}
		first = key + 1
	}
	return result
}
func ranges(ips []string) []string {
	var numbers []int
	for _, ip := range ips {
		b := netip.MustParseAddr(ip).As4()
		numbers = append(numbers, int(binary.BigEndian.Uint32(b[:])))
	}
	fmtIP := func(n int) string {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(n))
		return netip.AddrFrom4(b).String()
	}
	// MS-FASP rejects unspecified or loopback range endpoints. Keep the
	// loopback block out of the remote ranges and cover every other host.
	return append(complement(numbers, 1, 0x7effffff, fmtIP), complement(numbers, 0x80000000, 0xffffffff, fmtIP)...)
}

// Only add temporary routes. Refuse to claim any prefix already in use.
func plan(s *Snapshot, peers []string, udp map[string][]int, snowflake ...bool) ([]Rule, error) {
	if len(peers) == 0 {
		return nil, errors.New("no established Tor peers")
	}
	hosts := map[string]bool{}
	validRemote := func(s string) bool {
		ip, e := netip.ParseAddr(s)
		return e == nil && ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	for _, p := range peers {
		if !validRemote(p) {
			return nil, errors.New("invalid Tor peer address")
		}
		hosts[p] = true
	}
	var allowed []string
	for ip := range udp {
		if !validRemote(ip) {
			return nil, errors.New("invalid UDP exception address")
		}
		hosts[ip] = true
		allowed = append(allowed, ip)
	}
	useSnowflake := len(snowflake) > 0 && snowflake[0]
	rules := []Rule{
		// NetSecurity rejects ::/0 on Windows. The first two IPv6 addresses
		// are unspecified and loopback. Neither is a valid range endpoint.
		{"Any", []string{"::2-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"}, nil},
		{"TCP", ranges(peers), nil},
		{"UDP", ranges(allowed), nil},
		{"ICMPv4", []string{"Any"}, nil},
	}
	if useSnowflake {
		// Snowflake uses ICE/STUN over UDP/3478. Open that single remote port
		// while continuing to block all other UDP not explicitly authorized.
		rules[2].Ports = complement([]int{3478}, 1, 65535, strconv.Itoa)
	}
	for ip, ports := range udp {
		if useSnowflake {
			ports = append(append([]int(nil), ports...), 3478)
		}
		rules = append(rules, Rule{"UDP", []string{ip}, complement(ports, 1, 65535, strconv.Itoa)})
	}
	used := map[string]bool{}
	for _, prefix := range s.Prefixes {
		used[prefix] = true
	}
	var routes []Route
	for ip := range hosts {
		routes = append(routes, Route{s.Physical.Guid, ip + "/32", s.Physical.Gateway})
	}
	for _, prefix := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		routes = append(routes, Route{s.Tunnel, prefix, "0.0.0.0"})
	}
	for _, route := range routes {
		if used[route.Prefix] {
			return nil, fmt.Errorf("existing route %s", route.Prefix)
		}
	}
	s.Routes = routes
	s.RuleCount = len(rules)
	return rules, nil
}

func child(name string, args ...string) (*exec.Cmd, error) {
	f, err := os.OpenFile(path("logs", name+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	bin := path("components", name, name+".exe")
	cmd := hidden(exec.Command(bin, args...))
	cmd.Dir = filepath.Dir(bin)
	cmd.Stdout = f
	cmd.Stderr = f
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}
func (s *Session) running() bool { return s.node || s.xray!=nil || s.tor != nil || s.tun != nil || s.dns != nil }
func (s *Session) stop() error {
	s.stopSharing()
	if err := s.stopOnionSite(); err != nil {
		log.Print("onion site cleanup: ", err)
	}
	if s.node {
		var processErr error
		if s.tor != nil && s.tor.Process != nil {
			if err := s.tor.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				processErr = err
			} else {
				_ = s.tor.Wait()
			}
		}
		s.tor = nil
		// Remove any Tor or Lyrebird child still running from this installation,
		// including one left behind if the direct Process.Kill call failed.
		_, orphanErr := ps("orphans", []string{path("components", "tor", "tor.exe"), path("components", "tor", "lyrebird.exe")})
		_, fwErr := ps("relay-firewall", map[string]any{"Remove": true})
		s.node = false
		if cleanupErr := errors.Join(processErr, orphanErr, fwErr); cleanupErr != nil {
			return cleanupErr
		}
		stateErr := os.Remove(path("relay-state.json"))
		if os.IsNotExist(stateErr) {
			stateErr = nil
		}
		return stateErr
	}
	hadCurl := s.curl != nil
	curlErr := s.stopCurl()
	if s.dns != nil {
		s.dns.close()
		s.dns = nil
	}
	for _, cmd := range []*exec.Cmd{s.tun, s.tor,s.xray} {
		if cmd != nil {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				log.Print(err)
			} else {
				_ = cmd.Wait()
			}
		}
	}
	s.tun = nil
    s.xray=nil
	s.tor = nil
	if _, err := ps("orphans", []string{path("components", "tor", "tor.exe"), path("components", "tor", "lyrebird.exe"), path("components", "tun2socks", "tun2socks.exe"),path("components","xray","xray.exe")}); err != nil {
		return err
	}
	var old Snapshot
	err := read(path("snapshot.json"), &old)
	if os.IsNotExist(err) {
		return finishLegacy()
	}
	if err != nil {
		return err
	}
	if len(old.DNS) == 0 || old.Physical.Guid == "" {
		return errors.New("invalid network snapshot")
	}
	if old.CurlOnion && (!hadCurl || curlErr != nil) {
		// Do not request write access to another user's home or an existing
		// custom config. Only the standard-token helper may remove our file.
		if _, err = beginCurl(old.DNSMarker, true); err != nil {
			log.Print("curl.exe cleanup could not be verified")
			updateNotice("curl_cleanup", "")
		}
	}
	if _, err = ps("restore", old); err != nil {
		return err
	}
	if err = os.Remove(path("snapshot.json")); err != nil {
		return err
	}
	return finishLegacy()
}
func torConfig(s Settings) string {
	text := "DataDirectory ../../tor-data\nSocksPort 127.0.0.1:"+strconv.Itoa(s.torPort())
	if s.Isolate {
		text += " IsolateDestAddr"
	}
	text += "\nSocksPolicy accept 127.0.0.1\nSocksPolicy reject *\nControlPort 127.0.0.1:9051\nCookieAuthentication 1\nCookieAuthFile ../../tor-data/control_auth_cookie\nAvoidDiskWrites 1\nLog notice file ../../logs/tor-internal.log\nDNSPort 127.0.0.1:9053\nClientUseIPv6 0\nSafeLogging 1\nAutomapHostsOnResolve 1\nAutomapHostsSuffixes .onion\nVirtualAddrNetworkIPv4 " + onionNetwork + "\nLog notice stdout\n"
	if s.RouteMode=="xray-tor"{text+="Socks5Proxy 127.0.0.1:"+strconv.Itoa(s.xrayPort())+"\n"}
    if s.Country != "" {
		text += "GeoIPFile geoip\nExitNodes {" + strings.ToLower(s.Country) + "}\n"
	}
	return text
}
func (s *Session) start(ctx context.Context,update bool) error {
	*s = Session{}
    if err:=validateMode(prefs);err!=nil{return err}
	if prefs.NodeMode != "" && prefs.NodeMode != "off" {
		return s.startNode()
	}
	if err := guardSettings(prefs); err != nil {
		return err
	}
	if prefs.Country != "" && !country.MatchString(prefs.Country) {
		return errors.New("invalid country")
	}
	_, err := exceptions(prefs.UDP)
	if err != nil {
		return err
	}
	if _, err = os.Stat(path("snapshot.json")); !os.IsNotExist(err) {
		return errors.New("pending network restore")
	}
	snapshot, err := ps("snapshot", prefs.Adapter)
	if err != nil {
		return err
	}
	if err = json.Unmarshal([]byte(snapshot), &s.snapshot); err != nil {
		return err
	}
	s.snapshot.Requested = prefs.Adapter
	if len(s.snapshot.DNS) == 0 {
		return errors.New("no DNS backup")
	}
    s.snapshot.NeedsXray=prefs.xrayEnabled()
    s.snapshot.XrayOnly=!prefs.torEnabled()
    var endpoint xrayEndpoint
    var candidates []xrayEndpoint
    if prefs.xrayEnabled(){
        candidates,err=prefs.endpoints()
        if err!=nil{return err}
        if prefs.xrayExit(){s.snapshot.ExpectExit=candidates[0].Expected}
        emit("prepare","Xray-core "+xrayTag)
        if err=installXray();err!=nil{return err}
    }
    var bundle Bundle
    var trial bool
    if prefs.torEnabled(){
        bundle,trial,err=install(update && prefs.TorUpdates)
        s.trial=trial
        s.candidate=bundle.Version
    }else{err=installTunnel()}
    if err!=nil{return err}
    if prefs.torEnabled(){emit("starting_tor",bundle.Version+" · "+s.snapshot.Physical.Name)}
    if prefs.xrayEnabled() && prefs.torEnabled(){
        extra:=prefs.xrayPort()
        if extra==9050{extra=prefs.torPort()}
        test,err:=net.Listen("tcp4","127.0.0.1:"+strconv.Itoa(extra))
        if err!=nil{return err}
        test.Close()
    }
	probe, err := net.Listen("tcp4", "127.0.0.1:9050")
	if err != nil {
		return err
	}
	probe.Close()
    cfg:=path("components","tor","torrc")
    cookie:=path("tor-data","control_auth_cookie")
    var bridgeText string
    if prefs.torEnabled(){
    control, err := net.Listen("tcp4", controlAddress)
	if err != nil {
		return err
	}
	control.Close()
	probeUDP, err := net.ListenPacket("udp4", "127.0.0.1:9053")
	if err != nil {
		return err
	}
	probeUDP.Close()
	bridgeText, err = bridgeConfig(prefs)
	if err != nil {
		return err
	}
	if strings.Contains(bridgeText, "ClientTransportPlugin") {
		if err = prepareTransportExecutables(bridgeText, prefs.LyrebirdPath); err != nil {
			return err
		}
	}
	if err = os.WriteFile(cfg, []byte(torConfig(prefs)+bridgeText), 0600); err != nil {
		return err
	}
	if err = verifyTor(cfg); err != nil {
		return err
	}
	if err = os.Remove(cookie); err != nil && !os.IsNotExist(err) {
		return err
	}
    }
    if ctx.Err()!=nil{return ctx.Err()}
	if err = atomic(path("snapshot.json"), s.snapshot); err != nil {
		return err
	}
	if automaticProtection(prefs) {
		s.armed = true
		emit("arming", "WFP")
		if err = permitTor(s.snapshot.Physical.Guid, nil); err != nil {
			return err
		}
	}
	if prefs.xrayFirst(){
        if endpoint,err=s.connectProfile(ctx,candidates);err!=nil{return err}
    }
    if prefs.torEnabled(){
    s.tor, err = child("tor", "-f", cfg)
	if err != nil {
		return err
	}
	if err = waitBootstrapContext(ctx,s.tor.Process.Pid,controlAddress,cookie); err != nil {
		return err
	}
	    if prefs.xrayEnabled(){
            if err=waitLocalProxy(ctx,s.tor,prefs.torPort());err!=nil{return err}
        }
    }
    if prefs.RouteMode=="tor-xray"{
        if endpoint,err=s.connectProfile(ctx,candidates);err!=nil{return err}
    }
    if _, err = checkSocks(ctx,s.snapshot.ExpectExit); err != nil {
		return fmt.Errorf("SOCKS exit check: %w", err)
	}
	emit("creating_tunnel", "TSC-Tor")
	id, err := tunnelID()
	if err != nil {
		return err
	}
	s.tun, err = child("tun2socks", "--device", "tun://TSC-Tor?guid="+id, "--proxy", "socks5://127.0.0.1:9050", "--loglevel", "warn")
	if err != nil {
		return err
	}
	end := time.Now().Add(35 * time.Second)
	for time.Now().Before(end) {
		if ctx.Err()!=nil{return ctx.Err()}
		if isLatched() {
			return errors.New("emergency stop")
		}
		time.Sleep(time.Second)
		s.snapshot.Tunnel, err = ps("adapter", nil)
		if err != nil {
			return err
		}
		if s.snapshot.Tunnel != "" {
			break
		}
	}
	if s.snapshot.Tunnel == "" {
		return errors.New("Wintun did not start")
	}
	if !strings.EqualFold(id, s.snapshot.Tunnel) {
		return errors.New("Wintun GUID mismatch")
	}
	if _, err = ps("configure", s.snapshot.Tunnel); err != nil {
		return err
	}
	if prefs.xrayExit(){
		s.dns,err=listenDNS(listener,xrayDNS)
	} else {
		if _,err=psContext(ctx,"tor-dns-owner",s.tor.Process.Pid);err!=nil {return err}
		s.dns,err=openDNS()
	}
	if err != nil {
		return fmt.Errorf("Windows DNS (127.0.0.1:53 UDP and TCP): %w", err)
	}
	if err = checkDNS(ctx); err != nil {
		return err
	}
	// Wintun setup may take seconds. Read the established peers as late
	// as possible so the route snapshot reflects the live Tor connections.
	var peers []string
    if prefs.xrayFirst(){
        peers=[]string{endpoint.IP}
    }else{
    ptPaths := []string{path("components", "tor", "lyrebird.exe")}
    if prefs.xrayEnabled(){ptPaths=[]string{}}
	raw, err := ps("peers", map[string]any{"TorPID": s.tor.Process.Pid, "PTPaths": ptPaths})
	if err != nil {
		return err
	}
	var remote []string
	if err = json.Unmarshal([]byte(raw), &remote); err != nil {
		return err
	}
	for _, v := range remote {
		ip, e := netip.ParseAddr(v)
		if e == nil && ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() {
			peers = append(peers, v)
		}
	}
	}
    lookup:=torLookup
    if prefs.xrayExit(){lookup=xrayLookup}
    udp,permittedUDP,err:=planUDP(ctx,prefs,peers,lookup)
    if err!=nil{return err}
    rules, err := plan(&s.snapshot, peers, udp, strings.Contains(bridgeText, "Bridge snowflake "))
	if err != nil {
		return err
	}
	if ctx.Err()!=nil{return ctx.Err()}
	s.snapshot.TorDNS = !prefs.xrayExit()
	s.snapshot.CurlOnion = s.snapshot.TorDNS && prefs.CurlOnion
	if s.snapshot.TorDNS {
		if err = planOnionNetwork(&s.snapshot); err != nil {
			return err
		}
	}
	s.snapshot.DNSMarker, err = newDNSMarker()
	if err != nil {
		return err
	}
	if err = atomic(path("snapshot.json"), s.snapshot); err != nil {
		return err
	}
	if ctx.Err()!=nil{return ctx.Err()}
	emit("activating_routes", "IPv4 · DNS · Windows Firewall")
	if _, err = ps("firewall", rules); err != nil {
		return err
	}
	if s.armed {
		if err = permitTor(s.snapshot.Tunnel, peers); err != nil {
			return err
		}
	}
	if _, err = ps("activate", s.snapshot); err != nil {
		return err
	}
	if prefs.xrayExit(){emit("verifying","Xray · HTTPS · IPv4")}else{emit("verifying", "curl.exe · check.torproject.org")}
	ip, err := s.check(ctx,func(stage string){emit("verifying",stage)})
	if err != nil {
		return err
	}
	if ctx.Err()!=nil{return ctx.Err()}
	if err = recordComponents(bundle); err != nil {
		return err
	}
	if trial {
		_ = os.Remove(path("failed-tor.json"))
	}
	if isLatched() {
		return errors.New("emergency stop")
	}
	if len(permittedUDP)>0 && s.armed {
        if err=permitTor(s.snapshot.Tunnel,peers,permittedUDP...);err!=nil{return err}
    }
    if ctx.Err()!=nil{return ctx.Err()}
	if s.snapshot.TorDNS {
		status := checkOnionDNS(ctx)
		if ctx.Err()!=nil {return ctx.Err()}
		s.reportOnionDNS(status)
	}
	if ctx.Err()!=nil{return ctx.Err()}
	if isLatched(){return errors.New("emergency stop")}
	if s.snapshot.CurlOnion {
		s.curl, err = beginCurl(s.snapshot.DNSMarker, false)
		if err != nil {
			log.Print("curl.exe integration unavailable: ", err)
			updateNotice("curl_unavailable", "")
		}
	}
	if ctx.Err()!=nil{return ctx.Err()}
	if isLatched(){return errors.New("emergency stop")}
    emit("connected", ip)
	return nil
}
