//go:build windows && !amd64 && !386

package main

import "syscall"

func uiaPointAddress() uintptr {
	return syscall.NewCallback(func() uintptr { return 0x80004001 }) // E_NOTIMPL
}
