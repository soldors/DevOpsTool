package main

// ssh_term_find_windows.go · SSH 终端内容查找（Ctrl+Shift+F）。
//
// 检索范围：当前活动会话完整逻辑行——scrollback 历史行 + 当前 grid 行；
// 备用屏激活时只检索当前 altGrid（不混入主屏历史）。匹配按显示列记录，
// 兼容中文宽字符；默认不区分大小写。查找条悬浮在终端右上角（不改变终端
// 行高/PTY 行数），输入框为原生 createFlatEdit 子窗。

import (
	"strings"
	"sync"
	"syscall"
	"unicode"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// sshTermMatch 是一处命中：AbsRow 为逻辑绝对行号（历史行 0 起，grid 行接在
// 历史之后；备用屏时就是 grid 行号），列为显示列区间 [StartCol, EndCol)。
type sshTermMatch struct {
	AbsRow   int
	StartCol int
	EndCol   int
}

// sshTermFindState 是终端查找状态（保存在 sshState 上，随模块切换安全隐藏）。
type sshTermFindState struct {
	open    bool
	query   string
	matches []sshTermMatch
	current int
	hwnd    uintptr
	session int
	gen     int
	rect    wapi.RECT // 查找条外框（客户区物理像素；绘制/命中/测试共用）
}

// sshTermFindOwners 关联查找输入框与宿主窗口（WM_NCDESTROY 清理）。
var sshTermFindOwners sync.Map
var sshTermFindProcOnce sync.Once
var sshTermFindProcCB uintptr

// sshTermFindCallback 惰性创建 EDIT 子类回调（避免包级初始化环）。
func sshTermFindCallback() uintptr {
	sshTermFindProcOnce.Do(func() { sshTermFindProcCB = syscall.NewCallback(sshTermFindEditProc) })
	return sshTermFindProcCB
}

// sshTermFindLayout 计算查找条及内部控件矩形（终端视口右上角）。
func (d *nativeWindow) sshTermFindLayout(sess *sshSession) (bar, input, counter, prev, next, closeR wapi.RECT, ok bool) {
	if sess == nil || d.app.module != moduleSSH {
		return
	}
	px := d.px
	term := d.sshTerminalRectForPanel()
	vp := d.sshTerminalViewport(term, sess)
	if vp.Right-vp.Left < px(240) || vp.Bottom-vp.Top < px(80) {
		return
	}
	w := min32(px(384), vp.Right-vp.Left-2*px(10))
	h := px(36)
	bar = box(vp.Right-w-px(10), vp.Top+px(10), w, h)
	pad := px(6)
	btnW := px(48)
	btnH := h - 2*pad
	closeR = box(bar.Right-pad-btnW, bar.Top+pad, btnW, btnH)
	next = box(closeR.Left-px(4)-btnW, bar.Top+pad, btnW, btnH)
	prev = box(next.Left-px(4)-btnW, bar.Top+pad, btnW, btnH)
	counter = box(prev.Left-px(4)-px(52), bar.Top+pad, px(52), btnH)
	input = box(bar.Left+pad, bar.Top+pad, max(px(60), counter.Left-px(4)-(bar.Left+pad)), btnH)
	ok = true
	return
}

// sshTermFindRowRunes 提取网格一行的逻辑字符与显示列（跳过宽字符续格）。
func sshTermFindGridRow(g *termGrid, row int) (runes []rune, cols []int, widths []int) {
	if g == nil || row < 0 || row >= g.rows {
		return
	}
	for c := 0; c < g.cols; c++ {
		cell := g.cells[row][c]
		if cell.width == 0 {
			continue
		}
		w := int(cell.width)
		if w < 1 {
			w = 1
		}
		runes = append(runes, cell.ch)
		cols = append(cols, c)
		widths = append(widths, w)
	}
	return
}

// sshTermFindTextRow 把纯文本历史行转为逻辑字符/显示列/宽度。
func sshTermFindTextRow(text string) (runes []rune, cols []int, widths []int) {
	col := 0
	for _, r := range text {
		w := sshTermRuneWidth(r)
		if w == 0 {
			continue
		}
		runes = append(runes, r)
		cols = append(cols, col)
		widths = append(widths, w)
		col += w
	}
	return
}

// sshTermFindMatches 在会话完整逻辑行中查找 query（不区分大小写，显示列对齐）。
func sshTermFindMatches(sess *sshSession, query string) []sshTermMatch {
	if sess == nil || sess.grid == nil || query == "" {
		return nil
	}
	q := make([]rune, 0, len(query))
	for _, r := range strings.ToLower(query) {
		if w := sshTermRuneWidth(r); w > 0 {
			q = append(q, r)
		}
	}
	if len(q) == 0 {
		return nil
	}
	var out []sshTermMatch
	matchRow := func(absRow int, runes []rune, cols, widths []int) {
		for i := 0; i+len(q) <= len(runes); i++ {
			ok := true
			for k, qr := range q {
				if unicode.ToLower(runes[i+k]) != qr {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			out = append(out, sshTermMatch{
				AbsRow: absRow, StartCol: cols[i],
				EndCol: cols[i+len(q)-1] + widths[i+len(q)-1],
			})
			i += len(q) - 1
		}
	}
	// 备用屏激活：仅检索当前 altGrid。
	if sess.altGrid != nil && sess.grid == sess.altGrid {
		for r := 0; r < sess.grid.rows; r++ {
			runes, cols, widths := sshTermFindGridRow(sess.grid, r)
			matchRow(r, runes, cols, widths)
		}
		return out
	}
	// 主屏：scrollback 历史行 + 当前 grid 行。
	for i := 0; i < len(sess.scrollback); i++ {
		runes, cols, widths := sshTermFindTextRow(sess.historyLine(i))
		matchRow(i, runes, cols, widths)
	}
	for r := 0; r < sess.grid.rows; r++ {
		runes, cols, widths := sshTermFindGridRow(sess.grid, r)
		matchRow(len(sess.scrollback)+r, runes, cols, widths)
	}
	return out
}

// rowHits 返回某一绝对行的命中区间列表（当前命中带 current 标记）。
func (f *sshTermFindState) rowHits(absRow int) []termFindHit {
	if f == nil || !f.open || len(f.matches) == 0 {
		return nil
	}
	var out []termFindHit
	for i, m := range f.matches {
		if m.AbsRow == absRow {
			out = append(out, termFindHit{start: m.StartCol, end: m.EndCol, current: i == f.current})
		}
	}
	return out
}

// sshTermFindRefresh 重算当前活动会话的命中列表（保持当前命中序号在范围内）。
func (d *nativeWindow) sshTermFindRefresh(sess *sshSession) {
	f := &d.app.ssh.find
	if sess == nil {
		f.matches, f.current = nil, -1
		return
	}
	f.session, f.gen = sess.id, sess.gen
	f.matches = sshTermFindMatches(sess, f.query)
	if len(f.matches) == 0 {
		f.current = -1
		return
	}
	if f.current < 0 || f.current >= len(f.matches) {
		f.current = 0
	}
}

// sshTermFindOpen 打开查找条并聚焦输入框（再次触发时全选已有内容）。
func (d *nativeWindow) sshTermFindOpen() bool {
	if d.app.module != moduleSSH || d.app.ssh.downloadsOpen || d.modal.open || d.confirm.open || d.settingsDlg.open || d.app.ssh.prompt.open || d.app.ssh.hostForm.open {
		return false
	}
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected {
		return false
	}
	f := &d.app.ssh.find
	f.open = true
	d.sshTermFindRefresh(sess)
	if f.current >= 0 {
		d.sshTermFindScrollToCurrent(sess)
	}
	d.syncSSHTermFindOverlay(true)
	if f.hwnd != 0 {
		wapi.SetFocus(f.hwnd)
		wapi.SendMessageW(f.hwnd, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL(0, -1) 全选
	}
	d.invalidate()
	return true
}

// sshTermFindClose 关闭查找条，销毁输入框并把焦点还原到终端视口。
func (d *nativeWindow) sshTermFindClose() {
	f := &d.app.ssh.find
	wasOpen := f.open
	f.open = false
	d.destroySSHTermFindEdit()
	if sess := d.app.ssh.activeSession(); wasOpen && sess != nil && sess.status == sshConnected && d.app.module == moduleSSH {
		d.sshTermFocusViewport(sess)
	}
	d.invalidate()
}

// sshTermFindSetQuery 更新关键字并立即重算命中（输入时实时）。
func (d *nativeWindow) sshTermFindSetQuery(q string) {
	f := &d.app.ssh.find
	if f.query == q {
		return
	}
	f.query = q
	f.current = 0
	sess := d.app.ssh.activeSession()
	d.sshTermFindRefresh(sess)
	if sess != nil && f.current >= 0 {
		d.sshTermFindScrollToCurrent(sess)
	}
	d.invalidate()
}

// sshTermFindMove 循环切换上一个/下一个命中并滚动到可见位置。
func (d *nativeWindow) sshTermFindMove(delta int) {
	f := &d.app.ssh.find
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected {
		return
	}
	if len(f.matches) == 0 {
		d.sshTermFindRefresh(sess)
	}
	if len(f.matches) == 0 {
		f.current = -1
		d.invalidate()
		return
	}
	f.current = (f.current + delta + len(f.matches)) % len(f.matches)
	if f.current < 0 {
		f.current = 0
	}
	d.sshTermFindScrollToCurrent(sess)
	d.invalidate()
}

// sshTermFindScrollToCurrent 将当前命中所在行滚到视口内（尽量居中）。
func (d *nativeWindow) sshTermFindScrollToCurrent(sess *sshSession) {
	f := &d.app.ssh.find
	if sess == nil || sess.grid == nil || f.current < 0 || f.current >= len(f.matches) {
		return
	}
	m := f.matches[f.current]
	visibleRows := d.app.ssh.termMetrics.rows
	if visibleRows <= 0 {
		visibleRows = sess.grid.rows
	}
	total := len(sess.scrollback) + sess.grid.rows
	if total <= visibleRows || visibleRows <= 0 {
		sess.scrollBack = 0
		return
	}
	maxStart := total - visibleRows
	start := maxStart - min(max(0, sess.scrollBack), maxStart)
	if m.AbsRow >= start && m.AbsRow < start+visibleRows {
		return
	}
	desiredStart := m.AbsRow - visibleRows/2
	desiredStart = min(max(0, desiredStart), maxStart)
	next := maxStart - desiredStart
	next = min(max(0, next), len(sess.scrollback))
	if next != sess.scrollBack {
		sess.scrollBack = next
	}
}

// sshTermFindStatus 返回命中计数文案（当前序号 1 起；无命中显示 0 / 0）。
func (d *nativeWindow) sshTermFindStatus() string {
	f := &d.app.ssh.find
	if len(f.matches) == 0 || f.current < 0 {
		return "0 / 0"
	}
	return itoa(f.current+1) + " / " + itoa(len(f.matches))
}

// destroySSHTermFindEdit 销毁查找输入框子窗（切换模块/关闭/弹窗时调用）。
func (d *nativeWindow) destroySSHTermFindEdit() {
	f := &d.app.ssh.find
	if f.hwnd != 0 {
		hwnd := f.hwnd
		f.hwnd = 0
		sshTermFindOwners.Delete(hwnd)
		destroyWindowW.Call(hwnd)
	}
}

// syncSSHTermFindOverlay 每帧同步查找输入框子窗的显隐与几何。
func (d *nativeWindow) syncSSHTermFindOverlay(allow bool) {
	if d == nil {
		return
	}
	f := &d.app.ssh.find
	sess := d.app.ssh.activeSession()
	// 切换会话/代次：按当前活动会话重新计算命中并夹紧当前项。
	if sess != nil && sess.status == sshConnected && (f.session != sess.id || f.gen != sess.gen) {
		d.sshTermFindRefresh(sess)
		if f.current >= 0 {
			d.sshTermFindScrollToCurrent(sess)
		}
	}
	if sess == nil || sess.status != sshConnected || d.app.module != moduleSSH {
		// 关闭会话/切换模块：关闭查找条状态并销毁输入子窗，避免跨模块残留。
		if sess == nil || sess.status != sshConnected {
			f.open = false
			f.matches, f.current = nil, -1
		} else if d.app.module != moduleSSH && f.open {
			f.open = false
			f.matches, f.current = nil, -1
		}
		d.destroySSHTermFindEdit()
		return
	}
	if !f.open || !allow {
		d.destroySSHTermFindEdit()
		return
	}
	bar, input, counter, _, _, _, ok := d.sshTermFindLayout(sess)
	if !ok || d.hwnd == 0 {
		f.rect = wapi.RECT{}
		return
	}
	f.rect = bar
	if f.hwnd == 0 {
		edit := d.createFlatEdit(d.hwnd, editAutoHScroll, flatEditUI)
		if edit == 0 {
			return
		}
		setEditCue(edit, "查找终端内容…")
		sshTermFindOwners.Store(edit, d)
		if okSub, _, _ := editSubclass.Call(edit, sshTermFindCallback(), 90, 0); okSub == 0 {
			sshTermFindOwners.Delete(edit)
			wapi.DestroyWindow(edit)
			return
		}
		f.hwnd = edit
		if f.query != "" {
			text := f.query
			wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
		}
	}
	// 输入框位置：复用公共单行 EDIT 垂直居中布局。
	d.layoutFlatSingleLineEdit(f.hwnd, input, flatEditUI, 0)
	wapi.MoveWindow(f.hwnd, input.Left+8, input.Top-1, max(1, input.Right-input.Left-16), input.Bottom-input.Top+2, true)
	showWindowNative.Call(f.hwnd, 5)
	invalidateRect.Call(f.hwnd, 0, 1)
	_ = counter
}

// sshTermFindButton 绘制查找条上的轻量文字按钮。
func (d *nativeWindow) sshTermFindButton(dc uintptr, r wapi.RECT, label string, enabled bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	ink := c.Text
	if !enabled {
		ink = c.DisabledText
	}
	if enabled && d.hoverIn(r) {
		p.roundRect(dc, r, px(radiusControl), c.Hover)
	}
	p.textCenter(dc, r, p.status, ink, label)
}

// paintSSHTermFindBar 在终端域右上角悬浮绘制查找条（不挤压终端内容）。
func (d *nativeWindow) paintSSHTermFindBar(dc uintptr, sess *sshSession) {
	f := &d.app.ssh.find
	if !f.open || sess == nil || sess.status != sshConnected {
		return
	}
	bar, input, counter, prev, next, closeR, ok := d.sshTermFindLayout(sess)
	if !ok {
		return
	}
	f.rect = bar
	p, c, px := d.painter, d.painter.col(), d.px
	p.roundRect(dc, bar, px(RadiusMenu), c.Panel)
	p.roundFrame(dc, bar, px(RadiusMenu), c.Border, 1)
	// 输入框外壳（与原生 EDIT 底色一致，避免白块穿帮）。
	p.roundRect(dc, input, px(RadiusControl), c.Search)
	p.roundFrame(dc, input, px(RadiusControl), c.BorderStrong, 1)
	if f.hwnd == 0 {
		// 离屏/无原生控件时退化绘制关键字或占位提示。
		text := f.query
		ink := c.Text
		if text == "" {
			text, ink = "查找终端内容…", c.Text3
		}
		p.textLeft(dc, box(input.Left+8, input.Top, input.Right-input.Left-16, input.Bottom-input.Top), p.status, ink, text)
	}
	p.textCenter(dc, counter, p.status, c.Muted, d.sshTermFindStatus())
	enabled := len(f.matches) > 0
	d.sshTermFindButton(dc, prev, "上一个", enabled)
	d.sshTermFindButton(dc, next, "下一个", enabled)
	d.sshTermFindButton(dc, closeR, "关闭", true)
	d.hits.addFocus(prev, act("ssh-find-prev", "", 0), "上一个匹配")
	d.hits.addFocus(next, act("ssh-find-next", "", 0), "下一个匹配")
	d.hits.addFocus(closeR, act("ssh-find-close", "", 0), "关闭查找")
}

// sshTermFindEditProc 处理查找输入框按键（Enter 下一个 / Shift+Enter 上一个 / Esc 关闭）。
func sshTermFindEditProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := sshTermFindOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	if msg == 0x0082 { // WM_NCDESTROY
		sshTermFindOwners.Delete(hwnd)
		if d != nil && d.app != nil && d.app.ssh.find.hwnd == hwnd {
			d.app.ssh.find.hwnd = 0
		}
	}
	if d == nil || d.app == nil {
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	switch msg {
	case 0x0100: // WM_KEYDOWN
		if ctrlDown() && shiftDown() && (wParam == 'F' || wParam == 'f') {
			d.sshTermFindOpen() // 已打开时重新聚焦并全选内容
			return 0
		}
		switch wParam {
		case vkEscape:
			d.sshTermFindClose()
			return 0
		case vkReturn:
			if shiftDown() {
				d.sshTermFindMove(-1)
			} else {
				d.sshTermFindMove(1)
			}
			return 0
		case vkTabKey:
			return 0
		}
	case 0x0102: // WM_CHAR
		if wParam == '\r' || wParam == '\n' || wParam == '\t' {
			return 0
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	if msg == 0x0111 { // WM_COMMAND: EN_CHANGE
		if lParam == hwnd && uint16(wParam>>16) == 0x0300 {
			d.sshTermFindSetQuery(nativeEditText(hwnd))
		}
	}
	return ret
}

// sshTermFindHitAt 报告某点是否落在查找条上（测试/拦截用）。
func (d *nativeWindow) sshTermFindOpenAndShown() bool {
	f := &d.app.ssh.find
	return d.app.module == moduleSSH && f.open && !blockedRect(f.rect)
}
