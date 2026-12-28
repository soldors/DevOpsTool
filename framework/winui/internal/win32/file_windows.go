package win32

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	commonDialogs = windows.NewLazySystemDLL("comdlg32.dll")
	openFileName  = commonDialogs.NewProc("GetOpenFileNameW")
	saveFileName  = commonDialogs.NewProc("GetSaveFileNameW")
	dialogError   = commonDialogs.NewProc("CommDlgExtendedError")
)

type fileRequest struct {
	size                uint32
	owner, instance     uintptr
	filter, custom      *uint16
	customSize, index   uint32
	file                *uint16
	capacity            uint32
	fileTitle           *uint16
	titleCapacity       uint32
	directory, title    *uint16
	flags               uint32
	offset, extension   uint16
	defaultExt          *uint16
	data, hook          uintptr
	template            *uint16
	reserved            uintptr
	reserved32, flagsEx uint32
}

func fileParams(owner uintptr, title, dir, name string, save bool) (fileRequest, error) {
	var o fileRequest
	o.size = uint32(unsafe.Sizeof(o))
	o.owner = owner
	var err error
	if title != "" {
		if o.title, err = windows.UTF16PtrFromString(title); err != nil {
			return o, err
		}
	}
	if dir != "" {
		if o.directory, err = windows.UTF16PtrFromString(dir); err != nil {
			return o, err
		}
	}
	initial, err := windows.UTF16FromString(name)
	if err != nil {
		return o, err
	}
	if len(initial) > 32768 {
		return o, errors.New("winui: file name too long")
	}
	buf := make([]uint16, 32768)
	copy(buf, initial)
	o.file, o.capacity = &buf[0], uint32(len(buf))
	// Explorer, hide read-only, no current-directory changes, existing path,
	// no recent-file history and no test write on the selected path.
	o.flags = 0x80000 | 4 | 8 | 0x800 | 0x2000000 | 0x10000
	if save {
		o.flags |= 2
	} else {
		o.flags |= 0x1000
	}
	return o, nil
}

// ChooseFile returns cancellation separately from a common-dialog error.
func ChooseFile(owner uintptr, title, dir, name string, save bool) (string, bool, error) {
	o, err := fileParams(owner, title, dir, name, save)
	if err != nil {
		return "", false, err
	}
	proc := openFileName
	if save {
		proc = saveFileName
	}
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(o)
	var code uintptr
	if ok == 0 {
		code, _, _ = dialogError.Call()
	}
	return fileResult(o, ok != 0, code)
}
func fileResult(o fileRequest, ok bool, code uintptr) (string, bool, error) {
	if !ok {
		if code != 0 {
			return "", false, fmt.Errorf("winui: file dialog error %#x", code)
		}
		return "", false, nil
	}
	return windows.UTF16ToString(unsafe.Slice(o.file, o.capacity)), true, nil
}
