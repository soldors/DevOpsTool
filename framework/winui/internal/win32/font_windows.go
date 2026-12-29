package win32

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user         = windows.NewLazySystemDLL("user32.dll")
	getDC        = user.NewProc("GetDC")
	releaseDC    = user.NewProc("ReleaseDC")
	drawText     = user.NewProc("DrawTextW")
	enumFamilies = gdi.NewProc("EnumFontFamiliesExW")
	createFont   = gdi.NewProc("CreateFontW")
	getFace      = gdi.NewProc("GetTextFaceW")
	textExtent   = gdi.NewProc("GetTextExtentPoint32W")
	setBkMode    = gdi.NewProc("SetBkMode")
	setTextColor = gdi.NewProc("SetTextColor")
)

type enumLogFontEx struct {
	logFont  logFontW
	fullName [64]uint16
	style    [32]uint16
	script   [32]uint16
}

type logFontW struct {
	height, width, escapement, orientation, weight                                              int32
	italic, underline, strikeOut, charSet, outPrecision, clipPrecision, quality, pitchAndFamily byte
	faceName                                                                                    [32]uint16
}

// ScreenDC borrows a common DC. Release on the acquiring thread.
func ScreenDC() uintptr          { dc, _, _ := getDC.Call(0); return dc }
func ReleaseScreenDC(dc uintptr) { releaseDC.Call(0, dc) }

// Called once by the font catalog. Windows callback thunks cannot be freed.
func EnumerateFamilies() map[string]bool {
	dc := ScreenDC()
	if dc == 0 {
		return nil
	}
	defer ReleaseScreenDC(dc)
	names := make(map[string]bool)
	cb := syscall.NewCallback(func(info *enumLogFontEx, _, _, _ uintptr) uintptr {
		if name := windows.UTF16ToString(info.logFont.faceName[:]); name != "" {
			names[strings.ToLower(name)] = true
		}
		return 1
	})
	lf := logFontW{charSet: 1}
	enumFamilies.Call(dc, uintptr(unsafe.Pointer(&lf)), cb, 0, 0)
	return names
}

func CreateFont(face string, height, weight int32, quality byte) uintptr {
	ptr, err := windows.UTF16PtrFromString(face)
	if err != nil {
		return 0
	}
	font, _, _ := createFont.Call(uintptr(-height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, uintptr(quality), 0, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
	return font
}
func DeleteFont(font uintptr) {
	if font != 0 {
		deleteObject.Call(font)
	}
}

func FontFace(font uintptr) string {
	if font == 0 {
		return ""
	}
	dc := ScreenDC()
	if dc == 0 {
		return ""
	}
	defer ReleaseScreenDC(dc)
	prev, _, _ := syscall.SyscallN(selectObject.Addr(), dc, font)
	if prev == 0 || prev == ^uintptr(0) {
		return ""
	}
	defer syscall.SyscallN(selectObject.Addr(), dc, prev)
	var buf [64]uint16
	n, _, _ := getFace.Call(dc, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func Extent(dc, font uintptr, s string) (int32, int32) {
	if dc == 0 || s == "" {
		return 0, 0
	}
	chars, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, 0
	}
	prev, _, _ := syscall.SyscallN(selectObject.Addr(), dc, font)
	var size struct{ w, h int32 }
	textExtent.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&size)))
	if prev != 0 && prev != ^uintptr(0) {
		syscall.SyscallN(selectObject.Addr(), dc, prev)
	}
	runtime.KeepAlive(chars)
	return size.w, size.h
}

const (
	SingleLine = 0x0020 | 0x0004 | 0x0800 // vertical center, no mnemonic
	Ellipsis   = 0x8000
	Wrap       = 0x0010 | 0x0800
	CalcRect   = 0x0400
)

// Text restores all DC state it changes. DT_CALCRECT only measures.
func Text(dc, font uintptr, r Rect, color COLORREF, s string, flags uintptr) int32 {
	_, height := TextSize(dc, font, r, color, s, flags)
	return height
}

// TextSize also returns the width chosen by DT_CALCRECT. A long token
// without a line break can exceed the requested wrapping width.
func TextSize(dc, font uintptr, r Rect, color COLORREF, s string, flags uintptr) (int32, int32) {
	if dc == 0 || s == "" {
		return 0, 0
	}
	chars, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, 0
	}
	prev, _, _ := syscall.SyscallN(selectObject.Addr(), dc, font)
	var bk, ink uintptr
	// These calls pass only scalar values. SyscallN avoids heap-allocating
	// a LazyProc.Call argument slice on each color/mode change and restore.
	if flags&CalcRect == 0 {
		bk, _, _ = syscall.SyscallN(setBkMode.Addr(), dc, 1)
		ink, _, _ = syscall.SyscallN(setTextColor.Addr(), dc, uintptr(color))
	}
	drawText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&r)), flags)
	if flags&CalcRect == 0 {
		syscall.SyscallN(setTextColor.Addr(), dc, ink)
		syscall.SyscallN(setBkMode.Addr(), dc, bk)
	}
	if prev != 0 && prev != ^uintptr(0) {
		syscall.SyscallN(selectObject.Addr(), dc, prev)
	}
	runtime.KeepAlive(chars)
	return r.Right - r.Left, r.Bottom - r.Top
}
