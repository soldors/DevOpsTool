package main

// ui_v20_a11y_notify_windows_test.go · day-v20 D1: property-notify ABI verification (two-arch).
//
// Compares the corrected Go raise against the known-correct native reference (checks/D1-ref-*.log):
//   - VARIANT layout: sizeof/offset must match native (x64 24/8, x86 16/8), VARIANT_TRUE=-1;
//   - a real host provider (UiaHostProviderFromHwnd) receives the calls; raise returns S_OK (0x0)
//     for BOOL(TRUE->FALSE), BSTR(Name) and Structure — matching the native reference.
// Run on both GOARCH amd64 and 386.

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	u20HostProvider = u20Core.NewProc("UiaHostProviderFromHwnd")
	k32             = windows.NewLazySystemDLL("kernel32.dll")
	pGetModuleHandle = k32.NewProc("GetModuleHandleW")
	pCreateWindowEx  = windows.NewLazySystemDLL("user32.dll").NewProc("CreateWindowExW")
	pDestroyWindow   = windows.NewLazySystemDLL("user32.dll").NewProc("DestroyWindow")
)

func u20TestHostProvider(t *testing.T) (uintptr, uintptr) {
	t.Helper()
	if !u20Available() || u20HostProvider.Find() != nil {
		t.Skip("UIA raise/host provider API unavailable")
	}
	cls, _ := windows.UTF16PtrFromString("STATIC")
	txt, _ := windows.UTF16PtrFromString("d1")
	hInst, _, _ := pGetModuleHandle.Call(0)
	hwnd, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(txt)),
		0x80000000 /*WS_POPUP*/, 0, 0, 50, 50, 0, 0, hInst, 0)
	if hwnd == 0 {
		t.Fatalf("CreateWindowEx failed")
	}
	var prov uintptr
	hr, _, _ := u20HostProvider.Call(hwnd, uintptr(unsafe.Pointer(&prov)))
	if int32(hr) != 0 || prov == 0 {
		pDestroyWindow.Call(hwnd)
		t.Fatalf("UiaHostProviderFromHwnd hr=0x%x prov=0x%x", hr, prov)
	}
	return hwnd, prov
}

func TestD20VariantLayoutMatchesNative(t *testing.T) {
	size, boolOff, bstrOff := u20VariantLayout()
	wantSize := 24
	if runtime.GOARCH == "386" {
		wantSize = 16
	}
	if size != wantSize {
		t.Fatalf("sizeof(VARIANT)=%d want %d (arch %s)", size, wantSize, runtime.GOARCH)
	}
	if boolOff != 8 || bstrOff != 8 {
		t.Fatalf("union offset bool=%d bstr=%d want 8", boolOff, bstrOff)
	}
	if u20VariantTrue != -1 {
		t.Fatalf("VARIANT_TRUE=%d want -1", u20VariantTrue)
	}
	t.Logf("arch=%s sizeof(VARIANT)=%d offset=8 VARIANT_TRUE=-1 (matches native ref)", runtime.GOARCH, size)
}

func TestD20RaisePropertyBoolSOK(t *testing.T) {
	hwnd, prov := u20TestHostProvider(t)
	defer pDestroyWindow.Call(hwnd)
	hr := u20RaisePropertyBool(prov, u20IsEnabledPropertyId, true, false)
	if int32(hr) != 0 {
		t.Fatalf("raise bool hr=0x%x want S_OK", hr)
	}
	t.Logf("arch=%s raise_bool_hr=0x%x (S_OK, VARIANT_TRUE=-1)", runtime.GOARCH, hr)
}

func TestD20RaisePropertyNameSOK(t *testing.T) {
	hwnd, prov := u20TestHostProvider(t)
	defer pDestroyWindow.Call(hwnd)
	hr := u20RaisePropertyName(prov, "旧名", "新名")
	if int32(hr) != 0 {
		t.Fatalf("raise name hr=0x%x want S_OK", hr)
	}
	t.Logf("arch=%s raise_name_hr=0x%x (S_OK, BSTR lifetime ok)", runtime.GOARCH, hr)
}

func TestD20RaiseStructureSOK(t *testing.T) {
	hwnd, prov := u20TestHostProvider(t)
	defer pDestroyWindow.Call(hwnd)
	hr := u20RaiseStructure(prov, u20StructureChildrenInvalidated, []int32{3, 0}) // UiaAppendRuntimeId, id
	if int32(hr) != 0 {
		t.Fatalf("raise structure hr=0x%x want S_OK", hr)
	}
	t.Logf("arch=%s raise_structure_hr=0x%x (S_OK, 4-arg dedicated API)", runtime.GOARCH, hr)
}

// silence unused in case build tags vary
var _ = syscall.Getpid

