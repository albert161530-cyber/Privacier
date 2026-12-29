package main

import (
    "errors"
    "io"
    "fmt"
    "os"
    "regexp"
    "syscall"
    "unsafe"
)

var browserPipeID = regexp.MustCompile("^[0-9a-f]{32}$")

func requireStandardUser() error {
    token,err:=syscall.OpenCurrentProcessToken()
    if err!=nil {return fmt.Errorf("open browser token: %w",err)}
    defer token.Close()
    var elevated, size uint32
    err=syscall.GetTokenInformation(token,syscall.TokenElevation,(*byte)(unsafe.Pointer(&elevated)),4,&size)
    if err!=nil {return fmt.Errorf("read browser token: %w",err)}
    if size!=4 || elevated!=0 {return errors.New("Start Privacier from a standard Windows desktop. The browser cannot run elevated.")}
    return nil
}

func readBrowserPipe(id string) error {return browserChannel(id,false)}

// The build probe reads a fixed marker. It cannot open a browser or use a network.
func browserChannel(id string,probe bool) error {
    if !browserPipeID.MatchString(id){return errors.New("invalid browser channel")}
    name,err:=syscall.UTF16PtrFromString(`\\.\pipe\Privacier-Browser-`+id)
    if err!=nil{return err}
    // SECURITY_SQOS_PRESENT with SecurityAnonymous prevents impersonation.
    h,err:=syscall.CreateFile(name,syscall.GENERIC_READ,0,nil,syscall.OPEN_EXISTING,0x00100000,0)
    if err!=nil {
        if probe {return err}
        return nil // The dashboard handles an expired rendezvous.
    }
    f:=os.NewFile(uintptr(h),"browser pipe")
    defer f.Close()
    if probe{
        const marker="Privacier-IPC-1"
        buf:=make([]byte,len(marker))
        if _,err=io.ReadFull(f,buf);err!=nil{return err}
        if string(buf)!=marker{return errors.New("unexpected browser channel message")}
        return nil
    }
    return decodeBrowserRequest(f)
}
