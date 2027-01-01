package main

import (
	"bytes"
	"image"
	"math"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

var (
	p26MonitorFindWindow = syscall.NewLazyDLL("user32.dll").NewProc("FindWindowW")
	p26MonitorSend       = syscall.NewLazyDLL("user32.dll").NewProc("SendMessageW")
	p26MonitorUpdate     = syscall.NewLazyDLL("user32.dll").NewProc("UpdateWindow")
	p26MonitorClientRect = syscall.NewLazyDLL("user32.dll").NewProc("GetClientRect")
)

func p26MonitorHWND(title string) uintptr {
	p, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	h, _, _ := p26MonitorFindWindow.Call(0, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
	if h == 0 {
		class, _ := syscall.UTF16PtrFromString("Soldors.WinUI.Host.1")
		h, _, _ = p26MonitorFindWindow.Call(uintptr(unsafe.Pointer(class)), 0)
		runtime.KeepAlive(class)
	}
	return h
}

func p26MonitorLP(p gfx.Point) uintptr {
	return uintptr(uint16(int16(p.X))) | uintptr(uint16(int16(p.Y)))<<16
}

func p26MonitorMove(hwnd uintptr, p gfx.Point) {
	p26MonitorSend.Call(hwnd, 0x200, 0, p26MonitorLP(p))
}

func p26MonitorPaint(hwnd uintptr) {
	p26MonitorUpdate.Call(hwnd)
}

func p26MonitorBytes(w *host.Window) ([]byte, error) {
	img := w.Snapshot()
	if img == nil {
		return nil, nil
	}
	return append([]byte(nil), img.Pix...), nil
}

func p26MonitorRegionDiff(a, b *image.RGBA, r gfx.Rect) int {
	if a == nil || b == nil {
		return -1
	}
	n := 0
	for y := max(int(r.Top), 0); y < min(int(r.Bottom), a.Bounds().Dy(), b.Bounds().Dy()); y++ {
		for x := max(int(r.Left), 0); x < min(int(r.Right), a.Bounds().Dx(), b.Bounds().Dx()); x++ {
			i := a.PixOffset(x, y)
			if !bytes.Equal(a.Pix[i:i+4], b.Pix[i:i+4]) {
				n++
			}
		}
	}
	return n
}

func p26MonitorOutsideDiff(a, b *image.RGBA, r gfx.Rect) int {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return -1
	}
	n := 0
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x >= int(r.Left) && x < int(r.Right) && y >= int(r.Top) && y < int(r.Bottom) {
				continue
			}
			i := a.PixOffset(x, y)
			if !bytes.Equal(a.Pix[i:i+4], b.Pix[i:i+4]) {
				n++
			}
		}
	}
	return n
}

func p26MonitorClient(hwnd uintptr) gfx.Rect {
	var r gfx.Rect
	p26MonitorClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return gfx.Rect{Right: r.Right, Bottom: r.Bottom}
}

func p26MonitorArea(r gfx.Rect) int64 {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return 0
	}
	return int64(r.Right-r.Left) * int64(r.Bottom-r.Top)
}

// TestP26MonitorHoverRealPath drives the real monitor dashboard through a
// real window message loop. The host P26 tests prove that a non-empty hover
// damage clips actual drawing (GetClipBox and painted-pixel counters, not just
// Present). This test links that engine to the real example: its HoverDamage
// returns local old+new rects, the real partial frames are pixel-identical to
// forced full frames, and every changed pixel stays inside the reported damage
// (old hover cleared, new hover drawn, chart card updated).
func TestP26MonitorHoverRealPath(t *testing.T) {
	d := &dashboard{}
	start := time.Date(2026, 1, 1, 10, 20, 0, 0, time.Local)
	for i := range 300 {
		x := float64(i)
		d.appendSample(sample{
			when:        start.Add(time.Duration(i) * time.Second),
			valid:       [series]bool{true, true, true, true, true},
			values:      [series]float64{25 + 15*math.Sin(x*.38) + 10*math.Cos(x*.81), 60 + 4*math.Cos(x*.19), 95.5, 3 + 2*math.Sin(x*.27), 1 + .7*math.Sin(x*.61)},
			totalMemory: 32 << 30, freeDisk: 21 << 30,
		})
	}
	err := host.Run(func(a *host.App) error {
		const title = "P26 资源监控 真实示例"
		w, err := a.Open(host.Options{Title: title, Width: 880, Height: 600, MinWidth: 640, MinHeight: 450, Theme: gfx.DefaultTheme(false)}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		hwnd := p26MonitorHWND(title)
		if hwnd == 0 {
			t.Fatal("cannot find monitor window")
		}
		w.Invalidate()
		p26MonitorPaint(hwnd)
		if !d.hoverReady || d.hoverControlN < 2 || d.hoverCardN < 4 {
			t.Fatalf("monitor hover geometry missing: ready=%v controls=%d cards=%d", d.hoverReady, d.hoverControlN, d.hoverCardN)
		}
		fullArea := p26MonitorArea(p26MonitorClient(hwnd))
		ctrl0, ctrl1 := d.hoverControls[0], d.hoverControls[1]
		p0 := gfx.Point{X: (ctrl0.Left + ctrl0.Right) / 2, Y: (ctrl0.Top + ctrl0.Bottom) / 2}
		p1 := gfx.Point{X: (ctrl1.Left + ctrl1.Right) / 2, Y: (ctrl1.Top + ctrl1.Bottom) / 2}
		blank := gfx.Point{X: d.hoverClient.Right / 2, Y: d.hoverClient.Bottom - 10}

		// Entering from outside is conservatively full.
		p26MonitorMove(hwnd, blank)
		p26MonitorPaint(hwnd)
		p26MonitorMove(hwnd, p0)
		startHover := time.Now()
		p26MonitorPaint(hwnd)
		hoverElapsed := time.Since(startHover)
		img0 := w.Snapshot()
		part0, err := p26MonitorBytes(w)
		if err != nil || img0 == nil {
			return err
		}
		// Forced full redraw at the same pointer state must be pixel-identical.
		w.Invalidate()
		startFull := time.Now()
		p26MonitorPaint(hwnd)
		fullElapsed := time.Since(startFull)
		t.Logf("monitor hover/full redraw report: hover=%v full=%v", hoverElapsed, fullElapsed)
		full0, err := p26MonitorBytes(w)
		if err != nil {
			return err
		}
		if !bytes.Equal(part0, full0) {
			t.Fatal("monitor same-button partial frame differs from forced full")
		}
		// Re-enter through a blank point, then cross from control 0 to control 1.
		p26MonitorMove(hwnd, blank)
		p26MonitorPaint(hwnd)
		damage, ok := d.HoverDamage(p0, p1)
		if !ok || damage.Right <= damage.Left || damage.Bottom <= damage.Top ||
			damage.Left > min(ctrl0.Left, ctrl1.Left) || damage.Right < max(ctrl0.Right, ctrl1.Right) ||
			p26MonitorArea(damage) >= fullArea {
			t.Fatalf("monitor cross damage=%+v ok=%v full=%d", damage, ok, fullArea)
		}
		p26MonitorMove(hwnd, p1)
		p26MonitorPaint(hwnd)
		img1 := w.Snapshot()
		part1, err := p26MonitorBytes(w)
		if err != nil || img1 == nil {
			return err
		}
		if p26MonitorRegionDiff(img0, img1, ctrl0) == 0 || p26MonitorRegionDiff(img0, img1, ctrl1) == 0 {
			t.Fatal("cross-button partial frame did not clear old hover and update new hover")
		}
		if n := p26MonitorOutsideDiff(img0, img1, damage); n != 0 {
			t.Fatalf("cross-button partial changed %d pixels outside damage %+v", n, damage)
		}
		w.Invalidate()
		p26MonitorPaint(hwnd)
		if got, err := p26MonitorBytes(w); err != nil || !bytes.Equal(got, part1) {
			if err != nil {
				return err
			}
			t.Fatal("monitor cross-button partial differs from forced full")
		}

		// Chart hover inside the first card's graph damages that card only.
		card := d.hoverCards[0]
		dpi := w.DPI()
		px := func(v int32) int32 { return (v*dpi + 48) / 96 }
		graphTop, graphBottom := card.Top+px(76), card.Bottom-px(17)
		chart := gfx.Point{X: card.Right - px(24), Y: (graphTop + graphBottom) / 2}
		p26MonitorMove(hwnd, blank)
		p26MonitorPaint(hwnd)
		imgBlank := w.Snapshot()
		if imgBlank == nil {
			t.Fatal("missing blank frame")
		}
		chartDamage, ok := d.HoverDamage(blank, chart)
		if !ok || chartDamage != card || p26MonitorArea(chartDamage) >= fullArea {
			t.Fatalf("monitor chart damage=%+v ok=%v want card %+v full=%d", chartDamage, ok, card, fullArea)
		}
		p26MonitorMove(hwnd, chart)
		p26MonitorPaint(hwnd)
		imgChart := w.Snapshot()
		partChart, err := p26MonitorBytes(w)
		if err != nil || imgChart == nil {
			return err
		}
		if p26MonitorRegionDiff(imgBlank, imgChart, card) == 0 {
			t.Fatal("chart hover did not update the card region")
		}
		if n := p26MonitorOutsideDiff(imgBlank, imgChart, chartDamage); n != 0 {
			t.Fatalf("chart partial changed %d pixels outside card damage %+v", n, chartDamage)
		}
		w.Invalidate()
		p26MonitorPaint(hwnd)
		fullChart, err := p26MonitorBytes(w)
		if err != nil {
			return err
		}
		if !bytes.Equal(partChart, fullChart) {
			t.Fatal("monitor chart partial differs from forced full")
		}

		// The process view has row/header/scrollbar/native-edit hover and must
		// explicitly decline local damage.
		d.processes = true
		w.Invalidate()
		p26MonitorPaint(hwnd)
		if _, ok := d.HoverDamage(blank, p0); ok {
			t.Fatal("monitor process view must decline local hover damage")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
