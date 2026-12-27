package main

import (
	"strings"
	"sync/atomic"
	"testing"
	"unsafe"
)

func TestCompat386AtomicFieldAlignment(t *testing.T) {
	var st streamExportState
	if got := unsafe.Offsetof(st.rows) % 8; got != 0 {
		t.Fatalf("streamExportState.rows offset=%d not 8-byte aligned on this GOARCH", unsafe.Offsetof(st.rows))
	}
	if got := unsafe.Offsetof(st.bytes) % 8; got != 0 {
		t.Fatalf("streamExportState.bytes offset=%d not 8-byte aligned", unsafe.Offsetof(st.bytes))
	}
	// Exercise the raw 64-bit atomics that used to hit an unaligned address on 386.
	atomic.StoreInt64(&st.rows, 7)
	atomic.StoreInt64(&st.bytes, 11)
	if atomic.LoadInt64(&st.rows) != 7 || atomic.LoadInt64(&st.bytes) != 11 {
		t.Fatal("stream export 64-bit atomic roundtrip")
	}
}

func TestCompatWindowsVersionGate(t *testing.T) {
	if got := unsafe.Sizeof(osVersionInfoEx{}); got != 284 {
		t.Fatalf("osVersionInfoEx size=%d want 284", got)
	}
	if major, minor, build, ok := queryWindowsVersion(); !ok || major < 6 {
		t.Fatalf("RtlGetVersion probe failed: %d.%d.%d ok=%v", major, minor, build, ok)
	}
	for _, tc := range []struct {
		major, minor, build uint32
		ok                  bool
	}{
		{5, 2, 3790, false}, // XP x64
		{6, 0, 6002, false}, // Vista
		{6, 1, 7600, false}, // Win7 RTM needs SP1
		{6, 1, 7601, true},  // Win7 SP1 floor
		{6, 2, 9200, true},  // Win8
		{10, 0, 19045, true},
	} {
		err := checkWindowsVersion(tc.major, tc.minor, tc.build)
		if (err == nil) != tc.ok {
			t.Fatalf("checkWindowsVersion(%d,%d,%d)=%v want ok=%v", tc.major, tc.minor, tc.build, err, tc.ok)
		}
		if err != nil && !strings.Contains(err.Error(), "Windows 7 SP1") {
			t.Fatalf("gate error lacks actionable Win7 SP1 hint: %v", err)
		}
	}
	old := windowsVersionProbe
	defer func() { windowsVersionProbe = old }()
	windowsVersionProbe = func() (uint32, uint32, uint32, bool) { return 6, 1, 7601, true }
	if err := checkWindowsStartupGate(); err != nil {
		t.Fatalf("Win7 SP1 gate rejected: %v", err)
	}
	windowsVersionProbe = func() (uint32, uint32, uint32, bool) { return 6, 1, 7600, true }
	if err := checkWindowsStartupGate(); err == nil {
		t.Fatal("Win7 RTM should be rejected by startup gate")
	}
}
