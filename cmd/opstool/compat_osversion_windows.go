package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// osVersionInfoEx mirrors RTL_OSVERSIONINFOEXW. RtlGetVersion is the reliable
// probe: GetVersionEx is shimmed by application compatibility settings.
type osVersionInfoEx struct {
	size             uint32
	major, minor     uint32
	build, platform  uint32
	csd              [128]uint16
	servicePackMajor uint16
	servicePackMinor uint16
	suiteMask        uint16
	productType      byte
	reserved         byte
}

var (
	ntdllVersion        = windows.NewLazySystemDLL("ntdll.dll")
	rtlGetVersionProc   = ntdllVersion.NewProc("RtlGetVersion")
	windowsVersionProbe = queryWindowsVersion
)

func queryWindowsVersion() (major, minor, build uint32, ok bool) {
	if err := rtlGetVersionProc.Find(); err != nil {
		return 0, 0, 0, false
	}
	info := osVersionInfoEx{size: uint32(unsafe.Sizeof(osVersionInfoEx{}))}
	r1, _, _ := rtlGetVersionProc.Call(uintptr(unsafe.Pointer(&info)))
	if r1 != 0 {
		return 0, 0, 0, false
	}
	return info.major, info.minor, info.build, true
}

// checkWindowsVersion enforces the documented floor: Windows 7 SP1 (6.1.7601).
// Anything below that predates the API surface used by the GDI workbench.
func checkWindowsVersion(major, minor, build uint32) error {
	if major > 6 || (major == 6 && (minor > 1 || (minor == 1 && build >= 7601))) {
		return nil
	}
	return fmt.Errorf("OpsTool 需要 Windows 7 SP1（6.1.7601）或更高版本；当前为 Windows %d.%d build %d。Win7 请安装 SP1 与 KB2533623 后重试", major, minor, build)
}

// checkWindowsStartupGate is the process startup gate. It does not depend on
// any Win8+ export; a failed/unavailable probe fails open to legacy systems so
// an API-resolution failure can never itself block startup.
func checkWindowsStartupGate() error {
	major, minor, build, ok := windowsVersionProbe()
	if !ok {
		return nil
	}
	return checkWindowsVersion(major, minor, build)
}
