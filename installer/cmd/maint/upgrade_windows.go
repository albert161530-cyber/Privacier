package main

import (
    "errors"
    "strings"
    "syscall"
    "unsafe"
)

// Check the registered machine path even if the helper was started outside NSIS.
func updateVersion(root, version string) error {
    key,_:=syscall.UTF16PtrFromString("Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\Privacier")
    var h syscall.Handle
    if err:=syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE,key,0,syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE|syscall.KEY_WOW64_64KEY,&h);err!=nil{return err}
    defer syscall.RegCloseKey(h)
    name,_:=syscall.UTF16PtrFromString("InstallLocation")
    var buf [syscall.MAX_PATH]uint16
    size,kind:=uint32(len(buf)*2),uint32(0)
    if err:=syscall.RegQueryValueEx(h,name,nil,&kind,(*byte)(unsafe.Pointer(&buf[0])),&size);err!=nil{return err}
    if kind!=syscall.REG_SZ || !strings.EqualFold(syscall.UTF16ToString(buf[:]),root){return errors.New("unexpected install location")}
    name,_=syscall.UTF16PtrFromString("DisplayVersion")
    value,err:=syscall.UTF16FromString(version)
    if err!=nil{return err}
    code,_,_:=syscall.NewLazyDLL("advapi32.dll").NewProc("RegSetValueExW").Call(
        uintptr(h),uintptr(unsafe.Pointer(name)),0,syscall.REG_SZ,uintptr(unsafe.Pointer(&value[0])),uintptr(2*len(value)))
    if code!=0{return syscall.Errno(code)}
    return nil
}
