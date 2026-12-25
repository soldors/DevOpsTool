package homemon

import (
	"context"
	"testing"
	"unsafe"
)

func TestProcessMemoryCountersEX2SizeAndFallback(t *testing.T) {
	want := uintptr(96)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 56
	}
	if got := unsafe.Sizeof(processMemoryCountersEx2{}); got != want {
		t.Fatalf("processMemoryCountersEx2 size=%d want %d", got, want)
	}
	// PrivateWorkingSetSize must sit at byte 80 on amd64 and byte 44 on 386.
	off := unsafe.Offsetof(processMemoryCountersEx2{}.privateWorkingSet)
	wantOff := uintptr(80)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		wantOff = 44
	}
	if off != wantOff {
		t.Fatalf("privateWorkingSet offset=%d want %d", off, wantOff)
	}

	ex2Called, basicCalled := 0, 0
	ex2 := func(uintptr) (uint64, bool) { ex2Called++; return 64 << 20, true }
	basic := func(uintptr) (uint64, bool) { basicCalled++; return 128 << 20, true }

	// EX2 valid -> preferred, no fallback call.
	if got := processBytesFromReaders(123, ex2, basic); got != 64<<20 {
		t.Fatalf("EX2 value ignored: %d", got)
	}
	if ex2Called != 1 || basicCalled != 0 {
		t.Fatalf("reader counts ex2=%d basic=%d", ex2Called, basicCalled)
	}

	// EX2 fails (e.g. Win7) -> falls back to WorkingSet.
	ex2Fail := func(uintptr) (uint64, bool) { return 0, false }
	if got := processBytesFromReaders(123, ex2Fail, basic); got != 128<<20 {
		t.Fatalf("fallback WorkingSet=%d want %d", got, 128<<20)
	}

	// EX2 succeeds but reports 0 -> still falls back to WorkingSet.
	ex2Zero := func(uintptr) (uint64, bool) { return 0, true }
	if got := processBytesFromReaders(123, ex2Zero, basic); got != 128<<20 {
		t.Fatalf("zero EX2 fallback WorkingSet=%d want %d", got, 128<<20)
	}

	// Both unavailable -> 0.
	if got := processBytesFromReaders(123, ex2Fail, func(uintptr) (uint64, bool) { return 0, false }); got != 0 {
		t.Fatalf("all failed got=%d want 0", got)
	}
}

func TestDiskUsageAndProcessBytesLive(t *testing.T) {
	_, _, _, drive, ok := diskUsage()
	if !ok || drive == "" {
		t.Fatalf("diskUsage drive=%q ok=%v", drive, ok)
	}
	s := Local()(context.Background())
	if s.DiskDrive != drive {
		t.Fatalf("Snapshot.DiskDrive=%q want %q", s.DiskDrive, drive)
	}
	if len(s.Programs) == 0 {
		t.Fatal("expected process rows")
	}
	for _, p := range s.Programs {
		if p.Bytes == 0 {
			t.Fatalf("process %s has zero bytes", p.Name)
		}
	}
}
