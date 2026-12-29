package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestHandshakeRecovery(t *testing.T) {
	calls,notices:=0,0
	ip,err:=retryProbe(context.Background(),"HTTPS",func(context.Context)(string,error){
		calls++
		if calls==1 {return "",fmt.Errorf("HTTPS: %w",curlError(35,errors.New("handshake")))}
		if calls==2 {return "",networkError(context.DeadlineExceeded)}
		return confirmedExit([]byte(`{"IsTor":true,"IP":"203.0.113.8"}`))
	},func(string){ notices++ },0,0)
	if err!=nil || ip!="203.0.113.8" || calls!=3 || notices!=2 { t.Fatal(ip,err,calls,notices) }
}

func TestNoRetryOnSafetyOrInvalidExit(t *testing.T) {
	for _,raw:=range []string{`{"IsTor":false,"IP":"192.0.2.2"}`,`{"IsTor":true,"IP":"invalid"}`,`not json`} {
		_,bad:=confirmedExit([]byte(raw))
		if bad==nil {t.Fatal(raw)}
		for _,failure:=range []error{bad,errors.New("Routes changed"),errors.New("WFP protections changed"),curlError(60,errors.New("certificate"))}{
			calls:=0
			_,err:=retryProbe(context.Background(),"verify",func(context.Context)(string,error){
				calls++
				return "",failure
			},nil,0,0)
			if calls!=1 || !errors.Is(err,failure) { t.Fatal(failure,calls,err) }
		}
	}
}
func TestRetryLimitAndCancellation(t *testing.T) {
	attempts:=0
	probe:=func(context.Context)(string,error){attempts++;return "",curlError(28,errors.New("timeout"))}
	if _,err:=retryProbe(context.Background(),"verify",probe,nil,0,0);err==nil || attempts!=3 { t.Fatal(attempts,err) }
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	attempts=0
	if _,err:=retryProbe(ctx,"verify",probe,func(string){cancel()},time.Second);!errors.Is(err,context.Canceled) || attempts!=1 { t.Fatal(attempts,err) }
}
