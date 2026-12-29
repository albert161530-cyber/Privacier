package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// Mark a failure at the source. In particular, an unexpected response, a
// certificate error or a negative IsTor answer is never a slow handshake.
type temporaryProbe struct{ cause error }
func (e *temporaryProbe) Error() string { return e.cause.Error() }
func (e *temporaryProbe) Unwrap() error { return e.cause }

func networkError(err error) error {
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return err
	}
	var n net.Error
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		(errors.As(err, &n) && n.Timeout()) {
		return &temporaryProbe{err}
	}
	var op *net.OpError
	if errors.As(err, &op) && (op.Op == "read" || op.Op == "write" ||
		(op.Op=="remote error" && strings.Contains(op.Err.Error(),"handshake failure"))) {
		return &temporaryProbe{err}
	}
	return err
}

func curlError(code int, err error) error {
	switch code {
	case 6, 7, 18, 28, 35, 52, 55, 56: // DNS, connect, transfer, TLS negotiation, I/O
		return &temporaryProbe{err}
	}
	return err
}

func confirmedExit(b []byte) (string, error) {
	var data struct {
		IsTor bool
		IP string
	}
	if json.Unmarshal(b, &data) != nil || !data.IsTor || net.ParseIP(data.IP) == nil {
		return "", errors.New("Tor exit not confirmed")
	}
	return data.IP, nil
}

func confirmedRoute(b []byte, expected string)(string,error){
    if expected==""{return confirmedExit(b)}
    var reply struct{IP string}
    if json.Unmarshal(b,&reply)!=nil || net.ParseIP(reply.IP)==nil || reply.IP!=expected{
        return "",errors.New("Xray exit IP did not match the saved public IPv4 address")
    }
    return reply.IP,nil
}

func exitOnce(parent context.Context, socks bool, expected string) (string, error) {
	const url = "https://check.torproject.org/api/ip"
	ctx, cancel := context.WithTimeout(parent, 27*time.Second)
	defer cancel()
	if socks {
		t := &http.Transport{Proxy: http.ProxyURL(localProxy), TLSHandshakeTimeout: 16*time.Second}
		defer t.CloseIdleConnections()
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil { return "", err }
		client := &http.Client{Transport:t, CheckRedirect:func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := client.Do(q)
		if err != nil { return "", networkError(err) }
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK { return "", fmt.Errorf("exit check HTTP %d",res.StatusCode) }
		b, err := io.ReadAll(io.LimitReader(res.Body,16384))
		if err != nil { return "", networkError(err) }
		return confirmedRoute(b,expected)
	}
	// This request must traverse the real Windows routes, independently of
	// the SOCKS probe. Never retry it through a proxy or disable TLS checks.
	cmd := hidden(exec.CommandContext(ctx,system("curl.exe"),"-q","--noproxy","*","--max-time","25","--fail","--silent","--show-error",url))
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err()!=nil { return "", networkError(ctx.Err()) }
		var exit *exec.ExitError
		if !errors.As(err,&exit) { return "",err }
		if exit.ExitCode()==6 {
			return "",curlError(6,fmt.Errorf("Windows DNS (curl.exe): %w %s",err,out))
		}
		return "", curlError(exit.ExitCode(),fmt.Errorf("curl: %w %s",err,out))
	}
	return confirmedRoute(out,expected)
}

type healthProbe func(context.Context) (string,error)

func retryProbe(ctx context.Context, stage string, probe healthProbe, notice func(string), delays ...time.Duration) (string,error) {
	for n:=0;;n++ {
		if ctx.Err()!=nil { return "",ctx.Err() }
		if isLatched() { return "",errors.New("emergency stop") }
		ip,err:=probe(ctx)
		if ctx.Err()!=nil { return "",ctx.Err() }
		if err==nil {
			if n>0 { log.Printf("%s recovered on attempt %d",stage,n+1) }
			return ip,nil
		}
		var temporary *temporaryProbe
		if !errors.As(err,&temporary) || n>=len(delays) {
			return "",fmt.Errorf("%s (attempt %d): %w",stage,n+1,err)
		}
		log.Printf("%s attempt %d: %v. Retrying in %s",stage,n+1,err,delays[n])
		if notice!=nil { notice(fmt.Sprintf("%s · %d/%d",stage,n+2,len(delays)+1)) }
		select {
		case <-ctx.Done():return "",ctx.Err()
		case <-time.After(delays[n]):
		}
	}
}

func checkSocks(ctx context.Context, expected string) (string,error) {
	return retryProbe(ctx,"SOCKS5",func(ctx context.Context)(string,error){
		return exitOnce(ctx,true,expected)
	},nil,2*time.Second)
}
func checkDNS(ctx context.Context) error {
	_,err:=retryProbe(ctx,"DNS",func(context.Context)(string,error){
		if e:=probeDNS();e!=nil { return "",networkError(e) }
		return "",nil
	},nil,2*time.Second)
	return err
}

func (s *Session) check(ctx context.Context, notice func(string)) (string,error) {
	if s.node { return s.checkNode() }
	if (s.tor==nil && s.xray==nil) || s.tun==nil { return "",errors.New("session processes missing") }
	ctx,cancel:=context.WithTimeout(ctx,90*time.Second)
	defer cancel()
	return retryProbe(ctx,"DNS / HTTPS",func(ctx context.Context)(string,error){
		// Check local invariants on every attempt. Their failures are final.
		if err:=checkProcesses(s);err!=nil { return "",err }
		if _,err:=psContext(ctx,"verify",s.snapshot);err!=nil { return "",err }
		if err:=probeDNS();err!=nil { return "",fmt.Errorf("DNS: %w",networkError(err)) }
		if ctx.Err()!=nil { return "",ctx.Err() }
		if err := checkSystemDNS(ctx); err != nil { return "",err }
		ip,err:=exitOnce(ctx,false,s.snapshot.ExpectExit)
		if err!=nil { return "",fmt.Errorf("HTTPS: %w",err) }
		return ip,nil
	},notice,2*time.Second,5*time.Second)
}
