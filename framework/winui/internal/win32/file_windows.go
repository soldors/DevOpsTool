package win32

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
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

type FileFilter struct {
	Name, Pattern string
}

// Keep the backing arrays separate from the fixed OPENFILENAMEW ABI.
type fileBuffers struct {
	file, filter, title, directory, defaultExt []uint16
}

func (b *fileBuffers) params(owner uintptr, title, dir, name, ext string, filters []FileFilter, save bool) (fileRequest, error) {
	var o fileRequest
	*b = fileBuffers{}
	o.size = uint32(unsafe.Sizeof(o))
	o.owner = owner
	for _, field := range []struct {
		value string
		buf   *[]uint16
		ptr   **uint16
	}{
		{title, &b.title, &o.title},
		{dir, &b.directory, &o.directory},
		{strings.TrimPrefix(ext, "."), &b.defaultExt, &o.defaultExt},
	} {
		if field.value != "" {
			words, err := windows.UTF16FromString(field.value)
			if err != nil {
				return o, err
			}
			*field.buf, *field.ptr = words, &words[0]
		}
	}
	for _, item := range filters {
		for _, part := range [...]string{item.Name, item.Pattern} {
			if strings.TrimSpace(part) == "" {
				return o, errors.New("winui: file filter needs a name and pattern")
			}
			words, err := windows.UTF16FromString(part)
			if err != nil {
				return o, err
			}
			b.filter = append(b.filter, words...)
		}
	}
	if len(b.filter) != 0 {
		b.filter = append(b.filter, 0)
		o.filter, o.index = &b.filter[0], 1
	}
	initial, err := windows.UTF16FromString(name)
	if err != nil {
		return o, err
	}
	if len(initial) > 32768 {
		return o, errors.New("winui: file name too long")
	}
	b.file = make([]uint16, 32768)
	copy(b.file, initial)
	o.file, o.capacity = &b.file[0], uint32(len(b.file))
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
func ChooseFile(owner uintptr, title, dir, name, ext string, filters []FileFilter, save bool) (string, bool, error) {
	var buffers fileBuffers
	o, err := buffers.params(owner, title, dir, name, ext, filters, save)
	if err != nil {
		return "", false, err
	}
	proc := openFileName
	if save {
		proc = saveFileName
	}
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(&buffers)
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
