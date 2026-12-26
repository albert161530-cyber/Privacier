package main

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

// Use the regular user token associated with the elevated controller. Never
// start a network-facing file server with the controller's admin privileges.
func startWorker(cmd *exec.Cmd) error {
	current, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return err
	}
	defer current.Close()
	var token syscall.Token
	var size uint32
	err = syscall.GetTokenInformation(current, syscall.TokenLinkedToken, (*byte)(unsafe.Pointer(&token)), uint32(unsafe.Sizeof(token)), &size)
	if err != nil { return fmt.Errorf("TokenLinkedToken: %w",err) }
	if token == 0 {
		return errors.New("no standard user token")
	}
	defer token.Close()
	cmd.SysProcAttr = &syscall.SysProcAttr{Token: token, HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Start()
}
