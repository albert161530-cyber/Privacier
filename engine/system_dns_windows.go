package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

const onionNetwork = "198.19.0.0/16"

// Save the ownership marker in the transaction snapshot before installing the
// rule. A crash between Add-DnsClientNrptRule and its return is recoverable.
func newDNSMarker() (string, error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("Privacier-DNS-%x", token), nil
}

// The same Tor instance assigns these addresses and consumes them at SOCKS.
// A more specific route (including any direct exception) must not divert them.
func planOnionNetwork(s *Snapshot) error {
	block := netip.MustParsePrefix(onionNetwork)
	conflict := func(raw string) bool {
		p, err := netip.ParsePrefix(raw)
		return err != nil || (p.Bits() >= block.Bits() && block.Overlaps(p))
	}
	for _, existing := range s.Prefixes {
		if conflict(existing) {
			return fmt.Errorf("Tor DNS virtual network conflicts with existing route %s", existing)
		}
	}
	for _, route := range s.Routes {
		if conflict(route.Prefix) {
			return fmt.Errorf("Tor DNS virtual network conflicts with exception %s", route.Prefix)
		}
	}
	s.Routes = append(s.Routes, Route{s.Tunnel, onionNetwork, "0.0.0.0"})
	return nil
}

// Use the Windows resolver as a normal .NET application does. No -Server,
// custom resolver or proxy is passed. curl then performs a separate request.
func checkSystemDNS(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 14*time.Second)
	defer cancel()
	raw, err := psContext(ctx, "system-dns", nil)
	if err != nil {
		return &temporaryProbe{fmt.Errorf("Windows DNS (.NET): %w", err)}
	}
	return checkSystemAddresses(raw)
}

func checkSystemAddresses(raw string) error {
	addresses := strings.Fields(raw)
	if len(addresses) == 0 {
		return &temporaryProbe{fmt.Errorf("Windows DNS (.NET): no IPv4 answer")}
	}
	for _, value := range addresses {
		ip, err := netip.ParseAddr(value)
		if err != nil || !publicUDP(ip) {
			return fmt.Errorf("Windows DNS (.NET): non-public or invalid IPv4 answer for the exit check")
		}
	}
	return nil
}

// Tor exits use the adapter DNS path directly, as before the NRPT change.
// A root NRPT rule can change which resolver an already-running browser uses.
// Xray exits retain the root rule. Restore also understands older Tor snapshots.
// Never replace a rule belonging to another VPN or administrator.
const dnsPolicyFunctions = `
function Get-PrivacierEffectivePolicy {
 @(Get-DnsClientNrptPolicy -Effective -ErrorAction Stop | Where-Object { $_.Namespace })
}
function Test-PrivacierTarget($rule) {
 return (($rule.Namespace -join ',') -eq '.' -and ($rule.NameServers -join ',') -eq '127.0.0.1')
}
function Get-PrivacierOwnedRule {
 if(([string]$x.DNSMarker) -cnotmatch '^Privacier-DNS-[0-9a-f]{32}$'){throw 'Invalid Privacier DNS recovery marker'}
 @(Get-DnsClientNrptRule -ErrorAction Stop | Where-Object { $_.Comment -ceq $x.DNSMarker })
}
function Assert-PrivacierRule($rule) {
 if($rule.DisplayName -cne 'Privacier system DNS' -or !(Test-PrivacierTarget $rule) -or !$rule.Name){
  throw 'Privacier DNS rule was externally modified. Check the local NRPT before recovery.'
 }
}
function Test-PrivacierPolicy {
 $effective=@(Get-PrivacierEffectivePolicy)
 if($x.TorDNS){
  return ($effective.Count -eq 0 -and @(Get-DnsClientNrptRule -ErrorAction Stop).Count -eq 0)
 }
 if($effective.Count -ne 1 -or !(Test-PrivacierTarget $effective[0])){return $false}
 $owned=@(Get-PrivacierOwnedRule)
 if($owned.Count -ne 1){return $false}
 Assert-PrivacierRule $owned[0]
 return $true
}
function Assert-PrivacierPolicyAvailable {
 if(@(Get-PrivacierEffectivePolicy).Count -or @(Get-DnsClientNrptRule -ErrorAction Stop).Count){
  throw 'Windows already has an NRPT DNS policy. Privacier will not replace it. Check Diagnostics for other VPN or administrator rules.'
 }
}
`

const installDNSPolicy = `
Assert-PrivacierPolicyAvailable
$null=Get-PrivacierOwnedRule
if(!$x.TorDNS){
 Add-DnsClientNrptRule -Namespace '.' -NameServers '127.0.0.1' -DisplayName 'Privacier system DNS' -Comment $x.DNSMarker -ErrorAction Stop | Out-Null
}
Clear-DnsClientCache
for($attempt=0;$attempt -lt 20;$attempt++){
 if(Test-PrivacierPolicy){break}
 Start-Sleep -Milliseconds 250
}
if($attempt -ge 20){throw 'Windows did not activate the expected Privacier DNS configuration'}
`

const restoreDNSPolicy = `
if(!$x.Legacy -and $x.DNSMarker){
 $owned=@(Get-PrivacierOwnedRule)
 if($owned.Count -gt 1){throw 'Ambiguous Privacier DNS rule'}
 if($owned.Count -eq 1){
  Assert-PrivacierRule $owned[0]
  Remove-DnsClientNrptRule -Name $owned[0].Name -Force -ErrorAction Stop
  if(@(Get-PrivacierOwnedRule).Count){throw 'Could not remove the Privacier DNS rule'}
  Clear-DnsClientCache
 }
}
`

// Probe one known service without opening it. Test the local listener before
// testing Windows so a policy failure is distinguishable from a mapping error.
const onionProbeHost = "2gzyxa5ihm7nsggfxnu52rck2vv4rvmdlkiu3zzui5du4xyclen53wid.onion"

func localOnionProbe(send dnsExchange) (netip.Addr, bool) {
	q,err:=onionQuestion(onionProbeHost)
	if err!=nil {return netip.Addr{},false}
	b, err := send(listener, q)
	if err != nil || len(b)<len(q) || b[2]!=0x81 || b[3]&15!=0 ||
		!bytes.Equal(b[:2], q[:2]) || !bytes.Equal(b[4:6], q[4:6]) ||
		!bytes.EqualFold(b[12:len(q)], q[12:]) || !virtualOnionAnswer(q,b) {
		return netip.Addr{}, false
	}
	return netip.AddrFrom4([4]byte(b[len(b)-4:])), true
}

func matchesOnionResult(raw string, expected netip.Addr) bool {
	values := strings.Fields(raw)
	if len(values)==0 || !netip.MustParsePrefix(onionNetwork).Contains(expected) {
		return false
	}
	for _, value := range values {
		if ip,err := netip.ParseAddr(value); err!=nil || ip!=expected {
			return false
		}
	}
	return true
}

func checkOnionDNS(parent context.Context) string {
	expected, ok := localOnionProbe(func(dest string, q []byte) ([]byte, error) {
		return exchangeTimeout(dest, q, 4*time.Second)
	})
	if !ok { return "onion_mapping_problem" }
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	for attempt:=0; attempt<2; attempt++ {
		if attempt>0 {
			select {
			case <-ctx.Done(): return "onion_dns_problem"
			case <-time.After(250*time.Millisecond):
			}
		}
		raw, err := psContext(ctx, "onion-dns", map[string]string{"Host":onionProbeHost})
		if err==nil && matchesOnionResult(raw, expected) { return "onion_dns_ok" }
	}
	return "onion_dns_problem"
}


// Only the session owner reports successful, current-generation checks.
// Never include destination names or browser history in the report.
func (s *Session) reportOnionDNS(status string) {
	if status=="" || !s.snapshot.TorDNS || s.dns==nil || s.dns.stats==nil {return}
	if status!=s.onionStatus {
		log.Print("Onion DNS check: ",status)
		s.onionStatus=status
	}
	v:=s.dns.stats
	updateNotice(status,fmt.Sprintf(".onion A  %d    |    DNSPort  %d    MAPADDRESS  %d    SERVFAIL  %d",
		v.requests.Load(),v.port.Load(),v.control.Load(),v.failed.Load()))
}
