// The engine is the sole owner of the network session. One loop serializes mutations.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const version = "3.10.0"

type Settings struct {
    RouteMode, XraySecret, XrayExitIP string
    UDPProfile string
    UDPRules []udpRule
	OnionBrowser string
	CurlOnion bool
	BridgeMode, Bridges, MoatCountry, MoatTransport                                                   string
	NodeMode, NodeNickname, NodeContact, LyrebirdPath                                                 string
	ORPort, Obfs4Port                                                                                 int
	Language, Adapter, Country, UDP, KillSwitch                                                       string
	AutoStart, AutoConnect, Isolate, Cookies, Storage, Fingerprint, TorUpdates, AppUpdates, Translate bool
}
type Request struct {
    Linked bool `json:"linked"`
    ShellError int32 `json:"shellError"`
	Browser string `json:"browser"`
	Share      *shareSpec `json:"share"`
	Message    string     `json:"message"`
	Folder     string     `json:"folder"`
	SiteFolder string     `json:"site_folder"`
	Action     string     `json:"action"`
	Settings   *Settings  `json:"settings"`
}
type Event struct {
	State    string    `json:"state"`
	Detail   string    `json:"detail"`
	Settings *Settings `json:"settings,omitempty"`
	Paused   string    `json:"paused,omitempty"`
}

var enc = json.NewEncoder(os.Stdout)
var outputLock sync.Mutex
var home string
var prefs = Settings{Language: "en", Adapter: "AUTO", Isolate: true, Cookies: true, Storage: true, Fingerprint: true, TorUpdates: true, AppUpdates: true, MoatTransport: "auto", NodeMode: "off", NodeNickname: "PrivacierRelay", ORPort: 11443, Obfs4Port: 11444}
var language = regexp.MustCompile("^(en|es|zh|zh-CN|zh-TW|hi|ar|pt|ru|fr|de|ja|ko|fa|tr|it|id|vi|uk|pl|nl|th|bn|ur|ms|tl|ro|cs|sv|el|hu|he|fi|da|no|my|kk|be|sr|hr|bg|sk|lt|lv|et|sl|sw|ta|te|mr|pa|uz|az|ka|hy|ca|ku|ps|am)$")
var country = regexp.MustCompile("^[A-Z]{2}$")

func path(parts ...string) string { return filepath.Join(append([]string{home}, parts...)...) }
func atomic(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(name+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(name+".tmp", name)
}
func read(name string, v any) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func updateNotice(state, detail string) {
	outputLock.Lock()
	defer outputLock.Unlock()
	_ = enc.Encode(map[string]string{"state": state, "detail": detail})
}
func emit(state, msg string) {
	outputLock.Lock()
	defer outputLock.Unlock()
	if state != "diagnostics" {
		log.Print(state, " ", msg)
	}
	if state != "diagnostics" && len(msg) > 2000 {
		msg = msg[:2000]
	}
	present:=prefs
    present.XraySecret=""
    if prefs.XraySecret!=""{present.XraySecret="stored"}
    _ = enc.Encode(Event{state, msg, &present, pausedVersion()})
}
func exceptions(text string) (map[string][]int, error) {
	out := map[string][]int{}
	if strings.TrimSpace(text) == "" {
		return out, nil
	}
	for _, item := range strings.Split(text, ",") {
		ep, err := netip.ParseAddrPort(strings.TrimSpace(item))
		ip := ep.Addr()
		port := int(ep.Port())
		if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || port == 0 || port == 53 || port == 443 || port == 853 {
			return nil, fmt.Errorf("invalid UDP exception %q", item)
		}
		out[ip.String()] = append(out[ip.String()], port)
	}
	if len(out) > 12 {
		return nil, errors.New("at most 12 UDP destinations")
	}
	return out, nil
}
func save(s Settings) error {
    if err:=prepareMode(&s,prefs);err!=nil{return err}
	switch s.OnionBrowser {
	case "", "auto", "TorBrowser", "system", "BraveTor", "BraveProxy", "Firefox", "Brave", "BraveReader", "Chrome", "Edge":
	default:
		return errors.New("unknown onion browser")
	}
	if err := validateBridgeSettings(s); err != nil {
		return err
	}
	if err := validateNodeSettings(s); err != nil {
		return err
	}
	if s.MoatTransport == "" {
		s.MoatTransport = "auto"
	}
	if s.NodeMode == "" {
		s.NodeMode = "off"
	}
	if s.MoatCountry != "" && !country.MatchString(s.MoatCountry) {
		return errors.New("invalid Moat country")
	}
	if err := guardSettings(s); err != nil {
		return err
	}
	s.KillSwitch = guardMode(s)
	s.Country = strings.ToUpper(strings.TrimSpace(s.Country))
	if !language.MatchString(s.Language) || (s.Country != "" && !country.MatchString(s.Country)) {
		return errors.New("invalid language or country code")
	}
	if _, err := exceptions(s.UDP); err != nil {
		return err
	}
	if err := shortcuts(s.AutoStart, false); err != nil {
		return err
	}
	if err := atomic(path("settings.json"), s); err != nil {
		_ = shortcuts(prefs.AutoStart, false)
		return err
	}
	prefs = s
	scheduleTranslation(s.Language,s.Translate)
	return nil
}

// Registration at sign-in and connection on launch are independent preferences.
// Repair mode and a failed recovery always take priority over automatic connection.
func shouldConnect(s Settings, mode string, blocked bool) bool {
	// Starting a relay exposes a listening service and needs an explicit user
	// confirmation each time; never auto-start a relay/bridge at sign-in.
	return s.AutoConnect && (s.NodeMode == "" || s.NodeMode == "off") && mode == "serve" && !blocked
}

func serve(mode string) {
	// Coalesce background refreshes without blocking disconnect or recovery.
	refresh := make(chan struct{}, 1)
	requestPanel := func() {
		select {
		case refresh <- struct{}{}:
		default:
		}
	}
	go func() {
		for range refresh {
			info, err := ps("diagnostics", nil)
			if err != nil {
				info = err.Error()
			}
			updateNotice("panel", info)
		}
	}()
	var session Session
	type result struct {
		ip  string
		err error
		retrying bool
		onionStatus string
	}
	var results chan result
	var stopCheck context.CancelFunc
	rechecking:=false
	cancelCheck:=func(){
		if stopCheck!=nil {stopCheck();stopCheck=nil}
		results=nil
		rechecking=false
	}
	locked := false
	trip := func(reason string) {
		cancelCheck()
		locked = true
		err := lockTraffic()
		if cleanup := session.stopCurl(); cleanup != nil {
			log.Print("curl cleanup pending: ", cleanup)
		}
		session.stopSharing()
		if err := session.stopOnionSite(); err != nil {
			log.Print("onion site closed during network lock: ", err)
		}
		if err != nil {
			emit("guard_error", err.Error()+" · "+reason)
		} else {
			emit("locked", reason)
		}
	}
	warned := false
	failure := func(err error) {
		if session.node {
			emit("relay_error", err.Error())
			return
		}
		if automaticProtection(prefs) {
			trip(err.Error())
			return
		}
		if !warned {
			emit("risk_"+guardMode(prefs), err.Error())
			warned = true
		} else {
			updateNotice("risk_detail", err.Error())
		}
	}

	blocked := false
	restore := func(release bool) bool {
		emit("restoring", "")
		cancelCheck()
		if session.armed && !locked {
			if err := lockTraffic(); err != nil {
				trip(err.Error())
				return false
			}
			locked = true
		}
		err := session.stop()
		if err == nil && release {
			err = unlockTraffic()
		}
		if err == nil {
			locked = false
			session.armed = false
			warned = false
		}

		if err != nil {
			recoveryLog(err)
		}
		blocked = err != nil
		if blocked {
			emit("restore_incomplete", err.Error())
		} else {
			emit("disconnected", "")
		}
		requestPanel()
		return !blocked
	}
	defer func() {
		cancelCheck()
		if session.armed || locked {
			if err := lockTraffic(); err != nil {
				recoveryLog(err)
			}
		}
		if session.running() {
			if err := session.stop(); err != nil {
				recoveryLog(err)
				log.Print(err)
			}
		}
	}()
	if err := cleanupStaleRelay(); err != nil {
		log.Print("stale relay cleanup: ", err)
		emit("error", "Previous Tor node recovery is incomplete: "+err.Error())
		return
	}
	_, pending := os.Stat(path("pending-python.json"))
	count, inspection := policy(2)
	if inspection != nil {
		emit("error", inspection.Error())
		return
	}
	if count > 0 {
		trip("WFP")
	} else if _, e := os.Stat(path("snapshot.json")); !os.IsNotExist(e) || !os.IsNotExist(pending) {
		restore(false)
	} else {
		emit("disconnected", "")
	}
	requestPanel()
	// The session loop owns network changes. A manual stop must also
	// interrupt retry backoff during the synchronous startup sequence.
	var startingMu sync.Mutex
	var stopStartup context.CancelFunc
	requests := make(chan Request)
	go func() {
		defer close(requests)
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 65536), 12<<20) // profile plus JSON escaping and other settings
		for scanner.Scan() {
			var q Request
			if json.Unmarshal(scanner.Bytes(), &q) == nil {
				if q.Action=="panic" || q.Action=="quit" {
					startingMu.Lock()
					if stopStartup!=nil { stopStartup() }
					startingMu.Unlock()
				}
				requests <- q
			}
		}
	}()
	ticker := time.NewTicker(40 * time.Second)
	defer ticker.Stop()
	fast := time.NewTicker(2 * time.Second)
	defer fast.Stop()
	auto := shouldConnect(prefs, mode, blocked || locked)
	if prefs.Translate && !locked && !blocked && mode != "repair" {
		scheduleTranslation(prefs.Language,true)
	}
	if prefs.AppUpdates && !locked && !blocked && mode != "repair" {
		go checkAppUpdate()
	}
	for {
		var q Request
		scheduled := false
		if auto {
			q.Action = "connect"
			auto = false
		} else {
			select {
			case <-session.siteLost:
				_ = session.stopOnionSite()
				updateNotice("onion_site_error", "Tor closed the onion service.")
				continue
			case <-session.shareLost:
				session.shareFailed("tor")
				continue
			case ev, ok := <-session.shareEvents:
				session.shareEvent(ev, ok, registerOnion)
				continue
			case r, ok := <-requests:
				if !ok {
					return
				}
				q = r
			case r := <-results:
				if r.retrying {
					rechecking = true
					updateNotice("rechecking", r.ip)
					continue
				}
				cancelCheck()
				ticker.Reset(40*time.Second)
				if isLatched() {
					trip("Manual")
				} else if r.err != nil {
					if session.node {
						restore(false)
						emit("error", "Tor relay check failed: "+r.err.Error())
					} else {
						failure(r.err)
					}
				} else {
					warned = false
					session.reportOnionDNS(r.onionStatus)
					emit("connected", r.ip)
				}
				continue
			case <-fast.C:
				if session.running() && !locked {
					if err := checkProcesses(&session); err != nil {
						cancelCheck()
						if session.node {
							restore(false)
							emit("error", "Tor relay stopped: "+err.Error())
						} else {
							failure(err)
						}
					}
				}
				continue
			case <-ticker.C:
				requestPanel()
				if !session.running() || locked {
					continue
				}
				scheduled = true
				q.Action = "check"
			}
		}
		if q.Action == "quit" {
			return
		}
		if q.Action == "panic" {
			if session.node {
				restore(false)
				emit("disconnected", "Tor node stopped by emergency action.")
			} else {
				trip("Manual")
			}
			continue
		}
		if q.Action == "unlock" && (locked || session.armed || isLatched()) {
			restore(true)
			continue
		}
		if locked || isLatched() {
			trip("WFP")
			continue
		}
		if session.armed && (q.Action == "disconnect" || q.Action == "repair") {
			trip("Release requires confirmation")
			continue
		}
		if q.Action == "repair" || q.Action == "disconnect" {
			restore(false)
			continue
		}
		if blocked {
			emit("restore_incomplete", "Repair the previous session first.")
			continue
		}
		if q.Action == "open_browser" {
			if warned || rechecking || session.node || session.tun==nil || (session.tor==nil && session.xray==nil) {
				updateNotice("browser_error","onion_connect_first")
				continue
			}
			req:=browserRequest{Name:q.Browser, Address:q.Message}
            if !req.valid() || (req.Name=="system" && (prefs.OnionBrowser!="system" || session.onionStatus!="onion_dns_ok")) || (prefs.xrayExit() && (req.Address!="" || req.Name=="TorBrowser")){
                updateNotice("browser_error","browser_invalid")
                continue
            }
            if !q.Linked {
                raw,err:=json.Marshal(req)
                if err!=nil || len(raw)>32768 { updateNotice("browser_error","browser_invalid");continue }
                updateNotice("browser_approved",string(raw))
                continue
            }
            log.Printf("Browser desktop launch failed (0x%08x). Trying linked token.",uint32(q.ShellError))
            if err:=launchBrowser(req);err!=nil {
                log.Printf("Browser linked-token launch failed: %v",err)
                updateNotice("browser_error",fmt.Sprintf("browser_launch_error|Explorer 0x%08x / %v",uint32(q.ShellError),err))
			}
			continue
		}
		if q.Action == "share_start" {
			if warned || rechecking {
				updateNotice("share_error", "connect")
				continue
			}
			if reason := session.startSharing(q.Share); reason != "" {
				updateNotice("share_error", reason)
			} else {
				updateNotice("share_starting", "")
			}
			continue
		}
		if q.Action == "share_stop" {
			session.stopSharing()
			updateNotice("share_stopped", "")
			continue
		}
		if q.Action == "share_chat" {
			if session.chatMessage(q.Message) != nil {
				updateNotice("share_chat_error", "")
			}
			continue
		}
		if q.Action == "publish_site" {
			if warned || rechecking {
				updateNotice("onion_site_error", "Check your Tor connection first.")
				continue
			}
			address, err := session.publishSite(q.SiteFolder)
			if err != nil {
				updateNotice("onion_site_error", err.Error())
			} else {
				updateNotice("onion_site", address)
			}
			continue
		}
		if q.Action == "stop_site" {
			if err := session.stopOnionSite(); err != nil {
				updateNotice("onion_site_error", "Could not fully stop the onion service: "+err.Error())
			} else {
				emit("onion_site_stopped", "")
			}
			continue
		}
		if session.running() {
			if q.Action == "check" {
				if !scheduled {
					requestPanel()
					emit("checking", "")
				}
				if results == nil {
					results = make(chan result, 3)
					ctx,cancel := context.WithCancel(context.Background())
					stopCheck=cancel
					// Copy only immutable session inputs. A disconnect can clear the
					// live session while this check is still waiting for the network.
					current:=Session{node:session.node,tor:session.tor,xray:session.xray,tun:session.tun,armed:session.armed,
						snapshot:session.snapshot,nodeMode:session.nodeMode,orPort:session.orPort,obfsPort:session.obfsPort}
					go func(out chan result) {
						ip, e := current.check(ctx,func(stage string){out<-result{ip:stage,retrying:true}})
						r := result{ip:ip,err:e}
						if e==nil && current.snapshot.TorDNS && ctx.Err()==nil {
							r.onionStatus=checkOnionDNS(ctx)
						}
						out <- r
					}(results)
				}
			} else {
				emit("route_refresh", "Disconnect before changing settings.")
			}
			continue
		}
		switch q.Action {
		case "connect", "previous":
			emit("prepare", "")
			startContext,stop:=context.WithCancel(context.Background())
			startingMu.Lock()
			stopStartup=stop
			startingMu.Unlock()
			err := session.start(startContext,q.Action == "connect")
			startingMu.Lock()
			stopStartup=nil
			startingMu.Unlock()
			stop()
			// Discard any tick accumulated during a long bootstrap.
			ticker.Reset(40*time.Second)
			requestPanel()
			if err != nil {
				log.Print("setup failed: ", err)
				trial := session.trial
				if trial && !errors.Is(err,context.Canceled) {
					if e := atomic(path("failed-tor.json"), FailedBundle{session.candidate, time.Now().UTC()}); e != nil {
						log.Print("Could not pause failed bundle: ", e)
					}
				}
				if session.armed || isLatched() {
					trip(err.Error())
					continue
				}
				if !restore(false) {
					continue
				}
				if errors.Is(err,context.Canceled) {continue}
				if trial {
					emit("fallback", err.Error())
				} else {
					emit("prepare_failed", err.Error())
				}
			}
		case "import":
			if err := importPython(q.Folder); err != nil {
				if _, e := os.Stat(path("pending-python.json")); !os.IsNotExist(e) {
					blocked = true
					recoveryLog(err)
					emit("restore_incomplete", err.Error())
				} else {
					emit("error", err.Error())
				}
			} else {
				emit("saved", "")
			}
			requestPanel()
		case "retry":
			if !prefs.TorUpdates {
				candidate := prefs
				candidate.TorUpdates = true
                candidate.XraySecret=""
				if err := save(candidate); err != nil {
					emit("error", err.Error())
					continue
				}
			}
			if err := os.Remove(path("failed-tor.json")); err != nil && !os.IsNotExist(err) {
				emit("error", err.Error())
			} else {
				emit("saved", "")
			}
		case "save":
			if q.Settings == nil {
				emit("error", "Missing settings")
				continue
			}
			if err := save(*q.Settings); err != nil {
				emit("error", err.Error())
			} else {
				emit("saved", "")
			}
		case "shortcuts":
			if err := shortcuts(false, true); err != nil {
				emit("error", err.Error())
			} else {
				emit("saved", "Desktop shortcuts created.")
			}
		case "check":
			info, err := ps("diagnostics", nil)
			if err != nil {
				emit("error", err.Error())
			} else {
				emit("diagnostics", info)
			}
		default:
			emit("error", "Unknown action")
		}
	}
}
func main() {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	codeDir = filepath.Dir(exe)
	home = installRoot(codeDir)
	if len(os.Args) < 2 {
		return
	}
	mode := os.Args[1]
	if (mode == "--curl-session" || mode == "--curl-cleanup") && len(os.Args) == 3 {
		if err := curlWorker(os.Args[2], mode == "--curl-cleanup"); err != nil {
			os.Exit(1)
		}
		return
	}
	if mode == "--verify-archive" {
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "Expected --verify-archive <zip>")
			os.Exit(1)
		}
		if err := verifyPackage(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "ZIP:", err)
			os.Exit(1)
		}
		return
	}
	if mode == "--self-test" || mode == "serve" || mode == "manual" || mode == "repair" {
		if err = loadGuard(); err != nil {
			if mode == "--self-test" {
				fmt.Fprintln(os.Stderr, "WFP:", err)
				os.Exit(1)
			}
			emit("error", err.Error())
			os.Exit(1)
		}
	}
	if mode == "--self-test" {
		for _, name := range []string{"data/directory.json", "onionshare/python.exe", "onionshare/worker.py", "onionshare/path_policy.py", "onionshare/brave_reader.py", "onionshare/packages/onionshare_cli/web/web.py", "onionshare/python313.dll"} {
			info, err := os.Stat(asset(name))
			if err != nil {
				fmt.Fprintln(os.Stderr, "File check:", err)
				os.Exit(1)
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				fmt.Fprintln(os.Stderr, "Missing or empty file:", name)
				os.Exit(1)
			}
		}
		fmt.Println("TSC", version, strconv.IntSize)
		return
	}
	if mode=="--pipe-probe" && len(os.Args)==3 {
        if e:=browserChannel(os.Args[2],true);e!=nil{fmt.Fprintln(os.Stderr,e);os.Exit(1)}
        return
    }
    if mode=="browser-pipe" && len(os.Args)==3 {
        if e:=readBrowserPipe(os.Args[2]); e!=nil {showError(e)}
        return
    }
    if mode=="browser-request" {
		if e:=runBrowserRequest();e!=nil {showError(e)}
		return
	}
	if mode=="browser" && len(os.Args)==3 {
		if dispatchBrowser(os.Args[2]) { return }
		if e:=read(path("settings.json"),&prefs);e!=nil && !os.IsNotExist(e) {showError(e);return}
		if e:=browse(os.Args[2]);e!=nil {showError(e)}
		return
	}
	if err = os.MkdirAll(path("logs"), 0700); err != nil {
		panic(err)
	}
	f, err := os.OpenFile(path("logs", "controller.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	log.SetOutput(f)
	if err = read(path("settings.json"), &prefs); err != nil && !os.IsNotExist(err) {
		log.Print("Invalid settings. Automatic connection disabled: ", err)
		prefs = Settings{Language: "en", Adapter: "AUTO", Isolate: true, Cookies: true, Storage: true, Fingerprint: true, TorUpdates: true, AppUpdates: true, MoatTransport: "auto", NodeMode: "off", NodeNickname: "PrivacierRelay", ORPort: 11443, Obfs4Port: 11444}
	}
	// Backfill fields introduced after the original settings schema. This keeps
	// pre-Privacier installations usable without forcing a preferences reset.
	if prefs.MoatTransport == "" {
		prefs.MoatTransport = "auto"
	}
	if prefs.NodeMode == "" {
		prefs.NodeMode = "off"
	}
	if prefs.NodeNickname == "" {
		prefs.NodeNickname = "PrivacierRelay"
	}
	if prefs.ORPort < 1024 {
		prefs.ORPort = 11443
	}
	if prefs.Obfs4Port < 1024 {
		prefs.Obfs4Port = 11444
	}
	if mode == "select" || mode == "select-repair" {
		selectApp(mode == "select-repair")
		return
	}
	if mode != "serve" && mode != "manual" && mode != "repair" {
		return
	}
	release, err := lock()
	if err != nil {
		emit("error", err.Error())
		return
	}
	defer release()
	if _, err = ps("admin", nil); err != nil {
		emit("error", err.Error())
		return
	}
	serve(mode)
}
