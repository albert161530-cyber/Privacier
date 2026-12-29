package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Only the optional read-only browser uses a loopback reader. Direct Brave
// always gets the original address and the verified SOCKS endpoint.
type braveReader struct {
	alias, port string
	closeOnce sync.Once
	control io.WriteCloser
	exited chan struct{}
	worker *exec.Cmd
}

var localReaderHost = regexp.MustCompile("^pv-[0-9a-f]{32}\\.localhost$")

func (b *braveReader) acceptAlias(value string) bool {
	host,port,err:=net.SplitHostPort(value)
	n,e:=strconv.Atoi(port)
	if err!=nil || e!=nil || !localReaderHost.MatchString(host) ||
		n<1024 || n>65535 || strconv.Itoa(n)!=port {return false}
	b.alias,b.port=value,port
	return true
}

func (b *braveReader) localURL(link string) string {
	u,_:=url.Parse(link) // browserRequest.valid already checked the URL
	u.Scheme,u.Host="http",b.alias
	if u.Path=="" {u.Path="/"}
	return u.String()
}

func (b *braveReader) browserArgs(dir string) []string {
	args:=chromiumArgs("Brave",dir)
	for i,flag:=range args {
		if strings.HasPrefix(flag,"--proxy-server=") {
			args[i]="--proxy-server=http://127.0.0.1:"+b.port
		}
	}
	// Route even loopback through this private, one-origin viewer. It refuses
	// every other Host and does not implement HTTP CONNECT or forward proxying.
	return append(args,"--proxy-bypass-list=<-loopback>")
}

func (b *braveReader) stop() {
	b.closeOnce.Do(func(){
		b.control.Close()
		select {
		case <-b.exited:
		case <-time.After(2*time.Second):
			_ = b.worker.Process.Kill()
			<-b.exited
		}
	})
}

func startBraveReader(address string) (*braveReader,error) {
	marker:=path("snapshot.json")
	before,err:=os.Stat(marker)
	if err!=nil || !(browserRequest{Name:"BraveReader",Address:address}).valid() {
		return nil,errors.New("a verified Tor session and onion link are required")
	}
	dir:=asset("onionshare")
	cmd:=exec.Command(filepath.Join(dir,"python.exe"),"-I","-B","-u",filepath.Join(dir,"brave_reader.py"))
	cmd.Dir=dir
	cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true}
	stdout,err:=cmd.StdoutPipe()
	if err!=nil {return nil,err}
	control,err:=cmd.StdinPipe()
	if err!=nil {stdout.Close();return nil,err}
	if err=cmd.Start();err!=nil {control.Close();stdout.Close();return nil,err}
	b:=&braveReader{worker:cmd,control:control,exited:make(chan struct{})}
	ready:=make(chan string,1)
	go func(){
		line,e:=bufio.NewReader(io.LimitReader(stdout,96)).ReadString('\n')
		if e==nil {ready<-strings.TrimRight(line,"\r\n")}
		_ = cmd.Wait()
		close(b.exited)
	}()
	if json.NewEncoder(control).Encode(map[string]string{"url":address})==nil {
		select {
		case line:=<-ready:
			if b.acceptAlias(line) {
				go func(){
					ticker:=time.NewTicker(time.Second)
					defer ticker.Stop()
					for {
						select {
						case <-b.exited:return
						case <-ticker.C:
							now,e:=os.Stat(marker)
							if e!=nil || !os.SameFile(before,now) {b.stop();return}
						}
					}
				}()
				return b,nil
			}
		case <-b.exited:
		case <-time.After(12*time.Second):
		}
	}
	b.stop()
	return nil,errors.New("Brave reader failed to start. Check the bundled runtime")
}
