package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

func lock() (func(), error) {
	k := syscall.NewLazyDLL("kernel32.dll")
	name, _ := syscall.UTF16PtrFromString("Global\\TorSystemController.SingleInstance")
	h, _, err := k.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 || err == syscall.Errno(183) {
		return nil, errors.New("Another controller is running or the session lock is unavailable")
	}
	return func() { syscall.CloseHandle(syscall.Handle(h)) }, nil
}
func system(name string) string { return filepath.Join(os.Getenv("SystemRoot"), "System32", name) }
func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

// Only fixed scripts can be selected. Values travel as JSON, never as command text.
func ps(action string, input any) (string, error) {
	return psContext(context.Background(), action, input)
}
func psContext(parent context.Context, action string, input any) (string, error) {
	script, ok := scripts[action]
	if !ok {
		return "", errors.New("unknown Windows operation")
	}
	if input == nil {
		input = map[string]string{}
	}
	data, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	script = `$ErrorActionPreference='Stop'
$ProgressPreference='SilentlyContinue'
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$x=ConvertFrom-Json -InputObject $env:TSC_INPUT
` + script
	units := utf16.Encode([]rune(script))
	raw := make([]byte, len(units)*2)
	for i, n := range units {
		binary.LittleEndian.PutUint16(raw[i*2:], n)
	}
	ctx, cancel := context.WithTimeout(parent, 75*time.Second)
	defer cancel()
	cmd := hidden(exec.CommandContext(ctx, system("WindowsPowerShell/v1.0/powershell.exe"), "-NoProfile", "-NonInteractive", "-OutputFormat", "Text", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw)))
	cmd.Env = append(os.Environ(), "TSC_INPUT="+string(data))
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s: %w", action, ctx.Err())
		}
		msg := strings.TrimSpace(strings.TrimPrefix(string(output), "\ufeff"))
		if msg != "" {
			return "", fmt.Errorf("%s: %s", action, strings.Join(strings.Fields(msg), " "))
		}
		return "", fmt.Errorf("%s: %w", action, err)
	}
	return strings.TrimSpace(strings.TrimPrefix(string(output), "\ufeff")), nil
}
func showError(err error) { _, _ = ps("message", err.Error()) }
func shortcuts(enabled, browsers bool) error {
	_, err := ps("links", map[string]any{"Root": home, "Enabled": enabled, "Browsers": browsers})
	return err
}

const chooseAdapter = `$choices=@()
foreach($a in $adapters){
 $ip=Get-NetIPInterface -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue
 if(!$ip){continue}
 $guid=([guid]$a.InterfaceGuid).ToString('B')
 if(!$a.HardwareInterface -or $a.Name -match 'wintun|wireguard|loopback|virtualbox|vmware|hyper-v|tailscale|zerotier'){continue}
 foreach($r in $routes){
  if($r.InterfaceIndex -eq $a.ifIndex -and $r.DestinationPrefix -eq '0.0.0.0/0' -and $r.NextHop -ne '0.0.0.0'){
   $choices+=[pscustomobject]@{Guid=$guid;Name=$a.Name;Index=$a.ifIndex;Gateway=$r.NextHop;Metric=([int]$ip.InterfaceMetric+[int]$r.RouteMetric)}
  }
 }
}
$best=$choices | Sort-Object Metric,Guid,Gateway | Select-Object -First 1
$preferred=$choices | Where-Object Name -eq $requested | Sort-Object Metric,Guid,Gateway | Select-Object -First 1
if($preferred){$best=$preferred}
if(!$best){throw 'No physical adapter with an IPv4 gateway'}
`

var scripts = map[string]string{
	"admin":    `if(!([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)){throw 'Administrator privileges required'}`,
	"identity": `([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)`,
	"message":  `Add-Type -AssemblyName System.Windows.Forms; [Windows.Forms.MessageBox]::Show([string]$x,'Privacier') | Out-Null`,
	"links": `$shell=New-Object -ComObject WScript.Shell
function Link($folder,$name,$target,$arguments){
 $file=Join-Path ($shell.SpecialFolders.Item($folder)) ($name+'.lnk')
 $link=$shell.CreateShortcut($file)
 $link.TargetPath=Join-Path $x.Root $target
 $link.Arguments=$arguments
 $link.WorkingDirectory=$x.Root
 $link.Save()
}
if($x.Browsers){
 foreach($browser in 'Firefox','Chrome','Brave','Edge'){Link 'Desktop' ('Privacier - '+$browser) 'tsc-engine.exe' ('browser '+$browser)}
 Link 'Desktop' 'Privacier - Tor Browser' 'tsc-engine.exe' 'browser TorBrowser'
 $old=Join-Path ($shell.SpecialFolders.Item('Desktop')) 'Privacier - Brave Tor.lnk'
 if(Test-Path -LiteralPath $old){
  $prior=$shell.CreateShortcut($old)
  if($prior.TargetPath -eq (Join-Path $x.Root 'tsc-engine.exe') -and $prior.Arguments -eq 'browser BraveTor'){Remove-Item -LiteralPath $old}
 }
 Link 'Desktop' 'Privacier - Manual' 'Privacier.exe' '--manual'
 Link 'Desktop' 'Privacier - Repair' 'Privacier.exe' '--repair'
}elseif($x.Enabled){Link 'Startup' 'Privacier' 'Privacier.exe' ''}
else{$p=Join-Path ($shell.SpecialFolders.Item('Startup')) 'Privacier.lnk';if(Test-Path -LiteralPath $p){Remove-Item -LiteralPath $p}}`,
	"diagnostics": `Get-NetIPConfiguration | Select-Object InterfaceAlias,@{Name='IPv4';Expression={$_.IPv4Address.IPAddress -join ','}} | Format-Table -AutoSize | Out-String
Get-NetAdapter | Format-Table Name,Status,LinkSpeed | Out-String
Get-DnsClientServerAddress -AddressFamily IPv4 | Format-Table InterfaceAlias,ServerAddresses | Out-String
$activePolicy=@(Get-DnsClientNrptPolicy -Effective | Where-Object { $_.Namespace })
$localDNS=@($activePolicy | Where-Object { ($_.Namespace -join ',') -eq '.' -and ($_.NameServers -join ',') -eq '127.0.0.1' })
'Windows DNS (NRPT) - rules: '+$activePolicy.Count+' - root to 127.0.0.1: '+$localDNS.Count
Get-Process -Name tor,xray,tun2socks -ErrorAction SilentlyContinue | Format-Table Name,Id | Out-String
Get-NetRoute -AddressFamily IPv6 -ErrorAction SilentlyContinue | Where-Object DestinationPrefix -eq '::/0' | Format-Table InterfaceAlias,NextHop | Out-String
Get-NetRoute -AddressFamily IPv4 | Where-Object DestinationPrefix -in '0.0.0.0/0','0.0.0.0/1','128.0.0.0/1' | Format-Table InterfaceAlias,DestinationPrefix,NextHop,RouteMetric | Out-String`,
	"snapshot": dnsPolicyFunctions + `Assert-PrivacierPolicyAvailable
$adapters=@(Get-NetAdapter | Where-Object Status -eq 'Up')
if($adapters.Name -contains 'TSC-Tor'){throw 'TSC-Tor is already in use'}
if(Get-NetFirewallRule -Group 'TSC-Session-v2' -ErrorAction SilentlyContinue){throw 'Import the previous Python session before connecting'}
if(Get-NetFirewallRule -Group 'TSC-Go-3' -ErrorAction SilentlyContinue){throw 'Previous firewall rules found'}
if(Get-NetFirewallRule -Group 'Privacier-Tor-Relay' -ErrorAction SilentlyContinue){throw 'Stop the Tor node before starting the VPN tunnel'}
if(Get-NetFirewallProfile -PolicyStore ActiveStore | Where-Object Enabled -ne 'True'){throw 'Enable Windows Firewall'}
$routes=@(Get-NetRoute -AddressFamily IPv4)
$dns=@()
foreach($a in $adapters){
 $ip=Get-NetIPInterface -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue
 if(!$ip){continue}
 $guid=([guid]$a.InterfaceGuid).ToString('B')
 $reg=Get-ItemProperty -LiteralPath ('HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\'+$guid)
 $dns+=[pscustomobject]@{Guid=$guid;Static=[string]$reg.NameServer}
}
$requested=$x
` + chooseAdapter + `
[pscustomobject]@{Physical=$best;DNS=$dns;Prefixes=@($routes.DestinationPrefix)}|ConvertTo-Json -Depth 6 -Compress`,
	"running": `foreach($id in @($x)){Get-Process -Id ([int]$id) -ErrorAction Stop | Out-Null}`,
	"tor-dns-owner": `$endpoints=@(Get-NetUDPEndpoint -LocalPort 9053 -LocalAddress '127.0.0.1' -ErrorAction Stop)
if($endpoints.Count -ne 1 -or [int]$endpoints[0].OwningProcess -ne [int]$x){throw 'Unexpected Tor DNS listener owner'}`,
	"proxy-owner": `$listen=@(Get-NetTCPConnection -LocalAddress '127.0.0.1' -LocalPort ([int]$x.Port) -State Listen -ErrorAction Stop)
if($listen.Count -ne 1 -or [int]$listen[0].OwningProcess -ne [int]$x.Process){throw 'Unexpected SOCKS listener owner'}`,
    "peers": `$ids=@([int]$x.TorPID)
$ptPaths=@($x.PTPaths | ForEach-Object {[string]$_})
$pt=Get-CimInstance Win32_Process | Where-Object {$_.ExecutablePath -and $_.ExecutablePath -in $ptPaths}
$ids+=@($pt | Select-Object -ExpandProperty ProcessId)
$peers=@()
foreach($id in $ids){$peers+=@(Get-NetTCPConnection -OwningProcess $id -State Established -ErrorAction SilentlyContinue | Select-Object -ExpandProperty RemoteAddress)}
ConvertTo-Json -InputObject @($peers | Select-Object -Unique) -Compress`,
	"adapter": `$a=Get-NetAdapter -Name 'TSC-Tor' -ErrorAction SilentlyContinue
if($a -and $a.Status -eq 'Up'){([guid]$a.InterfaceGuid).ToString('B')}`,
	"configure": `$a=Get-NetAdapter -Name 'TSC-Tor'
if(([guid]$a.InterfaceGuid).ToString('B') -ne $x){throw 'Tunnel adapter changed'}
Set-NetIPInterface -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -Dhcp Disabled
if(!(Get-NetIPAddress -InterfaceIndex $a.ifIndex -IPAddress '198.18.254.1' -ErrorAction SilentlyContinue)){
 New-NetIPAddress -InterfaceIndex $a.ifIndex -IPAddress '198.18.254.1' -PrefixLength 24 -PolicyStore ActiveStore | Out-Null
}`,
	"node-preflight": `foreach($group in 'TSC-Session-v2','TSC-Go-3'){
 if(Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue){throw 'A previous Privacier VPN firewall session still exists. Run recovery before starting a Tor node.'}
}
if(Get-NetFirewallRule -Group 'Privacier-Tor-Relay' -ErrorAction SilentlyContinue){throw 'Privacier Tor node firewall rules already exist; recover the previous node before starting another.'}
`,
	"relay-firewall": `$group='Privacier-Tor-Relay'
if($x.Remove){
 Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue | Remove-NetFirewallRule
 if(Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue){throw 'Privacier relay firewall cleanup failed'}
}else{
 if(Get-NetFirewallProfile -PolicyStore ActiveStore | Where-Object Enabled -ne 'True'){throw 'Enable Windows Firewall before starting a Tor node'}
 $or=[int]$x.ORPort
 if($or -lt 1 -or $or -gt 65535){throw 'Invalid ORPort'}
 if(Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue){throw 'Privacier relay firewall rules already exist'}
 New-NetFirewallRule -Name 'Privacier-Tor-ORPort' -DisplayName 'Privacier Tor ORPort' -Group $group -Direction Inbound -Action Allow -Protocol TCP -LocalPort $or -Program ([string]$x.TorExe) -Profile Any -EdgeTraversalPolicy Block | Out-Null
 New-NetFirewallRule -Name 'Privacier-Tor-Outbound' -DisplayName 'Privacier Tor outbound' -Group $group -Direction Outbound -Action Allow -Protocol TCP -Program ([string]$x.TorExe) -Profile Any | Out-Null
 if($x.Bridge){
  $pt=[int]$x.Obfs4Port
  if($pt -lt 1 -or $pt -gt 65535 -or $pt -eq $or){throw 'Invalid obfs4 port'}
  New-NetFirewallRule -Name 'Privacier-Tor-obfs4' -DisplayName 'Privacier Tor obfs4' -Group $group -Direction Inbound -Action Allow -Protocol TCP -LocalPort $pt -Program ([string]$x.PTExe) -Profile Any -EdgeTraversalPolicy Block | Out-Null
  New-NetFirewallRule -Name 'Privacier-Tor-PT-Outbound' -DisplayName 'Privacier transport outbound' -Group $group -Direction Outbound -Action Allow -Protocol TCP -Program ([string]$x.PTExe) -Profile Any | Out-Null
 }
} `,
	"firewall": `$links=@(Get-NetAdapter | Where-Object Name -ne 'TSC-Tor' | Select-Object -ExpandProperty Name)
if(!$links.Count){throw 'No physical link'}
$i=0
foreach($rule in $x){
 $params=@{Name="TSC-Go-3-$i";DisplayName="TSC session $i";Group='TSC-Go-3';Action='Block';Direction='Outbound';Protocol=$rule.Protocol;RemoteAddress=[string[]]$rule.Remote;Profile='Any'}
 if($rule.Protocol -eq 'TCP'){$params.InterfaceAlias=$links}
 if($rule.Ports){$params.RemotePort=[string[]]$rule.Ports}
 try {
  New-NetFirewallRule @params -ErrorAction Stop | Out-Null
 } catch {
  # Report the exact rule without putting peer IPs into diagnostics.
  $why=($_.Exception.Message -split '[\r\n]')[0]
  $scope=if($i -eq 0){'IPv6'}else{'IPv4 / '+$rule.Protocol}
  [Console]::Error.WriteLine(("TSC-Go-3-{0} ({1}) - {2}" -f $i,$scope,$why))
  exit 1
 }
 $i++
}
$installed=@(Get-NetFirewallRule -PolicyStore ActiveStore -Group 'TSC-Go-3' -ErrorAction Stop | Where-Object {$_.Enabled -eq 'True' -and $_.Action -eq 'Block' -and $_.Direction -eq 'Outbound'})
if(!$i -or $installed.Count -ne $i){throw 'Incomplete Windows Firewall protection'}
foreach($n in 0..($i-1)){if("TSC-Go-3-$n" -notin $installed.Name){throw "Missing TSC-Go-3-$n"}}`,
	"activate": dnsPolicyFunctions + `$adapters=Get-NetAdapter
foreach($r in $x.Routes){
 $a=$adapters | Where-Object {([guid]$_.InterfaceGuid).ToString('B') -eq $r.Guid}
 if(!$a){throw 'Adapter missing'}
 New-NetRoute -InterfaceIndex $a.ifIndex -DestinationPrefix $r.Prefix -NextHop $r.Hop -RouteMetric 7 -PolicyStore ActiveStore | Out-Null
}
foreach($guid in @($x.DNS.Guid)+@($x.Tunnel)){
 $a=$adapters | Where-Object {([guid]$_.InterfaceGuid).ToString('B') -eq $guid}
 if(!$a){throw 'DNS adapter missing'}
 $v4=Get-DnsClientServerAddress -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -ErrorAction Stop
 if(!$v4){throw 'Cannot set the adapter DNS address'}
 $v4 | Set-DnsClientServerAddress -ServerAddresses '127.0.0.1' -ErrorAction Stop
}
` + installDNSPolicy,
	"onion-dns": `[System.Net.Dns]::GetHostAddresses([string]$x.Host) | Where-Object AddressFamily -eq 'InterNetwork' | ForEach-Object { $_.IPAddressToString }`,
	"system-dns": `[System.Net.Dns]::GetHostAddresses('check.torproject.org.') | Where-Object AddressFamily -eq 'InterNetwork' | ForEach-Object { $_.IPAddressToString }`,
	"verify": dnsPolicyFunctions + `if(!(Test-PrivacierPolicy)){throw 'Windows DNS policy changed or stopped applying'}
if(Get-NetFirewallProfile -PolicyStore ActiveStore | Where-Object Enabled -ne 'True'){throw 'Firewall disabled'}
$r=@(Get-NetFirewallRule -PolicyStore ActiveStore -Group 'TSC-Go-3' | Where-Object {$_.Enabled -eq 'True' -and $_.Action -eq 'Block'})
if($r.Count -ne $x.RuleCount){throw 'Firewall rules changed'}
$all=Get-NetAdapter
$required=@($x.DNS.Guid)+@($x.Tunnel)
$verified=@()
foreach($a in @($all | Where-Object Status -eq 'Up')){
 $id=([guid]$a.InterfaceGuid).ToString('B')
 $s=Get-DnsClientServerAddress -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue
 if(!$s){
  if($id -in $required -or (Get-NetIPInterface -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue)){throw 'Missing DNS adapter'}
  continue
 }
 if(($s.ServerAddresses -join ',') -ne '127.0.0.1' -or $id -notin $required){throw 'DNS or adapters changed'}
 $verified+=$id
}
if($x.Tunnel -notin $verified -or $x.Physical.Guid -notin $verified){throw 'Missing tunnel or physical DNS'}
$routes=Get-NetRoute -AddressFamily IPv4
if($x.TorDNS){
 $tun=$all | Where-Object {([guid]$_.InterfaceGuid).ToString('B') -eq $x.Tunnel}
 if(!$tun -or ($routes | Where-Object { $_.DestinationPrefix -like '198.19.*' -and [int]($_.DestinationPrefix.Split('/')[1]) -ge 16 -and $_.InterfaceIndex -ne $tun.ifIndex })){
  throw 'Conflicting Windows route for Tor DNS virtual addresses'
 }
}
$adapters=@($all | Where-Object Status -eq 'Up')
$requested=$x.Requested
` + chooseAdapter + `
if($best.Guid -ne $x.Physical.Guid -or $best.Gateway -ne $x.Physical.Gateway -or $best.Index -ne $x.Physical.Index){throw 'Preferred interface changed. Disconnect and reconnect.'}
$physical=$all | Where-Object {([guid]$_.InterfaceGuid).ToString('B') -eq $x.Physical.Guid}
if(!$physical -or $physical.Name -ne $x.Physical.Name -or !($routes | Where-Object {$_.DestinationPrefix -eq '0.0.0.0/0' -and $_.InterfaceIndex -eq $physical.ifIndex -and $_.NextHop -eq $x.Physical.Gateway})){throw 'Physical interface or gateway changed'}
foreach($route in $x.Routes){
 $a=$all | Where-Object {([guid]$_.InterfaceGuid).ToString('B') -eq $route.Guid}
 if(!$a -or $a.Status -ne 'Up' -or !($routes | Where-Object {$_.DestinationPrefix -eq $route.Prefix -and $_.InterfaceIndex -eq $a.ifIndex -and $_.NextHop -eq $route.Hop})){throw 'Routes changed'}
}`,
	"restore": dnsPolicyFunctions + restoreDNSPolicy + `$all=Get-NetAdapter -IncludeHidden
foreach($r in $x.Routes){
 $a=$all | Where-Object {([guid]$_.InterfaceGuid).ToString('B') -eq $r.Guid}
 if($a){
  Get-NetRoute -PolicyStore ActiveStore -AddressFamily IPv4 | Where-Object {$_.InterfaceIndex -eq $a.ifIndex -and $_.DestinationPrefix -eq $r.Prefix -and $_.NextHop -eq $r.Hop -and $_.RouteMetric -eq 7} | Remove-NetRoute -Confirm:$false
 }
}
foreach($d in $x.DNS){
 $a=$all | Where-Object {([guid]$_.InterfaceGuid).ToString('B') -eq $d.Guid}
 if(!$a){throw 'Reconnect the original network adapter and retry recovery'}
 $s=Get-DnsClientServerAddress -InterfaceIndex $a.ifIndex -AddressFamily IPv4
 if(($s.ServerAddresses -join ',') -eq '127.0.0.1'){
  if($d.Static){$s | Set-DnsClientServerAddress -ServerAddresses @($d.Static -split '[,;\s]+' | Where-Object {$_})}
  else{$s | Set-DnsClientServerAddress -ResetServerAddresses}
 }
}
Clear-DnsClientCache
$group='TSC-Go-3'
if($x.Legacy){$group='TSC-Session-v2'}
if(!$x.Legacy -or $x.Firewall){
 Get-NetFirewallRule | Where-Object Group -eq $group | Remove-NetFirewallRule
 if(Get-NetFirewallRule | Where-Object Group -eq $group){throw 'Firewall cleanup failed'}
}`,
	"orphans": `Get-CimInstance Win32_Process | Where-Object {$_.ExecutablePath -and $_.ExecutablePath -in $x} | ForEach-Object {Stop-Process -Id $_.ProcessId -Force}`,
}
