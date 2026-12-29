package win32

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func backdropResourceCounts() (gdi, user uintptr) {
	get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
	proc := uintptr(windows.CurrentProcess())
	gdi, _, _ = get.Call(proc, 0)
	user, _, _ = get.Call(proc, 1)
	return
}

func TestBackdropFallbackContract(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, want := range []Backdrop{BackdropNone, BackdropMica, BackdropAcrylic, Backdrop(99)} {
		if got := ApplyBackdrop(0, want, false); got != BackdropNone {
			t.Fatalf("ApplyBackdrop(0,%d) = %d, want BackdropNone", want, got)
		}
	}
	SetWindowDarkMode(0, true)
	major, minor, build := backdropVersion()
	enabled := backdropCompositionEnabled()
	t.Logf("backdrop env: windows %d.%d.%d DWM=%t", major, minor, build, enabled)

	className, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(className)), 0, 1<<31, 0, 0, 240, 120, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal("could not create fallback test window")
	}
	defer destroy.Call(hwnd)
	for _, want := range []Backdrop{BackdropMica, BackdropAcrylic} {
		got := ApplyBackdrop(hwnd, want, false)
		t.Logf("ApplyBackdrop want=%d got=%d", want, got)
		if got != BackdropNone && got != want && !(want == BackdropMica && got == BackdropBlur) {
			t.Fatalf("ApplyBackdrop(%d) returned unrelated %d", want, got)
		}
		if !enabled && got != BackdropNone {
			t.Fatalf("disabled DWM returned %d for %d", got, want)
		}
		if (major < 10 || build < 17134) && got != BackdropNone {
			t.Fatalf("unsupported Windows %d.%d returned %d", major, build, got)
		}
		if next := ApplyBackdrop(hwnd, BackdropNone, false); next != BackdropNone {
			t.Fatalf("BackdropNone restore returned %d", next)
		}
	}
	SetWindowDarkMode(hwnd, true)
	SetWindowDarkMode(hwnd, false)

	beforeG, beforeU := backdropResourceCounts()
	for i := 0; i < 50; i++ {
		_ = ApplyBackdrop(hwnd, BackdropNone, i%2 == 0)
		SetWindowDarkMode(hwnd, i%2 == 0)
	}
	afterG, afterU := backdropResourceCounts()
	t.Logf("backdrop fallback handles: GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	if afterG > beforeG || afterU > beforeU {
		t.Fatalf("BackdropNone produced handle growth: GDI %d->%d USER %d->%d", beforeG, afterG, beforeU, afterU)
	}
}

func TestBackdropCompositionPointerABI(t *testing.T) {
	var policy backdropAccentPolicy
	data := backdropCompositionData{attribute: 19, data: &policy, size: unsafe.Sizeof(policy)}
	ptr := unsafe.Sizeof(uintptr(0))
	if data.data != &policy || data.size != 16 || unsafe.Offsetof(data.data) != ptr ||
		unsafe.Offsetof(data.size) != 2*ptr || unsafe.Sizeof(data) != 3*ptr {
		t.Fatalf("invalid composition layout for %d-byte pointer", ptr)
	}
}

func TestShadowFrameResults(t *testing.T) {
	for _, tc := range []struct {
		enabled, policyOK, extendOK, want bool
	}{
		{true, false, true, false},
		{true, true, false, false},
		{true, true, true, true},
		{false, false, true, true},
		{false, true, false, false},
	} {
		var policyCalled, extendCalled bool
		got := setShadowFrame(7, tc.enabled, func(h uintptr, attr, value uint32) bool {
			if h != 7 || attr != 2 || value != 2 {
				t.Fatal("incorrect NC rendering policy")
			}
			policyCalled = true
			return tc.policyOK
		}, func(h uintptr, m backdropMargins) bool {
			var want backdropMargins
			if tc.enabled {
				want = backdropMargins{1, 1, 1, 1}
			}
			if h != 7 || m != want {
				t.Fatal("incorrect shadow margins", m)
			}
			extendCalled = true
			return tc.extendOK
		})
		if got != tc.want || policyCalled != tc.enabled || extendCalled != (!tc.enabled || tc.policyOK) {
			t.Fatalf("%+v: result=%t policy=%t extend=%t", tc, got, policyCalled, extendCalled)
		}
	}
}

func TestLegacyAccentMaterial(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p, actual := legacyAccent(BackdropMica, dark)
		if p.state != 3 || actual != BackdropBlur {
			t.Fatalf("ordinary blur reported as %d (state %d)", actual, p.state)
		}
		p, actual = legacyAccent(BackdropAcrylic, dark)
		if p.state != 4 || actual != BackdropAcrylic || p.gradientColor == 0 {
			t.Fatalf("acrylic fallback mismatch: %d %+v", actual, p)
		}
	}
}
