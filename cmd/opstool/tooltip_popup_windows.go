package main

// tooltip_popup_windows.go · 全站 Tooltip 脏区外扩记录、非激活浮窗承接与纯图标按钮提示。
//
// 两个核心问题：
//  1. 主窗局部脏区（hover 图标矩形）重绘会把图标外的 Tooltip 裁掉并留残影；
//     recordTooltipRect 把「提示框 + 12px 阴影外扩」记入 frameTipRect，paintWindow
//     在 EndPaint 之后对未被本帧完整覆盖的新旧提示区域补刷，下一帧立即收敛。
//  2. 主窗带 WS_CLIPCHILDREN，画在主窗 DC 上的提示框会被 Scintilla / 原生 EDIT 子窗遮挡；
//     有真实主窗且提示框覆盖子窗（或 SQL 工具栏直接指定）时，改由 WS_EX_NOACTIVATE |
//     WS_EX_TOOLWINDOW 的 owned WS_POPUP 小浮窗呈现（HTTRANSPARENT，绝不抢焦点或点击）。

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

const tooltipPopupClassName = "OpsToolTooltipPopupV1"

var (
	tooltipPopupClassOnce sync.Once
	tooltipPopupClassOK   bool
	tooltipPopupOwners    sync.Map // hwnd -> *nativeWindow
	findTooltipEditWindow = user32.NewProc("FindWindowExW")
)

func ensureTooltipPopupClass(instance uintptr) bool {
	tooltipPopupClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(tooltipPopupClassName)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0, // 显式不启用 CS_DROPSHADOW
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(tooltipPopupProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			tooltipPopupClassOK = true
		}
	})
	return tooltipPopupClassOK
}

// recordTooltipRect 将提示框连同 paintFloatingShadow 的 px(12) 阴影外扩并入本帧提示脏区。
func (d *nativeWindow) recordTooltipRect(r wapi.RECT) {
	if d == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	pad := d.px(12)
	ex := wapi.RECT{Left: r.Left - pad, Top: r.Top - pad, Right: r.Right + pad, Bottom: r.Bottom + pad}
	cur := d.frameTipRect
	if cur.Right <= cur.Left || cur.Bottom <= cur.Top {
		d.frameTipRect = ex
		return
	}
	d.frameTipRect = wapi.RECT{
		Left:   min(cur.Left, ex.Left),
		Top:    min(cur.Top, ex.Top),
		Right:  max(cur.Right, ex.Right),
		Bottom: max(cur.Bottom, ex.Bottom),
	}
}

// presentTooltipDamage 在 EndPaint 返回之后调用：把未包含在本帧 paintRect 内的
// 旧提示区（清残影）与新提示区（补绘提示）分别补刷；两者相等时零动作，绝不循环。
func (d *nativeWindow) presentTooltipDamage(hwnd uintptr, client, paintRect wapi.RECT) {
	if d == nil {
		return
	}
	prev, next := d.paintedTipRect, d.frameTipRect
	if prev != next {
		for _, r := range []wapi.RECT{prev, next} {
			if r.Right <= r.Left || r.Bottom <= r.Top {
				continue
			}
			if r.Left >= paintRect.Left && r.Top >= paintRect.Top && r.Right <= paintRect.Right && r.Bottom <= paintRect.Bottom {
				continue // 本帧 paint.paint 已完整覆盖
			}
			clipped := intersectRect(r, client)
			if clipped.Right > clipped.Left && clipped.Bottom > clipped.Top {
				invalidateRegion(hwnd, &clipped)
			}
		}
		d.paintedTipRect = next
	}
}

// paintTooltipCard 在主窗 DC（离屏 DIB）上绘制统一提示卡片（保留阴影与圆角样式）。
func (d *nativeWindow) paintTooltipCard(dc uintptr, r wapi.RECT, label string, pal wsPalette) {
	p, px := d.painter, d.px
	d.paintFloatingShadow(dc, r, px(RadiusControl))
	aaFillRoundRect(dc, p, r, px(6), pal.Surface2)
	aaStrokeRoundRect(dc, p, r, px(6), pal.BorderStrong, 1)
	p.textCenter(dc, r, p.status, pal.Text, label)
}

// globalIconTooltipKinds 是纯图标按钮动作白名单：这些按钮除悬停底色外无文字说明，
// 统一使用已登记的准确 h.label 作为提示文案。
var globalIconTooltipKinds = map[string]bool{
	"theme": true, "settings": true, "toggle-sidebar": true,
	"explorer-refresh": true, "sql-new-connection": true, "sql-obj-search-submit": true,
	"sql-obj-search-clear": true, "result-pane-toggle": true,
	"api-env-edit": true, "api-sidebar-refresh": true, "api-new-menu": true,
	"api-request-tab-close": true, "api-tabs-scroll-left": true, "api-tabs-scroll-right": true,
	"api-tabs-all": true, "api-resp-overflow": true, "api-resp-find-case": true,
	"api-resp-find-prev": true, "api-resp-find-next": true, "api-resp-find-close": true,
	"ssh-host-refresh": true, "ssh-host-new": true, "ssh-snippet-new": true,
	"ssh-host-more": true, "ssh-host-filter-clear": true, "ssh-sess-close": true,
	"ssh-tab-prev": true, "ssh-tab-next": true, "ssh-tab-all": true,
	"tracer-refresh": true, "tracer-new-target": true, "tracer-oci": true,
	"tracer-api-clear": true, "tracer-target-menu": true, "tracer-tab-close": true,
	"audit-refresh": true, "asset-more": true, "asset-detail-close": true,
	"taskcenter-detail-close": true,
}

// paintGlobalIconTooltip 为白名单内的纯图标按钮绘制可见悬停提示。
// 已在其他工具提示函数绘制过（tooltipFrameShown）或存在 SQL 预览浮层时跳过，避免双层叠画。
func (d *nativeWindow) paintGlobalIconTooltip(dc uintptr, client wapi.RECT) {
	if d == nil || d.modal.open || d.toolPopup.open || d.explorerMenu.open || d.explorerTip.visible || d.tooltipFrameShown {
		return
	}
	hover := d.paintHover
	if hover == nil || !hover.active {
		return
	}
	h, ok := d.hits.at(hover.x, hover.y)
	if !ok || h.label == "" || !globalIconTooltipKinds[h.action.kind] {
		return
	}
	p, px := d.painter, d.px
	pal := d.ws()
	w := textWidth(dc, p.status, h.label) + px(16)
	height := px(22)
	cw := client.Right - client.Left
	if w > max(0, cw-px(8)) {
		w = max(px(24), cw-px(8))
	}
	x := (h.rect.Left+h.rect.Right)/2 - w/2
	x = min(max(x, client.Left+px(4)), max(client.Left+px(4), client.Right-px(4)-w))
	y := h.rect.Bottom + px(4)
	if y+height > client.Bottom-px(4) {
		y = h.rect.Top - px(4) - height
	}
	tip := box(x, max(client.Top+px(2), y), w, height)
	if d.hwnd != 0 && d.tooltipOverlapsChildWindow(tip) {
		// 下方有原生 Scintilla / EDIT 子窗：改走非激活浮窗，避免被 WS_CLIPCHILDREN 裁掉。
		d.syncTooltipPopup(tip, h.label)
		return
	}
	d.paintTooltipCard(dc, tip, h.label, pal)
	d.recordTooltipRect(tip)
	d.tooltipFrameShown = true
}

// tooltipOverlapsChildWindow 检查提示框客户区矩形是否与可见原生 Scintilla 或子 EDIT
// 控件相交（这些子窗受主窗 WS_CLIPCHILDREN 保护，会直接遮住主窗 DC 上的提示框）。
func (d *nativeWindow) tooltipOverlapsChildWindow(r wapi.RECT) bool {
	if d.hwnd == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return false
	}
	overlaps := func(h uintptr) bool {
		if h == 0 || !wapi.IsWindow(h) || !wapi.IsWindowVisible(h) {
			return false
		}
		var wr wapi.RECT
		if !wapi.GetWindowRect(h, &wr) {
			return false
		}
		tl := wapi.POINT{X: wr.Left, Y: wr.Top}
		br := wapi.POINT{X: wr.Right, Y: wr.Bottom}
		procScreenToClient.Call(d.hwnd, uintptr(unsafe.Pointer(&tl)))
		procScreenToClient.Call(d.hwnd, uintptr(unsafe.Pointer(&br)))
		cr := box(tl.X, tl.Y, br.X-tl.X, br.Y-tl.Y)
		return rectIntersectionArea(cr, r) > 0
	}
	for _, pane := range d.panes {
		if pane != nil && overlaps(pane.Hwnd()) {
			return true
		}
	}
	if overlaps(d.findBarHwnd) || overlaps(d.app.ssh.sftpPathHwnd) {
		return true
	}
	// 遍历主窗下全部子 EDIT（侧栏过滤框、SQL 搜索框等），跳过隐藏句柄。
	editClass := mustUTF16("EDIT")
	var prev uintptr
	for {
		h, _, _ := findTooltipEditWindow.Call(d.hwnd, prev, uintptr(unsafe.Pointer(editClass)), 0)
		if h == 0 {
			break
		}
		if overlaps(h) {
			return true
		}
		prev = h
	}
	return false
}

// syncTooltipPopup 在主窗客户区坐标 tipRect 对应位置显示非激活提示浮窗（不抢焦点）。
func (d *nativeWindow) syncTooltipPopup(tipRect wapi.RECT, label string) {
	if d == nil || d.hwnd == 0 || label == "" || tipRect.Right <= tipRect.Left || tipRect.Bottom <= tipRect.Top ||
		d.modal.open || d.toolPopup.open || d.explorerMenu.open || d.closed {
		d.hideTooltipPopup()
		return
	}
	w, h := tipRect.Right-tipRect.Left, tipRect.Bottom-tipRect.Top
	pt := wapi.POINT{X: tipRect.Left, Y: tipRect.Top}
	wapi.ClientToScreen(d.hwnd, &pt)
	x, y := pt.X, pt.Y
	work := d.workAreaAtPoint(x, y)
	px := d.px
	if x+w > work.Right-px(4) {
		x = work.Right - px(4) - w
	}
	if x < work.Left+px(4) {
		x = work.Left + px(4)
	}
	if y+h > work.Bottom-px(4) {
		y = work.Bottom - px(4) - h
	}
	if y < work.Top+px(4) {
		y = work.Top + px(4)
	}

	if d.tipPopupHwnd != 0 && !wapi.IsWindow(d.tipPopupHwnd) {
		tooltipPopupOwners.Delete(d.tipPopupHwnd)
		releasePopupBuffer(d.tipPopupHwnd)
		d.tipPopupHwnd = 0
	}
	created := false
	if d.tipPopupHwnd == 0 {
		if d.instance == 0 {
			d.instance = wapi.GetModuleHandleW("")
		}
		if !ensureTooltipPopupClass(d.instance) {
			return
		}
		// WS_POPUP | 扩展样式 WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE
		hwnd := wapi.CreateWindowEx(0x00000080|0x08000000, tooltipPopupClassName, "", 0x80000000,
			x, y, w, h, d.hwnd, 0, d.instance, 0)
		if hwnd == 0 {
			return
		}
		d.tipPopupHwnd = hwnd
		tooltipPopupOwners.Store(hwnd, d)
		applyPopupRegion(hwnd, w, h, px(6))
		created = true
	}

	hwnd := d.tipPopupHwnd
	nextScreen := box(x, y, w, h)
	visible := wapi.IsWindowVisible(hwnd)
	changed := created || d.tipPopupRect != nextScreen || d.tipPopupLabel != label || !visible
	d.tipPopupRect = nextScreen
	d.tipPopupLabel = label
	d.tipPopupWanted = true
	d.tooltipFrameShown = true

	if !changed {
		return
	}
	preRendered := popupRenderOffscreen(hwnd, w, h, func(mem uintptr) { d.paintTooltipPopupCard(mem, w, h, label) })
	popupShowFirstFrame(hwnd, x, y, w, h, preRendered, false)
}

// paintTooltipPopupCard 在非激活浮窗客户区绘制提示卡片（与主窗卡片同一色板样式）。
func (d *nativeWindow) paintTooltipPopupCard(dc uintptr, w, h int32, label string) {
	p, pal := d.painter, d.ws()
	r := box(0, 0, w, h)
	p.fillRect(dc, r, pal.Surface2)
	aaFillRoundRect(dc, p, r, d.px(6), pal.Surface2)
	aaStrokeRoundRect(dc, p, r, d.px(6), pal.BorderStrong, 1)
	p.textCenter(dc, r, p.status, pal.Text, label)
}

// hideTooltipPopup 隐藏浮窗但保留句柄与离屏缓冲供下次复用（反复悬停零 GDI 增长）。
func (d *nativeWindow) hideTooltipPopup() {
	if d == nil {
		return
	}
	if d.tipPopupHwnd != 0 {
		showWindowNative.Call(d.tipPopupHwnd, 0) // SW_HIDE
	}
	d.tipPopupWanted = false
	d.tipPopupLabel = ""
}

// destroyTooltipPopup 销毁浮窗并释放离屏缓冲（窗口销毁时调用）。
func (d *nativeWindow) destroyTooltipPopup() {
	if d == nil {
		return
	}
	hwnd := d.tipPopupHwnd
	d.tipPopupHwnd = 0
	d.tipPopupWanted = false
	d.tipPopupLabel = ""
	d.tipPopupRect = wapi.RECT{}
	if hwnd != 0 {
		tooltipPopupOwners.Delete(hwnd)
		procDestroyWindow.Call(hwnd)
		releasePopupBuffer(hwnd)
	}
}

func tooltipPopupProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := tooltipPopupOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case wmNCHitTest: // 0x0084
		return ^uintptr(0) // HTTRANSPARENT = -1，鼠标穿透不拦截点击
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		var ps paintStruct
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			var rc wapi.RECT
			wapi.GetClientRect(hwnd, &rc)
			if rc.Right > 0 && rc.Bottom > 0 {
				label := d.tipPopupLabel
				popupPaintBuffered(hwnd, dc, rc.Right, rc.Bottom, func(mem uintptr) {
					if label != "" {
						d.paintTooltipPopupCard(mem, rc.Right, rc.Bottom, label)
					}
				})
			}
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		tooltipPopupOwners.Delete(hwnd)
		if d != nil && d.tipPopupHwnd == hwnd {
			d.tipPopupHwnd = 0
		}
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
