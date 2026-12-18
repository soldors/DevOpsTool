package main

// ssh_snippet_modal_windows.go · SSH 命令片段的富编辑弹窗与变量填写弹窗。
//
// 两个弹窗都复用 ModalDialogFrame 底座（遮罩、卡片、首帧防闪白、原生 EDIT
// 子窗）。编辑弹窗新增「分组」「保存后自动回车」；变量弹窗为每个唯一变量
// 创建一个单行 EDIT，并实时预览展开后的命令。

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

const (
	sshSnippetModalW = 560
	sshSnippetModalH = 520
)

// sshSnippetVarsState 是变量填写弹窗打开期间的会话状态。
type sshSnippetVarsState struct {
	target    sshTargetPin
	snippet   sshSnippet
	sessionID int
	vars      []sshSnippetVar
	edits     []uintptr
	editRects []wapi.RECT
}

func (d *nativeWindow) openSSHSnippetModal(id string) {
	item := d.sshSnippetByID(id)
	if id != "" && item == nil {
		return
	}
	title := "新建命令片段"
	name, command, group, autoEnter := "", "", "", false
	if item != nil {
		title = "编辑命令片段"
		name, command, group, autoEnter = item.Name, item.Command, item.Group, item.AutoEnter
	}
	width, height := d.px(sshSnippetModalW), d.px(sshSnippetModalH)
	if !d.openModalFrame(modalSSHSnippet, title, width, height, func() {
		m := &d.modal
		px := d.px
		m.editRect = box(px(24), px(108), width-px(72), px(30))
		m.snippetGroupRect = box(px(24), px(170), width-px(48), px(30))
		m.snippetRect = box(px(24), px(232), width-px(48), px(128))
		m.snippetAutoChecked = autoEnter

		m.edit = d.createFlatEdit(m.hwnd, editAutoHScroll, flatEditUI)
		if m.edit != 0 {
			d.layoutFlatSingleLineEdit(m.edit, m.editRect, flatEditUI, 0)
			wapi.SendMessageW(m.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(name))))
		}
		m.snippetGroupEdit = d.createFlatEdit(m.hwnd, editAutoHScroll, flatEditUI)
		if m.snippetGroupEdit != 0 {
			d.layoutFlatSingleLineEdit(m.snippetGroupEdit, m.snippetGroupRect, flatEditUI, 0)
			wapi.SendMessageW(m.snippetGroupEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(group))))
		}
		m.snippetEdit = d.createFlatMultilineEdit(m.hwnd, xcc.WS_VSCROLL, flatEditCode)
		if m.snippetEdit != 0 {
			d.layoutFlatMultiLineEdit(m.snippetEdit, m.snippetRect)
			wapi.SendMessageW(m.snippetEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(strings.ReplaceAll(command, "\n", "\r\n")))))
		}
		for _, h := range []uintptr{m.edit, m.snippetGroupEdit, m.snippetEdit} {
			if h != 0 {
				editSubclass.Call(h, syscall.NewCallback(modalEditProc), 1, m.hwnd)
			}
		}
	}) {
		return
	}
	if !d.modal.open {
		return
	}
	d.modal.subtitle = "保存常用的终端输入"
	d.modal.okLabel = "保存"
	d.modal.validateOK = func(value string) string {
		if d.modal.edit == 0 {
			return ""
		}
		name := nativeEditText(d.modal.edit)
		command := nativeEditText(d.modal.snippetEdit)
		group := nativeEditText(d.modal.snippetGroupEdit)
		if strings.TrimSpace(name) == "" || strings.TrimSpace(command) == "" {
			return "请输入片段名称和 Shell 命令"
		}
		if !d.saveSSHSnippetFull(id, name, command, group, d.modal.snippetAutoChecked) {
			return "保存失败，请检查工作区存储"
		}
		return ""
	}
	for _, h := range []uintptr{d.modal.edit, d.modal.snippetGroupEdit, d.modal.snippetEdit} {
		if h != 0 {
			showWindowNative.Call(h, 5)
		}
	}
	if d.modal.edit != 0 {
		wapi.SetFocus(d.modal.edit)
	}
	if d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) paintSSHSnippetModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	m := &d.modal
	p.textLeft(dc, box(px(24), px(16), r.Right-px(64), px(24)), p.panelTitle, pal.Text, m.title)
	p.textLeft(dc, box(px(24), px(44), r.Right-px(48), px(18)), p.status, pal.Text3, m.subtitle)
	_ = r

	p.textLeft(dc, box(px(24), px(88), r.Right-px(48), px(18)), p.status, pal.Text2, "片段名称")
	d.paintFlatEdit(dc, m.editRect, pal)
	p.textLeft(dc, box(px(24), px(150), r.Right-px(48), px(18)), p.status, pal.Text2, "分组（可选）")
	d.paintFlatEdit(dc, m.snippetGroupRect, pal)
	p.textLeft(dc, box(px(24), px(212), r.Right-px(48), px(18)), p.status, pal.Text2, "Shell 命令")
	d.paintFlatEdit(dc, m.snippetRect, pal)

	// 自动回车复选框
	m.snippetAutoRect = box(px(24), px(372), r.Right-px(48), px(24))
	cb := box(px(24), px(376), px(14), px(14))
	aaStrokeRoundRect(dc, p, cb, px(3), pal.BorderStrong, 1)
	if m.snippetAutoChecked {
		aaFillRoundRect(dc, p, box(cb.Left+px(3), cb.Top+px(3), px(8), px(8)), px(2), pal.Accent)
	}
	p.textLeft(dc, box(px(46), px(372), r.Right-px(70), px(24)), p.body, pal.Text2, "保存后自动回车执行")
	p.textLeft(dc, box(px(24), px(400), r.Right-px(48), px(18)), p.status, pal.Text3,
		"支持 {{变量}} 与 {{变量:默认值}}（如 {{host:localhost}}）；重复变量自动合并。")

	if err := m.inlineErr; err != "" {
		p.textLeft(dc, box(px(24), px(424), r.Right-px(48), px(18)), p.status, pal.RedHard, err)
	}

	btnY := r.Bottom - px(52)
	drawCrispHLine(p, dc, 0, btnY-px(12), r.Right, pal.Border)
	m.okRect = box(r.Right-px(24)-px(100), btnY, px(100), px(34))
	m.noRect = box(m.okRect.Left-px(10)-px(84), btnY, px(84), px(34))
	if m.hover == 0 {
		aaFillRoundRect(dc, p, m.noRect, px(7), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, m.noRect, px(7), pal.Border, 1)
	p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消")
	okColor := pal.Accent
	if m.hover == 1 {
		okColor = blendColor(okColor, pal.Surface, 0.12)
	}
	aaFillRoundRect(dc, p, m.okRect, px(7), okColor)
	p.textCenter(dc, m.okRect, p.bodyStrong, themeWhite, "保存")
}

// sshSnippetModalClick 处理片段编辑弹窗的点击（保存/取消/自动回车）。
func (d *nativeWindow) sshSnippetModalClick(x, y int32) bool {
	m := &d.modal
	if inside(m.snippetAutoRect, x, y) {
		m.snippetAutoChecked = !m.snippetAutoChecked
		invalidatePopup(m.hwnd, nil)
		return true
	}
	if inside(m.okRect, x, y) {
		d.modalAccept()
		return true
	}
	if inside(m.noRect, x, y) || inside(m.closeRect, x, y) {
		d.closeModal()
		return true
	}
	return false
}

// sshSnippetVarsModalHeight 计算变量填写弹窗高度。
func (d *nativeWindow) sshSnippetVarsModalHeight(n int) int32 {
	px := d.px
	h := px(96) + int32(n)*px(54) + px(150)
	if h < px(300) {
		h = px(300)
	}
	return h
}

// sshSnippetVarsEditRect 是第 i 个变量输入框的外壳矩形（唯一几何来源）。
func (d *nativeWindow) sshSnippetVarsEditRect(i, n int, width int32) wapi.RECT {
	px := d.px
	_ = n
	y := px(104) + int32(i)*px(54)
	return box(px(24), y, width-px(48), px(30))
}

// sshSnippetVarsPreviewRect 返回预览区域矩形。
func (d *nativeWindow) sshSnippetVarsPreviewRect(n int, width, height int32) wapi.RECT {
	px := d.px
	top := px(104) + int32(n)*px(54) + px(8)
	bottom := height - px(70)
	if bottom-top < px(52) {
		bottom = top + px(52)
	}
	return box(px(24), top, width-px(48), bottom-top)
}

func (d *nativeWindow) openSSHSnippetVarsModal(snippet sshSnippet, sess *sshSession) {
	vars := sshSnippetParseTemplate(snippet.Command)
	if len(vars) == 0 {
		return
	}
	sessionID := 0
	if sess != nil {
		sessionID = sess.id
	}
	width := d.px(580)
	height := d.sshSnippetVarsModalHeight(len(vars))
	state := &sshSnippetVarsState{target: pinSSH(sess), snippet: snippet, sessionID: sessionID, vars: vars, edits: make([]uintptr, len(vars)), editRects: make([]wapi.RECT, len(vars))}
	title := "填写命令片段变量"
	subtitle := snippet.Name
	if sess != nil {
		if h := d.sshHostByID(sess.hostID); h != nil {
			subtitle += " · " + h.name + " · " + sshDisplayAddress(*h) + " · " + h.env.riskLabel()
		}
	}
	if strings.TrimSpace(snippet.Group) != "" {
		subtitle += " · " + snippet.Group
	}
	if !d.openModalFrame(modalSSHSnippetVars, title, width, height, func() {
		m := &d.modal
		m.snippetVars = state
		m.subtitle = subtitle
		for i := range vars {
			rect := d.sshSnippetVarsEditRect(i, len(vars), width)
			state.editRects[i] = rect
			edit := d.createFlatEdit(m.hwnd, editAutoHScroll, flatEditUI)
			state.edits[i] = edit
			if edit == 0 {
				continue
			}
			d.layoutFlatSingleLineEdit(edit, rect, flatEditUI, 0)
			wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(vars[i].Default))))
			editSubclass.Call(edit, syscall.NewCallback(modalEditProc), 1, m.hwnd)
		}
	}) {
		return
	}
	if !d.modal.open {
		return
	}
	d.modal.subtitle = subtitle
	for _, h := range state.edits {
		if h != 0 {
			showWindowNative.Call(h, 5)
		}
	}
	if len(state.edits) > 0 && state.edits[0] != 0 {
		wapi.SetFocus(state.edits[0])
	}
	if d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
}

// sshSnippetVarsValues 读取弹窗中各变量的当前值。
func (d *nativeWindow) sshSnippetVarsValues() map[string]string {
	values := map[string]string{}
	if d.modal.snippetVars == nil {
		return values
	}
	for i, v := range d.modal.snippetVars.vars {
		if i < len(d.modal.snippetVars.edits) && d.modal.snippetVars.edits[i] != 0 {
			values[v.Name] = nativeEditText(d.modal.snippetVars.edits[i])
		} else {
			values[v.Name] = v.Default
		}
	}
	return values
}

// sshSnippetVarsExpanded 返回按当前输入实时展开的命令。
func (d *nativeWindow) sshSnippetVarsExpanded() string {
	if d.modal.snippetVars == nil {
		return ""
	}
	return sshSnippetExpandTemplate(d.modal.snippetVars.snippet.Command, d.sshSnippetVarsValues())
}

func (d *nativeWindow) paintSSHSnippetVarsModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	m := &d.modal
	st := m.snippetVars
	if st == nil {
		return
	}
	p.textLeft(dc, box(px(24), px(16), r.Right-px(64), px(24)), p.panelTitle, pal.Text, m.title)
	p.textLeft(dc, box(px(24), px(44), r.Right-px(48), px(18)), p.status, pal.Text3, m.subtitle)
	for i, v := range st.vars {
		rect := d.sshSnippetVarsEditRect(i, len(st.vars), r.Right-r.Left)
		st.editRects[i] = rect
		p.textLeft(dc, box(rect.Left, rect.Top-px(18), rect.Right-rect.Left, px(18)), p.status, pal.Text2, v.Name)
		d.paintFlatEdit(dc, rect, pal)
	}
	preview := d.sshSnippetVarsPreviewRect(len(st.vars), r.Right-r.Left, r.Bottom-r.Top)
	aaFillRoundRect(dc, p, preview, px(7), pal.Surface2)
	aaStrokeRoundRect(dc, p, preview, px(7), pal.Border, 1)
	p.textLeft(dc, box(preview.Left+px(10), preview.Top+px(6), preview.Right-preview.Left-px(20), px(18)), p.status, pal.Text3, "命令预览")
	p.textWrapped(dc, box(preview.Left+px(10), preview.Top+px(26), preview.Right-preview.Left-px(20), preview.Bottom-preview.Top-px(30)),
		p.code, pal.Text, d.sshSnippetVarsExpanded())

	btnY := r.Bottom - px(52)
	drawCrispHLine(p, dc, 0, btnY-px(12), r.Right, pal.Border)
	m.altLabel = "填充到终端"
	m.altRect = box(px(24), btnY, px(120), px(34))
	if m.hover == 2 {
		aaFillRoundRect(dc, p, m.altRect, px(7), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, m.altRect, px(7), pal.Border, 1)
	p.textCenter(dc, m.altRect, p.bodyStrong, pal.Text2, "填充到终端")
	m.okRect = box(r.Right-px(24)-px(110), btnY, px(110), px(34))
	m.noRect = box(m.okRect.Left-px(10)-px(84), btnY, px(84), px(34))
	if m.hover == 0 {
		aaFillRoundRect(dc, p, m.noRect, px(7), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, m.noRect, px(7), pal.Border, 1)
	p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消")
	okColor := pal.Accent
	if m.hover == 1 {
		okColor = blendColor(okColor, pal.Surface, 0.12)
	}
	aaFillRoundRect(dc, p, m.okRect, px(7), okColor)
	p.textCenter(dc, m.okRect, p.bodyStrong, themeWhite, "直接执行")
}

// sshSnippetVarsClick 处理变量弹窗按钮点击。
func (d *nativeWindow) sshSnippetVarsClick(x, y int32) bool {
	m := &d.modal
	if m.snippetVars == nil {
		return false
	}
	switch {
	case inside(m.okRect, x, y):
		d.sshSnippetVarsAction(true)
		return true
	case inside(m.altRect, x, y):
		d.sshSnippetVarsAction(false)
		return true
	case inside(m.noRect, x, y) || inside(m.closeRect, x, y):
		d.closeModal()
		return true
	}
	return false
}

// sshSnippetVarsAction 以当前输入展开并填充/执行命令。必须在关闭弹窗前抓取
// 文本；关闭后焦点由 closeModal 归还终端。
func (d *nativeWindow) sshSnippetVarsAction(execute bool) {
	st := d.modal.snippetVars
	if st == nil {
		return
	}
	expanded := d.sshSnippetVarsExpanded()
	sessionID := st.sessionID
	d.closeModal()
	sess := st.target.resolve(d)
	if sessionID != 0 && (sess == nil || sess.id != sessionID) {
		d.setToast("原目标已断开或重连，未发送")
		return
	}
	d.sshSnippetSend(sess, expanded, execute)
}
