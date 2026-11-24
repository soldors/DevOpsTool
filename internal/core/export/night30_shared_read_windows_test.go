//go:build windows

package export

import (
	"os"
	"syscall"
	"unsafe"
)

var night30Kernel32 = syscall.NewLazyDLL("kernel32.dll")

func night30OpenShared(path string) (*os.File, error) {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, _, err := night30Kernel32.NewProc("CreateFileW").Call(
		uintptr(unsafe.Pointer(ptr)), 0x80000000, 0x00000001|0x00000002|0x00000004,
		0, 3, 0x80, 0,
	)
	if err != syscall.Errno(0) {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}
