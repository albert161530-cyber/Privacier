package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// WFP objects are machine-wide. Never infer their presence from a settings file.
type guardAPI struct{ policy, seal, permit *syscall.Proc }

var api guardAPI
var guardMu sync.Mutex
var latched bool

func loadGuard() error {
	dll, e := syscall.LoadDLL(asset("privacier-wfp.dll"))
	if e != nil {
		return e
	}
	if api.policy, e = dll.FindProc("GuardPolicy"); e != nil {
		return e
	}
	if api.seal, e = dll.FindProc("GuardSeal"); e != nil {
		return e
	}
	api.permit, e = dll.FindProc("GuardPermitScoped")
	return e
}
func policy(op uintptr) (uint32, error) {
	var n uint32
	r, _, _ := api.policy.Call(op, uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return 0, fmt.Errorf("WFP policy error 0x%08x", r)
	}
	return n, nil
}
func seal() error {
	r, _, _ := api.seal.Call()
	if r != 0 {
		return fmt.Errorf("WFP permission removal error 0x%08x", r)
	}
	return nil
}
func ensureBlocks() error {
	n, e := policy(1)
	if e != nil {
		return e
	}
	if n != 4 {
		return errors.New("WFP filters incomplete")
	}
	return nil
}
func lockTraffic() error {
	guardMu.Lock()
	defer guardMu.Unlock()
	latched = true
	a := seal()
	b := ensureBlocks()
	return errors.Join(a, b)
}
func unlockTraffic() error {
	guardMu.Lock()
	defer guardMu.Unlock()
	if err := seal(); err != nil {
		return err
	}
	if _, err := policy(0); err != nil {
		return err
	}
	latched = false
	return nil
}
func isLatched() bool { guardMu.Lock(); defer guardMu.Unlock(); return latched }
func networkGUID(s string) (syscall.GUID, error) {
	var g syscall.GUID
	b, e := hex.DecodeString(strings.ReplaceAll(strings.Trim(canonicalID(s), "{}"), "-", ""))
	if e != nil || len(b) != 16 {
		return g, errors.New("invalid interface GUID")
	}
	g.Data1 = binary.BigEndian.Uint32(b)
	g.Data2 = binary.BigEndian.Uint16(b[4:])
	g.Data3 = binary.BigEndian.Uint16(b[6:])
	copy(g.Data4[:], b[8:])
	return g, nil
}
func permitTor(id string, peers []string, rules ...udpPermit) error {
	guardMu.Lock()
	defer guardMu.Unlock()
	if latched {
		return errors.New("manual block requested")
	}
	if peers != nil && len(peers) == 0 {
		return errors.New("empty Tor peer set")
	}
	guid, e := networkGUID(id)
	if e != nil {
		return e
	}
	first:="tor"
    if prefs.xrayFirst(){first="xray"}
    exe, e := syscall.UTF16PtrFromString(path("components",first,first+".exe"))
	if e != nil {
		return e
	}
	transportPaths := []string{path("components", "tor", "lyrebird.exe")}
	if prefs.xrayEnabled(){transportPaths=nil}
    transportNames := make([]*uint16, 0, len(transportPaths))
	for _, transportPath := range transportPaths {
		if _, statErr := os.Stat(transportPath); statErr == nil {
			name, nameErr := syscall.UTF16PtrFromString(transportPath)
			if nameErr != nil {
				return nameErr
			}
			transportNames = append(transportNames, name)
		} else if !os.IsNotExist(statErr) {
			return statErr
		}
	}
	var transportArray uintptr
	if len(transportNames) > 0 {
		transportArray = uintptr(unsafe.Pointer(&transportNames[0]))
	}
	ips := make([]uint32, len(peers)+1)
	for i, p := range peers {
		ip, e := netip.ParseAddr(p)
		if e != nil || !ip.Is4() {
			return errors.New("invalid Tor peer")
		}
		b := ip.As4()
		ips[i] = binary.BigEndian.Uint32(b[:])
	}
	if e = ensureBlocks(); e != nil {
		return e
	}
	// Keep the temporary UTF-16 strings reachable until the native transaction finishes.
    programs:=make([]*uint16,len(rules)+1)
    endpoints:=make([]uint32,2*len(rules)+1)
    for i,rule:=range rules {
        if !publicUDP(rule.IP) || rule.Port<1 || rule.Port>65535 {return errors.New("invalid UDP permission")}
        if rule.App!="" {
            programs[i],e=syscall.UTF16PtrFromString(rule.App)
            if e!=nil{return e}
        }
        b:=rule.IP.As4()
        endpoints[i*2]=binary.BigEndian.Uint32(b[:])
        endpoints[i*2+1]=uint32(rule.Port)
    }
    r, _, _ := api.permit.Call(uintptr(unsafe.Pointer(exe)), transportArray, uintptr(len(transportNames)), uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(&ips[0])), uintptr(len(peers)),
        uintptr(unsafe.Pointer(&programs[0])),uintptr(unsafe.Pointer(&endpoints[0])),uintptr(len(rules)))
    runtime.KeepAlive(programs)
	runtime.KeepAlive(transportNames)
	if r != 0 {
		return fmt.Errorf("WFP permissions error 0x%08x", r)
	}
	return nil
}
func guardMode(s Settings) string {
	switch s.KillSwitch {
	case "urgent", "silent", "gui", "scoped":
		return s.KillSwitch
	}
	return "auto"
}
func automaticProtection(s Settings) bool {
    return guardMode(s)=="auto" || guardMode(s)=="scoped"
}
func guardSettings(s Settings) error {
	if s.KillSwitch != "" && guardMode(s) != s.KillSwitch {
		return errors.New("unknown kill switch mode")
	}
	if automaticProtection(s) && strings.TrimSpace(s.UDP) != "" {
		return errors.New("Automatic protection requires an empty UDP exception list")
	}
	return validateUDP(s)
}
func checkProcesses(s *Session) error {
	if s.node {
		if s.tor == nil || s.tor.Process == nil {
			return errors.New("missing Tor relay process")
		}
		h, e := syscall.OpenProcess(0x00100000, false, uint32(s.tor.Process.Pid))
		if e != nil {
			return e
		}
		result, e := syscall.WaitForSingleObject(h, 0)
		syscall.CloseHandle(h)
		if e != nil {
			return e
		}
		if result != 258 {
			return errors.New("Tor relay stopped")
		}
		_, e = s.checkNode()
		return e
	}
	if s.tun==nil || (s.snapshot.NeedsXray && s.xray==nil) || (!s.snapshot.XrayOnly && s.tor==nil) {
		return errors.New("missing process")
	}
	pids:=[]int{s.tun.Process.Pid}
    if s.tor!=nil{pids=append(pids,s.tor.Process.Pid)}
    if s.xray!=nil{pids=append(pids,s.xray.Process.Pid)}
    for _,pid:=range pids{
		h, e := syscall.OpenProcess(0x00100000, false, uint32(pid))
		if e != nil {
			return e
		}
		result, e := syscall.WaitForSingleObject(h, 0)
		syscall.CloseHandle(h)
		if e != nil {
			return e
		}
		if result != 258 {
			return errors.New("A required tunnel process stopped")
		}
	}
	if s.armed {
		n, e := policy(2)
		if e != nil {
			return e
		}
		if n != 4 {
			return errors.New("WFP protections changed")
		}
	}
	return nil
}
