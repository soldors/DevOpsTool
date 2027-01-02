package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/host"

	"example.org/loganalyzer/internal/logdata"
	"example.org/loganalyzer/internal/settings"
)

func TestMain(m *testing.M) {
	os.Exit(host.RunChecks(0, m.Run))
}

type uiFlow struct {
	t     *testing.T
	w     *host.Window
	app   *app
	steps []func(*uiFlow)
	idx   int
	done  bool
}

func (f *uiFlow) start() {
	_ = f.w.Post(func() { f.run() })
}

func (f *uiFlow) run() {
	if f.done {
		return
	}
	if f.idx >= len(f.steps) {
		f.done = true
		if f.app != nil {
			f.app.shutdown()
		}
		f.w.Close()
		return
	}
	f.steps[f.idx](f)
}

func (f *uiFlow) next() {
	f.idx++
	_ = f.w.Post(func() { f.run() })
}

func (f *uiFlow) fail(format string, args ...any) {
	f.t.Helper()
	f.t.Errorf(format, args...)
	f.done = true
	if f.app != nil {
		f.app.shutdown()
	}
	f.w.Close()
}

func (f *uiFlow) waitFor(desc string, cond func() bool, next func()) {
	f.poll(desc, cond, next, time.Now().Add(8*time.Second))
}

func (f *uiFlow) poll(desc string, cond func() bool, next func(), deadline time.Time) {
	if f.done {
		return
	}
	if cond() {
		next()
		return
	}
	if time.Now().After(deadline) {
		f.fail("timeout waiting for %s", desc)
		return
	}
	time.AfterFunc(10*time.Millisecond, func() {
		_ = f.w.Post(func() { f.poll(desc, cond, next, deadline) })
	})
}

func waitShutdown(t *testing.T, a *app, timeout time.Duration) {
	t.Helper()
	if a == nil {
		return
	}
	select {
	case <-a.shutdownDone:
	case <-time.After(timeout):
		t.Error("timed out waiting for app cleanup")
	}
}

func fileA250() []byte {
	levels := []string{"INFO", "DEBUG", "WARN", "ERROR", "FATAL"}
	var b strings.Builder
	for i := 0; i < 250; i++ {
		fmt.Fprintf(&b, "2026-01-01T%02d:%02d:%02dZ %s source=A line=%03d", i/60, i%60, i%60, levels[i%5], i)
		if i%4 == 0 {
			b.WriteString(" alpha")
		} else {
			b.WriteString(" beta")
		}
		if i%10 == 0 {
			b.WriteString(" needle")
		}
		b.WriteString("\n")
	}
	return []byte(b.String())
}

func fileB40() []byte {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "2026-02-02T00:00:%02dZ %s source=B line=%02d", i%60, []string{"INFO", "WARN", "ERROR", "DEBUG"}[i%4], i)
		if i%4 == 0 {
			b.WriteString(" needle")
		}
		b.WriteString("\n")
	}
	return []byte(b.String())
}

func changedA120() []byte {
	var b strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&b, "INFO changed-line-%03d\n", i)
	}
	return []byte(b.String())
}

func TestP37CancelAndReplace(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a-synthetic.log")
	fileB := filepath.Join(dir, "b-synthetic.log")
	if err := os.WriteFile(fileA, fileA250(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, fileB40(), 0o600); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(dir, "settings.json")
	var ap *app
	err := host.Run(func(h *host.App) error {
		ap = newApp(settingsPath)
		w, err := openMainWindowSized(h, ap, 940, 620)
		if err != nil {
			return err
		}
		f := &uiFlow{t: t, w: w, app: ap}
		f.steps = []func(*uiFlow){
			func(f *uiFlow) {
				a, w := f.app, f.w
				a.openPath(w, fileA)
				f.waitFor("initial A page and index", func() bool {
					return a.source != nil && a.filePath == fileA && a.indexDone &&
						!a.pageLoading && len(a.lines) == 100 && a.totalItems == 250
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				// Three query changes in one UI turn: only the last may win.
				a.searchEdit.Value = "needle"
				a.Activate(w, 0, cmdSearch)
				a.searchEdit.Value = "alpha"
				a.Activate(w, 0, cmdSearch)
				a.searchEdit.Value = "beta"
				a.Activate(w, 0, cmdSearch)
				f.waitFor("final beta query", func() bool {
					return !a.filterScanning && !a.pageLoading && a.filter != nil &&
						a.filter.Done && a.appliedQuery.Text == "beta" && a.filter.Query.Text == "beta"
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if a.filter.Matches != 187 || a.filter.Query.Text != "beta" || a.appliedQuery.Text != "beta" || a.page != 1 || len(a.lines) != 100 {
					f.fail("beta state wrong: matches=%d query=%q page=%d lines=%d", a.filter.Matches, a.filter.Query.Text, a.page, len(a.lines))
					return
				}
				for i := 1; i < len(a.lines); i++ {
					if a.lines[i].Number <= a.lines[i-1].Number {
						f.fail("filtered page order broken at %d", i)
						return
					}
				}
				a.Activate(w, 0, cmdNextPage)
				f.waitFor("second filtered page", func() bool {
					return !a.pageLoading && a.page == 2 && len(a.lines) == 87 && a.filter.Query.Text == "beta"
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if a.lines[0].Number <= 1 || w.Snapshot() == nil {
					f.fail("second beta page did not render")
					return
				}
				// Start an A scan, then immediately switch to B in the same
				// UI turn. A's eventual result must never overwrite B.
				a.searchEdit.Value = "needle"
				a.Activate(w, 0, cmdSearch)
				a.openPath(w, fileB)
				f.waitFor("B result after rapid switch", func() bool {
					return a.source != nil && a.filePath == fileB && a.indexDone &&
						!a.pageLoading && !a.filterScanning && a.filter != nil &&
						a.filter.Done && a.appliedQuery.Text == "needle"
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if a.filter.Matches != 10 || len(a.lines) != 10 || a.page != 1 || a.fileName != filepath.Base(fileB) {
					f.fail("B state polluted by A: matches=%d lines=%d file=%q", a.filter.Matches, len(a.lines), a.fileName)
					return
				}
				for _, l := range a.lines {
					if l.Number < 1 || l.Number > 40 {
						f.fail("stale A line number %d in B result", l.Number)
						return
					}
				}
				if w.Snapshot() == nil {
					f.fail("B snapshot missing")
					return
				}
				a.Activate(w, 0, cmdClearFilter)
				f.waitFor("B unfiltered", func() bool {
					return a.appliedQuery.IsEmpty() && !a.pageLoading && a.filter == nil && len(a.lines) == 40 && a.totalItems == 40
				}, func() {
					a.openPath(w, fileA)
					f.waitFor("A reopened before change", func() bool {
						return a.filePath == fileA && a.source != nil && a.indexDone &&
							!a.pageLoading && a.appliedQuery.IsEmpty() && a.filter == nil &&
							len(a.lines) == 100 && a.totalItems == 250
					}, f.next)
				})
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if err := os.WriteFile(fileA, changedA120(), 0o600); err != nil {
					f.fail("rewrite synthetic A failed: %v", err)
					return
				}
				a.Activate(w, 0, cmdNextPage)
				f.waitFor("source change error", func() bool {
					return !a.pageLoading && a.pageErr != "" && a.fileChanged
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if a.pageErr == "" || !a.fileChanged || len(a.lines) != 0 {
					f.fail("changed-file state wrong: err=%q changed=%v lines=%d", a.pageErr, a.fileChanged, len(a.lines))
					return
				}
				if w.Snapshot() == nil {
					f.fail("changed-file snapshot missing")
					return
				}
				a.Activate(w, 0, cmdRetry)
				f.waitFor("retry reopens changed A", func() bool {
					return a.source != nil && a.filePath == fileA && !a.fileChanged &&
						a.indexDone && !a.pageLoading && a.appliedQuery.IsEmpty() &&
						len(a.lines) == 100 && a.totalItems == 120
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if a.indexLines != 120 || len(a.lines) == 0 || !strings.Contains(a.lines[0].Text, "changed-line-000") {
					f.fail("changed A content mismatch: index=%d", a.indexLines)
					return
				}
				if w.Snapshot() == nil {
					f.fail("reopened snapshot missing")
					return
				}
				f.next()
			},
		}
		f.start()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ap != nil {
		if !ap.waitWorkers(5 * time.Second) {
			t.Error("real-file flow workers did not stop")
		}
		waitShutdown(t, ap, 5*time.Second)
		if !ap.closed || ap.source != nil {
			t.Error("app did not release source after close")
		}
	}
	if err := os.Remove(fileA); err != nil {
		t.Errorf("source file still locked after close: %v", err)
	}
	if err := os.Remove(fileB); err != nil {
		t.Errorf("switched source file still locked after close: %v", err)
	}

	// Programmatic Window.Close while workers are blocked tests post failure,
	// close-driven cancellation, temp cleanup and gated backend release.
	closeDir := t.TempDir()
	closeSettings := filepath.Join(closeDir, "settings.json")
	target := filepath.Join(closeDir, "old-target.log")
	if err := os.WriteFile(target, []byte("old-cancel"), 0o600); err != nil {
		t.Fatal(err)
	}
	sb := newGatedBackend()
	var ap2 *app
	err = host.Run(func(h *host.App) error {
		ap2 = newApp(closeSettings)
		w, err := openMainWindowSized(h, ap2, 900, 600)
		if err != nil {
			return err
		}
		ap2.setSource(w, logdata.NewSource(sb, logdata.Options{PageSize: 10}), "")
		ap2.startExport(w, target, logdata.FormatRaw, false)
		if !ap2.exportBusy {
			return errors.New("export did not start before close")
		}
		time.AfterFunc(60*time.Millisecond, func() {
			_ = w.Post(func() { w.Close() })
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ap2 == nil {
		t.Fatal("close-flow app missing")
	}
	if !ap2.waitWorkers(5 * time.Second) {
		t.Error("workers blocked after window close (post failure / cancel leak)")
	}
	waitShutdown(t, ap2, 5*time.Second)
	if !ap2.closed || ap2.source != nil {
		t.Error("close flow did not release source")
	}
	if !sb.wasClosed() || sb.readCalls.Load() == 0 {
		t.Errorf("gated backend not released by close: closed=%v reads=%d", sb.wasClosed(), sb.readCalls.Load())
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "old-cancel" {
		t.Errorf("old target changed on close/cancel: %q err=%v", got, err)
	}
	for _, name := range mustReadDir(t, closeDir) {
		if strings.Contains(name, ".tmp-") {
			t.Errorf("temporary export left after close: %s", name)
		}
	}
}

func mustReadDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

type gatedBackend struct {
	data      []byte
	stop      chan struct{}
	once      sync.Once
	closed    atomic.Bool
	readCalls atomic.Int64
}

func newGatedBackend() *gatedBackend {
	return &gatedBackend{
		data: []byte(strings.Repeat("INFO gated line\n", 5000)),
		stop: make(chan struct{}),
	}
}

func (b *gatedBackend) Size() int64 { return int64(len(b.data)) }
func (b *gatedBackend) ReadAt(p []byte, off int64) (int, error) {
	b.readCalls.Add(1)
	select {
	case <-b.stop:
		return 0, os.ErrClosed
	case <-time.After(3 * time.Second):
		return 0, errors.New("gated backend read timeout")
	}
}
func (b *gatedBackend) Close() error {
	b.once.Do(func() {
		b.closed.Store(true)
		close(b.stop)
	})
	return nil
}
func (b *gatedBackend) wasClosed() bool { return b.closed.Load() }

var (
	testUser32            = syscall.NewLazyDLL("user32.dll")
	testKernel32          = syscall.NewLazyDLL("kernel32.dll")
	procFindWindowW       = testUser32.NewProc("FindWindowW")
	procMoveWindow        = testUser32.NewProc("MoveWindow")
	procGetGuiResources   = testUser32.NewProc("GetGuiResources")
	procGetCurrentProcess = testKernel32.NewProc("GetCurrentProcess")
)

func findTestWindow(title string) uintptr {
	p, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
	if h == 0 {
		class, _ := syscall.UTF16PtrFromString("Soldors.WinUI.Host.1")
		h, _, _ = procFindWindowW.Call(uintptr(unsafe.Pointer(class)), 0)
		runtime.KeepAlive(class)
	}
	return h
}

func moveTestWindow(h uintptr, width, height int) bool {
	if h == 0 {
		return false
	}
	r, _, _ := procMoveWindow.Call(h, 0, 0, uintptr(width), uintptr(height), 1)
	return r != 0
}

func guiHandleCounts() (int, int) {
	const currentProcess = ^uintptr(0)
	g, _, _ := procGetGuiResources.Call(currentProcess, 0) // GR_GDIOBJECTS
	u, _, _ := procGetGuiResources.Call(currentProcess, 1) // GR_USEROBJECTS
	return int(g), int(u)
}

func stableHandleCounts(maxWait time.Duration) (int, int) {
	deadline := time.Now().Add(maxWait)
	g, u := guiHandleCounts()
	for time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
		ng, nu := guiHandleCounts()
		if ng == g && nu == u {
			return g, u
		}
		g, u = ng, nu
	}
	return g, u
}

func imagesDiffer(a, b *image.RGBA) bool {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return true
	}
	return !bytes.Equal(a.Pix, b.Pix)
}

func TestP37IsolatedUI(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ui-synthetic.log")
	levels := []string{"INFO", "DEBUG", "WARN", "ERROR", "FATAL"}
	var b strings.Builder
	for i := 0; i < 260; i++ {
		fmt.Fprintf(&b, "2026-03-03T00:00:%02dZ %s ui-line=%03d", i%60, levels[i%5], i)
		if i%10 == 0 {
			b.WriteString(" needle")
		}
		b.WriteString("\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(dir, "settings.json")
	var ap *app
	var hwnd uintptr
	var narrowSnap *image.RGBA
	var narrowW, narrowH int
	var g0, u0, g1, u1 int
	err := host.Run(func(h *host.App) error {
		ap = newApp(settingsPath)
		w, err := openMainWindowSized(h, ap, 560, 440)
		if err != nil {
			return err
		}
		f := &uiFlow{t: t, w: w, app: ap}
		f.steps = []func(*uiFlow){
			func(f *uiFlow) {
				a, w := f.app, f.w
				a.openPath(w, path)
				f.waitFor("UI initial page and index", func() bool {
					return a.source != nil && a.indexDone && !a.pageLoading && len(a.lines) == 100 && a.totalItems == 260
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				snap := w.Snapshot()
				if snap == nil || snap.Bounds().Dx() <= 0 || snap.Bounds().Dy() <= 0 {
					f.fail("real window snapshot missing")
					return
				}
				narrowSnap = snap
				narrowW, narrowH = snap.Bounds().Dx(), snap.Bounds().Dy()
				hwnd = findTestWindow(appTitle)
				if hwnd == 0 {
					f.fail("real HWND not found for %q", appTitle)
					return
				}
				a.Activate(w, 0, cmdSettings)
				if !a.settingsOpen || w.Snapshot() == nil {
					f.fail("settings panel did not open in real window")
					return
				}
				a.Activate(w, 0, cmdSettingsPage50)
				a.Activate(w, 0, cmdSettingsApply)
				f.waitFor("page size 50 apply", func() bool {
					return !a.settingsOpen && a.pageSize == 50 && !a.pageLoading && len(a.lines) == 50 && a.totalItems == 260
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				loaded, err := settings.Load(settingsPath)
				if err != nil || loaded.PageSize != 50 {
					f.fail("page size setting not persisted: %+v err=%v", loaded, err)
					return
				}
				if w.Snapshot() == nil {
					f.fail("snapshot missing after page size apply")
					return
				}
				a.Activate(w, 0, cmdSettings)
				a.Activate(w, 0, cmdSettingsDefaults)
				a.Activate(w, 0, cmdSettingsApply)
				f.waitFor("defaults apply", func() bool {
					return !a.settingsOpen && a.pageSize == 100 && !a.pageLoading && len(a.lines) == 100 && a.totalItems == 260 && a.settings == settings.Defaults()
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				light := w.Snapshot()
				if light == nil {
					f.fail("light snapshot missing")
					return
				}
				a.Activate(w, 0, cmdTheme)
				if a.settings.Theme != "dark" {
					f.fail("theme command did not switch to dark")
					return
				}
				dark := w.Snapshot()
				if !imagesDiffer(light, dark) {
					f.fail("light/dark snapshots are identical")
					return
				}
				loaded, err := settings.Load(settingsPath)
				if err != nil || loaded.Theme != "dark" {
					f.fail("dark theme not persisted")
					return
				}
				a.Activate(w, 0, cmdTheme)
				if a.settings.Theme != "light" || w.Snapshot() == nil {
					f.fail("theme command did not switch back to light")
					return
				}
				a.Activate(w, 0, cmdNextPage)
				f.waitFor("UI page 2", func() bool {
					return !a.pageLoading && a.page == 2 && len(a.lines) == 100 && a.lines[0].Number == 101
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if w.Snapshot() == nil {
					f.fail("page 2 snapshot missing")
					return
				}
				a.Activate(w, 0, cmdNextPage)
				f.waitFor("UI page 3", func() bool {
					return !a.pageLoading && a.page == 3 && len(a.lines) == 60 && a.lines[0].Number == 201
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if w.Snapshot() == nil {
					f.fail("page 3 snapshot missing")
					return
				}
				a.Activate(w, 0, cmdPrevPage)
				f.waitFor("UI page 2 via prev", func() bool {
					return !a.pageLoading && a.page == 2 && len(a.lines) == 100 && a.lines[0].Number == 101
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				a.Activate(w, 0, cmdPrevPage)
				f.waitFor("UI page 1 via prev", func() bool {
					return !a.pageLoading && a.page == 1 && len(a.lines) == 100 && a.lines[0].Number == 1
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if a.totalItems != 260 {
					f.fail("unexpected total before search: %d", a.totalItems)
					return
				}
				a.searchEdit.Value = "needle"
				a.Activate(w, 0, cmdSearch)
				f.waitFor("UI filtered search", func() bool {
					return !a.filterScanning && !a.pageLoading && a.filter != nil && a.filter.Done
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if a.filter.Matches != 26 || len(a.lines) != 26 || a.page != 1 {
					f.fail("UI search count wrong: matches=%d lines=%d page=%d", a.filter.Matches, len(a.lines), a.page)
					return
				}
				if w.Snapshot() == nil {
					f.fail("filtered snapshot missing")
					return
				}
				// At narrow width the more menu is the overflow entry point;
				// opening and closing it must not disturb the document state.
				a.Activate(w, 0, cmdMore)
				if w.Snapshot() == nil {
					f.fail("overflow menu snapshot missing")
					return
				}
				w.CloseOverlay()
				a.Activate(w, 0, cmdClearFilter)
				f.waitFor("UI clear filter", func() bool {
					return a.appliedQuery.IsEmpty() && !a.pageLoading && a.filter == nil && len(a.lines) == 100 && a.totalItems == 260
				}, f.next)
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				if hwnd == 0 || !moveTestWindow(hwnd, 1500, 900) {
					f.fail("MoveWindow to wide size failed")
					return
				}
				w.Invalidate()
				wide := w.Snapshot()
				if wide == nil || narrowSnap == nil || wide.Bounds().Dx() <= narrowSnap.Bounds().Dx()+200 {
					f.fail("real window did not grow wider: narrow=%v wide=%v", snapWidth(narrowSnap), snapWidth(wide))
					return
				}
				a.Activate(w, 0, cmdNextPage)
				f.waitFor("wide page navigation", func() bool {
					return !a.pageLoading && a.page == 2 && len(a.lines) == 100
				}, func() {
					if !moveTestWindow(hwnd, narrowW, narrowH) {
						f.fail("MoveWindow back to narrow failed")
						return
					}
					w.Invalidate()
					f.next()
				})
			},
			func(f *uiFlow) {
				a, w := f.app, f.w
				a.Activate(w, 0, cmdPrevPage)
				f.waitFor("narrow page 1 again", func() bool {
					return !a.pageLoading && a.page == 1 && len(a.lines) == 100
				}, func() {
					// Stable state warm-up, then the 30-round handle gate.
					for i := 0; i < 3; i++ {
						w.Invalidate()
						if w.Snapshot() == nil {
							f.fail("warm-up snapshot missing")
							return
						}
					}
					g0, u0 = stableHandleCounts(2 * time.Second)
					for i := 0; i < 30; i++ {
						w.Invalidate()
						if w.Snapshot() == nil {
							f.fail("round %d snapshot missing", i)
							return
						}
					}
					g1, u1 = guiHandleCounts()
					t.Logf("P37 handle gate: GDI %d -> %d, USER %d -> %d (30 rounds same narrow state)", g0, g1, u0, u1)
					if g1 > g0 || u1 > u0 {
						f.fail("handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
						return
					}
					f.next()
				})
			},
		}
		f.start()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ap != nil {
		if !ap.waitWorkers(5 * time.Second) {
			t.Error("UI test workers did not stop")
		}
		waitShutdown(t, ap, 5*time.Second)
		if !ap.closed || ap.source != nil {
			t.Error("UI app did not release source after close")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Errorf("UI test source file still locked after close: %v", err)
	}
	t.Logf("P37 handle summary: baseline GDI=%d USER=%d final GDI=%d USER=%d", g0, u0, g1, u1)
}

func snapWidth(img *image.RGBA) int {
	if img == nil {
		return 0
	}
	return img.Bounds().Dx()
}
