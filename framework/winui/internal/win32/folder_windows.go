package win32

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	folderShell  = windows.NewLazySystemDLL("shell32.dll")
	browseFolder = folderShell.NewProc("SHBrowseForFolderW")
	folderPath   = folderShell.NewProc("SHGetPathFromIDListW")
	freeFolder   = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")
)

type browseInfo struct {
	owner, root     uintptr
	display, title  *uint16
	flags           uint32
	callback, param uintptr
	image           int32
}

// ChooseFolder runs on the owner's locked thread. The shell returns an
// allocated item ID list even when it cannot resolve a filesystem path.
func ChooseFolder(owner uintptr, title string) (string, bool, error) {
	label, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return "", false, err
	}
	if err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		return "", false, err
	}
	defer windows.CoUninitialize()
	var buf [windows.MAX_PATH]uint16
	info := browseInfo{owner: owner, display: &buf[0], title: label, flags: 1 | 0x40} // filesystem folders, resizable dialog
	item, _, _ := browseFolder.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(&info)
	if item == 0 {
		return "", false, nil
	}
	defer freeFolder.Call(item)
	ok, _, _ := folderPath.Call(item, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return "", false, errors.New("winui: cannot resolve selected folder path")
	}
	return windows.UTF16ToString(buf[:]), true, nil
}
