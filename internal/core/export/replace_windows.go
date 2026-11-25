//go:build windows

package export

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var replaceFileW = syscall.NewLazyDLL("kernel32.dll").NewProc("ReplaceFileW")

func replaceTarget(from, to string) error {
	fromPtr, err := syscall.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	toPtr, err := syscall.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	if _, _, err := replaceFileW.Call(
		uintptr(unsafe.Pointer(toPtr)),
		uintptr(unsafe.Pointer(fromPtr)),
		0,
		0,
		0,
		0,
	); err != syscall.Errno(0) {
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			return os.Rename(from, to)
		}
		return err
	}
	return nil
}
