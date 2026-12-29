package main

import (
	"bufio"
    "log"
    "syscall"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type shareSpec struct {
	Mode   string   `json:"mode"`
	Paths  []string `json:"paths"`
	Public bool     `json:"public"`
	Keep   bool     `json:"keep"`
	Limit  int      `json:"limit"`
}
type workerEvent struct {
    Code int `json:"code"`
	Kind    string `json:"kind"`
	Port    int    `json:"port"`
	Percent int    `json:"percent"`
	Text    string `json:"text"`
}
type shareProcess struct {
	cmd            *exec.Cmd
	input          chan any
	done           chan struct{}
	cancel         chan struct{}
	owner          *onionOwner
	secret         string
	mode           string
	private, ready bool
}

func (q *shareSpec) valid() bool {
	if q == nil || len(q.Paths) > 128 {
		return false
	}
	for _, name := range q.Paths {
		if !filepath.IsAbs(name) || strings.ContainsRune(name, 0) || strings.HasPrefix(name, `\\`) || filepath.Dir(name) == name {
			return false
		}
	}
	switch q.Mode {
	case "chat":
		return len(q.Paths) == 0
	case "share":
		return len(q.Paths) > 0
	case "receive":
		return len(q.Paths) == 1 && q.Limit > 0 && q.Limit <= 10240
	case "website":
		return len(q.Paths) == 1
	}
	return false
}

func (s *Session) startSharing(q *shareSpec) string {
	if s.node || s.snapshot.ExpectExit!="" || s.tor == nil || s.tun == nil {
		return "connect"
	}
	if s.sharing != nil {
		return "busy"
	}
	if !q.valid() {
		return "selection"
	}
	dir := asset("onionshare")
	bin, script := filepath.Join(dir, "python.exe"), filepath.Join(dir, "worker.py")
	for _, file := range []string{bin, script} {
		if fi, err := os.Stat(file); err != nil || !fi.Mode().IsRegular() {
			return "missing"
		}
	}
	cmd := exec.Command(bin, "-I", "-B", "-u", script)
	cmd.Dir = dir
	// Prefer the linked standard token. If Windows refuses that creation
    // path, Explorer can start a same-user standard desktop relay.
    if result:=s.runWorker(cmd, q, startWorker); result!="privilege"{return result}
    log.Print("OnionShare starting standard desktop relay")
    relay:=hidden(exec.Command(asset("Privacier.exe"),"--share-host"))
    relay.Dir=codeDir
    return s.runWorker(relay,q,(*exec.Cmd).Start)
}

func (s *Session) runWorker(cmd *exec.Cmd, q *shareSpec, start func(*exec.Cmd) error) string {
	in, err := cmd.StdinPipe()
	if err != nil {
		return "worker"
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return "worker"
	}
	if err = start(cmd); err != nil {
        var code syscall.Errno
        if errors.As(err,&code){log.Printf("OnionShare start failed, Win32 %d",uint32(code))}else{log.Printf("OnionShare start failed (%T)",err)}
		in.Close()
		out.Close()
		return "privilege"
	}
	p := &shareProcess{cmd: cmd, mode: q.Mode, private: !q.Public, input: make(chan any, 16), done: make(chan struct{}), cancel: make(chan struct{})}
	events := make(chan workerEvent, 32)
	s.sharing, s.shareEvents = p, events
	// Compression and pipe I/O must never block the emergency stop loop.
	go func() {
		defer in.Close()
		encoder := json.NewEncoder(in)
		if encoder.Encode(q) != nil {
			return
		}
		for {
			select {
			case <-p.cancel:
				return
			case msg := <-p.input:
				if encoder.Encode(msg) != nil {
					return
				}
			}
		}
	}()
	go func() {
		defer close(events)
		defer close(p.done)
		defer cmd.Wait()
		defer out.Close()
		scan := bufio.NewScanner(out)
		for scan.Scan() {
			var message workerEvent
			if json.Unmarshal(scan.Bytes(), &message) != nil {
				return
			}
			select {
			case events <- message:
			case <-p.cancel:
				return
			}
		}
	}()
	return ""
}
func (s *Session) stopSharing() {
	p := s.sharing
	if p == nil {
		return
	}
	s.sharing, s.shareEvents, s.shareLost = nil, nil, nil
	p.owner.close()
	p.secret = ""
	close(p.cancel)
	// EOF triggers cleanup. Force termination only if a transfer/zip is stuck.
	go func() {
		select {
		case <-p.done:
		case <-time.After(3 * time.Second):
			_ = p.cmd.Process.Kill()
		}
	}()
}

func (s *Session) shareFailed(reason string) {
	s.stopSharing()
	updateNotice("share_error", reason)
}

type onionRegistrar func(int, bool) (*onionOwner, string, error)

func (s *Session) shareEvent(e workerEvent, ok bool, register onionRegistrar) {
	p := s.sharing
	if p == nil {
		return
	}
	if !ok {
		s.shareFailed("worker")
		return
	}
	switch e.Kind {
	case "bound":
		if p.owner != nil || e.Port < 1024 || e.Port > 65535 {
			s.shareFailed("worker")
			return
		}
		owner, secret, err := register(e.Port, p.private)
		if err != nil {
			s.shareFailed("tor")
			return
		}
		p.owner, p.secret, s.shareLost = owner, secret, owner.lost
		p.input <- map[string]string{"host": owner.host}
	case "ready":
		if p.owner == nil || p.ready {
			s.shareFailed("worker")
			return
		}
		p.ready = true
		// Never call emit() with access details, messages or filenames: it logs.
		updateNotice("share_ready", "http://"+p.owner.host+"/"+"\n"+p.secret)
		p.secret = ""
	case "error":
        if e.Code!=0 {log.Printf("OnionShare relay stopped, Windows code 0x%08x",uint32(e.Code))}
		if e.Text == "selection" || e.Text == "privilege" {
			s.shareFailed(e.Text)
		} else {
			s.shareFailed("worker")
		}
	case "complete":
		s.stopSharing()
		updateNotice("share_stopped", "complete")
	case "progress":
		if p.ready && e.Percent >= 0 && e.Percent <= 100 {
			updateNotice("share_progress", strconv.Itoa(e.Percent)+"%")
		}
	case "received", "limit":
		if p.ready && p.mode == "receive" {
			updateNotice("share_"+e.Kind, "")
		}
	case "message":
		if p.ready && p.mode == "chat" && utf8.RuneCountInString(e.Text) <= 2150 {
			updateNotice("share_message", e.Text)
		}
	}
}

func (s *Session) chatMessage(msg string) error {
	p := s.sharing
	if p == nil || !p.ready || p.mode != "chat" || strings.TrimSpace(msg) == "" || utf8.RuneCountInString(msg) > 2000 {
		return errors.New("chat unavailable")
	}
	select {
	case p.input <- map[string]string{"text": msg}:
		return nil
	default:
		return errors.New("chat busy")
	}
}
