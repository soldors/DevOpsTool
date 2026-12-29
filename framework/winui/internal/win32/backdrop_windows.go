package win32

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Backdrop selects an optional system backdrop material. Values are kept
// aligned with host.Backdrop so the host can expose a type alias.
type Backdrop uint8

const (
	BackdropNone Backdrop = iota
	BackdropMica
	BackdropAcrylic
	BackdropBlur // Effective only: the legacy blur fallback for Mica.
)

var (
	backdropNtdll                         = windows.NewLazySystemDLL("ntdll.dll")
	backdropRtlGetVersion                 = backdropNtdll.NewProc("RtlGetVersion")
	backdropDwmapi                        = windows.NewLazySystemDLL("dwmapi.dll")
	backdropDwmIsCompositionEnabled       = backdropDwmapi.NewProc("DwmIsCompositionEnabled")
	backdropDwmExtendFrameIntoClientArea  = backdropDwmapi.NewProc("DwmExtendFrameIntoClientArea")
	backdropDwmSetWindowAttribute         = backdropDwmapi.NewProc("DwmSetWindowAttribute")
	backdropSetWindowCompositionAttribute = user.NewProc("SetWindowCompositionAttribute")
)

// ABI mirrors for the undocumented WindowCompositionAttribute entry point.
type backdropMargins struct {
	left, right, top, bottom int32
}

type backdropAccentPolicy struct {
	state, flags, gradientColor, animationID uint32
}

type backdropCompositionData struct {
	attribute uint32
	data      *backdropAccentPolicy
	size      uintptr
}

type backdropVersionInfo struct {
	size, major, minor, build, platform uint32
	service                             [128]uint16
}

// backdropVersion reads the real kernel version rather than the manifest
// version, so old Windows does not look like Windows 10 after compatibility
// shims. Failure returns zeros and the caller takes the unsupported path.
func backdropVersion() (major, minor, build uint32) {
	if backdropRtlGetVersion.Find() == nil {
		var v backdropVersionInfo
		v.size = uint32(unsafe.Sizeof(v))
		if status, _, _ := backdropRtlGetVersion.Call(uintptr(unsafe.Pointer(&v))); status == 0 {
			return v.major, v.minor, v.build
		}
	}
	if v := windows.RtlGetVersion(); v != nil {
		return v.MajorVersion, v.MinorVersion, v.BuildNumber
	}
	return 0, 0, 0
}

func backdropCompositionEnabled() bool {
	if backdropDwmIsCompositionEnabled.Find() != nil {
		return false
	}
	var enabled int32
	hr, _, _ := backdropDwmIsCompositionEnabled.Call(uintptr(unsafe.Pointer(&enabled)))
	return hr == 0 && enabled != 0
}

func backdropExtend(hwnd uintptr, full bool) bool {
	var m backdropMargins
	if full {
		m = backdropMargins{-1, -1, -1, -1}
	}
	return extendFrame(hwnd, m)
}

func extendFrame(hwnd uintptr, m backdropMargins) bool {
	if backdropDwmExtendFrameIntoClientArea.Find() != nil {
		return false
	}
	hr, _, _ := backdropDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&m)))
	return hr == 0
}

func backdropSetAttribute(hwnd uintptr, attribute uint32, value uint32) bool {
	if backdropDwmSetWindowAttribute.Find() != nil {
		return false
	}
	hr, _, _ := backdropDwmSetWindowAttribute.Call(hwnd, uintptr(attribute), uintptr(unsafe.Pointer(&value)), 4)
	return hr == 0
}

// ApplyWindowShadow requests the standard DWM drop shadow on a borderless
// top-level window via 1px non-client frame extension. It is a safe no-op
// when DWM composition is unavailable (Win7 classic, RDP, isolated checks).
func ApplyWindowShadow(hwnd uintptr, enabled bool) bool {
	if hwnd == 0 || !backdropCompositionEnabled() || backdropDwmExtendFrameIntoClientArea.Find() != nil {
		return false
	}
	return setShadowFrame(hwnd, enabled, backdropSetAttribute, extendFrame)
}

func setShadowFrame(hwnd uintptr, enabled bool, set func(uintptr, uint32, uint32) bool, extend func(uintptr, backdropMargins) bool) bool {
	if !enabled {
		return extend(hwnd, backdropMargins{})
	}
	// DWMWA_NCRENDERING_POLICY = DWMNCRP_ENABLED. Do not cache a partial
	// success if either the policy or the one-pixel extension was rejected.
	return set(hwnd, 2, 2) && extend(hwnd, backdropMargins{1, 1, 1, 1})
}

// SetWindowDarkMode keeps the system-painted Mica/Acrylic tint aligned with
// the view's light or dark Theme. Windows 10 20H1+ and Windows 11 use
// attribute 20; 1903/1909 used attribute 19.
func SetWindowDarkMode(hwnd uintptr, dark bool) {
	if hwnd == 0 || backdropDwmSetWindowAttribute.Find() != nil {
		return
	}
	var value uint32
	if dark {
		value = 1
	}
	if backdropSetAttribute(hwnd, 20, value) {
		return
	}
	backdropSetAttribute(hwnd, 19, value)
}

// Keep the nested pointer visible to Go throughout the native call, including
// stack moves. Both enabling and restoring the accent use the same ABI.
func setAccentPolicy(hwnd uintptr, policy *backdropAccentPolicy) bool {
	data := backdropCompositionData{attribute: 19, data: policy, size: unsafe.Sizeof(*policy)}
	ok, _, _ := backdropSetWindowCompositionAttribute.Call(hwnd, uintptr(unsafe.Pointer(&data)))
	runtime.KeepAlive(&data)
	return ok != 0
}

// The legacy API cannot produce Mica. Keep the reported material paired
// with the accent state that was actually requested.
func legacyAccent(want Backdrop, dark bool) (backdropAccentPolicy, Backdrop) {
	if want == BackdropMica {
		return backdropAccentPolicy{state: 3, flags: 2}, BackdropBlur // ACCENT_ENABLE_BLURBEHIND
	}
	// ACCENT_ENABLE_ACRYLICBLURBEHIND, AABBGGRR.
	shade := uint32(0xF3)
	if dark {
		shade = 0x1F
	}
	color := uint32(0xCC)<<24 | shade<<16 | shade<<8 | shade
	return backdropAccentPolicy{state: 4, flags: 2, gradientColor: color}, BackdropAcrylic
}

func restoreBackdrop(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	major, _, build := backdropVersion()
	if major >= 10 && build >= 22621 {
		backdropSetAttribute(hwnd, 38, 1) // DWMSBT_NONE
	}
	if backdropSetWindowCompositionAttribute.Find() == nil {
		setAccentPolicy(hwnd, &backdropAccentPolicy{}) // ACCENT_DISABLED
	}
	backdropExtend(hwnd, false)
}

// ApplyBackdrop applies the strongest backdrop the current desktop supports
// and returns the material actually in effect. Unsupported Windows versions,
// disabled DWM composition, remote sessions without composition, and isolated
// non-interactive test desktops all silently fall back to BackdropNone.
func ApplyBackdrop(hwnd uintptr, want Backdrop, dark bool) Backdrop {
	if hwnd == 0 {
		return BackdropNone
	}
	if want == BackdropNone || (want != BackdropMica && want != BackdropAcrylic) {
		restoreBackdrop(hwnd)
		return BackdropNone
	}
	if !backdropCompositionEnabled() {
		restoreBackdrop(hwnd)
		return BackdropNone
	}
	major, _, build := backdropVersion()
	if major < 10 || (major == 10 && build < 17134) {
		return BackdropNone
	}
	if major >= 10 && build >= 22621 {
		SetWindowDarkMode(hwnd, dark)
		if backdropExtend(hwnd, true) {
			value := uint32(2) // DWMSBT_MAINWINDOW (Mica)
			if want == BackdropAcrylic {
				value = 3 // DWMSBT_TRANSIENTWINDOW (Acrylic)
			}
			if backdropSetAttribute(hwnd, 38, value) {
				return want
			}
			// An earlier successful system material must not survive the
			// transition to an accent-based fallback.
			restoreBackdrop(hwnd)
		}
	}
	if major == 10 && build >= 17134 && backdropSetWindowCompositionAttribute.Find() == nil {
		SetWindowDarkMode(hwnd, dark)
		policy, actual := legacyAccent(want, dark)
		if backdropExtend(hwnd, true) && setAccentPolicy(hwnd, &policy) {
			return actual
		}
	}
	restoreBackdrop(hwnd)
	return BackdropNone
}
