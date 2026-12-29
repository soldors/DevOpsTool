package win32

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

type FileOptions struct {
	Title, Directory, Name, DefaultExt string
	Filters                            []FileFilter
	Save, NoOverwritePrompt            bool
}

// Both external owners and host.Window use this guard. Presence, even an empty
// value, means interactive dialogs are forbidden.
func CheckDialog() error {
	if _, isolated := os.LookupEnv("WINUI_CHECK_DESKTOP"); isolated {
		return errors.New("winui: interactive file dialog disabled during checks")
	}
	return nil
}

// Keep the backing arrays separate from the fixed OPENFILENAMEW ABI.
type fileBuffers struct {
	file, filter, title, directory, defaultExt []uint16
}

func (b *fileBuffers) params(owner uintptr, opts FileOptions, multi bool) (fileRequest, error) {
	var o fileRequest
	*b = fileBuffers{}
	if multi && opts.Save {
		return o, errors.New("winui: multiple selection is only supported when opening files")
	}
	ext := strings.TrimPrefix(opts.DefaultExt, ".")
	if ext == "*" {
		ext = ""
	}
	o.size = uint32(unsafe.Sizeof(o))
	o.owner = owner
	for _, field := range []struct {
		value string
		buf   *[]uint16
		ptr   **uint16
	}{
		{opts.Title, &b.title, &o.title},
		{opts.Directory, &b.directory, &o.directory},
		{ext, &b.defaultExt, &o.defaultExt},
	} {
		if field.value != "" {
			words, err := windows.UTF16FromString(field.value)
			if err != nil {
				return o, err
			}
			*field.buf, *field.ptr = words, &words[0]
		}
	}
	for _, item := range opts.Filters {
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
	initial, err := windows.UTF16FromString(opts.Name)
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
	if opts.Save {
		if !opts.NoOverwritePrompt {
			o.flags |= 2 // OFN_OVERWRITEPROMPT
		}
	} else {
		o.flags |= 0x1000 // OFN_FILEMUSTEXIST
		if multi {
			o.flags |= 0x200 // OFN_ALLOWMULTISELECT
		}
	}
	return o, nil
}

func ChooseFile(owner uintptr, opts FileOptions) (string, bool, error) {
	paths, ok, err := chooseFiles(owner, opts, false)
	if !ok {
		return "", false, err
	}
	return paths[0], true, nil
}

func ChooseFiles(owner uintptr, opts FileOptions) ([]string, bool, error) {
	return chooseFiles(owner, opts, true)
}

func chooseFiles(owner uintptr, opts FileOptions, multi bool) ([]string, bool, error) {
	if err := CheckDialog(); err != nil {
		return nil, false, err
	}
	var buffers fileBuffers
	o, err := buffers.params(owner, opts, multi)
	if err != nil {
		return nil, false, err
	}
	proc := openFileName
	if opts.Save {
		proc = saveFileName
	}
	// CommDlgExtendedError is thread-local, including for ownerless dialogs.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(&o)
	runtime.KeepAlive(&buffers)
	var code uintptr
	if ok == 0 {
		code, _, _ = dialogError.Call()
	}
	return fileResult(buffers.file, multi, o.offset, ok != 0, code)
}

func fileResult(buf []uint16, multi bool, offset uint16, ok bool, code uintptr) ([]string, bool, error) {
	if !ok {
		switch code {
		case 0:
			return nil, false, nil
		case 0x3003: // FNERR_BUFFERTOOSMALL
			return nil, false, errors.New("winui: file selection exceeds the dialog buffer (0x3003); select fewer files")
		default:
			return nil, false, fmt.Errorf("winui: file dialog error %#x", code)
		}
	}
	end := slices.Index(buf, 0)
	if end <= 0 {
		return nil, false, errors.New("winui: empty or unterminated file path")
	}
	first := windows.UTF16ToString(buf[:end])
	// A single selection can leave bytes from a longer initial name past
	// its terminator. nFileOffset then points inside the first string.
	rest := buf[end+1:]
	if !multi || (offset != 0 && int(offset) < end) || len(rest) == 0 || rest[0] == 0 {
		return []string{first}, true, nil
	}
	var paths []string
	for {
		n := slices.Index(rest, 0)
		if n < 0 {
			return nil, false, errors.New("winui: unterminated file list")
		}
		if n == 0 {
			return paths, true, nil
		}
		paths = append(paths, filepath.Join(first, windows.UTF16ToString(rest[:n])))
		rest = rest[n+1:]
	}
}
