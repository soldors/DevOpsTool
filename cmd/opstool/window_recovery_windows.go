package main

import (
	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

var procIsIconic = user32.NewProc("IsIconic")

// isWindowMinimized 统一封装 IsIconic，供模态恢复、无障碍与单实例唤醒共用。
func isWindowMinimized(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	return iconic != 0
}

// ensureMainWindowVisibleForModal 在打开任何模态/确认/设置窗前恢复最小化或
// 被隐藏的主窗，避免从 (-32000,-32000) 读取客户区后把弹窗建到屏外。
func (d *nativeWindow) ensureMainWindowVisibleForModal() bool {
	if d == nil || d.hwnd == 0 {
		return false
	}
	if !isWindowMinimized(d.hwnd) && wapi.IsWindowVisible(d.hwnd) {
		return false
	}
	wapi.ShowWindow(d.hwnd, xcc.SW_RESTORE)
	forceForegroundWindow(d.hwnd)
	return true
}

// clampRectToMonitorWork 把弹窗左上角限制在 hwnd 当前显示器的工作区内。
// 目标矩形整体或中心已越出工作区（例如 -32000 最小化坐标、删除显示器后的
// 旧坐标）时先在工作区居中，再按公式裁剪。超大尺寸贴住工作区左上角，
// 所有计算使用 int64 避免整数溢出。
func clampRectToMonitorWork(hwnd uintptr, x, y, w, h int32) (int32, int32) {
	work := monitorInfo(hwnd).RcWork
	if work.Right <= work.Left || work.Bottom <= work.Top {
		work = wapi.RECT{Left: 0, Top: 0,
			Right:  wapi.GetSystemMetrics(wapi.SM_CXSCREEN),
			Bottom: wapi.GetSystemMetrics(wapi.SM_CYSCREEN)}
	}
	workW := int64(work.Right) - int64(work.Left)
	workH := int64(work.Bottom) - int64(work.Top)
	if workW <= 0 || workH <= 0 {
		return x, y
	}
	ww, hh := int64(w), int64(h)
	if ww < 0 {
		ww = 0
	}
	if hh < 0 {
		hh = 0
	}
	xx, yy := int64(x), int64(y)
	centerX, centerY := xx+ww/2, yy+hh/2
	inside := xx >= int64(work.Left) && yy >= int64(work.Top) &&
		xx+ww <= int64(work.Right) && yy+hh <= int64(work.Bottom)
	centerInside := centerX >= int64(work.Left) && centerX <= int64(work.Right) &&
		centerY >= int64(work.Top) && centerY <= int64(work.Bottom)
	if !inside || !centerInside {
		xx = int64(work.Left) + (workW-ww)/2
		yy = int64(work.Top) + (workH-hh)/2
	}
	maxX := int64(work.Right) - ww
	if maxX < int64(work.Left) {
		maxX = int64(work.Left)
	}
	maxY := int64(work.Bottom) - hh
	if maxY < int64(work.Top) {
		maxY = int64(work.Top)
	}
	if xx < int64(work.Left) {
		xx = int64(work.Left)
	}
	if xx > maxX {
		xx = maxX
	}
	if yy < int64(work.Top) {
		yy = int64(work.Top)
	}
	if yy > maxY {
		yy = maxY
	}
	return int32(xx), int32(yy)
}

// activeModalHWND 返回当前真正存在 HWND 的最高优先级模态层。
func (d *nativeWindow) activeModalHWND() uintptr {
	if d == nil {
		return 0
	}
	// WinUI owns its HWND. Do not let the disabled-owner recovery path
	// re-enable the workbench on Alt+Tab, restore or a second launch.
	if d.modal.winuiWin != nil && d.hwnd != 0 {
		if h, _, _ := getWindow.Call(d.hwnd, 6); h != 0 && h != d.hwnd && wapi.IsWindow(h) {
			return h
		} // GW_ENABLEDPOPUP
	}
	candidates := []struct {
		open bool
		hwnd uintptr
	}{
		{d.confirm.open, d.confirm.hwnd},
		{d.netCfg.open, d.netCfg.hwnd},
		{d.snippetConfirm.open, d.snippetConfirm.hwnd},
		{d.snippetDlg.open, d.snippetDlg.hwnd},
		{d.snippetMgr.open, d.snippetMgr.hwnd},
		{d.settingsDlg.open, d.settingsDlg.hwnd},
		{d.modal.open, d.modal.hwnd},
		{d.popup != 0, d.popup},
	}
	for _, c := range candidates {
		if c.open && c.hwnd != 0 && wapi.IsWindow(c.hwnd) {
			return c.hwnd
		}
	}
	return 0
}

func (d *nativeWindow) activeModalBackdrop() uintptr {
	if d == nil {
		return 0
	}
	if d.confirm.open && d.confirm.hwnd != 0 && wapi.IsWindow(d.confirm.hwnd) {
		return d.confirm.backdrop
	}
	if d.netCfg.open && d.netCfg.hwnd != 0 && wapi.IsWindow(d.netCfg.hwnd) {
		return d.netCfg.backdrop
	}
	if d.snippetDlg.open && d.snippetDlg.hwnd != 0 && wapi.IsWindow(d.snippetDlg.hwnd) {
		return d.snippetDlg.backdrop
	}
	if d.modal.open && d.modal.hwnd != 0 && wapi.IsWindow(d.modal.hwnd) {
		return d.modal.backdrop
	}
	return 0
}

// bringActiveModalToFront 是 WM_ACTIVATEAPP / SC_RESTORE / 二次关闭共用的自愈入口：
// 恢复主窗 -> 将活跃模态及遮罩拉回当前工作区 -> 激活模态。若所有模态状态都已
// 关闭但主窗仍是 WS_DISABLED，则解除这个异常锁死状态。
func (d *nativeWindow) bringActiveModalToFront() bool {
	if d == nil || d.hwnd == 0 {
		return false
	}
	if isWindowMinimized(d.hwnd) || !wapi.IsWindowVisible(d.hwnd) {
		wapi.ShowWindow(d.hwnd, xcc.SW_RESTORE)
		forceForegroundWindow(d.hwnd)
	}
	h := d.activeModalHWND()
	if h == 0 || !wapi.IsWindow(h) {
		if !isWindowEnabledTest(d.hwnd) {
			procEnableWindow.Call(d.hwnd, 1)
			return true
		}
		return false
	}

	// 与弹窗关联的遮罩必须重新贴合拥有者客户区，否则主窗恢复后只剩卡片可见。
	owner := d.hwnd
	if d.snippetDlg.open && d.snippetDlg.hwnd == h && d.snippetDlg.owner != 0 && wapi.IsWindow(d.snippetDlg.owner) {
		owner = d.snippetDlg.owner
	}
	var client wapi.RECT
	var origin wapi.POINT
	hasClient := wapi.GetClientRect(owner, &client) && wapi.ClientToScreen(owner, &origin) &&
		client.Right > 0 && client.Bottom > 0
	if hasClient {
		if backdrop := d.activeModalBackdrop(); backdrop != 0 && wapi.IsWindow(backdrop) {
			wapi.SetWindowPos(backdrop, 0, origin.X, origin.Y, client.Right, client.Bottom, 0x0014)
		}
		if d.settingsDlg.open && d.settingsDlg.hwnd == h {
			wapi.SetWindowPos(h, 0, origin.X, origin.Y, client.Right, client.Bottom, 0x0014)
			d.settingsDlg.originX, d.settingsDlg.originY = origin.X, origin.Y
			d.settingsDlg.width, d.settingsDlg.height = client.Right, client.Bottom
			d.settingsModalRender()
		}
	}
	if !(d.settingsDlg.open && d.settingsDlg.hwnd == h) {
		var r wapi.RECT
		if wapi.GetWindowRect(h, &r) {
			w, hgt := r.Right-r.Left, r.Bottom-r.Top
			if w > 0 && hgt > 0 {
				x, y := clampRectToMonitorWork(d.hwnd, r.Left, r.Top, w, hgt)
				if x != r.Left || y != r.Top {
					wapi.SetWindowPos(h, 0, x, y, w, hgt, 0x0014)
				}
			}
		}
	}
	showWindowNative.Call(h, 5)
	forceForegroundWindow(h)
	wapi.SetFocus(h)
	return true
}

// activateFromExternalLaunch 处理单实例二次启动发来的唤醒信号。
func (d *nativeWindow) activateFromExternalLaunch() {
	if d == nil || d.hwnd == 0 {
		return
	}
	if isWindowMinimized(d.hwnd) || !wapi.IsWindowVisible(d.hwnd) {
		wapi.ShowWindow(d.hwnd, xcc.SW_RESTORE)
	}
	if d.activeModalHWND() != 0 {
		d.bringActiveModalToFront()
		return
	}
	if !isWindowEnabledTest(d.hwnd) {
		procEnableWindow.Call(d.hwnd, 1)
	}
	forceForegroundWindow(d.hwnd)
}

// recoverAfterDisplayChange 在远程桌面/多屏切换后把脱离可见区域的窗口拉回。
func (d *nativeWindow) recoverAfterDisplayChange() {
	if d == nil || d.hwnd == 0 {
		return
	}
	if d.activeModalHWND() != 0 {
		d.bringActiveModalToFront()
		return
	}
	if isWindowMinimized(d.hwnd) {
		return
	}
	// A normal visible/maximized window may legitimately extend into the
	// non-work monitor area; only recover a main window that is entirely off
	// every display (e.g. after a monitor was removed or Win+Shift arrow).
	if wapi.MonitorFromWindow(d.hwnd, 0) != 0 {
		return
	}
	var r wapi.RECT
	if !wapi.GetWindowRect(d.hwnd, &r) {
		return
	}
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w <= 0 || h <= 0 {
		return
	}
	x, y := clampRectToMonitorWork(d.hwnd, r.Left, r.Top, w, h)
	if x != r.Left || y != r.Top {
		wapi.SetWindowPos(d.hwnd, 0, x, y, w, h, 0x0014)
	}
}
