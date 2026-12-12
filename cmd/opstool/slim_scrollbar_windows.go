package main

// slim_scrollbar_windows.go · Scintilla 外部 6px 细圆角滚动条（Win7+，非分层子窗口）。

import (
	"math"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/editor"
)

type slimScrollBar struct {
	d        *nativeWindow
	pane     *editor.Pane
	hwnd     uintptr
	sci      uintptr
	vertical bool
	corner   bool
	pos      int
	maxPos   int
	pageSize int
	hover    bool
	dragging bool
	tracking bool
	grab     int32
}

type slimScrollPair struct {
	v, h, corner *slimScrollBar
}

var (
	slimClassOnce sync.Once
	slimClassOK   bool
	slimClassName = "OpsToolSlimScrollV1"
	slimOwners    sync.Map

	slimRegister   = user32.NewProc("RegisterClassExW")
	slimBeginPaint = user32.NewProc("BeginPaint")
	slimEndPaint   = user32.NewProc("EndPaint")
	slimSetCapture = user32.NewProc("SetCapture")
	slimReleaseCap = user32.NewProc("ReleaseCapture")
	slimSetPos     = user32.NewProc("SetWindowPos")
	slimDeferBegin = user32.NewProc("BeginDeferWindowPos")
	slimDeferAdd   = user32.NewProc("DeferWindowPos")
	slimDeferEnd   = user32.NewProc("EndDeferWindowPos")
)

func ensureSlimClass(instance uintptr) bool {
	slimClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(slimClassName)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0,
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(slimScrollProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := slimRegister.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			slimClassOK = true
		}
	})
	return slimClassOK
}

func (d *nativeWindow) editorBgColor() uint32 {
	if d != nil && d.app != nil && d.app.theme.dark {
		return themeDarkScrollbarSurface
	}
	return themeWhite
}

func (d *nativeWindow) ensureSlimScrollbars(pane *editor.Pane) *slimScrollPair {
	if d == nil || d.hwnd == 0 || pane == nil || !ensureSlimClass(d.instance) {
		return nil
	}
	if d.slimBySci == nil {
		d.slimBySci = map[uintptr]*slimScrollPair{}
	}
	if pair := d.slimBySci[pane.Hwnd()]; pair != nil {
		return pair
	}
	makeBar := func(vertical, corner bool) *slimScrollBar {
		b := &slimScrollBar{d: d, pane: pane, sci: pane.Hwnd(), vertical: vertical, corner: corner}
		b.hwnd = wapi.CreateWindowEx(0, slimClassName, "",
			0x40000000|0x04000000, 0, 0, 0, 0, d.hwnd, 0, d.instance, 0)
		if b.hwnd == 0 {
			return nil
		}
		slimOwners.Store(b.hwnd, b)
		return b
	}
	pair := &slimScrollPair{v: makeBar(true, false), h: makeBar(false, false), corner: makeBar(false, true)}
	if pair.v == nil || pair.h == nil || pair.corner == nil {
		for _, b := range []*slimScrollBar{pair.v, pair.h, pair.corner} {
			if b != nil && b.hwnd != 0 {
				slimOwners.Delete(b.hwnd)
				wapi.DestroyWindow(b.hwnd)
			}
		}
		return nil
	}
	pane.AttachScrollbars(pair.v.hwnd, pair.h.hwnd, pair.corner.hwnd)
	pane.SetScrollChanged(func() { d.syncScintillaScrollbars(pane.Hwnd()) })
	d.slimBySci[pane.Hwnd()] = pair
	return pair
}

// resizeEditorWithBars 同步 Scintilla 与三条轨道窗口。
func (d *nativeWindow) resizeEditorWithBars(pane *editor.Pane, inner wapi.RECT) {
	pair := d.slimBySci[pane.Hwnd()]
	if pair == nil {
		pane.Resize(inner.Left, inner.Top, inner.Right-inner.Left, inner.Bottom-inner.Top)
		return
	}
	track := d.px(10)
	w, h := inner.Right-inner.Left, inner.Bottom-inner.Top
	sciW, sciH := max(1, w-track), max(1, h-track)
	pane.Resize(inner.Left, inner.Top, sciW, sciH)
	vR := box(inner.Right-track, inner.Top, track, sciH)
	hR := box(inner.Left, inner.Bottom-track, sciW, track)
	cR := box(inner.Right-track, inner.Bottom-track, track, track)
	if hdwp, _, _ := slimDeferBegin.Call(3); hdwp != 0 {
		slimDeferAdd.Call(hdwp, pair.v.hwnd, 0, uintptr(vR.Left), uintptr(vR.Top), uintptr(vR.Right-vR.Left), uintptr(vR.Bottom-vR.Top), 0x0010|0x0004)
		slimDeferAdd.Call(hdwp, pair.h.hwnd, 0, uintptr(hR.Left), uintptr(hR.Top), uintptr(hR.Right-hR.Left), uintptr(hR.Bottom-hR.Top), 0x0010|0x0004)
		slimDeferAdd.Call(hdwp, pair.corner.hwnd, 0, uintptr(cR.Left), uintptr(cR.Top), uintptr(cR.Right-cR.Left), uintptr(cR.Bottom-cR.Top), 0x0010|0x0004)
		slimDeferEnd.Call(hdwp)
	} else {
		for _, item := range []struct {
			hwnd uintptr
			r    wapi.RECT
		}{{pair.v.hwnd, vR}, {pair.h.hwnd, hR}, {pair.corner.hwnd, cR}} {
			slimSetPos.Call(item.hwnd, 0, uintptr(item.r.Left), uintptr(item.r.Top),
				uintptr(item.r.Right-item.r.Left), uintptr(item.r.Bottom-item.r.Top), 0x0010|0x0004)
		}
	}
	d.syncScintillaScrollbars(pane.Hwnd())
}

// calcThumbGeometry 返回滑块在轨道内的起点与长度。
func calcThumbGeometry(pos, maxPos, pageSize, trackLen, minThumb int32) (int32, int32) {
	if trackLen <= 0 || maxPos <= 0 || pageSize <= 0 {
		return 0, 0
	}
	total := int64(maxPos) + int64(pageSize)
	thumb := int32(math.Round(float64(trackLen) * float64(pageSize) / float64(total)))
	thumb = max(minThumb, min(trackLen, thumb))
	rangePx := trackLen - thumb
	if rangePx <= 0 {
		return 0, trackLen
	}
	pos = max(0, min(maxPos, pos))
	offset := int32(math.Round(float64(pos) / float64(maxPos) * float64(rangePx)))
	return offset, thumb
}

// dragOffsetToPos 把鼠标位置反推为目标滚动位置。
func dragOffsetToPos(mousePos, grabOffset, trackLen, thumbLen, maxPos int32) int32 {
	rangePx := trackLen - thumbLen
	if rangePx <= 0 || maxPos <= 0 {
		return 0
	}
	local := max(0, min(rangePx, mousePos-grabOffset))
	return int32(math.Round(float64(local) / float64(rangePx) * float64(maxPos)))
}

func (b *slimScrollBar) thumbRect() wapi.RECT {
	var cr wapi.RECT
	wapi.GetClientRect(b.hwnd, &cr)
	w, h := cr.Right-cr.Left, cr.Bottom-cr.Top
	trackLen := h
	if !b.vertical {
		trackLen = w
	}
	off, length := calcThumbGeometry(int32(b.pos), int32(b.maxPos), int32(b.pageSize), trackLen, b.d.px(28))
	thick := b.d.px(6)
	if b.hover || b.dragging {
		thick = b.d.px(8)
	}
	trackSize := b.d.px(10)
	thick = min(trackLen, min(trackSize, thick))
	pad := (trackSize - thick) / 2
	if b.vertical {
		return box(w-pad-thick, off, thick, length)
	}
	return box(off, h-pad-thick, length, thick)
}

func (b *slimScrollBar) paint(dc uintptr, w, h int32) {
	if b == nil {
		return
	}
	bg := b.d.editorBgColor()
	b.d.painter.fillRect(dc, box(0, 0, w, h), bg)
	if b.corner || b.maxPos <= 0 {
		return
	}
	r := b.thumbRect()
	alpha := 0.30
	base := uint32(themeScrollbarLight)
	if b.d.app != nil && b.d.app.theme.dark {
		alpha, base = 0.28, themeScrollbarDark
	}
	if b.hover {
		alpha += 0.20
	}
	if b.dragging {
		alpha = 0.68
	}
	thick := r.Bottom - r.Top
	aaFillRoundRect(dc, b.d.painter, r, max(1, thick/2), blendColor(bg, base, alpha))
}

func (b *slimScrollBar) applyMouse(mousePos int32) {
	var cr wapi.RECT
	wapi.GetClientRect(b.hwnd, &cr)
	trackLen := cr.Bottom - cr.Top
	if !b.vertical {
		trackLen = cr.Right - cr.Left
	}
	_, thumbLen := calcThumbGeometry(int32(b.pos), int32(b.maxPos), int32(b.pageSize), trackLen, b.d.px(28))
	next := int(dragOffsetToPos(mousePos, b.grab, trackLen, thumbLen, int32(b.maxPos)))
	if next == b.pos {
		return
	}
	b.pos = next
	if b.vertical {
		b.pane.SetVerticalScroll(b.pos)
	} else {
		b.pane.SetHorizontalScroll(b.pos)
	}
	invalidatePopup(b.hwnd, nil)
}

func (b *slimScrollBar) mouseDown(lParam uintptr) {
	if b.corner || b.maxPos <= 0 {
		return
	}
	x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
	mousePos := y
	if !b.vertical {
		mousePos = x
	}
	r := b.thumbRect()
	insideThumb := x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
	if insideThumb {
		if b.vertical {
			b.grab = mousePos - r.Top
		} else {
			b.grab = mousePos - r.Left
		}
	} else {
		_, length := calcThumbGeometry(int32(b.pos), int32(b.maxPos), int32(b.pageSize), func() int32 {
			var cr wapi.RECT
			wapi.GetClientRect(b.hwnd, &cr)
			if b.vertical {
				return cr.Bottom - cr.Top
			}
			return cr.Right - cr.Left
		}(), b.d.px(28))
		b.grab = length / 2
	}
	b.dragging = true
	slimSetCapture.Call(b.hwnd)
	b.applyMouse(mousePos)
	invalidatePopup(b.hwnd, nil)
}

func slimScrollProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var b *slimScrollBar
	if v, ok := slimOwners.Load(hwnd); ok {
		b, _ = v.(*slimScrollBar)
	}
	switch msg {
	case 0x000F:
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := slimBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && b != nil {
			var cr wapi.RECT
			wapi.GetClientRect(hwnd, &cr)
			popupPaintBuffered(hwnd, dc, cr.Right, cr.Bottom, func(mem uintptr) { b.paint(mem, cr.Right, cr.Bottom) })
		}
		slimEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0014:
		return 1
	case 0x0200:
		if b != nil && !b.corner {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if !b.tracking {
				b.tracking = true
				trackPopupLeave(hwnd)
			}
			var cr wapi.RECT
			hover := wapi.GetClientRect(hwnd, &cr) && x >= 0 && y >= 0 && x < cr.Right && y < cr.Bottom
			if b.dragging {
				mousePos := x
				if b.vertical {
					mousePos = y
				}
				b.applyMouse(mousePos)
			} else if hover != b.hover {
				b.hover = hover
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x02A3:
		if b != nil {
			b.tracking = false
			if !b.dragging && b.hover {
				b.hover = false
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x0201:
		if b != nil {
			b.mouseDown(lParam)
		}
		return 0
	case 0x0202:
		if b != nil {
			b.dragging = false
			b.hover = false
			slimReleaseCap.Call()
			invalidatePopup(hwnd, nil)
		}
		return 0
	case 0x0215: // WM_CAPTURECHANGED
		if b != nil {
			b.dragging = false
			b.hover = false
			invalidatePopup(hwnd, nil)
		}
		return 0
	case 0x020A, 0x020E:
		if b != nil && b.sci != 0 {
			wapi.SendMessageW(b.sci, msg, wParam, lParam)
			b.d.syncScintillaScrollbars(b.sci)
		}
		return 0
	case 0x0002:
		releasePopupBuffer(hwnd)
		slimOwners.Delete(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (d *nativeWindow) syncScintillaScrollbars(sci uintptr) {
	if d.slimSyncing {
		return
	}
	pair := d.slimBySci[sci]
	if pair == nil || pair.v == nil || pair.h == nil {
		return
	}
	d.slimSyncing = true
	defer func() { d.slimSyncing = false }()
	vpos, vmax, vpage := pair.v.pane.ScrollVertical()
	hpos, hmax, hpage := pair.h.pane.ScrollHorizontal()
	changed := func(b *slimScrollBar, pos, maxPos, page int) bool {
		if b.pos == pos && b.maxPos == maxPos && b.pageSize == page {
			return false
		}
		b.pos, b.maxPos, b.pageSize = pos, maxPos, page
		invalidatePopup(b.hwnd, nil)
		return true
	}
	changed(pair.v, vpos, vmax, vpage)
	changed(pair.h, hpos, hmax, hpage)
}

// markSlimScrollbarsDirty 在原子上题切换的冻结窗口内标脏所有轨道。
func (d *nativeWindow) markSlimScrollbarsDirty() {
	for _, pair := range d.slimBySci {
		if pair.v != nil {
			invalidatePopup(pair.v.hwnd, nil)
		}
		if pair.h != nil {
			invalidatePopup(pair.h.hwnd, nil)
		}
		if pair.corner != nil {
			invalidatePopup(pair.corner.hwnd, nil)
		}
	}
}

type slimNotifyHeader struct {
	HwndFrom uintptr
	IDFrom   uintptr
	Code     uint32
}

// handleScintillaScrollNotification 在 Scintilla 更新 UI/修改/缩放后同步滑块。
func (d *nativeWindow) handleScintillaScrollNotification(address unsafe.Pointer) {
	if d == nil || address == nil {
		return
	}
	head := (*slimNotifyHeader)(address)
	switch head.Code {
	case 2007, 2008, 2017: // SCN_UPDATEUI / SCN_MODIFIED / SCN_ZOOM
		d.syncScintillaScrollbars(head.HwndFrom)
	}
}
