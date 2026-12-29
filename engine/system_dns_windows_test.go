package main

import (
	"strings"
	"testing"
)

func TestOnionNetworkRoute(t *testing.T) {
	for _, mode := range []string{"tor", "xray-tor"} {
		cfg := torConfig(Settings{RouteMode: mode})
		for _, want := range []string{"VirtualAddrNetworkIPv4 "+onionNetwork, "AutomapHostsSuffixes .onion", "SocksPort 127.0.0.1:9050", "DNSPort 127.0.0.1:9053"} {
			if !strings.Contains(cfg, want) {
				t.Fatalf("%s missing %s", mode, want)
			}
		}
	}
	s := Snapshot{Tunnel: "tun", Prefixes: []string{"0.0.0.0/0", "198.18.254.0/24"}}
	if err := planOnionNetwork(&s); err != nil || len(s.Routes) != 1 ||
		s.Routes[0] != (Route{"tun", onionNetwork, "0.0.0.0"}) {
		t.Fatal(s.Routes, err)
	}
	for _, prefix := range []string{"198.19.0.0/16", "198.19.0.0/24", "198.19.55.42/32"} {
		s := Snapshot{Tunnel: "tun", Prefixes: []string{prefix}}
		if planOnionNetwork(&s) == nil || len(s.Routes) != 0 {
			t.Fatal("allowed competing route", prefix)
		}
		s.Prefixes = nil
		s.Routes = []Route{{"physical", prefix, "192.168.0.1"}}
		if planOnionNetwork(&s) == nil || len(s.Routes) != 1 {
			t.Fatal("allowed physical exception", prefix)
		}
	}
}

func TestWindowsDNSProbeResults(t *testing.T) {
	if err := checkSystemAddresses("1.1.1.1\r\n8.8.8.8"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "no response", "127.0.0.1", "192.168.1.1", "198.19.0.2", "1.1.1.1\n::1"} {
		if checkSystemAddresses(text) == nil {
			t.Fatal("accepted", text)
		}
	}
}

// All DNS cmdlets are replaced locally. Running Compile.cmd never touches the
// test machine's NRPT, cache or adapters.
func TestDNSPolicyInstallAndRestore(t *testing.T) {
	marker, err := newDNSMarker()
	if err != nil {
		t.Fatal(err)
	}
	const mock = `
$script:rules=@()
$script:flushed=0
function Get-DnsClientNrptRule { param($ErrorAction) $script:rules }
function Get-DnsClientNrptPolicy { param([switch]$Effective,$ErrorAction)
 if(!$Effective){throw 'missing Effective'}
 $script:rules
}
function Add-DnsClientNrptRule { param($Namespace,$NameServers,$DisplayName,$Comment,$ErrorAction)
 if($Namespace -ne '.' -or $NameServers -ne '127.0.0.1' -or $Comment -cne $x.DNSMarker){throw 'wrong DNS scope'}
 $script:rules+= [pscustomobject]@{Namespace=@($Namespace);NameServers=@($NameServers);Name='session';DisplayName=$DisplayName;Comment=$Comment}
}
function Remove-DnsClientNrptRule { param($Name,[switch]$Force,$ErrorAction)
 if($Name -ne 'session' -or !$Force){throw 'wrong rule removal'}
 $script:rules=@($script:rules | Where-Object { $_.Name -ne $Name })
}
function Clear-DnsClientCache { $script:flushed++ }
`
	const key = "test-system-dns"
	scripts[key] = mock + dnsPolicyFunctions + installDNSPolicy + `
if(!(Test-PrivacierPolicy) -or $script:flushed -ne 1){throw 'missing system rule'}
$script:rules+=[pscustomobject]@{Name='other';Namespace=@('.corp');NameServers=@('192.0.2.3');Comment='external'}
if(Test-PrivacierPolicy){throw 'conflict ignored'}
$refused=$false
try {Assert-PrivacierPolicyAvailable} catch {$refused=$true}
if(!$refused){throw 'overwriting another policy'}
` + restoreDNSPolicy + restoreDNSPolicy + `
if($script:rules.Count -ne 1 -or $script:rules[0].Name -ne 'other' -or $script:flushed -ne 2){throw 'recovery was not scoped or idempotent'}
$script:rules[0].Comment=$x.DNSMarker
$refused=$false
try {
` + restoreDNSPolicy + `
} catch {$refused=$true}
if(!$refused -or $script:rules.Count -ne 1){throw 'modified policy removed'}
`
	defer delete(scripts, key)
	if _, err = ps(key, Snapshot{DNSMarker: marker}); err != nil {
		t.Fatal(err)
	}
}

// Exercise the Tor path using mock cmdlets. Windows DNS stays untouched.
func TestTorExitKeepsAdapterResolution(t *testing.T) {
	const name="test-tor-adapter-dns"
	mark,err:=newDNSMarker()
	if err!=nil {t.Fatal(err)}
	scripts[name]=`
$script:flushed=0
$script:external=$false
function Clear-DnsClientCache { $script:flushed++ }
function Get-DnsClientNrptRule { param($ErrorAction) }
function Get-DnsClientNrptPolicy { param([switch]$Effective,$ErrorAction)
 if($script:external){[pscustomobject]@{Namespace=@('.corp')}}
}
function Add-DnsClientNrptRule { throw 'Unexpected change to NRPT' }
function Remove-DnsClientNrptRule { throw 'Unexpected removal from NRPT' }
`+dnsPolicyFunctions+installDNSPolicy+`
if(!(Test-PrivacierPolicy) -or $script:flushed -ne 1){throw 'adapter-only DNS not effective'}
$script:external=$true
if(Test-PrivacierPolicy){throw 'policy conflict not detected'}
`+restoreDNSPolicy
	defer delete(scripts,name)
	if _,err:=ps(name,Snapshot{TorDNS:true,DNSMarker:mark});err!=nil {t.Fatal(err)}
}
