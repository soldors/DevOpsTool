package main

// P33 · SSH 命令片段编辑 WinUI 视图（modalSSHSnippet）。
// 复用 host.Edit（名称/分组单行，命令多行等宽 Monospace 且 Submit: 0），
// 保存前同步原生最新文本并复用 saveSSHSnippetFull；变量输入弹窗 modalSSHSnippetVars 不在此改造。
// 编辑器只负责保存，不向会话发送任何字节；AutoEnter 仅由原片段使用流程消费。

import (
	"strings"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

const (
	p33SnippetCmdSave host.CommandID = 3401 + iota
	p33SnippetCmdCancel
	p33SnippetCmdAutoEnter

	p33SnippetCmdNameError  = 1
	p33SnippetCmdGroupError = 2
	p33SnippetCmdCmdError   = 3
)

type winuiSSHSnippetView struct {
	d   *nativeWindow
	win *host.Window

	editID    string     // 原片段 ID；空串表示新建
	orig      sshSnippet // 打开时原片段快照，编辑态用于拒绝覆盖已删除/替换片段
	nameEdit  host.Edit
	groupEdit host.Edit
	cmdEdit   host.Edit
	autoEnter bool

	errMsg   string
	errField int
	closed   bool
	saved    bool

	// 布局外壳矩形（Draw 刷新，物理像素；测试与原生 HWND 匹配共用）。
	subtitleR  gfx.Rect
	nameShell  gfx.Rect
	groupShell gfx.Rect
	cmdShell   gfx.Rect
	autoR      gfx.Rect
	hintR      gfx.Rect
	errR       gfx.Rect
	cancelR    gfx.Rect
	okR        gfx.Rect
}

func (d *nativeWindow) openWinUISSHSnippetModal(id string) {
	item := d.sshSnippetByID(id)
	if id != "" && item == nil {
		return
	}
	title := "新建命令片段"
	orig := sshSnippet{}
	name, command, group := "", "", ""
	autoEnter := false
	if item != nil {
		title = "编辑命令片段"
		orig = *item
		name, command, group, autoEnter = item.Name, item.Command, item.Group, item.AutoEnter
	}
	st := &winuiSSHSnippetView{
		d:         d,
		editID:    id,
		orig:      orig,
		autoEnter: autoEnter,
	}
	st.nameEdit = host.Edit{
		Value: name, Placeholder: "片段名称", Submit: p33SnippetCmdSave, Cancel: 0,
	}
	st.groupEdit = host.Edit{
		Value: group, Placeholder: "分组（可选）", Submit: p33SnippetCmdSave, Cancel: 0,
	}
	st.cmdEdit = host.Edit{
		Value: command, Placeholder: "Shell 命令，支持 {{变量}} 与 {{变量:默认值}}",
		Submit: 0, Cancel: 0, Multiline: true, Monospace: true,
	}
	st.nameEdit.RequestFocus()
	if !d.openWinUIModal(modalSSHSnippet, title, sshSnippetModalW, sshSnippetModalH, st, func() {
		st.closeView()
		// 沿用原 closeModal 片段关闭还焦逻辑：仅当主窗仍存在且目标会话仍是
		// 当前已连接会话时恢复 SSH 视口焦点；只还焦不发命令，主窗/会话销毁不误还焦。
		if d.app != nil {
			if sess := d.app.ssh.activeSession(); sess != nil && sess.status == sshConnected &&
				!d.closed && d.hwnd != 0 && wapi.IsWindow(d.hwnd) && d.sshSessionByID(sess.id) == sess {
				d.sshTermFocusViewport(sess)
			}
		}
	}) {
		st.closeView()
		return
	}
	st.win = d.modal.winuiWin
	d.modal.sshSnippetUI = st
}

func (st *winuiSSHSnippetView) closeView() {
	if st == nil || st.closed {
		return
	}
	st.closed = true
	if st.d != nil && st.d.modal.sshSnippetUI == st {
		st.d.modal.sshSnippetUI = nil
	}
	st.nameEdit.Value = ""
	st.groupEdit.Value = ""
	st.cmdEdit.Value = ""
	st.win = nil
	st.d = nil
}

// nativeEditHandles 返回名称、分组、命令三个原生 EDIT HWND（按各字段外壳中心匹配）。
// 原生句柄由 host 按子窗口归属与回收，这里只借读最新原生文本，不持有也不销毁句柄。
func (st *winuiSSHSnippetView) nativeEditHandles() (nameH, groupH, cmdH uintptr) {
	if st == nil || st.d == nil || st.d.hwnd == 0 || st.closed {
		return 0, 0, 0
	}
	mh, _, _ := getWindow.Call(st.d.hwnd, 6) // GW_ENABLEDPOPUP
	if mh == 0 || mh == st.d.hwnd {
		return 0, 0, 0
	}
	cls, _ := windows.UTF16PtrFromString("EDIT")
	findProc := user32.NewProc("FindWindowExW")
	s2cProc := user32.NewProc("ScreenToClient")
	var prev uintptr
	for i := 0; i < 64; i++ {
		h, _, _ := findProc.Call(mh, prev, uintptr(unsafe.Pointer(cls)), 0)
		if h == 0 {
			break
		}
		prev = h
		var r wapi.RECT
		if !wapi.GetWindowRect(h, &r) {
			continue
		}
		pt := wapi.POINT{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
		s2cProc.Call(mh, uintptr(unsafe.Pointer(&pt)))
		p := gfx.Point{X: pt.X, Y: pt.Y}
		inRect := func(b gfx.Rect) bool {
			return p.X >= b.Left && p.X < b.Right && p.Y >= b.Top && p.Y < b.Bottom
		}
		switch {
		case nameH == 0 && inRect(st.nameShell):
			nameH = h
		case groupH == 0 && inRect(st.groupShell):
			groupH = h
		case cmdH == 0 && inRect(st.cmdShell):
			cmdH = h
		}
	}
	return nameH, groupH, cmdH
}

// syncFromNative 在保存前吸一次原生 EDIT 最新文本（按钮点击/回车时焦点可能未离开 EDIT）。
func (st *winuiSSHSnippetView) syncFromNative() {
	nameH, groupH, cmdH := st.nativeEditHandles()
	if nameH != 0 {
		st.nameEdit.Value = nativeEditText(nameH)
	}
	if groupH != 0 {
		st.groupEdit.Value = nativeEditText(groupH)
	}
	if cmdH != 0 {
		st.cmdEdit.Value = nativeEditText(cmdH)
	}
}

func (st *winuiSSHSnippetView) focusField(field int, w *host.Window) {
	if st == nil {
		return
	}
	var target *host.Edit
	switch field {
	case p33SnippetCmdCmdError:
		target = &st.cmdEdit
	case p33SnippetCmdGroupError:
		target = &st.groupEdit
	default:
		target = &st.nameEdit
	}
	target.RequestFocus()
	nameH, groupH, cmdH := st.nativeEditHandles()
	h := nameH
	if field == p33SnippetCmdGroupError {
		h = groupH
	} else if field == p33SnippetCmdCmdError {
		h = cmdH
	}
	if h != 0 {
		wapi.SetFocus(h)
	}
	if w == nil {
		w = st.win
	}
	if w != nil {
		w.Invalidate()
	}
}

func (st *winuiSSHSnippetView) fail(msg string, field int, w *host.Window) {
	st.errMsg = msg
	st.errField = field
	st.focusField(field, w)
}

func (st *winuiSSHSnippetView) saveDraft(w *host.Window) {
	if st == nil || st.closed || st.saved || st.d == nil || st.d.modal.sshSnippetUI != st {
		return
	}
	st.syncFromNative()
	name, command, group := st.nameEdit.Value, st.cmdEdit.Value, st.groupEdit.Value
	if strings.TrimSpace(name) == "" {
		st.fail("请输入片段名称和 Shell 命令", p33SnippetCmdNameError, w)
		return
	}
	if strings.TrimSpace(command) == "" {
		st.fail("请输入片段名称和 Shell 命令", p33SnippetCmdCmdError, w)
		return
	}
	if st.editID != "" {
		cur := st.d.sshSnippetByID(st.editID)
		if cur == nil || *cur != st.orig {
			st.fail("原片段已被删除或修改，请关闭后重试", p33SnippetCmdCmdError, w)
			return
		}
	}
	if !st.d.saveSSHSnippetFull(st.editID, name, command, group, st.autoEnter) {
		st.fail("保存失败，请检查工作区存储", p33SnippetCmdNameError, w)
		return
	}
	st.saved = true
	st.errMsg = ""
	if w != nil {
		w.Close()
	} else if st.d.modal.winuiWin != nil {
		st.d.modal.winuiWin.Close()
	} else {
		st.d.closeModal()
	}
}

func (st *winuiSSHSnippetView) Draw(f *host.Frame) {
	if st == nil || st.closed || f == nil {
		return
	}
	b, c, px := f.Bounds, f.Theme, f.Px
	f.Fill(b, c.CardSurface)
	left, right := b.Left+px(24), b.Right-px(24)
	if right < left {
		right = left
	}

	st.subtitleR = gfx.Rect{Left: left, Top: b.Top + px(6), Right: right, Bottom: b.Top + px(26)}
	btnH := px(32)
	btnY := b.Bottom - px(44)
	if btnY < b.Top+px(120) {
		btnY = b.Top + px(120)
	}
	st.errR = gfx.Rect{Left: left, Top: btnY - px(26), Right: right, Bottom: btnY - px(4)}
	st.hintR = gfx.Rect{Left: left, Top: btnY - px(48), Right: right, Bottom: btnY - px(28)}
	st.autoR = gfx.Rect{Left: left, Top: btnY - px(76), Right: right, Bottom: btnY - px(50)}

	nameTop := b.Top + px(50)
	st.nameShell = gfx.Rect{Left: left, Top: nameTop, Right: right, Bottom: nameTop + px(30)}
	groupTop := b.Top + px(106)
	st.groupShell = gfx.Rect{Left: left, Top: groupTop, Right: right, Bottom: groupTop + px(30)}
	cmdTop := b.Top + px(162)
	st.cmdShell = gfx.Rect{Left: left, Top: cmdTop, Right: right, Bottom: st.autoR.Top - px(6)}
	// 极端矮窗下宁可收缩命令框，也绝不下压 autoR/底栏按钮造成重叠。
	if st.cmdShell.Bottom <= st.cmdShell.Top {
		st.cmdShell.Bottom = st.cmdShell.Top + 1
	}

	// 底栏取消/保存在窄窗按比例收缩，始终不重叠且不越出 [left,right]。
	room := right - left
	cancelW, okW, gap := px(84), px(100), px(10)
	if need := cancelW + okW + gap; need > room && need > 0 {
		if room <= gap {
			gap = 0
			cancelW = room / 2
			okW = room - cancelW
		} else {
			avail := room - gap
			cancelW = avail * cancelW / need
			okW = avail - cancelW
		}
	}
	st.okR = gfx.Rect{Left: right - okW, Top: btnY, Right: right, Bottom: btnY + btnH}
	st.cancelR = gfx.Rect{Left: st.okR.Left - gap - cancelW, Top: btnY, Right: st.okR.Left - gap, Bottom: btnY + btnH}

	f.WithClip(st.subtitleR, func() {
		f.Text(st.subtitleR, gfx.FontSub, c.Muted, "保存常用的终端输入", gfx.AlignLeft)
	})
	f.Text(gfx.Rect{Left: left, Top: b.Top + px(30), Right: right, Bottom: b.Top + px(48)}, gfx.FontSub, c.Text, "片段名称", gfx.AlignLeft)
	f.Text(gfx.Rect{Left: left, Top: b.Top + px(86), Right: right, Bottom: b.Top + px(104)}, gfx.FontSub, c.Text, "分组（可选）", gfx.AlignLeft)
	f.Text(gfx.Rect{Left: left, Top: b.Top + px(142), Right: right, Bottom: b.Top + px(160)}, gfx.FontSub, c.Text, "Shell 命令", gfx.AlignLeft)

	// 按 Tab 顺序依次登记：名称 → 分组 → 命令 → 自动回车 → 取消 → 保存。
	_, _ = widget.TextField(f, f.ID(4431), &st.nameEdit, st.nameShell)
	_, _ = widget.TextField(f, f.ID(4432), &st.groupEdit, st.groupShell)
	_, _ = widget.TextField(f, f.ID(4433), &st.cmdEdit, st.cmdShell)
	widget.CheckBox(f, f.ID(4434), p33SnippetCmdAutoEnter, st.autoR, "保存后自动回车执行", st.autoEnter, false)

	f.WithClip(st.hintR, func() {
		f.Text(st.hintR, gfx.FontSub, c.Muted,
			"支持 {{变量}} 与 {{变量:默认值}}（如 {{host:localhost}}）；重复变量自动合并。", gfx.AlignLeft)
	})
	if st.errMsg != "" {
		f.WithClip(st.errR, func() {
			f.Text(st.errR, gfx.FontSub, c.Danger, st.errMsg, gfx.AlignLeft)
		})
	}

	dialogButton(f, p33SnippetCmdCancel, st.cancelR, "取消", 0)
	dialogButton(f, p33SnippetCmdSave, st.okR, "保存", widget.Primary)
}

func (st *winuiSSHSnippetView) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if st == nil || st.closed || st.d == nil || st.d.modal.sshSnippetUI != st {
		return
	}
	switch cmd {
	case p33SnippetCmdSave:
		st.saveDraft(w)
	case p33SnippetCmdCancel:
		if w != nil {
			w.Close()
		} else if st.d.modal.winuiWin != nil {
			st.d.modal.winuiWin.Close()
		} else {
			st.d.closeModal()
		}
	case p33SnippetCmdAutoEnter:
		st.autoEnter = !st.autoEnter
		if w != nil {
			w.Invalidate()
		}
	}
}
