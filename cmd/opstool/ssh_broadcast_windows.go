package main

// ssh_broadcast_windows.go · P2-1 多会话命令广播。
//
// 顶栏「广播」开关打开后，在 SSH 主区工具条下方显示紧凑命令栏：
// 目标选择（默认当前窗格内已连接会话）、生产环境风险徽标、快捷目标按钮、
// 单行原生 EDIT（createFlatEdit）、发送 / 发送并执行 / 实时按键同步。
// 单次发送逐个目标独立写入；任何生产目标遇到回车或换行时，先经统一确认
// 弹窗（默认取消）列出目标与命令预览，取消不写入任何会话。

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

const sshBroadcastBarHeight = 40

// 测试注入点（与既有 sshTestWriteHook / apiTreePromptHook 同风格）。
var (
	// sshBroadcastConfirmHook 替代生产确认弹窗：返回 true 表示确认（调用 onOK），false 表示取消。
	sshBroadcastConfirmHook func(d *nativeWindow, title, message, okLabel string, onOK func()) bool
)

var (
	sshBroadcastOwners         sync.Map
	sshBroadcastEditCallback   uintptr
	sshBroadcastEditSubclassID = 86
)

func (d *nativeWindow) sshBroadcastBarVisible() bool {
	s := &d.app.ssh
	return s.broadcastOn && !s.downloadsOpen && len(s.sessions) > 0 && s.activeSession() != nil
}

func (d *nativeWindow) sshBroadcastEditBlocked() bool {
	s := &d.app.ssh
	return d.modal.open || d.confirm.open || d.settingsDlg.open || s.prompt.open || s.hostForm.open
}

// toggleSSHBroadcast 打开/关闭广播命令栏；打开时目标默认取当前窗格内已连接会话。
func (d *nativeWindow) toggleSSHBroadcast() {
	s := &d.app.ssh
	if s.broadcastOn {
		s.broadcastOn = false
		s.broadcastLiveKeys = false
		d.hideSSHBroadcastEdit()
		d.setToast("广播已关闭")
		d.invalidate()
		return
	}
	if s.broadcastTargets == nil {
		s.broadcastTargets = map[int]bool{}
	}
	clear(s.broadcastTargets)
	for _, sess := range d.sshSplitCurrentPaneSessions() {
		if sess.status == sshConnected {
			s.broadcastTargets[sess.id] = true
		}
	}
	s.broadcastOn = true
	s.broadcastLiveKeys = false
	sel, avail, _ := d.sshBroadcastCounts()
	if avail == 0 {
		d.setToast("广播已开启：暂无已连接会话")
	} else {
		d.setToast(fmt.Sprintf("广播已开启：%d/%d 个目标", sel, avail))
	}
	d.invalidate()
}

func (d *nativeWindow) toggleSSHBroadcastLiveKeys() {
	s := &d.app.ssh
	if !s.broadcastOn {
		return
	}
	s.broadcastLiveKeys = !s.broadcastLiveKeys
	if s.broadcastLiveKeys {
		d.setToast("实时按键同步：开")
	} else {
		d.setToast("实时按键同步：关")
	}
	d.invalidate()
}

// sshBroadcastDisable 在无会话时收起广播栏并清空目标。
func (d *nativeWindow) sshBroadcastDisable() {
	s := &d.app.ssh
	s.broadcastOn = false
	s.broadcastLiveKeys = false
	s.broadcastDraft = ""
	clear(s.broadcastTargets)
	d.hideSSHBroadcastEdit()
}

func (d *nativeWindow) sshBroadcastSessionIsProd(sess *sshSession) bool {
	if sess == nil {
		return false
	}
	h := d.sshHostByID(sess.hostID)
	return h != nil && h.env == envProd
}

// sshBroadcastAllConnected 返回全部已连接会话（按会话列表顺序）。
func (d *nativeWindow) sshBroadcastAllConnected() []*sshSession {
	var out []*sshSession
	for _, sess := range d.app.ssh.sessions {
		if sess != nil && sess.status == sshConnected {
			out = append(out, sess)
		}
	}
	return out
}

// sshBroadcastTargetSessions 返回当前选中的已连接目标（去重）。
func (d *nativeWindow) sshBroadcastTargetSessions() []*sshSession {
	s := &d.app.ssh
	if len(s.broadcastTargets) == 0 {
		return nil
	}
	var out []*sshSession
	seen := map[int]bool{}
	for _, sess := range s.sessions {
		if sess == nil || sess.status != sshConnected || !s.broadcastTargets[sess.id] || seen[sess.id] {
			continue
		}
		seen[sess.id] = true
		out = append(out, sess)
	}
	return out
}

// sshBroadcastCounts 返回（已选已连接 / 全部已连接 / 其中生产目标）数量。
func (d *nativeWindow) sshBroadcastCounts() (selected, available, prod int) {
	for _, sess := range d.sshBroadcastAllConnected() {
		available++
		if d.app.ssh.broadcastTargets[sess.id] {
			selected++
			if d.sshBroadcastSessionIsProd(sess) {
				prod++
			}
		}
	}
	return
}

func (d *nativeWindow) sshBroadcastTargetsSet(sessions []*sshSession, toast string) {
	s := &d.app.ssh
	if s.broadcastTargets == nil {
		s.broadcastTargets = map[int]bool{}
	}
	clear(s.broadcastTargets)
	for _, sess := range sessions {
		if sess != nil && sess.status == sshConnected {
			s.broadcastTargets[sess.id] = true
		}
	}
	if toast != "" {
		d.setToast(toast)
	}
	d.invalidate()
}

func (d *nativeWindow) sshBroadcastSelectPanes() {
	var targets []*sshSession
	for _, sess := range d.sshSplitCurrentPaneSessions() {
		if sess.status == sshConnected {
			targets = append(targets, sess)
		}
	}
	d.sshBroadcastTargetsSet(targets, fmt.Sprintf("广播目标：当前分屏 %d 个", len(targets)))
}

func (d *nativeWindow) sshBroadcastSelectAllConnected() {
	targets := d.sshBroadcastAllConnected()
	d.sshBroadcastTargetsSet(targets, fmt.Sprintf("广播目标：全部已连接 %d 个", len(targets)))
}

func (d *nativeWindow) sshBroadcastClearTargets() {
	d.sshBroadcastTargetsSet(nil, "广播目标已清空")
}

func (d *nativeWindow) sshBroadcastToggleTarget(id int) {
	s := &d.app.ssh
	if s.broadcastTargets == nil {
		s.broadcastTargets = map[int]bool{}
	}
	if s.broadcastTargets[id] {
		delete(s.broadcastTargets, id)
	} else {
		s.broadcastTargets[id] = true
	}
	d.invalidate()
}

// sshBroadcastTargetItems 构造目标多选浮层项（点击切换，不关闭浮层）。
func (d *nativeWindow) sshBroadcastTargetItems() []toolPopupItem {
	s := &d.app.ssh
	var items []toolPopupItem
	for _, sess := range d.sshBroadcastAllConnected() {
		sub := ""
		if h := d.sshHostByID(sess.hostID); h != nil {
			sub = h.user + "@" + h.host + ":" + h.port
			if h.env == envProd {
				sub += " · 生产"
			}
		}
		items = append(items, toolPopupItem{title: sess.title, sub: sub, value: itoa(sess.id),
			checked: s.broadcastTargets[sess.id]})
	}
	if len(items) == 0 {
		items = append(items, toolPopupItem{title: "暂无已连接的会话", disabled: true})
	}
	return items
}

func (d *nativeWindow) openSSHBroadcastTargets() {
	s := &d.app.ssh
	if !d.sshBroadcastBarVisible() {
		return
	}
	anchor := s.broadcastTargetsAnchor
	if blockedRect(anchor) {
		return
	}
	d.openToolPopup("ssh-broadcast-targets", anchor)
}

func sshBroadcastPreview(cmd string) string {
	preview := strings.NewReplacer("\r", "\\r", "\n", "\\n", "\t", "\\t").Replace(cmd)
	runes := []rune(preview)
	if len(runes) > 240 {
		return string(runes[:240]) + "…"
	}
	return preview
}

func (d *nativeWindow) sshBroadcastConfirmMessage(cmd string, targets []*sshSession) string {
	var b strings.Builder
	b.WriteString("以下目标包含生产环境主机：\n")
	for _, sess := range targets {
		b.WriteString("• ")
		b.WriteString(sess.title)
		if h := d.sshHostByID(sess.hostID); h != nil {
			b.WriteString("（")
			b.WriteString(h.name)
			b.WriteString(" · ")
			b.WriteString(h.user + "@" + h.host + ":" + h.port)
			if h.env == envProd {
				b.WriteString(" · 生产")
			}
			b.WriteString("）")
		}
		b.WriteString("\n")
	}
	b.WriteString("\n命令预览（转义换行）：\n")
	b.WriteString(sshBroadcastPreview(cmd))
	b.WriteString("\n\n发送后将立即写入以上全部会话，请确认目标与命令无误。")
	return b.String()
}

// sshBroadcastSend 发送广播命令；execute 为 true 时追加回车。返回（成功数, 失败数）。
func (d *nativeWindow) sshBroadcastSend(execute bool) (int, int) {
	s := &d.app.ssh
	cmd := s.broadcastDraft
	if trimSpace(cmd) == "" {
		d.setToast("请输入要广播的命令")
		return 0, 0
	}
	data := []byte(cmd)
	if execute {
		data = append(data, '\r')
	}
	targets := d.sshBroadcastTargetSessions()
	if len(targets) == 0 {
		d.setToast("没有已连接的广播目标")
		return 0, 0
	}
	prod := false
	for _, sess := range targets {
		if d.sshBroadcastSessionIsProd(sess) {
			prod = true
			break
		}
	}
	if prod && (strings.ContainsAny(cmd, "\r\n") || execute) {
		title := "确认广播到生产环境"
		message := d.sshBroadcastConfirmMessage(string(data), targets)
		ids := make([]int, 0, len(targets))
		for _, sess := range targets {
			ids = append(ids, sess.id)
		}
		var ok, fail int
		onOK := func() {
			ok, fail = d.sshBroadcastDispatchByIDs(data, ids)
		}
		if sshBroadcastConfirmHook != nil {
			if !sshBroadcastConfirmHook(d, title, message, "仍要发送", onOK) {
				return 0, 0
			}
			return ok, fail
		}
		if d.hwnd == 0 || d.confirm.open || d.modal.open {
			d.setToast("生产环境广播需要确认，未发送")
			return 0, 0
		}
		d.showConfirmWith(title, message, "仍要发送", onOK)
		if d.confirm.open {
			return 0, 0
		}
		d.setToast("无法打开生产环境确认，未发送")
		return 0, 0
	}
	return d.sshBroadcastDispatch(data, targets)
}

// sshBroadcastDispatch 向目标列表逐会话独立写入并汇总提示。
func (d *nativeWindow) sshBroadcastDispatch(data []byte, targets []*sshSession) (int, int) {
	if len(targets) == 0 {
		d.setToast("没有已连接的广播目标")
		return 0, 0
	}
	ok, fail := d.sshBroadcastWriteRaw(data, targets)
	s := &d.app.ssh
	if ok > 0 && fail == 0 {
		s.broadcastDraft = ""
		if h := s.broadcastEdit; h != 0 && d.hwnd != 0 {
			wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(""))))
		}
	}
	d.setToast(fmt.Sprintf("广播完成：成功 %d / 失败 %d", ok, fail))
	d.invalidate()
	return ok, fail
}

func (d *nativeWindow) sshBroadcastDispatchByIDs(data []byte, ids []int) (int, int) {
	if len(ids) == 0 {
		return 0, 0
	}
	targets := make([]*sshSession, 0, len(ids))
	for _, id := range ids {
		if sess := d.sshSessionByID(id); sess != nil && sess.status == sshConnected {
			targets = append(targets, sess)
		}
	}
	return d.sshBroadcastDispatch(data, targets)
}

// sshBroadcastWriteByIDs 仅写入（实时按键镜像用，不弹汇总提示、不清草稿）。
func (d *nativeWindow) sshBroadcastWriteByIDs(data []byte, ids []int) (int, int) {
	if len(ids) == 0 {
		return 0, 0
	}
	targets := make([]*sshSession, 0, len(ids))
	for _, id := range ids {
		if sess := d.sshSessionByID(id); sess != nil && sess.status == sshConnected {
			targets = append(targets, sess)
		}
	}
	return d.sshBroadcastWriteRaw(data, targets)
}

// sshBroadcastWriteRaw 独立写入每个目标：单个失败不中断其他目标，不弹全局提示。
func (d *nativeWindow) sshBroadcastWriteRaw(data []byte, targets []*sshSession) (ok, fail int) {
	for _, sess := range targets {
		if sess == nil || sess.status != sshConnected {
			fail++
			continue
		}
		if d.sshWriteToSession(sess, data) {
			ok++
		} else {
			fail++
		}
	}
	return ok, fail
}

// sshBroadcastMirrorKeys 实时按键同步：把聚焦终端的按键镜像到其余已选目标。
func (d *nativeWindow) sshBroadcastMirrorKeys(src *sshSession, data []byte) {
	s := &d.app.ssh
	if !s.broadcastOn || !s.broadcastLiveKeys || src == nil || len(data) == 0 {
		return
	}
	targets := d.sshBroadcastTargetSessions()
	others := make([]*sshSession, 0, len(targets))
	for _, sess := range targets {
		if sess != nil && sess.id != src.id {
			others = append(others, sess)
		}
	}
	if len(others) == 0 {
		return
	}
	prod := false
	for _, sess := range others {
		if d.sshBroadcastSessionIsProd(sess) {
			prod = true
			break
		}
	}
	if prod && strings.ContainsAny(string(data), "\r\n") {
		ids := make([]int, 0, len(others))
		for _, sess := range others {
			ids = append(ids, sess.id)
		}
		message := d.sshBroadcastConfirmMessage(string(data), others)
		onOK := func() { d.sshBroadcastWriteByIDs(data, ids) }
		if sshBroadcastConfirmHook != nil {
			sshBroadcastConfirmHook(d, "确认同步按键到生产环境", message, "仍要发送", onOK)
			return
		}
		if d.hwnd == 0 || d.confirm.open || d.modal.open {
			return
		}
		d.showConfirmWith("确认同步按键到生产环境", message, "仍要发送", onOK)
		return
	}
	d.sshBroadcastWriteRaw(data, others)
}

// paintSSHBroadcastBar 绘制命令栏并登记命中；同步原生单行 EDIT 的位置/显隐。
func (d *nativeWindow) paintSSHBroadcastBar(dc uintptr, r wapi.RECT) {
	s := &d.app.ssh
	p, c, px := d.painter, d.painter.col(), d.px
	s.broadcastComposeRect = wapi.RECT{}
	s.broadcastTargetsAnchor = wapi.RECT{}
	if blockedRect(r) {
		d.hideSSHBroadcastEdit()
		return
	}
	p.fillRect(dc, r, c.Panel)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)

	btnH := px(28)
	y := r.Top + (r.Bottom-r.Top-btnH)/2
	right := r.Right - px(12)

	// 右侧：实时按键 / 发送并执行 / 发送。
	liveLabel := "实时按键同步"
	liveW := textWidth(dc, p.status, liveLabel) + px(18)
	liveR := box(right-liveW, y, liveW, btnH)
	d.drawAPIGhostButton(dc, liveR, liveLabel, apiGhostButtonStyle{hover: d.hoverIn(liveR), active: s.broadcastLiveKeys})
	d.hits.addFocus(liveR, act("ssh-broadcast-livekeys", "", 0), "实时按键同步（开/关）")
	right = liveR.Left - px(4)

	sendExecLabel := "发送并执行"
	sendExecW := textWidth(dc, p.body, sendExecLabel) + px(24)
	sendExecR := box(right-sendExecW, y, sendExecW, btnH)
	drawSecondaryButton(dc, p, c, sendExecR, sendExecLabel, true, d.hoverIn(sendExecR))
	d.hits.addFocus(sendExecR, act("ssh-broadcast-send-enter", "", 0), "发送并执行（追加回车）")
	right = sendExecR.Left - px(6)

	sendLabel := "发送"
	sendW := textWidth(dc, p.body, sendLabel) + px(24)
	sendR := box(right-sendW, y, sendW, btnH)
	drawSecondaryButton(dc, p, c, sendR, sendLabel, true, d.hoverIn(sendR))
	d.hits.addFocus(sendR, act("ssh-broadcast-send", "", 0), "发送（不追加回车）")
	right = sendR.Left - px(8)

	// 左侧：目标选择 + 生产风险徽标 + 快捷按钮。
	sel, avail, prod := d.sshBroadcastCounts()
	targetLabel := fmt.Sprintf("目标 %d/%d", sel, avail)
	targetW := textWidth(dc, p.body, targetLabel) + px(44)
	left := r.Left + px(12)
	targetR := box(left, y, targetW, btnH)
	drawSelect(dc, p, c, targetR, targetLabel, false, d.hoverIn(targetR))
	s.broadcastTargetsAnchor = targetR
	d.hits.addFocus(targetR, act("ssh-broadcast-targets", "", 0), "选择广播目标")
	left = targetR.Right + px(8)
	if prod > 0 {
		badgeLabel := "含生产目标"
		bw := textWidth(dc, p.status, badgeLabel) + px(16)
		badge := box(left, y+(btnH-px(20))/2, bw, px(20))
		drawMiniBadge(dc, p, c, badge, badgeLabel, c.Danger)
		left = badge.Right + px(8)
	}

	quick := []struct{ label, action string }{
		{"当前分屏", "ssh-broadcast-targets-panes"},
		{"全部已连接", "ssh-broadcast-targets-all"},
		{"清空", "ssh-broadcast-targets-clear"},
	}
	quickW := int32(0)
	for _, q := range quick {
		quickW += textWidth(dc, p.status, q.label) + px(18) + px(4)
	}
	if right-left >= quickW+px(140) {
		for _, q := range quick {
			w := textWidth(dc, p.status, q.label) + px(18)
			qr := box(left, y+px(1), w, btnH-px(2))
			disabled := q.action == "ssh-broadcast-targets-clear" && sel == 0
			d.drawAPIGhostButton(dc, qr, q.label, apiGhostButtonStyle{hover: d.hoverIn(qr), disabled: disabled})
			if !disabled {
				d.hits.addFocus(qr, act(q.action, "", 0), q.label)
			}
			left = qr.Right + px(4)
		}
		left += px(4)
	}

	shell := box(left, y, max(0, right-left), btnH)
	if shell.Right-shell.Left >= px(60) {
		focused := false
		if h := s.broadcastEdit; h != 0 && d.hwnd != 0 {
			if f, _, _ := uiaNativeFocus.Call(); f == h {
				focused = true
			}
		}
		border := c.BorderStrong
		if focused {
			border = c.Accent
		}
		aaFillRoundRect(dc, p, shell, px(RadiusControl), d.ideSearchFill())
		aaStrokeRoundRect(dc, p, shell, px(RadiusControl), border, 1)
		s.broadcastComposeRect = shell
		editLive := s.broadcastEdit != 0 && d.hwnd != 0 && wapi.IsWindow(s.broadcastEdit)
		if !editLive {
			text := s.broadcastDraft
			ink := c.Text
			if text == "" {
				text = "输入广播命令，Enter 发送并执行"
				ink = c.Text3
			}
			p.textLeft(dc, box(shell.Left+px(10), shell.Top, shell.Right-shell.Left-px(20), shell.Bottom-shell.Top), p.body, ink, text)
		}
		d.hits.addFocus(shell, act("ssh-broadcast-compose", "", 0), "广播命令输入")
	}
	d.syncSSHBroadcastEdit()
}

// sshBroadcastEditBrush 为命令栏原生 EDIT 提供与外壳一致的底色画刷（主题色）。
func (d *nativeWindow) sshBroadcastEditBrush(dc, edit uintptr) uintptr {
	if edit == 0 || edit != d.app.ssh.broadcastEdit {
		return 0
	}
	pal := d.v4Panel()
	background := d.ideSearchFill()
	setTextColor.Call(dc, colorRef(pal.Text))
	gdiSetBkColor.Call(dc, colorRef(background))
	brush, _, _ := getStockObject.Call(18) // DC_BRUSH
	if brush != 0 {
		setBrushColor.Call(dc, colorRef(background))
	}
	return brush
}

// syncSSHBroadcastEdit 每帧同步命令输入 EDIT 的位置、文本与显隐。
func (d *nativeWindow) syncSSHBroadcastEdit() {
	if d.hwnd == 0 {
		return
	}
	s := &d.app.ssh
	h := s.broadcastEdit
	show := d.app.module == moduleSSH && d.sshBroadcastBarVisible() &&
		!blockedRect(s.broadcastComposeRect) && !d.sshBroadcastEditBlocked()
	if !show {
		if h != 0 {
			showWindowNative.Call(h, 0)
		}
		return
	}
	if h == 0 {
		h = d.createFlatEdit(d.hwnd, editAutoHScroll, flatEditUI)
		if h == 0 {
			return
		}
		showWindowNative.Call(h, 0)
		sshBroadcastOwners.Store(h, d)
		if sshBroadcastEditCallback == 0 {
			sshBroadcastEditCallback = syscall.NewCallback(sshBroadcastEditSubclass)
		}
		if ok, _, _ := editSubclass.Call(h, sshBroadcastEditCallback, uintptr(sshBroadcastEditSubclassID), 0); ok == 0 {
			sshBroadcastOwners.Delete(h)
			destroyWindowW.Call(h)
			return
		}
		s.broadcastEdit = h
		setEditCue(h, "输入广播命令，Enter 发送并执行")
		d.applyFlatEditFont(h, flatEditUI)
		d.invalidate()
	}
	if got := nativeEditText(h); got != s.broadcastDraft {
		wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(s.broadcastDraft))))
	}
	inner := d.flatSingleLineRect(s.broadcastComposeRect, flatEditUI, 0)
	if inner.Right <= inner.Left || inner.Bottom <= inner.Top {
		showWindowNative.Call(h, 0)
		return
	}
	if inner != s.broadcastEditRect {
		s.broadcastEditRect = inner
		wapi.MoveWindow(h, inner.Left, inner.Top, inner.Right-inner.Left, inner.Bottom-inner.Top, true)
	}
	showWindowNative.Call(h, 5)
}

func (d *nativeWindow) hideSSHBroadcastEdit() {
	if d == nil || d.app == nil {
		return
	}
	if h := d.app.ssh.broadcastEdit; h != 0 {
		showWindowNative.Call(h, 0)
	}
}

func (d *nativeWindow) focusSSHBroadcastCompose() bool {
	s := &d.app.ssh
	if d.hwnd == 0 || !d.sshBroadcastBarVisible() || d.sshBroadcastEditBlocked() {
		return false
	}
	if s.broadcastEdit == 0 {
		d.syncSSHBroadcastEdit()
	}
	if s.broadcastEdit == 0 {
		return false
	}
	wapi.SetFocus(s.broadcastEdit)
	return true
}

// sshBroadcastEditSubclass 处理命令输入 EDIT 的焦点、输入同步、Enter 发送与 Esc 退出。
func sshBroadcastEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := sshBroadcastOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	if msg == 0x0082 { // WM_NCDESTROY
		sshBroadcastOwners.Delete(hwnd)
		if d != nil && d.app != nil && d.app.ssh.broadcastEdit == hwnd {
			d.app.ssh.broadcastEdit = 0
			d.app.ssh.broadcastEditRect = wapi.RECT{}
			d.app.ssh.broadcastComposeRect = wapi.RECT{}
		}
	}
	if d == nil || d.app == nil {
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	s := &d.app.ssh
	switch msg {
	case 0x0007: // WM_SETFOCUS
		d.textTargetKind = "ssh-broadcast-compose"
		d.sshTermBlurViewport()
		d.invalidate()
	case 0x0008: // WM_KILLFOCUS
		s.broadcastDraft = nativeEditText(hwnd)
		if d.textTargetKind == "ssh-broadcast-compose" {
			d.textTargetKind = ""
		}
		d.invalidate()
	case uintptr(wapi.WM_PAINT):
		dc := acquireDC(hwnd)
		if dc != 0 {
			var client wapi.RECT
			if wapi.GetClientRect(hwnd, &client) {
				d.painter.fillRect(dc, client, d.ideSearchFill())
			}
			freeDC(hwnd, dc)
		}
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		return ret
	case 0x0318: // WM_PRINTCLIENT
		if wParam != 0 {
			var client wapi.RECT
			if wapi.GetClientRect(hwnd, &client) {
				d.painter.fillRect(wParam, client, d.ideSearchFill())
			}
		}
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		return ret
	case 0x0014: // WM_ERASEBKGND
		if wParam != 0 {
			var client wapi.RECT
			if wapi.GetClientRect(hwnd, &client) {
				d.painter.fillRect(wParam, client, d.ideSearchFill())
			}
		}
		return 1
	}
	if msg == 0x0100 { // WM_KEYDOWN
		switch wParam {
		case vkEscape:
			if d.hwnd != 0 {
				wapi.SetFocus(d.hwnd)
			}
			return 0
		case vkReturn:
			s.broadcastDraft = nativeEditText(hwnd)
			d.sshBroadcastSend(true)
			return 0
		}
	}
	switch msg {
	case 0x0101, 0x0102, 0x0286, 0x0302, 0x0300, 0x0303: // 输入/粘贴/删除/清空/撤销
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		s.broadcastDraft = nativeEditText(hwnd)
		d.invalidate()
		return ret
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}
