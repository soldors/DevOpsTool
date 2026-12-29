package win32

import (
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Notification icon actions and flags used by Shell_NotifyIconW.
const (
	NimAdd uint32 = iota
	NimModify
	NimDelete
)

const (
	NifMessage uint32 = 1
	NifIcon    uint32 = 2
	NifTip     uint32 = 4
	NifInfo    uint32 = 0x10
)

const NiifInfo uint32 = 1

// NotifyIconDataW is the Win7+ NOTIFYICONDATAW layout. Its field order and
// types also preserve the Windows x86/x64 offsets checked by the ABI test.
type NotifyIconDataW struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	TimeoutOrVersion uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

var (
	trayShell             = windows.NewLazySystemDLL("shell32.dll")
	shellNotifyIconProc   = trayShell.NewProc("Shell_NotifyIconW")
	registerWindowMessage = user.NewProc("RegisterWindowMessageW")
	taskbarCreated        = sync.OnceValue(func() uint32 {
		name, _ := windows.UTF16PtrFromString("TaskbarCreated")
		r, _, _ := registerWindowMessage.Call(uintptr(unsafe.Pointer(name)))
		return uint32(r)
	})
)

// TaskbarCreatedMessage is the broadcast message sent when Explorer restarts.
func TaskbarCreatedMessage() uint32 { return taskbarCreated() }

func copyNotifyUTF16(dst []uint16, s string) {
	for i := range dst {
		dst[i] = 0
	}
	if len(dst) == 0 {
		return
	}
	runes := make([]rune, 0, len(s))
	for _, r := range s {
		if r != 0 {
			runes = append(runes, r)
		}
	}
	units := utf16.Encode(runes)
	limit := len(dst) - 1
	if len(units) > limit {
		units = units[:limit]
		if n := len(units); n > 0 && units[n-1] >= 0xD800 && units[n-1] <= 0xDBFF {
			units = units[:n-1]
		}
	}
	copy(dst, units)
}

func SetNotifyIconTip(d *NotifyIconDataW, tip string) {
	if d != nil {
		copyNotifyUTF16(d.SzTip[:], tip)
	}
}

func SetNotifyIconInfo(d *NotifyIconDataW, title, body string) {
	if d != nil {
		copyNotifyUTF16(d.SzInfoTitle[:], title)
		copyNotifyUTF16(d.SzInfo[:], body)
	}
}

// NewNotifyIconData fills the common add/modify fields.
func NewNotifyIconData(hwnd uintptr, id, callback uint32, icon uintptr, tip string) NotifyIconDataW {
	d := NotifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(NotifyIconDataW{})),
		Hwnd:             hwnd,
		UID:              id,
		UFlags:           NifMessage | NifIcon | NifTip,
		UCallbackMessage: callback,
		HIcon:            icon,
	}
	SetNotifyIconTip(&d, tip)
	return d
}

func ShellNotifyIcon(action uint32, data *NotifyIconDataW) bool {
	if data == nil || data.CbSize == 0 || shellNotifyIconProc.Find() != nil {
		return false
	}
	ok, _, _ := shellNotifyIconProc.Call(uintptr(action), uintptr(unsafe.Pointer(data)))
	return ok != 0
}
