package widget

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
	"golang.org/x/sys/windows"
)

// p21InteractivePage wires TextView into host window input interfaces (KeyView, DragView, CopyView, View).
type p21InteractivePage struct {
	tv     TextView
	src    LogSource
	cmd    host.CommandID
	box    gfx.Rect
	copies string
}

func (p *p21InteractivePage) Draw(f *host.Frame) {
	p.box = f.Bounds
	p.tv.Draw(f, f.ID(1), p.cmd, f.Bounds, p.src)
}

func (p *p21InteractivePage) Activate(_ *host.Window, id host.WidgetID, _ host.CommandID) {
	p.tv.Click(id, false)
}

func (p *p21InteractivePage) Key(w *host.Window, ev host.KeyEvent) bool {
	return p.tv.Key(w, ev)
}

func (p *p21InteractivePage) Drag(id host.WidgetID, _ host.CommandID, pt gfx.Point, start bool) bool {
	if p.tv.IsScrollBar(id) {
		return p.tv.Drag(pt.Y, start)
	}
	if p.tv.IsHScrollBar(id) {
		return p.tv.HDrag(pt.X, start)
	}
	return false
}

func (p *p21InteractivePage) Copy(_ *host.Window, _ host.WidgetID, _ host.CommandID) {
	// Bounded in-memory selection output (never touches real system clipboard in tests):
	txt, _ := p.tv.SelectedTextBounded(p.src, DefaultShortCopyMaxBytes)
	p.copies = txt
}

func sendClientMouse(hwnd uintptr, msg, buttons uintptr, x, y int32) {
	lp := uintptr(uint32(x)&0xffff) | (uintptr(uint32(y)&0xffff) << 16)
	win32.Send(hwnd, msg, buttons, lp)
}

func TestP21ExternalTailEditIncrementalAndSelectionIO(t *testing.T) {
	lines := make([]string, 300)
	for i := 0; i < 300; i++ {
		lines[i] = fmt.Sprintf("row %d plain", i)
	}
	cs := &p21CountingSource{lines: lines}
	tv := &TextView{ShowLineNo: true}

	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "tail edit search", Width: 700, Height: 440}, &p21BlankView{})
		if err != nil {
			return err
		}
		f := &p21Flow{t: t, w: w, tv: tv}
		steps := []func(*p21Flow){
			func(fl *p21Flow) {
				tv.SetSearch(w, cs, "alpha", false, SearchOptions{MaxMatches: 500, BatchLines: 50})
				fl.waitFor("initial alpha search done", func() bool { return !tv.SearchStats().Searching }, func() {
					if len(tv.SearchMatches()) != 0 {
						t.Errorf("expected 0 initial alpha matches, got %d", len(tv.SearchMatches()))
					}
					fl.next()
				})
			},
			func(fl *p21Flow) {
				// Modify ONLY tail row text (same row count) + append 3 new rows containing alpha:
				cs.mu.Lock()
				cs.lines[299] = "row 299 edited to include alpha and ALPHA"
				cs.lines = append(cs.lines,
					"new row 300 alpha",
					"new row 301 beta",
					"new row 302 Alpha omega alpha",
				)
				cs.mu.Unlock()
				beforeScanned := tv.SearchStats().ScannedLines
				tv.NotifySourceUpdated(w, cs)
				fl.waitFor("tail edit + new rows incremental scan done", func() bool {
					return !tv.SearchStats().Searching
				}, func() {
					st := tv.SearchStats()
					delta := st.ScannedLines - beforeScanned
					t.Logf("tail edit incremental: scanned delta rows = %d (expected only edited tail + 3 new rows, far < 303)", delta)
					if delta > 10 || delta <= 0 {
						t.Errorf("tail edit incremental scanned %d rows, expected 1..10 (not full rescan of 303 rows)", delta)
					}
					// Expected alpha ci matches: row 299 ("alpha" + "ALPHA" = 2) + row 300 (1) + row 302 (2) = 5:
					if st.CachedMatches != 5 {
						t.Errorf("tail edit match count = %d, want 5", st.CachedMatches)
					}
					for _, m := range tv.SearchMatches() {
						ln := cs.lines[m.Index]
						got := ln[m.StartByte:m.EndByte]
						if strings.ToLower(got) != "alpha" {
							t.Errorf("match span text %q != alpha at %+v", got, m)
						}
					}
					// Selection bounded copy + WriteSelectedTo must agree:
					tv.SetSelection(299, 300)
					sel, tr := tv.SelectedTextBounded(cs, 0)
					var buf bytes.Buffer
					n, werr := tv.WriteSelectedTo(context.Background(), &buf, cs, SelectionWriteOptions{ChunkBytes: 64})
					if werr != nil || tr || sel != buf.String() || int64(len(sel)) != n || sel != cs.lines[299]+"\n"+cs.lines[300] {
						t.Errorf("WriteSelectedTo vs SelectedTextBounded mismatch: err=%v tr=%v selLen=%d bufLen=%d n=%d", werr, tr, len(sel), buf.Len(), n)
					}
					w.Close()
				})
			},
		}
		f.steps = steps
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP21RealWindowKeyboardScrollbarsSelectionAndDPIThemes(t *testing.T) {
	lines := make([]string, 500)
	for i := 0; i < 500; i++ {
		lines[i] = fmt.Sprintf("line %04d normal", i)
		if i < 8 {
			lines[i] += " " + strings.Repeat("longtext", 80)
		}
		lines[i] += " target"
	}
	for _, tc := range []struct {
		dpi  int32
		dark bool
	}{{96, false}, {144, true}, {192, false}, {120, true}} {
		err := host.Run(func(a *host.App) error {
			pg := &p21InteractivePage{src: &p21CountingSource{lines: lines}, cmd: 42}
			pg.tv.ShowLineNo = true
			w, err := a.Open(host.Options{Title: "p21 real input", Width: 720, Height: 460, Theme: gfx.DefaultTheme(tc.dark)}, pg)
			if err != nil {
				return err
			}
			defer w.Close()

			// Synthetic DPI message to real HWND (WM_DPICHANGED = 0x2e0, lp=0 -> updates host DPI without moving rect):
			hwnd := win32.Active()
			win32.Send(hwnd, 0x2e0, uintptr(tc.dpi), 0)
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatal("missing frame after DPI/theme setup")
			}
			if pg.tv.VisibleRows() <= 0 || !pg.tv.IsHScrollBar(pg.tv.hbarID) || !pg.tv.IsScrollBar(pg.tv.barID) {
				t.Fatalf("expected visible rows and both scrollbars at dpi=%d: visible=%d vbarTravel=%d vbarID=%x hbarTravel=%d hbarMaxOff=%d hbarID=%x box=%+v view=%+v",
					tc.dpi, pg.tv.VisibleRows(), pg.tv.bar.travel, pg.tv.barID, pg.tv.hTravel, pg.tv.hMaxOff, pg.tv.hbarID, pg.box, pg.tv.ViewRect())
			}

			// Real keyboard messages (WM_KEYDOWN = 0x100) routed to host.KeyView:
			off0 := pg.tv.Offset
			win32.Send(hwnd, 0x100, 40, 0) // VK_DOWN
			win32.Send(hwnd, 0x100, 34, 0) // VK_NEXT (PageDown)
			if pg.tv.Offset <= off0 {
				t.Fatalf("keyboard Down/PageDown did not change Offset: %d -> %d", off0, pg.tv.Offset)
			}
			offAfterDown := pg.tv.Offset
			win32.Send(hwnd, 0x100, 38, 0) // VK_UP
			if pg.tv.Offset >= offAfterDown {
				t.Fatal("VK_UP did not scroll up")
			}
			ox0 := pg.tv.OffsetX
			win32.Send(hwnd, 0x100, 39, 0) // VK_RIGHT
			win32.Send(hwnd, 0x100, 39, 0)
			if pg.tv.OffsetX <= ox0 {
				t.Fatalf("VK_RIGHT did not increase OffsetX: %d -> %d", ox0, pg.tv.OffsetX)
			}
			ox1 := pg.tv.OffsetX
			win32.Send(hwnd, 0x100, 37, 0) // VK_LEFT
			if pg.tv.OffsetX >= ox1 {
				t.Fatal("VK_LEFT did not decrease OffsetX")
			}
			win32.Send(hwnd, 0x100, 35, 0) // VK_END -> bottom + Follow
			if !pg.tv.Follow {
				t.Fatal("VK_END did not restore Follow at bottom")
			}

			// F3 search key via real keyboard -> NextMatch moves cursor:
			pg.tv.SetSearch(w, pg.src, "target", false, SearchOptions{MaxMatches: 50, BatchLines: 64})
			// Pump until search done before F3 so cache has matches (bounded Post chain):
			if !p21PumpSyncUntil(w, func() bool { return !pg.tv.SearchStats().Searching }, 5*time.Second) {
				return fmt.Errorf("search did not finish before F3")
			}
			win32.Send(hwnd, 0x100, 114, 0) // VK_F3
			if _, ok := pg.tv.CurrentMatch(); !ok {
				t.Fatal("VK_F3 did not select current match")
			}
			pg.tv.ClearSearch()

			// Vertical scrollbar drag via real mouse messages (WM_LBUTTONDOWN 0x201, MOVE 0x200, UP 0x202):
			tv := &pg.tv
			tv.Follow = false
			tv.Offset = 10
			w.Invalidate()
			w.Snapshot()
			vx := (tv.ViewRect().Right + pg.box.Right) / 2
			vy0 := tv.ViewRect().Top + 3
			beforeOffset := tv.Offset
			sendClientMouse(hwnd, 0x201, 1, vx, vy0)
			sendClientMouse(hwnd, 0x200, 1, vx, tv.ViewRect().Bottom-6)
			sendClientMouse(hwnd, 0x202, 0, vx, tv.ViewRect().Bottom-6)
			w.Invalidate()
			w.Snapshot()
			if tv.Offset == beforeOffset {
				t.Fatalf("vertical scrollbar mouse drag did not change Offset: stayed %d", beforeOffset)
			}

			// Horizontal scrollbar drag starting at OffsetX=0 -> dragging thumb right increases OffsetX:
			tv.OffsetX = 0
			w.Invalidate()
			w.Snapshot()
			if !tv.IsHScrollBar(tv.hbarID) {
				t.Fatal("horizontal scrollbar ID not active")
			}
			hx0 := tv.hThumb + tv.hThumbW/2
			hy := (tv.ViewRect().Bottom + pg.box.Bottom) / 2
			sendClientMouse(hwnd, 0x201, 1, hx0, hy)
			sendClientMouse(hwnd, 0x200, 1, hx0+80, hy)
			sendClientMouse(hwnd, 0x202, 0, hx0+80, hy)
			w.Invalidate()
			w.Snapshot()
			if tv.OffsetX <= 0 {
				t.Fatalf("horizontal scrollbar drag did not increase OffsetX from 0: got %d (travel=%d maxOff=%d)", tv.OffsetX, tv.hTravel, tv.hMaxOff)
			}

			// Selection + Copy (in-memory bounded) on real window:
			tv.SetSelection(tv.Offset, tv.Offset+2)
			pg.Copy(w, 0, 0)
			wantSel, _ := tv.SelectedTextBounded(pg.src, 0)
			if pg.copies == "" || pg.copies != wantSel {
				t.Fatalf("Copy hook bounded output mismatch: got len=%d want len=%d", len(pg.copies), len(wantSel))
			}
			t.Logf("dpi=%d dark=%v real keys & scrollbar drags passed: final Offset=%d OffsetX=%d", tc.dpi, tc.dark, tv.Offset, tv.OffsetX)
			return nil
		})
		if err != nil {
			t.Fatalf("real input run failed: %v", err)
		}
	}
}

// p21PumpSyncUntil pumps messages on a helper private pump using Win32 PeekMessageW
// for non-blocking pumping on UI thread until cond or deadline. Only used inside Run callbacks on UI thread.
func p21PumpSyncUntil(w *host.Window, cond func() bool, timeout time.Duration) bool {
	user := windows.NewLazySystemDLL("user32.dll")
	peek := user.NewProc("PeekMessageW")
	dispatch := user.NewProc("DispatchMessageW")
	translate := user.NewProc("TranslateMessage")
	deadline := time.Now().Add(timeout)
	var msg [12]uintptr
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		// Drain pending window messages:
		for {
			r, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 1) // PM_REMOVE = 1
			if r == 0 {
				break
			}
			translate.Call(uintptr(unsafe.Pointer(&msg[0])))
			dispatch.Call(uintptr(unsafe.Pointer(&msg[0])))
		}
		if cond() {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return cond()
}

func TestP21ThirtyRoundsSwitchSearchCancelGDIUSERAndTasksExit(t *testing.T) {
	srcA := NewBoundedLogSource(BoundedLogConfig{MaxLines: 2000, MaxBytes: 4 << 20})
	srcB := NewBoundedLogSource(BoundedLogConfig{MaxLines: 1000, MaxBytes: 2 << 20})
	for i := 0; i < 1500; i++ {
		srcA.AppendLine(fmt.Sprintf("alpha row %d needle", i))
	}
	for i := 0; i < 800; i++ {
		srcB.AppendLine(fmt.Sprintf("beta row %d needle", i))
	}

	var baseG, baseU int
	err := host.Run(func(a *host.App) error {
		pg := &p21InteractivePage{cmd: 9}
		w, err := a.Open(host.Options{Title: "p21 30 rounds", Width: 700, Height: 440, Theme: gfx.DefaultTheme(false)}, pg)
		if err != nil {
			return err
		}
		flowHwnd := win32.Active()

		var steps []func(*p21Flow)
		delay := func(d time.Duration) func(*p21Flow) {
			return func(fl *p21Flow) {
				time.AfterFunc(d, func() { _ = fl.anchor().Post(func() { fl.next() }) })
			}
		}
		// 5 warmup cycles of start search -> short delay -> cancel/clear/source switch -> draw:
		for i := 0; i < 5; i++ {
			idx := i
			steps = append(steps, func(f *p21Flow) {
				pg.src = srcA
				pg.tv.SetSearch(f.w, srcA, "needle", idx%2 == 0, SearchOptions{MaxMatches: 256, BatchLines: 64})
				f.next()
			}, delay(5*time.Millisecond), func(f *p21Flow) {
				pg.tv.CancelSearch()
				pg.tv.SetSource(f.w, srcB)
				pg.tv.ClearSearch()
				pg.src = srcB
				f.next()
			})
		}
		// Baseline measurement step after warmup:
		steps = append(steps, func(f *p21Flow) {
			w.Snapshot()
			g, u, err := uitest.StableHandleBaseline(scrollHandleCounts)
			if err != nil {
				t.Errorf("baseline failed: %v", err)
			}
			baseG, baseU = g, u
			t.Logf("30-round baseline after warmup: GDI=%d USER=%d", baseG, baseU)
			f.next()
		})
		// 30 measured cycles mixing theme switch, synthetic DPI switch, source switch and search start/cancel:
		for i := 0; i < 30; i++ {
			idx := i
			steps = append(steps, func(f *p21Flow) {
				f.w.SetTheme(gfx.DefaultTheme(idx%2 == 1))
				dpis := []uintptr{96, 120, 144, 168, 192}
				win32.Send(flowHwnd, 0x2e0, dpis[idx%len(dpis)], 0)
				src := srcA
				if idx%2 == 1 {
					src = srcB
				}
				pg.src = src
				pg.tv.SetSearch(f.w, src, "needle", false, SearchOptions{MaxMatches: 200, BatchLines: 64})
				f.next()
			}, delay(2*time.Millisecond), func(f *p21Flow) {
				pg.tv.CancelSearch()
				pg.tv.ClearSearch()
				w.Invalidate()
				w.Snapshot()
				f.next()
			})
		}
		steps = append(steps, func(f *p21Flow) {
			pg.tv.ClearSearch()
			f.waitFor("all background workers exit before final handle check", func() bool {
				return pg.tv.SearchStats().ActiveWorkers == 0
			}, func() {
				pg.tv.SetSearchOptions(SearchOptions{})
				w.Invalidate()
				w.Snapshot()
				g1, u1 := scrollHandleCounts()
				t.Logf("30 measured rounds final handles: GDI %d -> %d (delta=%d), USER %d -> %d (delta=%d), ActiveWorkers=%d",
					baseG, g1, g1-baseG, baseU, u1, u1-baseU, pg.tv.SearchStats().ActiveWorkers)
				if g1 > baseG || u1 > baseU {
					t.Errorf("GDI/USER net growth > 0: GDI %d->%d USER %d->%d", baseG, g1, baseU, u1)
				}
				w.Close()
			})
		})
		flow := &p21Flow{t: t, w: w, steps: steps}
		_ = w.Post(flow.run)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
