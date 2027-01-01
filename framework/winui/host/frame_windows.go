package host

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

type paintStats struct {
	frames                    int
	fullFrames, partialFrames int
	fullPixels                int64
	paintedPixels             int64
	presentedPixels           int64
}

func rectArea(r gfx.Rect) int64 {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return 0
	}
	return int64(r.Right-r.Left) * int64(r.Bottom-r.Top)
}

// WidgetID identifies a stable interactive element. CommandID describes the
// operation shared by one or more elements. Zero is reserved for no target.
type WidgetID uint64
type CommandID uint32

// HashID extends a scope with one fixed-width key. Use model keys, not row
// indices. Fixed-width steps distinguish paths like (1,23) and (12,3).
func HashID(scope WidgetID, key uint64) WidgetID {
	x := uint64(scope) ^ 14695981039346656037
	for range 8 {
		x = (x ^ uint64(byte(key))) * 1099511628211
		key >>= 8
	}
	return WidgetID(max(1, x))
}

func scale(n, dpi int32) int32 {
	v := int64(n) * int64(dpi)
	if v < 0 {
		return int32((v - 48) / 96)
	}
	return int32((v + 48) / 96)
}

// Frame and the resources it borrows are valid only during Draw. Bounds is
// the client area below the native drag strip, in physical pixels.
type Frame struct {
	DC      uintptr
	Bounds  gfx.Rect
	DPI     int32
	Theme   gfx.Theme
	Fonts   *gfx.FontSet
	Raster  *gfx.Raster
	Icons   *gfx.IconCache
	Pointer gfx.Point
	Inside  bool

	input             *inputState
	window            *Window
	scopes            []WidgetID
	notice            gfx.Rect
	effectiveBackdrop Backdrop
	alphaSurface      *gfx.Surface
	clip              gfx.Rect
	clipped           bool
}

func (f *Frame) Px(n int32) int32 { return scale(n, f.DPI) }
func (f *Frame) Fill(r gfx.Rect, c gfx.Color) {
	if f != nil && f.effectiveBackdrop != BackdropNone {
		if target := f.alphaTarget(); target != nil {
			f.fillOpaque(target, r, c)
			return
		}
	}
	win32.Fill(f.DC, r, c.ColorRef())
}

// Backdrop reports the system backdrop currently in effect for this window.
// A view can leave its root surface untouched only while this is non-zero.
func (f *Frame) Backdrop() Backdrop {
	if f == nil {
		return BackdropNone
	}
	return f.effectiveBackdrop
}

func (f *Frame) clipRect() gfx.Rect {
	if f.clipped {
		return f.clip
	}
	return f.Bounds
}

func (f *Frame) paintClipRect() (gfx.Rect, bool) {
	if f == nil || f.window == nil || !f.window.paintClipped {
		return gfx.Rect{}, false
	}
	return f.window.paintClip, true
}

// ClipBounds returns the current physical viewport, including nested WithClip regions.
func (f *Frame) ClipBounds() gfx.Rect { return f.clipRect() }

// WithClip narrows both GDI drawing and hit registration to the intersection
// of the current clip bounds and r, then restores the previous state. It
// always invokes paint so a fully clipped frame still mounts its children;
// otherwise finishChildren would destroy native edits during a scroll.
func (f *Frame) WithClip(r gfx.Rect, paint func()) {
	if f == nil || paint == nil {
		return
	}
	oldClip, oldClipped := f.clip, f.clipped
	next := intersect(f.clipRect(), r)
	saved := 0
	if f.DC != 0 {
		saved = win32.SaveDC(f.DC)
		if saved != 0 {
			win32.IntersectClipRect(f.DC, next)
		}
	}
	f.clip, f.clipped = next, true
	defer func() {
		f.clip, f.clipped = oldClip, oldClipped
		if saved != 0 {
			win32.RestoreDC(f.DC, saved)
		}
	}()
	paint()
}

// Cursor records a client-area cursor zone for the current frame. Later
// registrations cover earlier ones, like Hit; an active drag keeps the cursor
// captured at pointer down.
func (f *Frame) Cursor(r gfx.Rect, c Cursor) {
	if f == nil || f.input == nil {
		return
	}
	clip := f.clipRect()
	r.Left = max(r.Left, clip.Left)
	r.Top = max(r.Top, clip.Top)
	r.Right = min(r.Right, clip.Right)
	r.Bottom = min(r.Bottom, clip.Bottom)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	f.input.cursors = append(f.input.cursors, cursorRegion{r: r, c: c})
}

func (f *Frame) alphaTarget() *gfx.Surface {
	if f == nil {
		return nil
	}
	if f.alphaSurface != nil {
		return f.alphaSurface
	}
	if f.window != nil {
		return f.window.buffer
	}
	return nil
}

func (f *Frame) fillOpaque(s *gfx.Surface, r gfx.Rect, c gfx.Color) {
	if s == nil {
		return
	}
	if f.clipped {
		r = intersect(r, f.clip)
	}
	if pc, ok := f.paintClipRect(); ok {
		r = intersect(r, pc)
	}
	w, h := int64(s.Width()), int64(s.Height())
	left, top := max(int64(r.Left), 0), max(int64(r.Top), 0)
	right, bottom := min(int64(r.Right), w), min(int64(r.Bottom), h)
	if right <= left || bottom <= top {
		return
	}
	gfx.Flush()
	pixels := s.Pixels()
	value := uint32(255)<<24 | uint32(c)&(1<<24-1)
	for y := top; y < bottom; y++ {
		row := int(y) * int(w)
		for x := left; x < right; x++ {
			pixels[row+int(x)] = value
		}
	}
}

// FillAlpha paints a solid translucent rectangle clipped to the client bounds.
// alpha is an 8-bit source opacity: zero is a no-op and 255 is fully opaque.
func (f *Frame) FillAlpha(r gfx.Rect, c gfx.Color, alpha uint8) {
	if f == nil || f.Raster == nil {
		return
	}
	clip := f.clipRect()
	r.Left = max(r.Left, clip.Left)
	r.Top = max(r.Top, clip.Top)
	r.Right = min(r.Right, clip.Right)
	r.Bottom = min(r.Bottom, clip.Bottom)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	if f.effectiveBackdrop != BackdropNone {
		if target := f.alphaTarget(); target != nil && alpha == 255 {
			f.fillOpaque(target, r, c)
			return
		}
	}
	f.Raster.FillAlpha(f.DC, r, c, alpha)
}

func (f *Frame) Text(r gfx.Rect, role gfx.FontRole, ink gfx.Color, s string, a gfx.Alignment) {
	f.drawText(r, role, ink, s, a, false)
}

// TextWrapped draws a paragraph with the line breaks of Font.WrappedHeight.
func (f *Frame) TextWrapped(r gfx.Rect, role gfx.FontRole, ink gfx.Color, s string) {
	f.drawText(r, role, ink, s, gfx.AlignLeft, true)
}

func (f *Frame) drawText(r gfx.Rect, role gfx.FontRole, ink gfx.Color, s string, a gfx.Alignment, wrap bool) {
	font := f.Fonts.Font(role)
	if f.effectiveBackdrop != BackdropNone && f.Raster != nil {
		clip := r
		if f.clipped {
			clip = f.clip
		}
		if pc, ok := f.paintClipRect(); ok {
			clip = intersect(clip, pc)
		}
		if target := f.alphaTarget(); target != nil {
			if wrap {
				if f.Raster.TextWrappedAlphaClipped(target, font, r, clip, ink, s) {
					return
				}
			} else if f.Raster.TextAlphaClipped(target, font, r, clip, ink, s, a) {
				return
			}
		}
	}
	if wrap {
		font.DrawWrapped(f.DC, r, ink, s)
	} else {
		font.DrawText(f.DC, r, ink, s, a)
	}
}

// Image draws scaled bitmaps into the current visible client clip. Callers
// choose the destination rectangle in physical pixels (use f.Px for logical
// sizes at high DPI).
func (f *Frame) Image(r gfx.Rect, img *gfx.Image) {
	if f == nil || img == nil {
		return
	}
	visible := intersect(f.clipRect(), r)
	if pc, ok := f.paintClipRect(); ok {
		visible = intersect(visible, pc)
	}
	if visible.Right <= visible.Left || visible.Bottom <= visible.Top {
		return
	}
	// Preserve the source-to-destination mapping while cropping the output.
	if !f.clipped && visible != r {
		f.WithClip(visible, func() { img.Draw(f.DC, r) })
		return
	}
	img.Draw(f.DC, r)
}

func (f *Frame) ID(key uint64) WidgetID { return HashID(f.scopes[len(f.scopes)-1], key) }
func (f *Frame) PushID(key uint64)      { f.scopes = append(f.scopes, f.ID(key)) }
func (f *Frame) PopID() {
	if len(f.scopes) <= 1 {
		panic("winui: PopID without PushID")
	}
	f.scopes = f.scopes[:len(f.scopes)-1]
}

// Hit registers in paint order. Last hit wins. Reuse IDs across frames,
// never within a frame. Registration retains no business object or closure.
func (f *Frame) Hit(id WidgetID, cmd CommandID, r gfx.Rect) State {
	if id == 0 || cmd == 0 {
		panic("winui: zero widget or command")
	}
	f.reserve(id)
	clip := f.clipRect()
	r.Left = max(r.Left, clip.Left)
	r.Right = min(r.Right, clip.Right)
	r.Top = max(r.Top, clip.Top)
	r.Bottom = min(r.Bottom, clip.Bottom)
	if r.Left >= r.Right || r.Top >= r.Bottom {
		return State{}
	}
	t := target{id: id, command: cmd}
	if f.window != nil && !f.input.blocked && f.input.focus.id == 0 {
		if o := &f.window.overlay; o.view != nil && (o.initial == 0 || o.initial == cmd) {
			f.input.focus = t
		}
	}
	return f.input.add(t, r)
}

func clearPixelsRect(s *gfx.Surface, r gfx.Rect, value uint32) {
	if s == nil {
		return
	}
	w, h := int(s.Width()), int(s.Height())
	left, top := max(int(r.Left), 0), max(int(r.Top), 0)
	right, bottom := min(int(r.Right), w), min(int(r.Bottom), h)
	if right <= left || bottom <= top {
		return
	}
	pixels := s.Pixels()
	for y := top; y < bottom; y++ {
		row := pixels[y*w : y*w+w]
		for x := left; x < right; x++ {
			row[x] = value
		}
	}
}

func (w *Window) draw(dest uintptr, b, dirty gfx.Rect) {
	if w.drawing {
		return
	}
	w.drawing = true
	defer func() { w.drawing = false }()
	if b.Right <= 0 || b.Bottom <= 0 {
		return
	}
	w.lastClient = b
	dirty = intersect(dirty, b)
	full := w.paintFull || dirty.Right <= dirty.Left || dirty.Bottom <= dirty.Top
	if w.buffer == nil || w.buffer.Width() != b.Right || w.buffer.Height() != b.Bottom {
		w.buffer.Close()
		w.buffer = gfx.NewDIB(dest, b.Right, b.Bottom)
		full = true
	}
	dc := dest
	if w.buffer != nil {
		dc = w.buffer.DC()
	} else if dc == 0 {
		return
	}
	if full || dirty == b {
		dirty, full = b, true
	}
	w.paintFull = false
	if w.fonts == nil {
		w.fonts = gfx.NewFontSet(w.dpi, gfx.QualityStandard)
	}
	saved := 0
	if w.buffer != nil {
		saved = win32.SaveDC(dc)
		if saved == 0 || !win32.IntersectClipRect(dc, dirty) {
			if saved != 0 {
				win32.RestoreDC(dc, saved)
			}
			// A failed clip or SaveDC cannot safely preserve partial pixels:
			// fall back to a complete frame and a full Present.
			dirty, full = b, true
			saved = win32.SaveDC(dc)
			if saved != 0 {
				win32.IntersectClipRect(dc, dirty)
			}
		}
	}
	defer func() {
		if saved != 0 {
			win32.RestoreDC(dc, saved)
		}
	}()
	// SaveDC/IntersectClipRect may have promoted the update to a full
	// frame. CPU writes into the DIB must follow that final decision too.
	w.paintClip, w.paintClipped = dirty, true
	defer func() { w.paintClipped = false }()
	w.input.begin()
	for _, s := range w.children {
		s.mounted = false
	}
	f := &w.frame
	*f = Frame{DC: dc, Bounds: b, DPI: w.dpi, Theme: w.options.Theme, Fonts: w.fonts, Raster: &w.raster, Icons: &w.icons,
		Pointer: w.input.point, Inside: w.input.inside, window: w, input: &w.input, scopes: append(f.scopes[:0], WidgetID(w.token)),
		effectiveBackdrop: w.effectiveBackdrop, alphaSurface: w.buffer}
	if w.effectiveBackdrop != BackdropNone && w.buffer != nil {
		gfx.Flush()
		// Initialize the premultiplied DIB before chrome and controls.
		// Tinting the background preserves text and child edit opacity.
		if a := w.BackdropTint(); a != 0 {
			base := uint32(a)<<24 | uint32(gfx.Mix(0, f.Theme.PageCanvas, float64(a)/255))
			clearPixelsRect(w.buffer, dirty, base)
		} else {
			clearPixelsRect(w.buffer, dirty, 0)
		}
	} else {
		f.Fill(b, f.Theme.PageCanvas)
	}
	f.Bounds.Top = min(w.px(38), b.Bottom)
	w.input.blocked = w.overlay.view != nil
	if w.input.blocked {
		f.Inside = false
	}
	w.chrome(f)
	w.view.Draw(f)
	w.input.blocked = false
	if w.overlay.view != nil {
		w.drawOverlay(f)
	}
	if len(f.scopes) != 1 {
		panic("winui: unbalanced PushID")
	}
	if w.modal() || !win32.Zoomed(w.hwnd) {
		// One physical pixel, including the caption, above any view fill and
		// without changing f.Bounds or hit-test coordinates. Maximized main
		// windows have no outer border.
		edge := f.Theme.Border
		if w.modal() || w.active {
			edge = f.Theme.BorderStrong
		}
		f.Fill(gfx.Rect{Right: b.Right, Bottom: 1}, edge)
		f.Fill(gfx.Rect{Top: b.Bottom - 1, Right: b.Right, Bottom: b.Bottom}, edge)
		f.Fill(gfx.Rect{Right: 1, Bottom: b.Bottom}, edge)
		f.Fill(gfx.Rect{Left: b.Right - 1, Right: b.Right, Bottom: b.Bottom}, edge)
	}
	w.finishChildren()
	w.finishInput()
	if saved != 0 {
		win32.RestoreDC(dc, saved)
		saved = 0
	}
	painted := rectArea(dirty)
	presented := int64(0)
	if dest != 0 && w.buffer != nil {
		presented = painted
		w.buffer.Present(dest, dirty)
	}
	w.stats.frames++
	if full {
		w.stats.fullFrames++
	} else {
		w.stats.partialFrames++
	}
	w.stats.fullPixels += rectArea(b)
	w.stats.paintedPixels += painted
	w.stats.presentedPixels += presented
	win32.RecordPaintFrame(full, rectArea(b), painted, presented)
}

func (w *Window) chrome(f *Frame) {
	c := f.Theme
	h := f.Bounds.Top
	right := f.Bounds.Right
	if w.effectiveBackdrop == BackdropNone {
		f.Fill(gfx.Rect{Right: right, Bottom: h}, c.Bar)
		f.Fill(gfx.Rect{Right: right, Top: h - 1, Bottom: h}, c.Border)
	} else {
		// Keep the title background on the same material as the client and
		// keep only a subtle separator. Frame.Text paints readable alpha text.
		f.Raster.FillAlpha(f.DC, gfx.Rect{Right: right, Top: h - 1, Bottom: h}, c.Border, 96)
	}
	for _, id := range [...]caption{closeButton, maxButton, minButton} {
		if w.modal() && id != closeButton {
			break
		}
		r := gfx.Rect{Left: right - f.Px(44), Right: right, Bottom: h - 1}
		st := f.input.add(target{caption: id}, r)
		ink := c.Text
		if st.Hovered || st.Pressed {
			fill := c.Hover
			if st.Pressed {
				fill = c.Pressed
			}
			if id == closeButton {
				fill = c.Danger
				ink = c.AccentOnFill
			}
			f.Fill(r, fill)
		}
		x, y := (r.Left+r.Right)/2, h/2
		s := f.Px(8)
		icon := gfx.Rect{Left: x - s, Top: y - s, Right: x + s, Bottom: y + s}
		switch id {
		case closeButton:
			f.Raster.Glyph(f.DC, icon, gfx.GlyphClose, ink)
		case minButton:
			f.Raster.Glyph(f.DC, icon, gfx.GlyphMinimize, ink)
		case maxButton:
			side := f.Px(5)
			stroke := max(1, f.Px(1))
			l, t := x-side, y-side
			if win32.Zoomed(w.hwnd) {
				side = f.Px(4)
				t += f.Px(2)
				f.Fill(gfx.Rect{Left: l + f.Px(2), Top: t - f.Px(2), Right: l + 2*side + f.Px(2), Bottom: t - f.Px(2) + stroke}, ink)
				f.Fill(gfx.Rect{Left: l + 2*side + f.Px(2) - stroke, Top: t - f.Px(2), Right: l + 2*side + f.Px(2), Bottom: t + 2*side - f.Px(2)}, ink)
			}
			a, b := l+2*side, t+2*side
			f.Fill(gfx.Rect{Left: l, Top: t, Right: a, Bottom: t + stroke}, ink)
			f.Fill(gfx.Rect{Left: l, Top: b - stroke, Right: a, Bottom: b}, ink)
			f.Fill(gfx.Rect{Left: l, Top: t, Right: l + stroke, Bottom: b}, ink)
			f.Fill(gfx.Rect{Left: a - stroke, Top: t, Right: a, Bottom: b}, ink)
		}
		right = r.Left
	}
	f.Text(gfx.Rect{Left: f.Px(16), Right: right - f.Px(8), Bottom: h}, gfx.FontPanelTitle, c.Text, w.options.Title, gfx.AlignLeft)
}
