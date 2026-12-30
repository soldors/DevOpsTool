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
