package main

// confirm_popup_windows.go · 自绘 GDI+ 轻量防误关确认弹窗（不抢焦点）。

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
)

const (
	confirmDefaultCancel uint8 = 8
	confirmReadOnly      uint8 = 9
)

// confirmActivatable reports whether the confirm card participates in keyboard
// activation and focus. Exit/close confirmations (1,2,6) must be activatable
// so they can never become an off-screen, no-activate ghost together with a
// disabled main window.
func confirmActivatable(kind uint8) bool {
	switch kind {
	case 1, 2, 6, confirmDefaultCancel, confirmReadOnly:
		return true
	}
	return false
}

type confirmPopup struct {
	openedAt        time.Time
	keyboardOK      bool
	ownerWasEnabled bool
	restoreHwnd     uintptr // 关闭后优先还原焦点的子窗（如远端编辑器）
	hwnd            uintptr
	backdrop        uintptr
	open            bool
	kind            uint8 // 1=关闭标签 2=退出程序
	title           string
	message         string
	sessionID       int
	assetID         string
	path            string
	okLabel         string
	w, h            int32
	hover           int // 0=取消 1=确认
	okRect          wapi.RECT
	noRect          wapi.RECT
	closeRect       wapi.RECT
	// 可选第三按钮（如「不保存」）：非空时渲染在「取消」左侧。
	thirdLabel string
	thirdRect  wapi.RECT
	onThird    func()
	notice     *confirmNotice
	// onOK is the action taken after a generic confirmation is accepted.
	onOK func()
}

var (
	confirmOnce    sync.Once
	confirmClassOK bool
	confirmClass   = "OpsToolConfirmV13"
	confirmOwners  sync.Map
)

func ensureConfirmClass(instance uintptr) bool {
	confirmOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(confirmClass)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0x0008,
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(confirmProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			confirmClassOK = true
		}
	})
	return confirmClassOK
}

// beginDirtyClose 打开“关闭未保存标签”确认。
// dirtyCloseHook 是"未保存修改 → 关闭确认"的唯一入口；测试可替换以观察调用。
// 用变量声明（而非初始化表达式）避免与 beginDirtyClose 形成初始化环。
var dirtyCloseHook func(d *nativeWindow, s *session)

func (d *nativeWindow) beginDirtyClose(s *session) {
	if s == nil {
		return
	}
	d.showConfirm(1, "未保存的修改", fmt.Sprintf("「%s」有未保存的修改，关闭后本次修改将丢失。", s.name), "关闭", s.id)
}

// beginDirtyExit 打开“退出程序”聚合确认（列出最多 4 个脏标签）。
func (d *nativeWindow) beginDirtyExit() {
	var names []string
	total := 0
	hasGridDraft := false
	for _, s := range d.app.sessions {
		draft := s.gridEdit != nil && len(s.gridEdit.changes) > 0
		hasGridDraft = hasGridDraft || draft
		if !draft && !d.sessionDirty(s) {
			continue
		}
		total++
		if len(names) < 4 {
			names = append(names, s.name)
		}
	}
	intro := "以下查询脚本有未保存的修改：\n"
	if hasGridDraft {
		intro = "以下标签有未保存的脚本或未提交的数据修改：\n"
	}
	msg := intro + strings.Join(names, "、")
	if total > len(names) {
		msg += fmt.Sprintf(" 等 %d 个", total)
	}
	msg += "\n退出后这些修改将丢失。"
	d.showConfirm(2, "退出 OpsTool", msg, "退出", 0)
}

// showConfirm 居中打开确认弹窗。
func (d *nativeWindow) showConfirm(kind uint8, title, message, okLabel string, sessionID int) {
	if d == nil || d.hwnd == 0 || !ensureConfirmClass(d.instance) {
		return
	}
	d.closeConfirm()
	d.clearToast()
	d.ensureMainWindowVisibleForModal()
	width := d.px(380)
	dc, _, _ := getDCW.Call(d.hwnd)
	if dc == 0 {
		return
	}
	lines := d.wrapConfirmText(dc, message, width-d.px(40))
	releaseDCW.Call(d.hwnd, dc)
	height := d.px(confirmBodyTop) + int32(len(lines))*d.px(confirmLineHeight) + d.px(confirmFooterHeight)
	var main wapi.RECT
	wapi.GetWindowRect(d.hwnd, &main)
	x := main.Left + (main.Right-main.Left-width)/2
	y := main.Top + (main.Bottom-main.Top-height)/2
	x, y = clampRectToMonitorWork(d.hwnd, x, y, width, height)
	ensureModalClass(d.instance)
	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	var backdrop uintptr
	if client.Right > 0 && client.Bottom > 0 {
		backdrop = wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "",
			0x80000000, origin.X, origin.Y, client.Right, client.Bottom, d.hwnd, 0, d.instance, 0)
	}
	if backdrop != 0 {
		modalOwners.Store(backdrop, d)
		cardLocal := box(x-origin.X, y-origin.Y, width, height)
		if buf := popupBackBuffer(backdrop, client.Right, client.Bottom); buf != nil {
			pixels := popupPixels(buf)
			DrawSoftShadow(pixels, client.Right, client.Bottom, cardLocal, d.px(RadiusModal), d.dpi, d.app.theme.dark)
			fill := 0xFF000000 | (d.ws().Surface & 0x00FFFFFF)
			for yy := max(0, cardLocal.Top); yy < min(client.Bottom, cardLocal.Bottom); yy++ {
				for xx := max(0, cardLocal.Left); xx < min(client.Right, cardLocal.Right); xx++ {
					if insideRoundRect(cardLocal, xx, yy, d.px(10)) {
						pixels[yy*client.Right+xx] = fill
					}
				}
			}
			dst := wapi.POINT{X: origin.X, Y: origin.Y}
			size := settingsSize{CX: client.Right, CY: client.Bottom}
			src := wapi.POINT{}
			blend := settingsBlend{SourceConstantAlpha: 255, AlphaFormat: 1}
			settingsUpdateULW.Call(backdrop, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)),
				buf.mem, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 0x00000002)
			// 分层窗口持有已提交画面，普通弹窗无需保留源位图。
			releasePopupBuffer(backdrop)
		}
		showWindowNative.Call(backdrop, 4)
	}
	exStyle := xcc.WS_EX_(0x08000000 | 0x00000080)
	activate := confirmActivatable(kind)
	if activate {
		exStyle = 0x00000080
		d.hideSidebarFilterEdits()
	}
	hwnd := wapi.CreateWindowEx(exStyle, confirmClass, "",
		0x80000000|0x04000000, x, y, width, height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			destroyWindowW.Call(backdrop)
			releasePopupBuffer(backdrop)
		}
		return
	}
	d.confirm = confirmPopup{hwnd: hwnd, backdrop: backdrop, open: true, kind: kind, title: title, message: message,
		sessionID: sessionID, okLabel: okLabel, hover: -1, w: width, h: height, openedAt: time.Now(),
		ownerWasEnabled: wapi.GetWindowLongPtrW(d.hwnd, windowStyle)&int(xcc.WS_DISABLED) == 0}
	confirmOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, width, height, d.px(10))
	preRendered := popupRenderOffscreen(hwnd, width, height, func(mem uintptr) { d.paintConfirm(mem) })
	popupShowFirstFrame(hwnd, x, y, width, height, preRendered, activate)
	enableWindow.Call(d.hwnd, 0)
	if activate {
		wapi.SetFocus(hwnd)
	}
}

func (d *nativeWindow) closeConfirm() {
	if d.confirm.hwnd != 0 {
		hwnd, backdrop := d.confirm.hwnd, d.confirm.backdrop
		restoreFocus := confirmActivatable(d.confirm.kind)
		ownerWasEnabled := d.confirm.ownerWasEnabled
		restoreHwnd := d.confirm.restoreHwnd
		d.confirm = confirmPopup{}
		confirmOwners.Delete(hwnd)
		if d.hwnd != 0 && ownerWasEnabled {
			d.restoreMainWindowBeforeDestroy()
		}
		showWindowNative.Call(hwnd, 0)
		compPostMessage.Call(hwnd, 0x0010, 0, 0)
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			destroyWindowW.Call(backdrop)
			releasePopupBuffer(backdrop)
		}
		if d.hwnd != 0 && ownerWasEnabled {
			if restoreFocus {
				if restoreHwnd != 0 && wapi.IsWindow(restoreHwnd) {
					wapi.SetFocus(restoreHwnd)
				} else {
					d.restoreFocus()
				}
			}
			d.reassertMainWindowAfterDestroy()
			d.invalidate()
		}
	}
}

func (d *nativeWindow) wrapConfirmText(dc uintptr, text string, maxW int32) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, r := range para {
			next := line + string(r)
			if textWidth(dc, d.painter.body, next) > maxW && line != "" {
				out = append(out, line)
				line = string(r)
				continue
			}
			line = next
		}
		out = append(out, line)
	}
	return out
}

const confirmBodyTop = 16 + 22 + 8
const confirmLineHeight = 20
const confirmFooterHeight = 16 + 34 + 16

// paintConfirm 绘制弹窗。
func (d *nativeWindow) paintConfirm(dc uintptr) {
	cp := &d.confirm
	if !cp.open {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	r := box(0, 0, cp.w, cp.h)
	p.fillRect(dc, r, pal.Surface)
	aaFillRoundRect(dc, p, r, px(10), pal.Surface)
	aaStrokeRoundRect(dc, p, r, px(10), pal.Border, 1)
	cp.closeRect = box(r.Right-px(36), px(12), px(24), px(24))
	p.textLeft(dc, box(px(20), px(16), r.Right-px(52), px(22)), p.bodyStrong, pal.Text, cp.title)
	xr := box(cp.closeRect.Left+px(8), cp.closeRect.Top+px(8), px(8), px(8))
	closeInk := pal.Text3
	if cp.notice != nil && cp.hover == 3 {
		aaFillRoundRect(dc, p, cp.closeRect, px(5), pal.Surface2)
		closeInk = pal.Text
	}
	aaLine(dc, xr.Left, xr.Top, xr.Right, xr.Bottom, closeInk, 1.2)
	aaLine(dc, xr.Right, xr.Top, xr.Left, xr.Bottom, closeInk, 1.2)
	bodyW := r.Right - px(40)
	var lines []string
	if cp.notice != nil {
		notice := cp.notice
		first := int(notice.scroll.Pos)
		lines = notice.lines[first:min(len(notice.lines), first+int(notice.scroll.Viewport))]
		if notice.scroll.Visible {
			bodyW -= px(12)
			notice.scroll.Draw(p, dc, pal.Surface, pal.Dark)
		}
	} else {
		lines = d.wrapConfirmText(dc, cp.message, bodyW)
	}
	y := px(confirmBodyTop)
	for _, line := range lines {
		p.textLeft(dc, box(px(20), y, bodyW, px(confirmLineHeight)), p.body, pal.Text2, line)
		y += px(confirmLineHeight)
	}
	btnW := max(px(88), textWidth(dc, p.bodyStrong, cp.okLabel)+px(32))
	ok := box(r.Right-px(20)-btnW, r.Bottom-px(16+34), btnW, px(34))
	cp.okRect = ok
	if cp.notice == nil && cp.kind != confirmReadOnly {
		no := box(ok.Left-px(8)-px(88), ok.Top, px(88), px(34))
		cp.noRect = no
		if cp.hover == 0 || cp.kind == confirmDefaultCancel && !cp.keyboardOK {
			aaFillRoundRect(dc, p, no, px(7), pal.Surface2)
		}
		frame := pal.Border
		if cp.kind == confirmDefaultCancel && !cp.keyboardOK {
			frame = pal.Accent
		}
		aaStrokeRoundRect(dc, p, no, px(7), frame, 1)
		p.textCenter(dc, no, p.bodyStrong, pal.Text2, "取消")
		if cp.thirdLabel != "" {
			third := box(px(20), no.Top, min(px(88), no.Left-px(28)), px(34))
			cp.thirdRect = third
			if cp.hover == 2 {
				aaFillRoundRect(dc, p, third, px(7), pal.Surface2)
			}
			p.textCenter(dc, third, p.bodyStrong, pal.RedHard, cp.thirdLabel)
		}
	}
	okColor := pal.Accent
	if cp.kind == confirmDefaultCancel && cp.thirdLabel == "" {
		okColor = pal.RedHard
	}
	if cp.hover == 1 || cp.keyboardOK {
		okColor = blendColor(okColor, pal.Surface, 0.12)
	}
	aaFillRoundRect(dc, p, ok, px(7), okColor)
	p.textCenter(dc, ok, p.bodyStrong, themeWhite, cp.okLabel)
}

func confirmWidth(d *nativeWindow) int32  { return d.confirm.w }
func confirmHeight(d *nativeWindow) int32 { return d.confirm.h }

func confirmProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := confirmOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	if d != nil && d.confirm.notice != nil && d.confirmNoticeInput(hwnd, msg, wParam, lParam) {
		return 0
	}
	switch msg {
	case wapi.WM_CLOSE:
		if d != nil && d.confirm.notice == nil {
			d.closeConfirm()
			return 0
		}
	case 0x0014:
		return 1
	case 0x0021:
		if d != nil && (d.confirm.notice != nil || confirmActivatable(d.confirm.kind)) {
			return 1 // MA_ACTIVATE
		}
		return 3
	case 0x000F:
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := compBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			popupPaintBuffered(hwnd, dc, confirmWidth(d), confirmHeight(d), func(mem uintptr) {
				d.paintConfirm(mem)
			})
		}
		compEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			hover := -1
			if inside(d.confirm.closeRect, x, y) {
				hover = 3
			} else if inside(d.confirm.okRect, x, y) {
				hover = 1
			} else if d.confirm.thirdLabel != "" && inside(d.confirm.thirdRect, x, y) {
				hover = 2
			} else if inside(d.confirm.noRect, x, y) {
				hover = 0
			}
			if hover != d.confirm.hover {
				d.confirm.hover = hover
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x0100:
		if d != nil && confirmActivatable(d.confirm.kind) {
			switch wParam {
			case vkEscape:
				d.closeConfirm()
			case vkReturn:
				if d.confirm.kind == confirmReadOnly || d.confirm.keyboardOK {
					d.confirmAccepted()
				} else {
					d.closeConfirm()
				}
			case vkTabKey, 0x25, 0x27:
				if d.confirm.kind != confirmReadOnly {
					d.confirm.keyboardOK = !d.confirm.keyboardOK
					invalidatePopup(hwnd, nil)
				}
			}
			return 0
		}
	case 0x0202:
		if d != nil {
			if confirmActivatable(d.confirm.kind) {
				x, y := msgX(lParam), msgY(lParam)
				switch {
				case inside(d.confirm.okRect, x, y):
					d.confirmAccepted()
				case d.confirm.thirdLabel != "" && inside(d.confirm.thirdRect, x, y):
					d.confirmThirdAccepted()
				case inside(d.confirm.noRect, x, y), inside(d.confirm.closeRect, x, y):
					d.closeConfirm()
				}
				return 0
			}
			if d.confirm.hover == 3 {
				d.closeConfirm()
			} else if d.confirm.hover == 1 {
				d.confirmAccepted()
			} else if d.confirm.hover == 0 {
				d.closeConfirm()
			}
		}
		return 0
	case 0x0002:
		releasePopupBuffer(hwnd)
		if d != nil && d.confirm.notice != nil {
			confirmOwners.Delete(hwnd)
			d.confirm = confirmPopup{}
			wapi.PostQuitMessage(0)
		}
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// confirmAccepted 处理确认结果。
func (d *nativeWindow) confirmAccepted() {
	cp := d.confirm
	d.closeConfirm()
	switch cp.kind {
	case 1:
		for i, s := range d.app.sessions {
			if s.id == cp.sessionID {
				d.removeQuerySession(i)
				return
			}
		}
	case 2:
		d.closeConfirmed = true
		wapi.PostMessageW(d.hwnd, wmClose, 0, 0)
	case 4:
		if cp.path != "" {
			cmd := exec.Command("explorer", "/select,", cp.path)
			_ = cmd.Start()
		}
	case 5:
		d.clearExplorerHistoryNow(d.explorerSearchSession())
	case 6:
		d.closeConfirmed = true
		wapi.PostMessageW(d.hwnd, wmClose, 0, 0)
	default:
		if cp.onOK != nil {
			cp.onOK()
		}
	case 3:
		if cp.assetID != "" {
			kept := d.app.assets[:0]
			for _, a := range d.app.assets {
				if a.id != cp.assetID {
					kept = append(kept, a)
				}
			}
			d.app.assets = kept
			if s := d.app.currentSession(); s != nil {
				root := explorerRootID(cp.assetID)
				for id := range s.explorer.nodes {
					if id == root || strings.HasPrefix(id, root+"/") {
						delete(s.explorer.nodes, id)
					}
				}
			}
			if d.emptyExplorer != nil {
				root := explorerRootID(cp.assetID)
				for id := range d.emptyExplorer.explorer.nodes {
					if id == root || strings.HasPrefix(id, root+"/") {
						delete(d.emptyExplorer.explorer.nodes, id)
					}
				}
			}
			d.setToast("已删除连接")
			d.invalidate()
		}
	}
}

// beginDeleteConnection 删除连接（本地配置）二次确认。
func (d *nativeWindow) beginDeleteConnection(assetID string) {
	if assetID == "" {
		return
	}
	name := assetID
	if a := d.app.assetFor(assetID); a != nil {
		name = a.name
	}
	d.showModal(modalStrong, "删除连接", "连接 "+name+" · 仅移除本地连接配置",
		"", "", false, "DELETE CONNECTION "+name, name, "删除连接", func(_ string, _ bool) {
			kept := d.app.assets[:0]
			for _, a := range d.app.assets {
				if a.id != assetID {
					kept = append(kept, a)
				}
			}
			d.app.assets = kept
			root := explorerRootID(assetID)
			if s := d.app.currentSession(); s != nil {
				for id := range s.explorer.nodes {
					if id == root || strings.HasPrefix(id, root+"/") {
						delete(s.explorer.nodes, id)
					}
				}
			}
			if d.emptyExplorer != nil {
				for id := range d.emptyExplorer.explorer.nodes {
					if id == root || strings.HasPrefix(id, root+"/") {
						delete(d.emptyExplorer.explorer.nodes, id)
					}
				}
			}
			d.setToast("已删除连接 " + name)
			d.invalidate()
		})
}

// showFolderConfirm 导出完成后提示打开所在文件夹。
func (d *nativeWindow) showFolderConfirm(path, message string) {
	if d == nil || path == "" {
		return
	}
	d.showConfirm(4, "导出完成", message, "打开所在文件夹", 0)
	d.confirm.path = path
}

// showConfirmWith 打开通用确认框，点「确认」后执行 onOK（用于 API 集合/请求删除）。
func (d *nativeWindow) showConfirmWith(title, message, okLabel string, onOK func()) {
	d.showConfirm(confirmDefaultCancel, title, message, okLabel, 0)
	if d.confirm.open {
		d.confirm.onOK = onOK
	}
}

// confirmAction preserves the blocking contract of callers that must settle a
// confirmation before returning, such as export and closing an active query.
func (d *nativeWindow) confirmAction(title, message, okLabel string) bool {
	previousFocus, _, _ := uiaNativeFocus.Call()
	modal := d.modal.hwnd
	if modal != 0 && wapi.GetWindowLongPtrW(modal, windowStyle)&int(xcc.WS_DISABLED) == 0 {
		enableWindow.Call(modal, 0)
		defer func() {
			if wapi.IsWindow(modal) {
				enableWindow.Call(modal, 1)
				if previousFocus != 0 && wapi.IsWindow(previousFocus) {
					wapi.SetFocus(previousFocus)
				}
			}
		}()
	}
	accepted := false
	d.showConfirmWith(title, message, okLabel, func() { accepted = true })
	hwnd := d.confirm.hwnd
	if hwnd == 0 {
		return false
	}
	var packet struct {
		msg     wapi.MSG
		padding uint32
	}
	for d.confirm.hwnd == hwnd && wapi.IsWindow(hwnd) {
		switch wapi.GetMessage(&packet.msg, 0, 0, 0) {
		case -1:
			d.closeConfirm()
			return false
		case 0:
			d.closeConfirm()
			wapi.PostQuitMessage(int32(packet.msg.WParam))
			return false
		default:
			wapi.TranslateMessage(&packet.msg)
			wapi.DispatchMessage(&packet.msg)
		}
	}
	return accepted
}

// showConfirmThird 打开带第三按钮的确认框（如「保存并关闭 / 不保存 / 取消」）。
// 第三按钮渲染在「取消」左侧，默认焦点仍在「取消」，符合删除/丢弃类操作的安全约定。
func (d *nativeWindow) showConfirmThird(title, message, okLabel, thirdLabel string, onOK, onThird func()) {
	d.showConfirmWith(title, message, okLabel, onOK)
	d.confirm.thirdLabel = thirdLabel
	d.confirm.onThird = onThird
	if d.confirm.hwnd != 0 {
		invalidatePopup(d.confirm.hwnd, nil)
	} else {
		d.invalidate()
	}
}

// confirmThirdAccepted 执行第三按钮回调并关闭弹窗。
func (d *nativeWindow) confirmThirdAccepted() {
	onThird := d.confirm.onThird
	d.confirm.thirdLabel = ""
	d.confirm.onThird, d.confirm.thirdRect = nil, wapi.RECT{}
	d.closeConfirm()
	if onThird != nil {
		onThird()
	}
}
