package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

var fingerprintPattern = regexp.MustCompile(`^[A-Fa-f0-9]{40}$`)
var bridgeTransport = map[string]bool{
	"vanilla": true, "obfs4": true, "snowflake": true, "webtunnel": true, "meek_lite": true,
}

func normalizeTransport(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "meek" {
		return "meek_lite"
	}
	return value
}

func validBridgeEndpoint(endpoint string) bool {
	if ap, err := netip.ParseAddrPort(endpoint); err == nil {
		return ap.Port() != 0 && ap.Addr().IsGlobalUnicast() && !ap.Addr().IsPrivate() && !ap.Addr().IsLoopback() && !ap.Addr().IsUnspecified()
	}
	host, portText, err := strings.Cut(endpoint, ":")
	if !err || host == "" || strings.Contains(host, ":") || strings.ContainsAny(host, " /\\") {
		return false
	}
	port, e := strconv.Atoi(portText)
	if e != nil || port < 1 || port > 65535 {
		return false
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// bridgeLines accepts Tor bridge lines without allowing arbitrary torrc directives.
// Transport parameters (cert, url, front, utls-imitate, ice, etc.) remain intact.
func bridgeLines(raw string) ([]string, error) {
	if len(raw) > 16000 {
		return nil, errors.New("bridge list too long")
	}
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 && strings.EqualFold(fields[0], "Bridge") {
			fields = fields[1:]
		}
		if len(fields) < 1 || len(fields) > 16 {
			return nil, errors.New("invalid bridge line")
		}
		transport := "vanilla"
		endpointIndex := 0
		if len(fields) > 1 && bridgeTransport[normalizeTransport(fields[0])] {
			transport = normalizeTransport(fields[0])
			endpointIndex = 1
			if transport == "vanilla" {
				// Tor's native bridge syntax has no literal "vanilla" prefix.
				fields = fields[1:]
				endpointIndex = 0
			}
		}
		if endpointIndex >= len(fields) {
			return nil, errors.New("missing bridge endpoint")
		}
		endpoint := fields[endpointIndex]
		if !validBridgeEndpoint(endpoint) {
			return nil, fmt.Errorf("invalid %s bridge endpoint", transport)
		}
		if transport == "vanilla" && len(fields) > endpointIndex+1 && !fingerprintPattern.MatchString(fields[endpointIndex+1]) {
			return nil, errors.New("invalid bridge fingerprint")
		}
		for _, field := range fields {
			if strings.ContainsAny(field, "\r\n\x00\"'`;|&<>\\") || strings.HasPrefix(field, "--") {
				return nil, errors.New("invalid bridge option")
			}
		}
		line = strings.Join(fields, " ")
		if !seen[line] {
			out = append(out, line)
			seen[line] = true
		}
	}
	if len(out) == 0 || len(out) > 32 {
		return nil, errors.New("provide between 1 and 32 bridges")
	}
	return out, nil
}

func validateBridgeSettings(s Settings) error {
	switch s.BridgeMode {
	case "", "direct":
		return nil
	case "manual":
		_, e := bridgeLines(s.Bridges)
		return e
	case "moat":
		switch normalizeTransport(s.MoatTransport) {
		case "", "auto", "vanilla", "obfs4", "snowflake", "webtunnel", "meek_lite":
			return nil
		default:
			return errors.New("unsupported Moat transport")
		}
	default:
		return errors.New("unknown bridge mode")
	}
}

func moatTransportList(preference string) []string {
	switch normalizeTransport(preference) {
	case "vanilla":
		return []string{"vanilla"}
	case "obfs4":
		return []string{"obfs4"}
	case "snowflake":
		return []string{"snowflake"}
	case "webtunnel":
		return []string{"webtunnel"}
	case "meek_lite":
		return []string{"meek_lite"}
	default:
		// The current full-tunnel route supports TCP-oriented transports. Snowflake
		// remains accepted in explicit/manual configuration, but its dynamic
		// WebRTC UDP peer sockets are not routed safely by this Wintun design.
		return []string{"vanilla", "obfs4", "webtunnel", "meek_lite"}
	}
}

const torMoatEndpoint = "https://bridges.torproject.org/moat/"

// Moat is reached only through the domain-fronted Meek tunnel.
var moatEndpoint = torMoatEndpoint

var moatClientFactory = moatHTTPClient

func moatRequestWithClient(client *http.Client, procedure string, payload any, output any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if len(body) > 32*1024 {
		return errors.New("Moat request too large")
	}
	endpoint := moatEndpoint
	if !strings.HasSuffix(endpoint, "/") {
		endpoint += "/"
	}
	req, err := http.NewRequest(http.MethodPost, endpoint+procedure, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/vnd.api+json")
	req.Header.Set("Accept", "application/vnd.api+json")
	// Tor Browser strips browser-identifying headers before sending Moat RPCs.
	req.Header["User-Agent"] = []string{}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Moat request failed through the domain-fronted Meek tunnel: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return errors.New("Moat response too large")
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Moat HTTP %d", res.StatusCode)
	}
	if err = json.Unmarshal(data, output); err != nil {
		return fmt.Errorf("invalid Moat response: %w", err)
	}
	return nil
}

func moatRequest(procedure string, payload any, output any) error {
	client, cleanup, err := moatClientFactory()
	if err != nil {
		return fmt.Errorf("start domain-fronted Moat channel: %w", err)
	}
	defer cleanup()
	return moatRequestWithClient(client, procedure, payload, output)
}

type moatBridgeInfo struct {
	Source        string   `json:"source"`
	Type          string   `json:"type"`
	BridgeStrings []string `json:"bridge_strings"`
}
type moatSetting struct {
	Bridges moatBridgeInfo `json:"bridges"`
}
type moatSettingsResponse struct {
	Settings []moatSetting `json:"settings"`
	Errors   []struct {
		Code   int    `json:"code"`
		Detail string `json:"detail"`
	} `json:"errors"`
}

func moatBuiltinWithClient(client *http.Client, transports []string) (map[string][]string, error) {
	result := map[string][]string{}
	if err := moatRequestWithClient(client, "circumvention/builtin", map[string]any{"transports": transports}, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func moatBuiltin(transports []string) (map[string][]string, error) {
	client, cleanup, err := moatClientFactory()
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return moatBuiltinWithClient(client, transports)
}

func moatBridges(country, preference string) ([]string, error) {
	transports := moatTransportList(preference)
	client, cleanup, err := moatClientFactory()
	if err != nil {
		return nil, fmt.Errorf("start domain-fronted Moat channel: %w", err)
	}
	defer cleanup()

	payload := map[string]any{"transports": transports}
	if country != "" {
		payload["country"] = strings.ToUpper(country)
	}
	var response moatSettingsResponse
	settingsErr := moatRequestWithClient(client, "circumvention/settings", payload, &response)
	if settingsErr != nil || len(response.Settings) == 0 {
		// Rdsys defaults supply a usable fallback when no regional settings exist.
		var defaults moatSettingsResponse
		if err := moatRequestWithClient(client, "circumvention/defaults", map[string]any{"transports": transports}, &defaults); err == nil && len(defaults.Settings) > 0 {
			response = defaults
			settingsErr = nil
		}
	}

	var lines []string
	var builtinTypes []string
	for _, setting := range response.Settings {
		kind := normalizeTransport(setting.Bridges.Type)
		if kind == "" || !bridgeTransport[kind] {
			continue
		}
		if preference != "" && normalizeTransport(preference) != "auto" && kind != normalizeTransport(preference) {
			continue
		}
		if setting.Bridges.Source == "builtin" {
			builtinTypes = append(builtinTypes, kind)
			continue
		}
		if setting.Bridges.Source == "bridgedb" || len(setting.Bridges.BridgeStrings) > 0 {
			for _, value := range setting.Bridges.BridgeStrings {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				fields := strings.Fields(value)
				if len(fields) > 0 && bridgeTransport[normalizeTransport(fields[0])] {
					lines = append(lines, value)
				} else {
					lines = append(lines, kind+" "+value)
				}
			}
		}
	}
	if len(builtinTypes) > 0 {
		builtin, err := moatBuiltinWithClient(client, uniqueStrings(builtinTypes))
		if err != nil {
			return nil, fmt.Errorf("Moat built-in bridge lookup: %w", err)
		}
		for kind, values := range builtin {
			kind = normalizeTransport(kind)
			if !bridgeTransport[kind] {
				continue
			}
			if preference != "" && normalizeTransport(preference) != "auto" && kind != normalizeTransport(preference) {
				continue
			}
			for _, value := range values {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				fields := strings.Fields(value)
				if len(fields) > 0 && bridgeTransport[normalizeTransport(fields[0])] {
					lines = append(lines, value)
				} else {
					lines = append(lines, kind+" "+value)
				}
			}
		}
	}
	if len(lines) == 0 {
		builtin, err := moatBuiltinWithClient(client, transports)
		if err != nil {
			if settingsErr != nil {
				return nil, fmt.Errorf("Moat settings failed (%v); built-in lookup failed: %w", settingsErr, err)
			}
			return nil, fmt.Errorf("Moat returned no usable bridge settings; built-in lookup failed: %w", err)
		}
		for kind, values := range builtin {
			kind = normalizeTransport(kind)
			if !bridgeTransport[kind] {
				continue
			}
			for _, value := range values {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				fields := strings.Fields(value)
				if len(fields) > 0 && bridgeTransport[normalizeTransport(fields[0])] {
					lines = append(lines, value)
				} else {
					lines = append(lines, kind+" "+value)
				}
			}
		}
	}
	if len(lines) == 0 {
		return nil, errors.New("Moat did not return any bridge lines for the selected transport")
	}
	validated, err := bridgeLines(strings.Join(lines, "\n"))
	if err != nil {
		return nil, fmt.Errorf("Moat returned invalid bridge data: %w", err)
	}
	return validated, nil
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

func bridgeConfig(s Settings) (string, error) {
	var lines []string
	var err error
	switch s.BridgeMode {
	case "", "direct":
		return "", nil
	case "manual":
		lines, err = bridgeLines(s.Bridges)
	case "moat":
		lines, err = moatBridges(s.MoatCountry, s.MoatTransport)
	default:
		return "", errors.New("unknown bridge mode")
	}
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("UseBridges 1\n")
	needsPT := map[string]bool{}
	for _, line := range lines {
		fields := strings.Fields(line)
		transport := "vanilla"
		if len(fields) > 1 && bridgeTransport[normalizeTransport(fields[0])] {
			transport = normalizeTransport(fields[0])
		}
		if transport != "vanilla" {
			needsPT[transport] = true
		}
		b.WriteString("Bridge ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	// Tor's Windows Expert Bundle ships one lyrebird.exe implementing meek_lite,
	// obfs4, Snowflake and WebTunnel. Register only the transports in use.
	var transports []string
	for _, transport := range []string{"meek_lite", "obfs4", "snowflake", "webtunnel"} {
		if needsPT[transport] {
			transports = append(transports, transport)
		}
	}
	if len(transports) > 0 {
		b.WriteString("ClientTransportPlugin ")
		b.WriteString(strings.Join(transports, ","))
		b.WriteString(" exec ")
		b.WriteString(torQuote(path("components", "tor", "lyrebird.exe")))
		b.WriteByte('\n')
	}
	return b.String(), nil
}
