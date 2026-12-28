package win32

import (
	"errors"
	"fmt"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clipKernel   = windows.NewLazySystemDLL("kernel32.dll")
	globalAlloc  = clipKernel.NewProc("GlobalAlloc")
	globalFree   = clipKernel.NewProc("GlobalFree")
	globalLock   = clipKernel.NewProc("GlobalLock")
	globalUnlock = clipKernel.NewProc("GlobalUnlock")
	globalSize   = clipKernel.NewProc("GlobalSize")
	openClip     = user.NewProc("OpenClipboard")
	closeClip    = user.NewProc("CloseClipboard")
	emptyClip    = user.NewProc("EmptyClipboard")
	setClip      = user.NewProc("SetClipboardData")
	getClip      = user.NewProc("GetClipboardData")
)

const unicodeText = 13
const maxClipBytes = 64 << 20

// Clipboard must be opened, used and closed on a single OS thread.
type Clipboard struct{}

func (Clipboard) Open(owner uintptr) bool { ok, _, _ := openClip.Call(owner); return ok != 0 }
func (Clipboard) Close()                  { closeClip.Call() }

func (Clipboard) Read() (string, error) {
	h, _, _ := getClip.Call(unicodeText)
	if h == 0 {
		return "", errors.New("winui: no Unicode clipboard text")
	}
	size, _, _ := globalSize.Call(h)
	if size < 2 || size > maxClipBytes {
		return "", errors.New("winui: invalid or oversized clipboard text")
	}
	addr, _, err := globalLock.Call(h)
	if addr == 0 {
		return "", fmt.Errorf("winui: lock clipboard: %w", err)
	}
	defer globalUnlock.Call(h)
	data := unsafe.Slice(MessageData[uint16](addr), size/2)
	n := slices.Index(data, uint16(0))
	if n < 0 {
		return "", errors.New("winui: unterminated clipboard text")
	}
	return windows.UTF16ToString(data[:n]), nil
}

func (Clipboard) Write(text string) error {
	data, err := clipWords(text)
	if err != nil {
		return err
	}
	h, _, err := globalAlloc.Call(2, uintptr(2*len(data))) // GMEM_MOVEABLE
	if h == 0 {
		return fmt.Errorf("winui: allocate clipboard: %w", err)
	}
	defer func() {
		if h != 0 {
			globalFree.Call(h)
		}
	}()
	addr, _, err := globalLock.Call(h)
	if addr == 0 {
		return fmt.Errorf("winui: lock clipboard: %w", err)
	}
	copy(unsafe.Slice(MessageData[uint16](addr), len(data)), data)
	globalUnlock.Call(h)
	// Keep the previous clipboard intact through all allocation and validation.
	if ok, _, err := emptyClip.Call(); ok == 0 {
		return fmt.Errorf("winui: empty clipboard: %w", err)
	}
	if ok, _, err := setClip.Call(unicodeText, h); ok == 0 {
		return fmt.Errorf("winui: set clipboard: %w", err)
	}
	h = 0 // ownership passed to Windows
	return nil
}

func clipWords(text string) ([]uint16, error) {
	if len(text) > maxClipBytes {
		return nil, errors.New("winui: oversized clipboard input")
	}
	words, err := windows.UTF16FromString(text)
	if err != nil {
		return nil, err
	}
	if len(words) > maxClipBytes/2 {
		return nil, errors.New("winui: oversized clipboard text")
	}
	return words, nil
}
