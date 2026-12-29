package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// This runs in the standard-user browser helper after the session checks.
// The URI is the file parameter, never a command line or a program name.
func openSystemOnion(address string) error {
	if !(browserRequest{Name: "system", Address: address}).valid() {
		return errors.New("invalid onion URL")
	}
	if err := requireStandardUser(); err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(address)
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	type shellExecuteInfo struct {
		size, mask uint32
		window uintptr
		verb, file, params, dir *uint16
		show int32
		instance, idList, class, classKey uintptr
		hotKey uint32
		icon, process uintptr
	}
	const noAsync = 0x100
	const noUI = 0x400
	info := shellExecuteInfo{mask:noAsync|noUI, verb:verb, file:file, show:1}
	info.size = uint32(unsafe.Sizeof(info))
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL(system("ole32.dll"))
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2|4) // STA, disable OLE1 DDE
	if int32(hr)<0 { return fmt.Errorf("Windows COM 0x%08x",uint32(hr)) }
	defer ole.NewProc("CoUninitialize").Call()
	shell := syscall.NewLazyDLL(system("shell32.dll"))
	ok, _, callErr := shell.NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	if ok == 0 {return fmt.Errorf("Windows default browser: %w",callErr)}
	return nil
}
