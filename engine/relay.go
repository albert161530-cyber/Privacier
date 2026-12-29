package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const relayControlAddress = "127.0.0.1:9052"

var relayNicknamePattern = regexp.MustCompile(`^[A-Za-z0-9]{1,19}$`)

// Node mode deliberately supports non-exit relays only. Exit relays are not
// offered by the UI because they expose the operator's public IP to third-party
// traffic and require a separately reviewed abuse/contact policy.
func validateNodeSettings(s Settings) error {
	switch s.NodeMode {
	case "", "off":
		return nil
	case "relay", "bridge":
	default:
		return errors.New("unknown Tor node mode")
	}
	if s.ORPort < 1 || s.ORPort > 65535 {
		return errors.New("ORPort must be between 1 and 65535")
	}
	if s.NodeNickname != "" && !relayNicknamePattern.MatchString(s.NodeNickname) {
		return errors.New("nickname must contain 1–19 ASCII letters or numbers")
	}
	if len(s.NodeContact) > 254 || strings.ContainsAny(s.NodeContact, "\r\n\x00") {
		return errors.New("invalid relay contact information")
	}
	if s.NodeContact != "" {
		if !strings.Contains(s.NodeContact, "@") || strings.ContainsAny(s.NodeContact, " <>\\\"'`;&|") {
			return errors.New("contact must be a plain email address")
		}
	}
	if s.NodeMode == "bridge" {
		if s.Obfs4Port < 1 || s.Obfs4Port > 65535 || s.Obfs4Port == s.ORPort {
			return errors.New("obfs4 port must be between 1 and 65535 and different from ORPort")
		}
	}
	return nil
}

func torQuote(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`
}

func nodeConfig(s Settings) string {
	var b strings.Builder
	b.WriteString("DataDirectory ../../tor-node-data\n")
	b.WriteString("GeoIPFile geoip\nGeoIPv6File geoip6\n")
	b.WriteString("SocksPort 0\nDNSPort 0\n")
	b.WriteString("ControlPort " + relayControlAddress + "\n")
	b.WriteString("CookieAuthentication 1\nCookieAuthFile ../../tor-node-data/control_auth_cookie\n")
	b.WriteString("Log notice file ../../logs/tor-node.log\nLog notice stdout\n")
	b.WriteString(fmt.Sprintf("ORPort %d\n", s.ORPort))
	b.WriteString("ExitPolicy reject *:*\n")
	b.WriteString("RelayBandwidthRate 2 MB\nRelayBandwidthBurst 4 MB\n")
	b.WriteString("ClientOnly 0\n")
	if s.NodeNickname != "" {
		b.WriteString("Nickname " + s.NodeNickname + "\n")
	}
	if s.NodeContact != "" {
		b.WriteString("ContactInfo " + torQuote(s.NodeContact) + "\n")
	}
	if s.NodeMode == "bridge" {
		b.WriteString("BridgeRelay 1\n")
		b.WriteString("ServerTransportPlugin obfs4 exec " + torQuote(path("components", "tor", "lyrebird.exe")) + "\n")
		b.WriteString(fmt.Sprintf("ServerTransportListenAddr obfs4 0.0.0.0:%d\n", s.Obfs4Port))
		b.WriteString("ExtORPort auto\n")
	} else {
		b.WriteString("BridgeRelay 0\n")
	}
	return b.String()
}

// prepareLyrebird is shared by client transports and an obfs4 Bridge Relay.
// Tor's Windows Expert Bundle ships one lyrebird.exe for meek_lite, obfs4,
// Snowflake and WebTunnel. A custom file may be selected, but the bundled one
// is preferred and is installed as part of the authenticated Expert Bundle.
func prepareLyrebird(configured string) error {
	return prepareTransportExecutables("ClientTransportPlugin obfs4 exec", configured)
}

func prepareTransportExecutables(config, configured string) error {
	needed := false
	for _, line := range strings.Split(config, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "ClientTransportPlugin" {
			for _, transport := range strings.Split(fields[1], ",") {
				transport = normalizeTransport(transport)
				if bridgeTransport[transport] && transport != "vanilla" {
					needed = true
				}
			}
		}
	}
	if !needed {
		return nil
	}

	destination := path("components", "tor", "lyrebird.exe")
	if strings.TrimSpace(configured) != "" {
		source := filepath.Clean(strings.TrimSpace(configured))
		if strings.ToLower(filepath.Base(source)) != "lyrebird.exe" {
			return errors.New("select lyrebird.exe from the Tor Expert Bundle or Tor Browser")
		}
		copyRequired := source != destination
		if sourceInfo, sourceErr := os.Stat(source); sourceErr == nil {
			if destinationInfo, destinationErr := os.Stat(destination); destinationErr == nil && os.SameFile(sourceInfo, destinationInfo) {
				copyRequired = false
			}
		}
		if copyRequired {
			if err := copyExecutable(source, destination); err != nil {
				return fmt.Errorf("install custom lyrebird.exe: %w", err)
			}
		}
	}
	if err := validatePE(destination, false); err != nil {
		return fmt.Errorf("Tor pluggable transports require the Windows x64 lyrebird.exe from the official Tor Expert Bundle: %w", err)
	}
	return nil
}

func copyExecutable(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 100<<20 {
		return errors.New("Lyrebird file is not a valid regular executable size")
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err = os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	tmp := destination + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if err = os.Remove(destination); err != nil && !os.IsNotExist(err) {
		_ = os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, destination); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return validatePE(destination, false)
}

func ensurePortAvailable(port int) error {
	addr := net.JoinHostPort("0.0.0.0", strconv.Itoa(port))
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		return fmt.Errorf("TCP port %d is already in use or unavailable: %w", port, err)
	}
	return listener.Close()
}

func (s *Session) startNode() error {
	if err := validateNodeSettings(prefs); err != nil {
		return err
	}
	if prefs.NodeMode == "" || prefs.NodeMode == "off" {
		return errors.New("Tor node mode is disabled")
	}
	if _, err := os.Stat(path("snapshot.json")); !os.IsNotExist(err) {
		return errors.New("restore the previous VPN session before starting a Tor node")
	}
	if _, err := ps("node-preflight", nil); err != nil {
		return err
	}
	if isLatched() {
		return errors.New("release the network kill switch before starting a Tor node")
	}
	if err := os.MkdirAll(path("tor-node-data"), 0700); err != nil {
		return err
	}
	bundle, trial, err := installTor(prefs.TorUpdates)
	s.trial, s.candidate = trial, bundle.Version
	if err != nil {
		return err
	}
	if err = ensurePortAvailable(prefs.ORPort); err != nil {
		return err
	}
	if err = ensurePortAvailable(9052); err != nil {
		return fmt.Errorf("Tor control port: %w", err)
	}
	if prefs.NodeMode == "bridge" {
		if err = ensurePortAvailable(prefs.Obfs4Port); err != nil {
			return err
		}
		if err = prepareLyrebird(prefs.LyrebirdPath); err != nil {
			return err
		}
	}
	cfg := path("components", "tor", "tor-node.torrc")
	if err = os.WriteFile(cfg, []byte(nodeConfig(prefs)), 0600); err != nil {
		return err
	}
	if err = verifyTor(cfg); err != nil {
		return err
	}
	cookie := path("tor-node-data", "control_auth_cookie")
	if err = os.Remove(cookie); err != nil && !os.IsNotExist(err) {
		return err
	}
	// Remove stale rules from a previous crashed instance before creating the
	// exact allow-list for this node. This touches only Privacier's rule group.
	if _, err = ps("relay-firewall", map[string]any{"Remove": true}); err != nil {
		return err
	}
	firewall := map[string]any{
		"Remove":    false,
		"Bridge":    prefs.NodeMode == "bridge",
		"ORPort":    prefs.ORPort,
		"Obfs4Port": prefs.Obfs4Port,
		"TorExe":    path("components", "tor", "tor.exe"),
		"PTExe":     path("components", "tor", "lyrebird.exe"),
	}
	if _, err = ps("relay-firewall", firewall); err != nil {
		return err
	}
	s.node = true
	s.nodeMode = prefs.NodeMode
	s.orPort = prefs.ORPort
	s.obfsPort = prefs.Obfs4Port
	s.tor, err = child("tor", "-f", cfg)
	if err != nil {
		_, _ = ps("relay-firewall", map[string]any{"Remove": true})
		s.node = false
		return err
	}
	emit("starting_tor", "Tor relay · "+bundle.Version)
	if err = waitBootstrapAt(s.tor.Process.Pid, relayControlAddress, cookie); err != nil {
		return err
	}
	if err = recordComponents(bundle); err != nil {
		return err
	}
	state := map[string]any{
		"Mode": s.nodeMode, "PID": s.tor.Process.Pid,
		"ORPort": s.orPort, "Obfs4Port": s.obfsPort,
		"Started": time.Now().UTC(),
	}
	if err = atomic(path("relay-state.json"), state); err != nil {
		return err
	}
	if trial {
		_ = os.Remove(path("failed-tor.json"))
	}
	modeLabel := "non-exit relay"
	if s.nodeMode == "bridge" {
		modeLabel = "obfs4 bridge relay"
	}
	detail := fmt.Sprintf("%s running · ORPort %d", modeLabel, s.orPort)
	if s.nodeMode == "bridge" {
		detail += fmt.Sprintf(" · obfs4 %d", s.obfsPort)
	}
	detail += " · Router port-forwarding and public reachability still need verification."
	emit("connected", detail)
	return nil
}

func (s *Session) checkNode() (string, error) {
	if !s.node || s.tor == nil {
		return "", errors.New("Tor relay process is not active")
	}
	if _, err := ps("running", []int{s.tor.Process.Pid}); err != nil {
		return "", err
	}
	for _, port := range []int{s.orPort} {
		conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 2*time.Second)
		if err != nil {
			return "", fmt.Errorf("ORPort %d is not listening: %w", port, err)
		}
		_ = conn.Close()
	}
	if s.nodeMode == "bridge" {
		conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(s.obfsPort)), 2*time.Second)
		if err != nil {
			return "", fmt.Errorf("obfs4 port %d is not listening: %w", s.obfsPort, err)
		}
		_ = conn.Close()
	}
	logBytes, _ := os.ReadFile(torNodeLogPath())
	logText := string(logBytes)
	public := strings.Contains(logText, "Self-testing indicates your ORPort") && strings.Contains(logText, "reachable from the outside")
	if s.nodeMode == "bridge" {
		registered := strings.Contains(logText, "Registered server transport 'obfs4'")
		if public && registered {
			return "Tor bridge process and local listeners are healthy; Tor reports that the ORPort is publicly reachable and obfs4 registered.", nil
		}
		return "Tor bridge and local listeners are healthy; waiting for Tor's public ORPort self-test and obfs4 registration. Forward both configured TCP ports on your router.", nil
	}
	if public {
		return "Tor non-exit relay is healthy; Tor reports that the ORPort is publicly reachable.", nil
	}
	return "Tor non-exit relay and local ORPort are healthy; public reachability is still being tested. Forward the configured TCP ORPort on your router.", nil
}

func cleanupStaleRelay() error {
	// A crashed UI can leave its Tor child and its exact firewall rules behind.
	// The executable path is scoped to this installation, not every tor.exe.
	_, processErr := ps("orphans", []string{path("components", "tor", "tor.exe"), path("components", "tor", "lyrebird.exe")})
	_, firewallErr := ps("relay-firewall", map[string]any{"Remove": true})
	if processErr != nil || firewallErr != nil {
		return errors.Join(processErr, firewallErr)
	}
	if err := os.Remove(path("relay-state.json")); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func torNodeLogPath() string { return filepath.Join(home, "logs", "tor-node.log") }
