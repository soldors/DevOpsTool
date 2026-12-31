package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
)

// p17Sample is a test-only process resource sample. It deliberately excludes
// window titles, SQL, paths and any other business data.
type p17Sample struct {
	PID          int
	Seq          int
	At           time.Time
	Stage        string
	Round        int
	GDI          int
	USER         int
	PrivateBytes uint64
	HeapAlloc    uint64
	Goroutines   int
}

func p17PrivateBytes() uint64 {
	var c processMemoryCountersEx
	c.size = uint32(unsafe.Sizeof(c))
	ok, _, _ := readProcessCounters.Call(^uintptr(0), uintptr(unsafe.Pointer(&c)), uintptr(c.size))
	if ok == 0 {
		return 0
	}
	return uint64(c.privateUsage)
}

func p17TakeSample(stage string, round int) p17Sample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return p17Sample{
		PID: os.Getpid(), At: time.Now(), Stage: stage, Round: round,
		GDI: gdiHandleCount(), USER: userHandleCount(),
		PrivateBytes: p17PrivateBytes(), HeapAlloc: ms.HeapAlloc,
		Goroutines: runtime.NumGoroutine(),
	}
}

// p17Diag is an opt-in, explicitly requested diagnostic stream. High-frequency
// polling is never started unless OPSTOOL_GDI_DIAG names an output file.
type p17Diag struct {
	mu       sync.Mutex
	file     *os.File
	seq      int
	interval time.Duration
}

func p17OpenDiagFromEnv() (*p17Diag, error) {
	path := strings.TrimSpace(os.Getenv("OPSTOOL_GDI_DIAG"))
	if path == "" {
		return nil, nil
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create GDI diagnostic directory: %w", err)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("create GDI diagnostic log: %w", err)
	}
	d := &p17Diag{file: f, interval: 250 * time.Millisecond}
	if raw := strings.TrimSpace(os.Getenv("OPSTOOL_GDI_DIAG_INTERVAL_MS")); raw != "" {
		if ms, err := strconv.Atoi(raw); err == nil && ms >= 10 {
			d.interval = time.Duration(ms) * time.Millisecond
		}
	}
	_, _ = fmt.Fprintln(f, "pid,seq,at,stage,round,gdi,user,private_bytes,heap_alloc,goroutines")
	return d, nil
}

func (d *p17Diag) record(stage string, round int) {
	if d == nil {
		return
	}
	s := p17TakeSample(stage, round)
	d.mu.Lock()
	if d.file != nil {
		d.seq++
		_, _ = fmt.Fprintf(d.file, "%d,%d,%s,%s,%d,%d,%d,%d,%d,%d\n",
			s.PID, d.seq, s.At.Format(time.RFC3339Nano), s.Stage, s.Round,
			s.GDI, s.USER, s.PrivateBytes, s.HeapAlloc, s.Goroutines)
	}
	d.mu.Unlock()
}

func (d *p17Diag) close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	if d.file != nil {
		_ = d.file.Close()
		d.file = nil
	}
	d.mu.Unlock()
}

// p17ReleaseWindowGDI closes every GDI owner a test-only nativeWindow can
// create outside nativePainter (SSH terminal fonts, modal edit/field brushes,
// grid null fonts and the SSH search brush). The production window teardown
// already calls these methods; offline fixtures previously only released the
// painter, leaving 1-2 handles per drawing test. Each release is idempotent.
func p17ReleaseWindowGDI(d *nativeWindow, painters ...nativePainter) {
	if d == nil {
		return
	}
	// Offline previews never receive the normal window close messages.
	if d.modal.hwnd == 0 && d.modal.previewFont != 0 {
		procDeleteObject.Call(d.modal.previewFont)
		d.modal.previewFont = 0
		d.modal.previewFontKey = ""
	}
	if d.settingsDlg.hwnd == 0 && d.settingsDlg.previewFont != 0 {
		procDeleteObject.Call(d.settingsDlg.previewFont)
		d.settingsDlg.previewFont = 0
		d.settingsDlg.previewFontKey = ""
	}
	d.releaseSSHPreferenceFont()
	d.releaseEditBrush()
	d.releaseFieldBrush()
	d.releaseGridNullFont()
	d.releaseSSHSearchBrush()
	if len(painters) == 0 {
		d.painter.release()
		return
	}
	for _, p := range painters {
		p.release()
	}
}

// TestP17PainterReleaseIdempotent covers the explicit-release-then-finalizer
// path. release() has a value receiver, so a deferred release and a later
// finalizer both see the same map: any pen left in iconPens can be deleted
// twice, including a new pen which reused the freed GDI slot.
func TestP17PainterReleaseIdempotent(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	createPen := gdi32.NewProc("CreatePen")
	getObjectType := gdi32.NewProc("GetObjectType")
	before := gdiHandleCount()
	p := newNativePainter(96, newTheme(false))
	defer p.release()
	defer p.release()
	h, _, _ := createPen.Call(0, 1, 0)
	if h == 0 {
		t.Fatal("CreatePen failed")
	}
	key := iconPenKey{width: 1, color: 0}
	p.iconPens[key] = h
	p.release()
	if got := len(p.iconPens); got != 0 {
		t.Fatalf("release retained %d icon pens", got)
	}
	// Simulate the later finalizer after another owner reused the slot.
	reused, _, _ := createPen.Call(0, 1, 0)
	if reused == 0 {
		t.Fatal("CreatePen reuse failed")
	}
	p.release()
	typ, _, _ := getObjectType.Call(reused)
	procDeleteObject.Call(reused)
	if typ == 0 {
		t.Fatal("second release deleted a reused GDI pen handle")
	}
	if after := gdiHandleCount(); after > before {
		t.Fatalf("GDI grew: before=%d after=%d", before, after)
	}
}

// TestP17FixtureReleaseCycle is the test-fixture control group: each cycle
// creates the same offline window helpers used across the suite, touches the
// extra lazy GDI owners (SSH terminal font, modal edit/field brushes), then
// releases with the snapshot-preserving combined cleanup.
func TestP17FixtureReleaseCycle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const warmup, measured = 120, 50
	cycle := func() {
		d, _ := v4TestSession()
		if d.modalEditBrush() == 0 || d.modalFieldBrush() == 0 || d.sshTerminalFont() == 0 {
			t.Fatal("P17 fixture lazy GDI owner was not created")
		}
		p17ReleaseWindowGDI(d, d.painter)
		a := makeAnchorWindow()
		p17ReleaseWindowGDI(a, a.painter)
		p := newNativePainter(96, newTheme(false))
		p.release()
	}
	for i := 0; i < warmup; i++ {
		cycle()
	}
	base := p17TakeSample("fixture-baseline", 0)
	for i := 0; i < measured; i++ {
		cycle()
	}
	final := p17TakeSample("fixture-final", measured)
	t.Logf("P17 fixture control warmup=%d rounds=%d gdi=%d->%d user=%d->%d private=%d->%d heap=%d->%d goroutines=%d->%d",
		warmup, measured, base.GDI, final.GDI, base.USER, final.USER,
		base.PrivateBytes, final.PrivateBytes, base.HeapAlloc, final.HeapAlloc,
		base.Goroutines, final.Goroutines)
	if final.GDI > base.GDI || final.USER > base.USER {
		t.Fatalf("P17 fixture control grew: gdi=%d->%d user=%d->%d", base.GDI, final.GDI, base.USER, final.USER)
	}
}

// TestP17RealHwndLifecycleControl is the real-HWND control group: it creates
// and destroys a real top-level window per cycle and uses OpsTool's real
// paintBuffer, modal brushes and terminal fonts with the same release path.
func TestP17RealHwndLifecycleControl(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const warmup, measured = 30, 30
	cycle := func() {
		hwnd := createTestWindow("P17 real HWND lifecycle", false, nil)
		if hwnd == 0 {
			t.Fatal("createTestWindow failed")
		}
		d := makeAnchorWindow()
		d.hwnd = hwnd
		d.app.module = moduleHome
		dc, _, _ := procGetDC.Call(hwnd)
		if dc == 0 {
			p17ReleaseWindowGDI(d, d.painter)
			procDestroyWindow.Call(hwnd)
			t.Fatal("GetDC failed")
		}
		if !d.windowBuffer.prepare(dc, d.px(640), d.px(360)) {
			procReleaseDC.Call(hwnd, dc)
			p17ReleaseWindowGDI(d, d.painter)
			procDestroyWindow.Call(hwnd)
			t.Fatal("real window paintBuffer allocation failed")
		}
		d.windowBuffer.release()
		procReleaseDC.Call(hwnd, dc)
		if d.modalEditBrush() == 0 || d.modalFieldBrush() == 0 || d.sshTerminalFont() == 0 {
			p17ReleaseWindowGDI(d, d.painter)
			procDestroyWindow.Call(hwnd)
			t.Fatal("real window lazy GDI owner was not created")
		}
		p17ReleaseWindowGDI(d, d.painter)
		procDestroyWindow.Call(hwnd)
	}
	for i := 0; i < warmup; i++ {
		cycle()
	}
	base := p17TakeSample("real-hwnd-baseline", 0)
	for i := 0; i < measured; i++ {
		cycle()
	}
	final := p17TakeSample("real-hwnd-final", measured)
	t.Logf("P17 real HWND control warmup=%d rounds=%d gdi=%d->%d user=%d->%d private=%d->%d heap=%d->%d goroutines=%d->%d",
		warmup, measured, base.GDI, final.GDI, base.USER, final.USER,
		base.PrivateBytes, final.PrivateBytes, base.HeapAlloc, final.HeapAlloc,
		base.Goroutines, final.Goroutines)
	if final.GDI > base.GDI || final.USER > base.USER {
		t.Fatalf("P17 real HWND control grew: gdi=%d->%d user=%d->%d", base.GDI, final.GDI, base.USER, final.USER)
	}
}
