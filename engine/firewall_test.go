package main

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func inRemote(t *testing.T, r Rule, s string) bool {
	t.Helper()
	ip := netip.MustParseAddr(s)
	for _, part := range r.Remote {
		lo, hi, ok := strings.Cut(part, "-")
		if !ok {
			hi = lo
		}
		first, last := netip.MustParseAddr(lo), netip.MustParseAddr(hi)
		if first.IsUnspecified() || last.IsUnspecified() || first.IsLoopback() || last.IsLoopback() || first.BitLen() != last.BitLen() || first.Compare(last) > 0 {
			t.Fatal(part)
		}
		if ip.Compare(first) >= 0 && ip.Compare(last) <= 0 {
			return true
		}
	}
	return false
}

func TestFirewallRanges(t *testing.T) {
	s := Snapshot{}
	rules, err := plan(&s, []string{"1.1.1.1", "1.1.1.2", "1.1.1.1", "203.0.113.4"}, map[string][]int{"9.9.9.9": {123}})
	if err != nil || len(rules) != s.RuleCount || len(rules) != 5 {
		t.Fatal(err, rules)
	}
	v6, tcp, udp, icmp := rules[0], rules[1], rules[2], rules[3]
	if v6.Protocol != "Any" || icmp.Protocol != "ICMPv4" || strings.Join(icmp.Remote, ",") != "Any" {
		t.Fatal(rules)
	}
	for _, ip := range []string{"::2", "::ffff:192.0.2.1", "2001:db8::2", "fc00::1", "fe80::123", "ff02::1", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"} {
		if !inRemote(t, v6, ip) {
			t.Error(ip)
		}
	}
	for _, ip := range []string{"::", "::1"} {
		if inRemote(t, v6, ip) {
			t.Error(ip)
		}
	}
	for _, ip := range []string{"0.0.0.1", "1.1.1.0", "1.1.1.3", "126.255.255.255", "128.0.0.0", "192.168.0.1", "203.0.113.3", "203.0.113.5", "224.0.0.251", "255.255.255.255"} {
		if !inRemote(t, tcp, ip) || !inRemote(t, udp, ip) {
			t.Error(ip)
		}
	}
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", "127.255.255.255"} {
		if inRemote(t, tcp, ip) || inRemote(t, udp, ip) {
			t.Error(ip)
		}
	}
	if inRemote(t, tcp, "1.1.1.1") || inRemote(t, tcp, "1.1.1.2") || inRemote(t, tcp, "203.0.113.4") || inRemote(t, udp, "9.9.9.9") || !inRemote(t, tcp, "9.9.9.9") || !inRemote(t, udp, "1.1.1.1") {
		t.Fatal(rules)
	}
	for _, bad := range []string{"::1", "127.0.0.1", "not an IP", "0.0.0.0"} {
		if _, e := plan(&Snapshot{}, []string{bad}, nil); e == nil {
			t.Error(bad)
		}
	}
}

// Exercise the same script and PowerShell serialization as Windows. Mock all
// network cmdlets. The optional provider test below uses only disabled rules.
func TestFirewallScript(t *testing.T) {
	rules, e := plan(&Snapshot{}, []string{"203.0.113.4"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	const setup = `$script:created=@()
function Get-NetAdapter { [pscustomobject]@{Name='Wi-Fi'};[pscustomobject]@{Name='TSC-Tor'} }
function New-NetFirewallRule {
 param($Name,$DisplayName,$Group,$Action,$Direction,$Protocol,[string[]]$RemoteAddress,$Profile,$InterfaceAlias,$RemotePort,$ErrorAction)
 if($RemoteAddress -match '/0$' -or $RemoteAddress -match '^0\\.0\\.0\\.0-' -or !$RemoteAddress.Count){throw 'bad prefix'}
 if($Protocol -eq 'TCP' -and ($InterfaceAlias -join ',') -ne 'Wi-Fi'){throw 'wrong interface'}
 if($env:TEST_FAIL_RULE -eq $Name){throw 'mock provider rejection'}
 $script:created+=[pscustomobject]@{Name=$Name;Enabled='True';Direction=$Direction;Action=$Action}
}
function Get-NetFirewallRule { if($env:TEST_FAIL_RULE -ne 'missing'){$script:created} }
`
	const key = "test-firewall"
	scripts[key] = setup + scripts["firewall"]
	defer delete(scripts, key)
	for _, fail := range []string{"", "TSC-Go-3-0", "TSC-Go-3-2", "missing"} {
		t.Setenv("TEST_FAIL_RULE", fail)
		_, err := ps(key, rules)
		if fail == "" && err != nil || fail != "" && err == nil {
			t.Fatal(fail, err)
		}
		if strings.HasPrefix(fail, "TSC") && (!strings.Contains(err.Error(), fail) || strings.Contains(err.Error(), "CLIXML") || !strings.Contains(err.Error(), "mock provider rejection")) {
			t.Fatal(err)
		}
	}
}

// On a disposable Windows runner, ask the actual NetSecurity provider to
// validate disabled, nonpersistent rules. No network sessions are opened.
func TestWindowsFirewallProvider(t *testing.T) {
	if os.Getenv("PRIVACIER_TEST_NETSECURITY") != "1" {
		t.Skip("optional isolated Windows runner")
	}
	for _, snow := range []bool{false, true} {
		rules, e := plan(&Snapshot{}, []string{"203.0.113.4", "198.51.100.4"}, map[string][]int{"9.9.9.9": {123}}, snow)
		if e != nil {
			t.Fatal(e)
		}
		raw, _ := json.Marshal(rules)
		code := `$ErrorActionPreference='Stop'
$x=ConvertFrom-Json -InputObject $env:TEST_RULES
$group='Privacier-validation-'+[guid]::NewGuid().ToString('N')
try {
 foreach($rule in $x){
  $params=@{Name=[guid]::NewGuid().ToString('N');Group=$group;DisplayName=$group;Direction='Outbound';Action='Block';Protocol=$rule.Protocol;RemoteAddress=[string[]]$rule.Remote;Profile='Any';Enabled='False';PolicyStore='ActiveStore'}
  if($rule.Ports){$params.RemotePort=[string[]]$rule.Ports}
  New-NetFirewallRule @params | Out-Null
 }
} finally {
 Get-NetFirewallRule -PolicyStore ActiveStore -Group $group -ErrorAction SilentlyContinue | Remove-NetFirewallRule -Confirm:$false
}`
		cmd := exec.Command(system("WindowsPowerShell/v1.0/powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", code)
		cmd.Env = append(os.Environ(), fmt.Sprintf("TEST_RULES=%s", raw))
		if raw, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(string(raw), e)
		}
	}
}
