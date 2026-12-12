package main

// slim_scroll_core_windows.go · 全系统共享的细圆角滚动条状态机、几何与绘制。

import (
	"math"

	"github.com/twgh/xcgui/wapi"
)

type SlimScrollBarCore struct {
	Vertical    bool
	Visible     bool
	Viewport    int64
	Content     int64
	Pos         int64
	MaxPos      int64
	Track       wapi.RECT
	Thumb       wapi.RECT
	Hover       bool
	Dragging    bool
	grabOffset  int64
	grabPointer int64
	grabPos     int64
	DPI         int32
}

func coreScale(v int32, dpi int32) int32 {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

func (b *SlimScrollBarCore) SetDPI(dpi int32) { b.DPI = dpi }

func (b *SlimScrollBarCore) scale(v int32) int32 { return coreScale(v, b.DPI) }

// SetMetrics 更新视口/内容/位置；内容不满屏时 Visible=false。
func (b *SlimScrollBarCore) SetMetrics(viewportLen, contentLen, pos int64) {
	if viewportLen < 0 {
		viewportLen = 0
	}
	if contentLen < 0 {
		contentLen = 0
	}
	b.Viewport, b.Content = viewportLen, contentLen
	b.MaxPos = max64(0, contentLen-viewportLen)
	b.Visible = contentLen > viewportLen
	b.Pos = max64(0, min64(b.MaxPos, pos))
	b.recalcThumb()
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func (b *SlimScrollBarCore) SetTrack(track wapi.RECT) {
	b.Track = track
	b.recalcThumb()
}

func (b *SlimScrollBarCore) recalcThumb() {
	b.Thumb = b.CalcThumbRect(b.Track)
}

// CalcThumbRect 是 Draw / HitTest / Drag 共用的滑块几何唯一真源。
func (b *SlimScrollBarCore) CalcThumbRect(track wapi.RECT) wapi.RECT {
	trackLen := int64(track.Bottom - track.Top)
	if !b.Vertical {
		trackLen = int64(track.Right - track.Left)
	}
	if !b.Visible || trackLen <= 0 || b.MaxPos <= 0 {
		return wapi.RECT{}
	}
	off, length := calcSlimThumb(b.Viewport, b.Content, b.Pos, trackLen, int64(b.scale(28)))
	thick := int64(b.scale(6))
	if b.Hover || b.Dragging {
		thick = int64(b.scale(8))
	}
	trackSize := int64(b.scale(10))
	thick = min64(thick, min64(trackSize, trackLen))
	pad := (trackSize - thick) / 2
	if b.Vertical {
		return wapi.RECT{Left: track.Right - int32(pad+thick), Top: track.Top + int32(off),
			Right: track.Right - int32(pad), Bottom: track.Top + int32(off+length)}
	}
	return wapi.RECT{Left: track.Left + int32(off), Top: track.Bottom - int32(pad+thick),
		Right: track.Left + int32(off+length), Bottom: track.Bottom - int32(pad)}
}

// calcSlimThumb 使用 int64/float64，避免十万行级别乘积溢出。
func calcSlimThumb(viewportLen, contentLen, pos, trackLen, minThumb int64) (int64, int64) {
	if viewportLen <= 0 || contentLen <= viewportLen || trackLen <= 0 {
		return 0, 0
	}
	thumb := int64(math.Round(float64(trackLen) * float64(viewportLen) / float64(contentLen)))
	thumb = min64(trackLen, max64(minThumb, thumb))
	rangePx := trackLen - thumb
	pos = max64(0, min64(pos, contentLen-viewportLen))
	if rangePx <= 0 {
		return 0, trackLen
	}
	off := int64(math.Round(float64(pos) / float64(contentLen-viewportLen) * float64(rangePx)))
	return off, thumb
}

// axisSpan returns the start and length in the same pixels used for drawing.
func (b *SlimScrollBarCore) axisSpan(rect wapi.RECT) (start, length int64) {
	if b.Vertical {
		return int64(rect.Top), int64(rect.Bottom - rect.Top)
	}
	return int64(rect.Left), int64(rect.Right - rect.Left)
}

func (b *SlimScrollBarCore) dragPointer(x, y int) (along int64, onRail bool) {
	// Allow small sideways movements while dragging a narrow rail.
	// Along its axis, fast moves can cross either end and reach the limit.
	slop := b.scale(8)
	if b.Vertical {
		return int64(y), int(b.Track.Left-slop) <= x && x < int(b.Track.Right+slop)
	}
	return int64(x), int(b.Track.Top-slop) <= y && y < int(b.Track.Bottom+slop)
}

func slimDragToPos(local, trackLen, thumbLen, maxPos int64) int64 {
	rangePx := trackLen - thumbLen
	if rangePx <= 0 || maxPos <= 0 {
		return 0
	}
	local = max64(0, min64(rangePx, local))
	return int64(math.Round(float64(local) / float64(rangePx) * float64(maxPos)))
}

func (b *SlimScrollBarCore) HitTest(x, y int) (onTrack, onThumb bool) {
	if !b.Visible || !inside(b.Track, int32(x), int32(y)) {
		return false, false
	}
	return true, inside(b.Thumb, int32(x), int32(y))
}

func (b *SlimScrollBarCore) OnMouseDown(x, y int) bool {
	onTrack, onThumb := b.HitTest(x, y)
	if !onTrack {
		return false
	}
	mousePos, _ := b.dragPointer(x, y)
	trackStart, trackLen := b.axisSpan(b.Track)
	thumbStart, thumbLen := b.axisSpan(b.Thumb)
	b.Hover = true
	if thumbLen <= 0 || thumbLen >= trackLen {
		b.recalcThumb()
		return true
	}

	b.grabOffset = mousePos - thumbStart
	if !onThumb {
		b.grabOffset = thumbLen / 2
		b.Pos = slimDragToPos(mousePos-trackStart-b.grabOffset, trackLen, thumbLen, b.MaxPos)
		// A track click near an end can be clamped. Capture the offset from
		// the thumb's actual position after it has moved.
		b.recalcThumb()
		thumbStart, _ = b.axisSpan(b.Thumb)
		b.grabOffset = mousePos - thumbStart
	}
	b.grabPointer, b.grabPos = mousePos, b.Pos
	b.Dragging = true
	b.recalcThumb()
	return true
}

func (b *SlimScrollBarCore) OnMouseMove(x, y int) (changed bool, pos int64) {
	if b.Dragging {
		mousePos, onRail := b.dragPointer(x, y)
		if !onRail {
			return false, b.Pos
		}
		trackStart, trackLen := b.axisSpan(b.Track)
		_, thumbLen := b.axisSpan(b.Thumb)
		if thumbLen <= 0 || thumbLen >= trackLen {
			return false, b.Pos
		}
		next := min64(b.grabPos, b.MaxPos)
		if mousePos != b.grabPointer {
			next = slimDragToPos(mousePos-trackStart-b.grabOffset, trackLen, thumbLen, b.MaxPos)
		}
		if next == b.Pos {
			return false, b.Pos
		}
		b.Pos = next
		b.recalcThumb()
		return true, next
	}
	onTrack, _ := b.HitTest(x, y)
	if b.Hover != onTrack {
		b.Hover = onTrack
		b.recalcThumb()
		return true, b.Pos
	}
	return false, b.Pos
}

func (b *SlimScrollBarCore) OnMouseUp() {
	b.Dragging = false
	b.Hover = false
	b.recalcThumb()
}

func (b *SlimScrollBarCore) OnMouseLeave() {
	if b.Dragging {
		return
	}
	if b.Hover {
		b.Hover = false
		b.recalcThumb()
	}
}

// Draw 在离屏 DC 上绘制轨道底色与胶囊滑块。
func (b *SlimScrollBarCore) Draw(p nativePainter, dc uintptr, bg uint32, dark bool) {
	p.fillRect(dc, b.Track, bg)
	if !b.Visible || b.Thumb.Right <= b.Thumb.Left || b.Thumb.Bottom <= b.Thumb.Top {
		return
	}
	base := uint32(themeScrollbarLight)
	alpha := 0.30
	if dark {
		base, alpha = themeScrollbarDark, 0.28
	}
	if b.Hover {
		alpha += 0.20
	}
	if b.Dragging {
		if dark {
			alpha = 0.68
		} else {
			alpha = 0.68
		}
	}
	thick := b.Thumb.Bottom - b.Thumb.Top
	if !b.Vertical {
		thick = b.Thumb.Right - b.Thumb.Left
	}
	aaFillRoundRect(dc, p, b.Thumb, max(1, thick/2), blendColor(bg, uint32(base), alpha))
}

// gridScrollbarHit 返回表格滚动条命中；corner 表示右下交汇块。
func (d *nativeWindow) gridScrollbarHit(s *session, x, y int32) (*SlimScrollBarCore, bool) {
	if s == nil || s.result == nil || s.view.gridVBar == nil || s.view.gridHBar == nil {
		return nil, false
	}
	v, h := s.view.gridVBar, s.view.gridHBar
	if v.Visible && inside(v.Track, x, y) {
		return v, false
	}
	if h.Visible && inside(h.Track, x, y) {
		return h, false
	}
	if v.Track.Right > v.Track.Left && h.Track.Bottom > h.Track.Top {
		corner := wapi.RECT{Left: v.Track.Left, Top: h.Track.Top, Right: v.Track.Right, Bottom: h.Track.Bottom}
		if inside(corner, x, y) {
			return nil, true
		}
	}
	return nil, false
}

// gridScrollbarArea 判断是否落在三条轨道几何内（无论内容是否可滚）。
func (d *nativeWindow) gridScrollbarArea(s *session, x, y int32) bool {
	if s == nil {
		return false
	}
	v, h := s.view.gridVBar, s.view.gridHBar
	if v != nil && v.Track.Right > v.Track.Left && inside(v.Track, x, y) {
		return true
	}
	if h != nil && h.Track.Bottom > h.Track.Top && inside(h.Track, x, y) {
		return true
	}
	if v == nil || h == nil {
		return false
	}
	corner := wapi.RECT{Left: v.Track.Left, Top: h.Track.Top, Right: v.Track.Right, Bottom: h.Track.Bottom}
	return inside(corner, x, y)
}

func (d *nativeWindow) gridScrollbarMouseDown(s *session, x, y int32) bool {
	bar, corner := d.gridScrollbarHit(s, x, y)
	if corner {
		return true
	}
	if bar == nil || !bar.OnMouseDown(int(x), int(y)) {
		return false
	}
	if !bar.Dragging {
		d.gridReleaseSuppress = true
		invalidateRegion(d.hwnd, &d.layout.results)
		return true
	}
	if d.hwnd != 0 {
		setCapture.Call(d.hwnd)
		if capture, _, _ := getCapture.Call(); capture != d.hwnd {
			bar.OnMouseUp()
			d.gridReleaseSuppress = true
			invalidateRegion(d.hwnd, &d.layout.results)
			return true
		}
	}

	d.gridDragBar = bar
	d.gridDragSessionID = s.id
	d.gridDragResult = s.result
	d.gridDragResultTab = s.view.resultTab
	if bar.Vertical {
		s.view.gridScrollY = int32(bar.Pos)
	} else {
		s.view.gridScrollX = int32(bar.Pos)
	}
	d.repaintGridDrag()
	return true
}

// clearGridDrag 结束拖拽；release=false 用于 WM_CAPTURECHANGED，避免递归释放。
func (d *nativeWindow) clearGridDrag(release bool) {
	if d.gridDragBar != nil {
		d.gridDragBar.OnMouseUp()
	}
	d.gridDragBar = nil
	d.gridDragSessionID = 0
	d.gridDragResult = nil
	d.gridDragResultTab = 0
	if release && d.hwnd != 0 {
		if capture, _, _ := getCapture.Call(); capture == d.hwnd {
			releaseCapture.Call()
		}
	}
}

func (d *nativeWindow) endGridDrag() {
	if d.gridDragBar == nil {
		return
	}
	d.gridReleaseSuppress = true
	d.clearGridDrag(true)
	invalidateRegion(d.hwnd, &d.layout.results)
}

func (d *nativeWindow) repaintGridDrag() {
	if d.hwnd == 0 {
		return
	}
	dirty := &d.layout.results
	// Let a pending repaint from another control go through the full frame.
	if pending, _, _ := getUpdateRect.Call(d.hwnd, 0, 0); pending == 0 && d.canPaintScrolledGrid() {
		d.gridPaintPending = true
		dirty = &d.gridPaint.body
	}
	invalidateRegion(d.hwnd, dirty)
	// WM_PAINT would otherwise wait for queued pointer input to drain.
	wapi.UpdateWindow(d.hwnd)
	d.gridPaintPending = false
}

func (d *nativeWindow) gridDragMatches(s *session) bool {
	return d.gridDragBar != nil && s != nil && s.id == d.gridDragSessionID &&
		s.result == d.gridDragResult && s.view.resultTab == d.gridDragResultTab
}

func (d *nativeWindow) gridScrollbarMouseMove(x, y int32) bool {
	if d.gridDragBar == nil {
		return false
	}
	s := d.app.currentSession()
	if !d.gridDragMatches(s) {
		// 拖拽发起标签已切换/关闭、结果视图或结果快照已替换：本次手势立即作废。
		d.endGridDrag()
		return true
	}
	changed, pos := d.gridDragBar.OnMouseMove(int(x), int(y))
	if changed {
		if d.gridDragBar.Vertical {
			s.view.gridScrollY = int32(pos)
		} else {
			s.view.gridScrollX = int32(pos)
		}
		d.repaintGridDrag()
	}
	return true
}

func (d *nativeWindow) gridScrollbarMouseUp(x, y int32) bool {
	if d.gridDragBar == nil {
		return false
	}
	// The last pointer position can arrive in the button-up message when
	// Windows coalesces mouse moves.
	if capture, _, _ := getCapture.Call(); capture == d.hwnd {
		d.gridScrollbarMouseMove(x, y)
	}
	d.clearGridDrag(true)
	d.gridReleaseSuppress = false
	d.gridScrollbarHover(x, y)
	invalidateRegion(d.hwnd, &d.layout.results)
	return true
}

func (d *nativeWindow) gridScrollbarHover(x, y int32) bool {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return false
	}
	changed, onBar := false, false
	for _, b := range []*SlimScrollBarCore{s.view.gridVBar, s.view.gridHBar} {
		if b == nil {
			continue
		}
		on, _ := b.HitTest(int(x), int(y))
		onBar = onBar || on
		if c, _ := b.OnMouseMove(int(x), int(y)); c {
			changed = true
		}
	}
	if changed {
		invalidateRegion(d.hwnd, &d.layout.results)
	}
	_, corner := d.gridScrollbarHit(s, x, y)
	return onBar || corner
}

// gridScrollbarLeaveHover 在指针移出结果区时立即复位滑块悬停（拖拽中由 OnMouseLeave 自行保持）。
func (d *nativeWindow) gridScrollbarLeaveHover() bool {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return false
	}
	changed := false
	for _, b := range []*SlimScrollBarCore{s.view.gridVBar, s.view.gridHBar} {
		if b == nil {
			continue
		}
		before := b.Hover
		b.OnMouseLeave()
		if b.Hover != before {
			changed = true
		}
	}
	if changed {
		invalidateRegion(d.hwnd, &d.layout.results)
	}
	return changed
}
