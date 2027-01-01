package host

import (
	"bytes"
	"fmt"
	"reflect"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
	"golang.org/x/sys/windows"
)

const (
	p26CmdA CommandID = iota + 1
	p26CmdB
	p26CmdChart
	p26CmdNested
)

var p26GetClipBox = windows.NewLazySystemDLL("gdi32.dll").NewProc("GetClipBox")

func rect(l, t, r, b int32) gfx.Rect { return gfx.Rect{Left: l, Top: t, Right: r, Bottom: b} }
func point(x, y int32) gfx.Point     { return gfx.Point{X: x, Y: y} }

func p26ClipBox(dc uintptr) gfx.Rect {
	var r gfx.Rect
	if dc == 0 {
		return r
	}
	if ret, _, _ := p26GetClipBox.Call(dc, uintptr(unsafe.Pointer(&r))); ret == 0 {
		return gfx.Rect{}
	}
	return r
}

func p26LP(p gfx.Point) uintptr {
	return uintptr(uint16(int16(p.X))) | uintptr(uint16(int16(p.Y)))<<16
}

func p26Move(w *Window, p gfx.Point) {
	win32.Send(w.hwnd, wmMoveMouse, 0, p26LP(p))
}

func p26Full(w *Window) {
	w.Invalidate()
	win32.Update(w.hwnd)
}

func p26Click(w *Window, p gfx.Point) {
	win32.Send(w.hwnd, wmDown, 1, p26LP(p))
	win32.Send(w.hwnd, wmUp, 0, p26LP(p))
}

func p26StatsDelta(before, after paintStats) paintStats {
	return paintStats{
		frames: after.frames - before.frames, fullFrames: after.fullFrames - before.fullFrames,
		partialFrames: after.partialFrames - before.partialFrames, fullPixels: after.fullPixels - before.fullPixels,
		paintedPixels: after.paintedPixels - before.paintedPixels, presentedPixels: after.presentedPixels - before.presentedPixels,
	}
}

func p26ImageBytes(w *Window) ([]byte, error) {
	img := w.Snapshot()
	if img == nil {
		return nil, fmt.Errorf("nil snapshot")
	}
	return append([]byte(nil), img.Pix...), nil
}

func p26FullSize(w *Window) gfx.Rect {
	b := win32.Client(w.hwnd)
	return gfx.Rect{Right: b.Right, Bottom: b.Bottom}
}

func p26DIBBytes(w *Window) int64 {
	n := int64(0)
	if w.buffer != nil {
		n += int64(w.buffer.Width()) * int64(w.buffer.Height()) * 4
	}
	v := reflect.ValueOf(&w.raster).Elem().FieldByName("scratch")
	if !v.IsNil() {
		n += int64(v.Elem().FieldByName("pixels").Len()) * 4
	}
	return n
}

func p26GoHeapBytes() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// p26View is a realistic self-painted frame: hover buttons, a chart with a
// pointer crosshair/readout, a native EDIT, a nested clip region, a scroll
// footer and optional animation. It records the DC clip seen inside Draw so
// tests can prove local repaint clips drawing, not just Present.
type p26View struct {
	frames, hoverCalls int
	actA, actB         int
	actNested          int
	wheelCalls         int

	edit Edit

	btnA, btnB, chart, graph gfx.Rect
	editBox, nested, footer  gfx.Rect
	idA, idB, idChart        WidgetID
	idNested, idEdit         WidgetID
	lastClip                 gfx.Rect
	lastDamage               gfx.Rect
	layoutReady              bool

	animate        bool
	phase          int
	scroll         int
	hoverForceFull bool
	editErr        error
}

func newP26View() *p26View {
	return &p26View{edit: Edit{Value: "原生草稿"}}
}

func (v *p26View) Draw(f *Frame) {
	v.frames++
	if v.animate {
		v.phase++
		f.WakeAt(time.Now().Add(33 * time.Millisecond))
	}
	c, px := f.Theme, f.Px
	b := f.Bounds
	f.Fill(b, c.PageCanvas)
	pad := px(18)
	content := rect(b.Left+pad, b.Top+px(10), b.Right-pad, b.Bottom-px(10))
	rightW := px(230)
	topBar := rect(content.Left, content.Top, content.Right, content.Top+px(44))
	v.btnA = rect(content.Left+px(8), content.Top+px(8), content.Left+px(122), content.Top+px(38))
	v.btnB = rect(content.Left+px(132), content.Top+px(8), content.Left+px(246), content.Top+px(38))
	v.editBox = rect(content.Right-rightW, content.Top+px(52), content.Right, content.Top+px(86))
	v.nested = rect(content.Right-rightW, content.Top+px(100), content.Right, content.Bottom-px(40))
	chartRight := max(content.Left+px(180), content.Right-rightW-px(16))
	v.chart = rect(content.Left, content.Top+px(52), chartRight, content.Bottom-px(40))
	v.graph = rect(v.chart.Left+px(12), v.chart.Top+px(34), v.chart.Right-px(12), v.chart.Bottom-px(12))
	v.footer = rect(content.Left, content.Bottom-px(28), content.Right, content.Bottom)
	v.layoutReady = true

	f.Fill(topBar, c.Bar)
	f.Text(rect(topBar.Left+px(8), topBar.Top, topBar.Right, topBar.Bottom), gfx.FontBodyBold, c.Text, "P26 局部重绘夹具", gfx.AlignLeft)
	_, _ = f.Fonts.Font(gfx.FontBodyBold).MeasureText(f.DC, "P26 局部重绘夹具")
	v.idA = f.ID(1)
	v.idB = f.ID(2)
	v.idChart = f.ID(3)
	v.idNested = f.ID(4)
	v.idEdit = f.ID(5)
	v.drawHoverButton(f, v.idA, p26CmdA, v.btnA, "按钮 A")
	v.drawHoverButton(f, v.idB, p26CmdB, v.btnB, "按钮 B")

	st := f.Hit(v.idChart, p26CmdChart, v.chart)
	f.Cursor(v.chart, CursorIBeam)
	f.Fill(v.chart, c.CardBorder)
	f.Fill(rect(v.chart.Left+1, v.chart.Top+1, v.chart.Right-1, v.chart.Bottom-1), c.CardSurface)
	hover := st.Hovered && f.Inside && contains(v.graph, f.Pointer)
	readout := "图表"
	if hover {
		readout = fmt.Sprintf("图表 X=%d", f.Pointer.X)
	}
	_, _ = f.Fonts.Font(gfx.FontBodyBold).MeasureText(f.DC, readout)
	f.Text(rect(v.chart.Left+px(10), v.chart.Top+px(4), v.chart.Right-px(10), v.chart.Top+px(30)), gfx.FontBodyBold, c.Text, readout, gfx.AlignLeft)
	for i := int32(0); i <= 3; i++ {
		y := v.graph.Top + (v.graph.Bottom-v.graph.Top)*i/3
		f.Fill(rect(v.graph.Left, y, v.graph.Right, y+1), c.SoftBorder)
	}
	pts := []gfx.Point{
		{X: v.graph.Left + px(4), Y: v.graph.Bottom - px(14)},
		{X: v.graph.Left + (v.graph.Right-v.graph.Left)/4, Y: v.graph.Top + px(28)},
		{X: v.graph.Left + (v.graph.Right-v.graph.Left)/2, Y: v.graph.Top + px(42)},
		{X: v.graph.Left + (v.graph.Right-v.graph.Left)*3/4, Y: v.graph.Top + px(20)},
		{X: v.graph.Right - px(6), Y: v.graph.Top + px(36)},
	}
	for i := 1; i < len(pts); i++ {
		f.Raster.Line(f.DC, pts[i-1], pts[i], c.Accent, float32(max(1, px(2))))
	}
	if hover {
		x := max(v.graph.Left, min(f.Pointer.X, v.graph.Right-1))
		f.Fill(rect(x, v.graph.Top, x+1, v.graph.Bottom), c.BorderStrong)
		f.Raster.Circle(f.DC, point(x, (v.graph.Top+v.graph.Bottom)/2), px(4), c.Accent, 0)
	}

	f.Fill(v.editBox, c.Search)
	f.Fill(rect(v.editBox.Left, v.editBox.Top, v.editBox.Right, v.editBox.Top+1), c.CardBorder)
	if _, err := f.Edit(v.idEdit, &v.edit, v.editBox, v.editBox); err != nil && v.editErr == nil {
		v.editErr = err
	}

	f.Fill(v.nested, c.CardBorder)
	f.Fill(rect(v.nested.Left+1, v.nested.Top+1, v.nested.Right-1, v.nested.Bottom-1), c.CardSurface)
	f.WithClip(v.nested, func() {
		for i := int32(0); i < 5; i++ {
			y := v.nested.Top + px(10) + i*px(24)
			f.Fill(rect(v.nested.Left+px(12), y, v.nested.Right+px(30), min(v.nested.Bottom, y+px(10))), c.AccentSoft)
		}
		f.Hit(v.idNested, p26CmdNested, v.nested)
	})
	f.Text(v.footer, gfx.FontSub, c.Muted, fmt.Sprintf("滚动 %d   相位 %d", v.scroll, v.phase), gfx.AlignLeft)
	f.Hit(0x12345678, 77, rect(v.footer.Left, v.footer.Top, v.footer.Right, v.footer.Top+1))
	v.lastClip = p26ClipBox(f.DC)
}

func (v *p26View) drawHoverButton(f *Frame, id WidgetID, cmd CommandID, r gfx.Rect, label string) {
	st := f.Hit(id, cmd, r)
	f.Cursor(r, CursorHand)
	c := f.Theme
	_, _ = f.Fonts.Font(gfx.FontBody).MeasureText(f.DC, label)
	f.Fill(r, c.CardBorder)
	inner := rect(r.Left+1, r.Top+1, r.Right-1, r.Bottom-1)
	ink := c.Text
	if st.Hovered {
		f.Fill(inner, c.Hover)
		ink = c.AccentText
		f.Fill(rect(inner.Left, inner.Bottom-2, inner.Right, inner.Bottom), c.Accent)
	} else {
		f.Fill(inner, c.CardSurface)
	}
	f.Text(inner, gfx.FontBody, ink, label, gfx.AlignCenter)
}

func (v *p26View) Activate(_ *Window, _ WidgetID, cmd CommandID) {
	switch cmd {
	case p26CmdA:
		v.actA++
	case p26CmdB:
		v.actB++
	case p26CmdNested:
		v.actNested++
	}
}

func (v *p26View) Wheel(_ gfx.Point, delta int) {
	v.wheelCalls++
	v.scroll += delta
}

func (v *p26View) HoverDamage(from, to gfx.Point) (gfx.Rect, bool) {
	v.hoverCalls++
	v.lastDamage = gfx.Rect{}
	if v.hoverForceFull || !v.layoutReady {
		return gfx.Rect{}, false
	}
	var d gfx.Rect
	any := false
	add := func(r gfx.Rect) {
		if r.Right <= r.Left || r.Bottom <= r.Top {
			return
		}
		if !any {
			d, any = r, true
			return
		}
		d = gfx.Rect{Left: min(d.Left, r.Left), Top: min(d.Top, r.Top), Right: max(d.Right, r.Right), Bottom: max(d.Bottom, r.Bottom)}
	}
	for _, r := range [...]gfx.Rect{v.btnA, v.btnB, v.chart} {
		if contains(r, from) || contains(r, to) {
			add(r)
		}
	}
	if !any {
		return gfx.Rect{}, true
	}
	v.lastDamage = d
	return d, true
}

var _ HoverDamageView = (*p26View)(nil)

type p26AccessView struct{ *p26View }

func (v *p26AccessView) AccessibilityContent() AccessibilityContent {
	return AccessibilityContent{WindowName: "P26 辅助功能", Enabled: true, Nodes: []AccessibilityNode{
		{ID: v.idA, Role: AccessibilityRoleButton, Name: "按钮 A", Enabled: true, Rect: v.btnA},
		{ID: v.idB, Role: AccessibilityRoleButton, Name: "按钮 B", Enabled: true, Rect: v.btnB},
		{ID: v.idChart, Role: AccessibilityRoleGroup, Name: "数据图表", Enabled: true, Rect: v.chart},
	}}
}

// p26PlainView intentionally omits HoverDamageView. It must keep the old
// full-invalidation semantics for every mouse move.
type p26PlainView struct{ v *p26View }

func (p *p26PlainView) Draw(f *Frame) { p.v.Draw(f) }
func (p *p26PlainView) Activate(w *Window, id WidgetID, c CommandID) {
	p.v.Activate(w, id, c)
}
func (p *p26PlainView) Wheel(pt gfx.Point, d int) { p.v.Wheel(pt, d) }

func TestP26HoverDamagePartialFrameAndPixelEquivalence(t *testing.T) {
	err := Run(func(a *App) error {
		v := newP26View()
		w, err := a.Open(Options{Title: "p26-hover", Width: 720, Height: 520}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p26Full(w)
		if v.editErr != nil {
			t.Fatalf("edit mount: %v", v.editErr)
		}
		b := p26FullSize(w)
		// Establish an inside pointer in a non-interactive footer area first:
		// entering from outside is deliberately conservative full.
		blank := point(b.Left+12, b.Bottom-12)
		p26Move(w, blank)
		win32.Update(w.hwnd)

		before := w.stats
		p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
		win32.Update(w.hwnd)
		d := p26StatsDelta(before, w.stats)
		fullPixels := rectArea(b)
		if d.frames != 1 || d.partialFrames != 1 || d.fullFrames != 0 {
			t.Fatalf("same-button move frames=%+v want one partial", d)
		}
		if d.paintedPixels <= 0 || d.paintedPixels >= fullPixels || d.presentedPixels != d.paintedPixels {
			t.Fatalf("same-button painted/presented=%d/%d full=%d", d.paintedPixels, d.presentedPixels, fullPixels)
		}
		if v.lastClip == (gfx.Rect{}) || rectArea(v.lastClip) != d.paintedPixels || rectArea(v.lastClip) >= fullPixels {
			t.Fatalf("Draw DC clip=%+v painted=%d full=%d; paint must be clipped, not only Present", v.lastClip, d.paintedPixels, fullPixels)
		}
		wantClip := intersect(v.lastDamage, b)
		wantClip = gfx.Rect{
			Left: max(b.Left, wantClip.Left-hoverDamageFringe), Top: max(b.Top, wantClip.Top-hoverDamageFringe),
			Right: min(b.Right, wantClip.Right+hoverDamageFringe), Bottom: min(b.Bottom, wantClip.Bottom+hoverDamageFringe),
		}
		if v.lastClip != wantClip {
			t.Fatalf("DC clip %+v want hover damage+fringe %+v", v.lastClip, wantClip)
		}
		partialImage, err := p26ImageBytes(w)
		if err != nil {
			t.Fatal(err)
		}

		// Force a complete redraw of the same state and compare every pixel,
		// including title chrome, border and native EDIT compositing.
		p26Full(w)
		fullImage, err := p26ImageBytes(w)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(partialImage, fullImage) {
			diff := -1
			for i := range partialImage {
				if partialImage[i] != fullImage[i] {
					diff = i / 4
					break
				}
			}
			t.Fatalf("partial frame differs from forced full at pixel %d", diff)
		}
		if v.lastClip != intersect(v.lastClip, p26FullSize(w)) {
			t.Fatalf("DC clip not restored to client: %+v", v.lastClip)
		}

		// Two targets must clear the old hover and paint the new one.
		p26Move(w, point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2))
		win32.Update(w.hwnd)
		if v.lastDamage.Left > v.btnA.Left || v.lastDamage.Right < v.btnB.Right {
			t.Fatalf("cross-button damage does not cover old+new: %+v", v.lastDamage)
		}
		crossPartial, err := p26ImageBytes(w)
		if err != nil {
			t.Fatal(err)
		}
		p26Full(w)
		crossFull, err := p26ImageBytes(w)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(crossPartial, crossFull) {
			t.Fatal("cross-button partial frame differs from full")
		}

		// Moving to a non-interactive footer point must clear the old hover.
		p26Move(w, blank)
		win32.Update(w.hwnd)
		if !contains(v.lastDamage, point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2)) {
			t.Fatalf("leaving button did not damage old hover: %+v", v.lastDamage)
		}
		blankPartial, _ := p26ImageBytes(w)
		p26Full(w)
		blankFull, _ := p26ImageBytes(w)
		if !bytes.Equal(blankPartial, blankFull) {
			t.Fatal("clearing old hover differs from full")
		}

		// A point outside the previous damage still activates from the partial
		// frame's complete hit table.
		p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
		win32.Update(w.hwnd)
		target := point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2)
		if !contains(v.btnB, target) || contains(v.lastDamage, target) {
			t.Fatalf("test point should be outside damage: %+v target=%+v", v.lastDamage, target)
		}
		p26Click(w, target)
		win32.Update(w.hwnd)
		if v.actB != 1 {
			t.Fatalf("click outside partial damage activated %d times, want 1", v.actB)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP26HoverDamageMatrixDPIThemeBackdrop(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, dark := range []bool{false, true} {
			for _, mode := range []Backdrop{BackdropNone, BackdropMica, BackdropBlur} {
				name := fmt.Sprintf("dpi=%d/dark=%v/backdrop=%d", dpi, dark, mode)
				t.Run(name, func(t *testing.T) {
					err := Run(func(a *App) error {
						v := newP26View()
						opts := Options{Title: "p26-matrix", Width: 720, Height: 520, Theme: gfx.DefaultTheme(dark)}
						if mode == BackdropBlur {
							opts.BackdropTint = 0
						}
						w, err := a.Open(opts, v)
						if err != nil {
							return err
						}
						defer w.Close()
						r := gfx.Rect{Left: 4, Top: 4, Right: 4 + scale(720, dpi), Bottom: 4 + scale(520, dpi)}
						win32.Send(w.hwnd, wmDPI, uintptr(dpi)|uintptr(dpi)<<16, uintptr(unsafe.Pointer(&r)))
						if w.DPI() != dpi {
							t.Fatalf("DPI=%d want %d", w.DPI(), dpi)
						}
						if mode != BackdropNone {
							// Isolated desktops may not composite DWM material;
							// force the same host alpha path used in production.
							w.effectiveBackdrop = mode
						}
						p26Full(w)
						if v.editErr != nil || v.lastClip != p26FullSize(w) {
							t.Fatalf("initial frame clip=%+v want %+v err=%v", v.lastClip, p26FullSize(w), v.editErr)
						}
						b := p26FullSize(w)
						blank := point(12, b.Bottom-12)
						p26Move(w, blank)
						win32.Update(w.hwnd)
						before := w.stats
						p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
						win32.Update(w.hwnd)
						d := p26StatsDelta(before, w.stats)
						if d.frames != 1 || d.partialFrames != 1 || d.paintedPixels <= 0 || d.paintedPixels >= rectArea(b) {
							t.Fatalf("matrix partial stats=%+v area=%d", d, rectArea(b))
						}
						partial, err := p26ImageBytes(w)
						if err != nil {
							return err
						}
						if mode == BackdropBlur {
							wantTint := uint8(112)
							if dark {
								wantTint = 168
							}
							if w.BackdropTint() != wantTint {
								t.Fatalf("blur fallback tint=%d want %d", w.BackdropTint(), wantTint)
							}
						}
						p26Full(w)
						full, err := p26ImageBytes(w)
						if err != nil {
							return err
						}
						if !bytes.Equal(partial, full) {
							t.Fatalf("matrix partial/full mismatch at dpi=%d dark=%v mode=%d", dpi, dark, mode)
						}
						if v.editErr != nil {
							t.Fatalf("edit mount at dpi=%d: %v", dpi, v.editErr)
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

func TestP26DamageMergeFullDominanceAndEmpty(t *testing.T) {
	err := Run(func(a *App) error {
		v := newP26View()
		w, err := a.Open(Options{Title: "p26-merge", Width: 720, Height: 520}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p26Full(w)
		b := p26FullSize(w)
		fullPixels := rectArea(b)
		blank := point(b.Left+12, b.Bottom-12)
		p26Move(w, blank)
		win32.Update(w.hwnd)

		// true + empty reports no visual change and must not schedule a frame.
		before := w.stats
		calls := v.hoverCalls
		p26Move(w, point(blank.X+6, blank.Y-4))
		win32.Update(w.hwnd)
		d := p26StatsDelta(before, w.stats)
		if d.frames != 0 || v.hoverCalls != calls+1 {
			t.Fatalf("empty hover damage frames=%+v hoverCalls=%d", d, v.hoverCalls-calls)
		}

		// Two independent pending partial invalidations must merge into one
		// frame and both must be visible after the single Update.
		p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
		v.scroll = 7
		w.invalidateRect(v.footer)
		before = w.stats
		win32.Update(w.hwnd)
		d = p26StatsDelta(before, w.stats)
		if d.frames != 1 || d.partialFrames != 1 || d.fullFrames != 0 {
			t.Fatalf("merged disjoint partial invalidation frames=%+v", d)
		}
		merged, err := p26ImageBytes(w)
		if err != nil {
			t.Fatal(err)
		}
		p26Full(w)
		mergedFull, err := p26ImageBytes(w)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(merged, mergedFull) {
			t.Fatal("merged independent regions differ from full")
		}

		// Full invalidation followed by a later hover damage request stays full.
		p26Move(w, blank)
		win32.Update(w.hwnd)
		before = w.stats
		w.Invalidate()
		p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
		win32.Update(w.hwnd)
		d = p26StatsDelta(before, w.stats)
		if d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 || d.paintedPixels != fullPixels {
			t.Fatalf("full-then-hover lost full invalidation: %+v full=%d", d, fullPixels)
		}
		afterFullImage, _ := p26ImageBytes(w)
		p26Full(w)
		if fullAgain, _ := p26ImageBytes(w); !bytes.Equal(afterFullImage, fullAgain) {
			t.Fatal("full-then-hover frame differs from reference full")
		}

		// Partial first and a later full invalidation must also draw full.
		p26Move(w, blank)
		win32.Update(w.hwnd)
		before = w.stats
		p26Move(w, point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2))
		w.Invalidate()
		win32.Update(w.hwnd)
		d = p26StatsDelta(before, w.stats)
		if d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 || d.paintedPixels != fullPixels {
			t.Fatalf("hover-then-full downgraded full invalidation: %+v full=%d", d, fullPixels)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type p26TestOverlay struct{ drawn, hits int }

func (o *p26TestOverlay) DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect {
	o.drawn++
	r := gfx.Rect{Left: anchor.Left, Top: anchor.Bottom + f.Px(4), Right: anchor.Right + f.Px(120), Bottom: anchor.Bottom + f.Px(84)}
	r = intersect(f.Bounds, r)
	f.Fill(r, f.Theme.CardSurface)
	f.Fill(gfx.Rect{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Top + 1}, f.Theme.BorderStrong)
	item := gfx.Rect{Left: r.Left + f.Px(4), Top: r.Top + f.Px(4), Right: r.Right - f.Px(4), Bottom: r.Top + f.Px(30)}
	f.Hit(f.ID(1), 99, item)
	o.hits++
	return r
}

type p26DragView struct{ *p26View }

func (v *p26DragView) Drag(WidgetID, CommandID, gfx.Point, bool) bool { return true }

type p26ModalView struct{ frames int }

func (v *p26ModalView) Draw(f *Frame) {
	v.frames++
	f.Fill(f.Bounds, f.Theme.PageCanvas)
	f.Text(f.Bounds, gfx.FontBody, f.Theme.Text, "模态", gfx.AlignCenter)
}
func (*p26ModalView) Activate(*Window, WidgetID, CommandID) {}

func TestP26ConservativePathsAudit(t *testing.T) {
	t.Run("unknown-view-full", func(t *testing.T) {
		err := Run(func(a *App) error {
			inner := newP26View()
			v := &p26PlainView{v: inner}
			w, err := a.Open(Options{Title: "p26-plain", Width: 720, Height: 520}, v)
			if err != nil {
				return err
			}
			defer w.Close()
			p26Full(w)
			b := p26FullSize(w)
			p26Move(w, point(12, b.Bottom-12))
			win32.Update(w.hwnd)
			before := w.stats
			p26Move(w, point((inner.btnA.Left+inner.btnA.Right)/2, (inner.btnA.Top+inner.btnA.Bottom)/2))
			win32.Update(w.hwnd)
			if d := p26StatsDelta(before, w.stats); d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 {
				t.Fatalf("view without HoverDamageView was partially repainted: %+v", d)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("view-requests-full-and-title-strip", func(t *testing.T) {
		err := Run(func(a *App) error {
			v := newP26View()
			w, err := a.Open(Options{Title: "p26-conservative", Width: 720, Height: 520}, v)
			if err != nil {
				return err
			}
			defer w.Close()
			p26Full(w)
			b := p26FullSize(w)
			blank := point(12, b.Bottom-12)
			p26Move(w, blank)
			win32.Update(w.hwnd)
			v.hoverForceFull = true
			before := w.stats
			p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
			win32.Update(w.hwnd)
			if d := p26StatsDelta(before, w.stats); d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 {
				t.Fatalf("HoverDamage false did not request full: %+v", d)
			}
			v.hoverForceFull = false
			p26Move(w, blank)
			win32.Update(w.hwnd)
			// The host-drawn caption strip always takes the conservative path.
			calls := v.hoverCalls
			before = w.stats
			p26Move(w, point(b.Right-30, max(1, w.px(18))))
			win32.Update(w.hwnd)
			if d := p26StatsDelta(before, w.stats); d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 || v.hoverCalls != calls {
				t.Fatalf("title-strip move frames=%+v hoverCalls=%d", d, v.hoverCalls-calls)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("overlay-and-modal", func(t *testing.T) {
		err := Run(func(a *App) error {
			v := newP26View()
			w, err := a.Open(Options{Title: "p26-overlay", Width: 720, Height: 520}, v)
			if err != nil {
				return err
			}
			defer w.Close()
			p26Full(w)
			b := p26FullSize(w)
			p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
			win32.Update(w.hwnd)
			ov := &p26TestOverlay{}
			if !w.OpenOverlay(v.idA, ov) {
				t.Fatal("OpenOverlay failed")
			}
			win32.Update(w.hwnd)
			if ov.drawn == 0 || ov.hits == 0 {
				t.Fatal("overlay did not draw")
			}
			calls := v.hoverCalls
			before := w.stats
			p26Move(w, point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2))
			win32.Update(w.hwnd)
			if d := p26StatsDelta(before, w.stats); d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 || v.hoverCalls != calls {
				t.Fatalf("overlay move frames=%+v hoverCalls=%d", d, v.hoverCalls-calls)
			}
			w.CloseOverlay()
			win32.Update(w.hwnd)
			p26Move(w, point(12, b.Bottom-12))
			win32.Update(w.hwnd)

			m, err := w.OpenModal(Options{Title: "p26-modal", Width: 260, Height: 170}, &p26ModalView{})
			if err != nil {
				return err
			}
			win32.Update(m.hwnd)
			win32.Update(w.hwnd)
			calls = v.hoverCalls
			before = w.stats
			w.handleInput(wmMoveMouse, 0, p26LP(point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2)))
			win32.Update(w.hwnd)
			if d := p26StatsDelta(before, w.stats); d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 || v.hoverCalls != calls {
				t.Fatalf("modal owner move frames=%+v hoverCalls=%d", d, v.hoverCalls-calls)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("drag-capture", func(t *testing.T) {
		err := Run(func(a *App) error {
			inner := newP26View()
			v := &p26DragView{p26View: inner}
			w, err := a.Open(Options{Title: "p26-drag", Width: 720, Height: 520}, v)
			if err != nil {
				return err
			}
			defer w.Close()
			p26Full(w)
			center := point((inner.btnA.Left+inner.btnA.Right)/2, (inner.btnA.Top+inner.btnA.Bottom)/2)
			win32.Send(w.hwnd, wmDown, 1, p26LP(center))
			win32.Update(w.hwnd)
			if !w.input.dragging {
				t.Fatal("drag did not start")
			}
			calls := inner.hoverCalls
			before := w.stats
			p26Move(w, point(center.X+8, center.Y))
			win32.Update(w.hwnd)
			if d := p26StatsDelta(before, w.stats); d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 || inner.hoverCalls != calls {
				t.Fatalf("drag move frames=%+v hoverCalls=%d", d, inner.hoverCalls-calls)
			}
			win32.Send(w.hwnd, wmUp, 0, p26LP(point(center.X+8, center.Y)))
			win32.Update(w.hwnd)
			if w.input.dragging || w.input.pressed != (target{}) {
				t.Fatal("drag release did not clear state")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("scroll-animation-theme-title-size", func(t *testing.T) {
		err := Run(func(a *App) error {
			v := newP26View()
			w, err := a.Open(Options{Title: "p26-state", Width: 720, Height: 520}, v)
			if err != nil {
				return err
			}
			defer w.Close()
			p26Full(w)
			b := p26FullSize(w)
			p26Move(w, point(12, b.Bottom-12))
			win32.Update(w.hwnd)
			checkFull := func(name string, action func()) {
				t.Helper()
				before := w.stats
				action()
				win32.Update(w.hwnd)
				if d := p26StatsDelta(before, w.stats); d.frames != 1 || d.fullFrames != 1 || d.partialFrames != 0 {
					t.Fatalf("%s did not repaint full: %+v", name, d)
				}
			}
			checkFull("wheel", func() {
				win32.Send(w.hwnd, wmWheel, uintptr(120)<<16, p26LP(point(200, 200)))
			})
			if v.wheelCalls == 0 || v.scroll == 0 {
				t.Fatal("wheel was not delivered")
			}
			checkFull("animation", func() {
				v.animate = true
				w.Invalidate()
			})
			if w.wake.IsZero() {
				t.Fatal("partial/animation frame did not schedule WakeAt")
			}
			v.animate = false
			checkFull("theme", func() { w.SetTheme(gfx.DefaultTheme(true)) })
			checkFull("title", func() { w.SetTitle("p26-title-2") })
			checkFull("backdrop", func() { w.SetBackdrop(BackdropMica) })
			checkFull("resize", func() {
				win32.Place(w.hwnd, win32.Rect{Right: 760, Bottom: 560})
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func p26NodeEqual(a, b AccessibilitySnapshot) bool {
	if a.WindowName != b.WindowName || a.Enabled != b.Enabled || len(a.Nodes) != len(b.Nodes) {
		return false
	}
	for i := range a.Nodes {
		x, y := a.Nodes[i], b.Nodes[i]
		if x.ID != y.ID || x.Role != y.Role || x.Name != y.Name || x.Enabled != y.Enabled ||
			x.Focused != y.Focused || x.ScreenRect != y.ScreenRect {
			return false
		}
	}
	return true
}

func TestP26ChildFocusUIAAndNestedClipSurvivePartial(t *testing.T) {
	err := Run(func(a *App) error {
		v := newP26View()
		view := &p26AccessView{p26View: v}
		w, err := a.Open(Options{Title: "p26-child", Width: 720, Height: 520}, view)
		if err != nil {
			return err
		}
		defer w.Close()
		p26Full(w)
		if v.editErr != nil {
			t.Fatalf("edit mount: %v", v.editErr)
		}
		s := w.children[v.idEdit]
		if s == nil || s.hwnd == 0 {
			t.Fatal("native edit missing")
		}
		hwnd, box, cut := s.hwnd, s.box, s.cut
		if win32.ControlText(hwnd) != v.edit.Value {
			t.Fatalf("edit text=%q want %q", win32.ControlText(hwnd), v.edit.Value)
		}
		v.edit.RequestFocus()
		p26Full(w)
		if win32.Focus() != hwnd || w.input.focus.id != v.idEdit {
			t.Fatalf("edit focus lost: focusHWND=%#x want %#x focusID=%x", win32.Focus(), hwnd, w.input.focus.id)
		}
		sem0, ok := w.AccessibilitySnapshot()
		if !ok || len(sem0.Nodes) != 3 {
			t.Fatalf("initial semantics ok=%v nodes=%d", ok, len(sem0.Nodes))
		}
		for _, n := range sem0.Nodes {
			if n.ID == v.idEdit {
				t.Fatal("native edit leaked into custom semantics")
			}
		}

		b := p26FullSize(w)
		blank := point(12, b.Bottom-12)
		p26Move(w, blank)
		win32.Update(w.hwnd)
		before := w.stats
		p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
		win32.Update(w.hwnd)
		if d := p26StatsDelta(before, w.stats); d.partialFrames != 1 || d.fullFrames != 0 {
			t.Fatalf("hover partial before edit check failed: %+v", d)
		}
		s2 := w.children[v.idEdit]
		if s2 == nil || s2.hwnd != hwnd || s2.box != box || s2.cut != cut || !s2.visible || s2.parked {
			t.Fatalf("partial hover disturbed native edit: %+v", s2)
		}
		if win32.Focus() != hwnd || win32.ControlText(hwnd) != v.edit.Value {
			t.Fatalf("partial hover lost edit focus/text: focus=%#x text=%q", win32.Focus(), win32.ControlText(hwnd))
		}
		if w.input.index(target{id: v.idEdit}) < 0 {
			t.Fatal("partial frame dropped child hit registration")
		}
		if got := w.input.at(point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2)).id; got != v.idB {
			t.Fatalf("outside-damage button hit=%x want %x", got, v.idB)
		}
		if got := w.input.at(point((v.chart.Left+v.chart.Right)/2, (v.chart.Top+v.chart.Bottom)/2)).id; got != v.idChart {
			t.Fatalf("chart hit=%x want %x", got, v.idChart)
		}
		if got := w.input.at(point((v.nested.Left+v.nested.Right)/2, (v.nested.Top+v.nested.Bottom)/2)).id; got != v.idNested {
			t.Fatalf("nested hit=%x want %x", got, v.idNested)
		}
		if w.input.cursorAt(point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2)) != CursorHand ||
			w.input.cursorAt(point((v.chart.Left+v.chart.Right)/2, (v.chart.Top+v.chart.Bottom)/2)) != CursorIBeam ||
			w.input.cursorAt(blank) != CursorArrow {
			t.Fatal("partial frame cursor regions wrong")
		}
		if v.lastClip == (gfx.Rect{}) || rectArea(v.lastClip) >= rectArea(b) {
			t.Fatalf("partial frame base DC clip=%+v full=%+v", v.lastClip, b)
		}
		img := w.Snapshot()
		if img == nil {
			t.Fatal("missing snapshot")
		}
		x, y := min(b.Right-2, v.nested.Right+2), v.nested.Top+w.px(12)
		if x >= b.Right || y >= b.Bottom {
			t.Fatalf("nested clip probe outside client %d,%d", x, y)
		}
		i := img.PixOffset(int(x), int(y))
		got := uint32(img.Pix[i])<<16 | uint32(img.Pix[i+1])<<8 | uint32(img.Pix[i+2])
		if got != uint32(w.options.Theme.PageCanvas)&0xffffff {
			t.Fatalf("nested WithClip leaked pixels outside its region at %d,%d: %06x", x, y, got)
		}
		sem1, ok := w.AccessibilitySnapshot()
		if !ok || !p26NodeEqual(sem0, sem1) {
			t.Fatalf("partial frame changed semantics: ok=%v before=%+v after=%+v", ok, sem0, sem1)
		}
		// Click outside the hover damage still activates and keeps the edit.
		p26Click(w, point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2))
		win32.Update(w.hwnd)
		if v.actB != 1 || w.children[v.idEdit] == nil || w.children[v.idEdit].hwnd != hwnd || win32.ControlText(hwnd) != v.edit.Value {
			t.Fatalf("outside click disturbed edit or failed: actB=%d hwnd=%#x", v.actB, hwnd)
		}
		// A timer-driven frame must still be scheduled from a partial frame.
		v.animate = true
		win32.StopWake(w.hwnd)
		w.wake = time.Time{}
		p26Move(w, point((v.chart.Left+v.chart.Right)/2, (v.chart.Top+v.chart.Bottom)/2))
		win32.Update(w.hwnd)
		if w.wake.IsZero() {
			t.Fatal("partial frame did not schedule WakeAt")
		}
		v.animate = false
		win32.StopWake(w.hwnd)
		w.wake = time.Time{}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP26HiddenMinimizedAndThirtyRestores(t *testing.T) {
	err := Run(func(a *App) error {
		v := newP26View()
		v.animate = true
		w, err := a.Open(Options{Title: "p26-hidden", Width: 720, Height: 520}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p26Full(w)
		b := p26FullSize(w)
		blank := point(12, b.Bottom-12)
		p26Move(w, blank)
		win32.Update(w.hwnd)

		cycle := func(round int) error {
			draws := v.frames
			statFrames := w.stats.frames
			w.Hide()
			if w.reclaimAt.IsZero() {
				return fmt.Errorf("round %d did not arm reclaim", round)
			}
			w.reclaimAt = time.Now().Add(-time.Second)
			w.handleReclaimTimer()
			if w.buffer != nil || !w.idleReclaimed {
				return fmt.Errorf("round %d did not reclaim frame", round)
			}
			// Animation timer and pointer movement while hidden must not lay
			// out or rebuild a frame or run text measurement.
			win32.Send(w.hwnd, 0x113, uintptr(win32.WakeID), 0)
			win32.Update(w.hwnd)
			if round%2 == 0 {
				p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
			} else {
				p26Move(w, point((v.chart.Left+v.chart.Right)/2, (v.chart.Top+v.chart.Bottom)/2))
			}
			win32.Update(w.hwnd)
			if v.frames != draws || w.stats.frames != statFrames {
				return fmt.Errorf("round %d drew while hidden: frames %d->%d", round, draws, v.frames)
			}
			if w.buffer != nil {
				return fmt.Errorf("round %d rebuilt buffer while hidden", round)
			}
			win32.Show(w.hwnd, 5) // SW_SHOW without foreground activation.
			win32.Update(w.hwnd)
			if v.frames != draws+1 || w.buffer == nil || w.idleReclaimed {
				return fmt.Errorf("round %d restore frames=%d want %d buffer=%v reclaimed=%v", round, v.frames, draws+1, w.buffer != nil, w.idleReclaimed)
			}
			if v.lastClip != p26FullSize(w) || w.stats.frames != statFrames+1 {
				return fmt.Errorf("round %d restore was not full: clip=%+v frames=%d", round, v.lastClip, w.stats.frames)
			}
			return nil
		}
		for i := 0; i < 3; i++ {
			if err := cycle(i); err != nil {
				return err
			}
		}
		baseG, baseU, err := uitest.StableHandleBaseline(func() (int, int) {
			g, u := childHandles()
			return int(g), int(u)
		})
		if err != nil {
			return err
		}
		t.Logf("P26 hide/restore warm baseline GDI %d USER %d", baseG, baseU)
		g0, u0 := childHandles()
		t.Logf("P26 resources warm GDI %d USER %d DIB %d GoHeap %d", g0, u0, p26DIBBytes(w), p26GoHeapBytes())
		for i := 3; i < 33; i++ {
			if err := cycle(i); err != nil {
				return err
			}
			g, u := childHandles()
			if int(g) > baseG || int(u) > baseU {
				return fmt.Errorf("round %d handle growth GDI %d->%d USER %d->%d", i, baseG, g, baseU, u)
			}
		}
		finalG, finalU := childHandles()
		t.Logf("P26 hide/restore 30 rounds final GDI %d USER %d DIB %d GoHeap %d", finalG, finalU, p26DIBBytes(w), p26GoHeapBytes())

		// Hiding without reclaim must also suppress animation/pointer redraws.
		draws := v.frames
		w.Hide()
		win32.Update(w.hwnd)
		p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
		win32.Update(w.hwnd)
		if v.frames != draws {
			return fmt.Errorf("hidden holder redrew: %d -> %d", draws, v.frames)
		}
		win32.Show(w.hwnd, 5)
		win32.Update(w.hwnd)
		if v.frames != draws+1 || w.buffer == nil {
			return fmt.Errorf("show after no-reclaim hide frames=%d want %d", v.frames, draws+1)
		}

		// Minimized animation and pointer movement are likewise deferred until
		// an explicit restore rebuilds the first frame.
		win32.Show(w.hwnd, 6) // SW_MINIMIZE
		win32.Send(w.hwnd, wmSize, 1, 0)
		w.reclaimAt = time.Now().Add(-time.Second)
		w.handleReclaimTimer()
		draws = v.frames
		win32.Send(w.hwnd, 0x113, uintptr(win32.WakeID), 0)
		win32.Update(w.hwnd)
		p26Move(w, point((v.chart.Left+v.chart.Right)/2, (v.chart.Top+v.chart.Bottom)/2))
		win32.Update(w.hwnd)
		if v.frames != draws {
			return fmt.Errorf("minimized window redrew: %d -> %d", draws, v.frames)
		}
		win32.Show(w.hwnd, 9) // SW_RESTORE
		win32.Update(w.hwnd)
		if v.frames != draws+1 || w.buffer == nil {
			return fmt.Errorf("restore after minimize frames=%d want %d buffer=%v", v.frames, draws+1, w.buffer != nil)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP26DualWindowIsolation(t *testing.T) {
	err := Run(func(a *App) error {
		v1, v2 := newP26View(), newP26View()
		w1, err := a.Open(Options{Title: "p26-dual-1", Width: 720, Height: 520}, v1)
		if err != nil {
			return err
		}
		w2, err := a.Open(Options{Title: "p26-dual-2", Width: 720, Height: 520, Theme: gfx.DefaultTheme(true)}, v2)
		if err != nil {
			defer w1.Close()
			return err
		}
		win32.Send(w2.hwnd, wmDPI, 120, 0)
		if w2.DPI() != 120 {
			t.Fatalf("w2 DPI=%d want 120", w2.DPI())
		}
		p26Full(w1)
		p26Full(w2)
		if w1.buffer == w2.buffer || w1.fonts == w2.fonts || w1.token == w2.token {
			t.Fatal("dual windows share graphics state")
		}
		b1, b2 := p26FullSize(w1), p26FullSize(w2)
		p26Move(w1, point(12, b1.Bottom-12))
		win32.Update(w1.hwnd)
		p26Move(w2, point(12, b2.Bottom-12))
		win32.Update(w2.hwnd)
		img2Before, err := p26ImageBytes(w2)
		if err != nil {
			return err
		}
		stats2 := w2.stats
		before1 := w1.stats
		p26Move(w1, point((v1.btnA.Left+v1.btnA.Right)/2, (v1.btnA.Top+v1.btnA.Bottom)/2))
		win32.Update(w1.hwnd)
		if d := p26StatsDelta(before1, w1.stats); d.frames != 1 || d.partialFrames != 1 || d.paintedPixels >= rectArea(b1) {
			t.Fatalf("w1 hover not partial: %+v", d)
		}
		if w2.stats != stats2 {
			t.Fatalf("w2 drew during w1 hover: %+v -> %+v", stats2, w2.stats)
		}
		img2After, err := p26ImageBytes(w2)
		if err != nil {
			return err
		}
		if !bytes.Equal(img2Before, img2After) {
			t.Fatal("w1 hover changed w2 pixels")
		}
		img1After, err := p26ImageBytes(w1)
		if err != nil {
			return err
		}
		before2 := w2.stats
		p26Move(w2, point((v2.chart.Left+v2.chart.Right)/2, (v2.chart.Top+v2.chart.Bottom)/2))
		win32.Update(w2.hwnd)
		if d := p26StatsDelta(before2, w2.stats); d.frames != 1 || d.partialFrames != 1 || d.paintedPixels >= rectArea(b2) {
			t.Fatalf("w2 chart hover not partial: %+v", d)
		}
		if img1After2, _ := p26ImageBytes(w1); !bytes.Equal(img1After2, img1After) {
			t.Fatal("w2 chart hover changed w1 pixels")
		}
		w1.Close()
		if !w2.Post(func() {
			defer w2.Close()
			select {
			case <-w1.Done():
			default:
				t.Error("w1 did not close while w2 remained")
			}
			if w2.buffer == nil || w2.Snapshot() == nil {
				t.Error("w2 lost frame after w1 closed")
			}
		}) {
			t.Fatal("could not post dual isolation check")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
