package main

import (
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type hostKeyView struct {
	modalText
	d      *nativeWindow
	prompt hostKeyPrompt
}

func (d *nativeWindow) presentHostKey() {
	if !d.hasModalOwner() {
		return
	}
	// A delayed handshake must not discard an unrelated draft or confirm.
	if d.activeModalHWND() != 0 {
		d.rejectHostKey()
		d.setToast("当前有其他对话框，已取消连接，请关闭后重试")
		return
	}
	if !d.openHostKeyModal() {
		d.rejectHostKey()
		d.setToast("无法打开主机指纹确认窗口，已取消连接")
	}
}

func (d *nativeWindow) openHostKeyModal() bool {
	pr := d.app.ssh.prompt
	if !pr.open || d.hwnd == 0 {
		return false
	}
	title := "确认主机指纹"
	if pr.changed {
		title = "主机指纹已变化（已阻断）"
	}
	v := &hostKeyView{d: d, prompt: pr}
	return d.openWinUIModal(modalHostKey, title, 560, 356, v, func() {
		// Accept/cancel clears the prompt before closing. Only an outstanding
		// matching request can be rejected by an Esc or title-bar close.
		if d.app.ssh.prompt == pr {
			d.rejectHostKey()
		}
	})
}

const (
	hostKeyReject host.CommandID = iota + 1
	hostKeyAccept
)

type hostKeyButton struct {
	cmd   host.CommandID
	rect  gfx.Rect
	label string
	style widget.Style
}

func hostKeyButtons(changed bool, right, bottom int32, px func(int32) int32) []hostKeyButton {
	r := dialogBox(right-px(116), bottom-px(48), px(96), px(32))
	if changed {
		return []hostKeyButton{{hostKeyReject, r, "知道了", 0}}
	}
	return []hostKeyButton{
		{hostKeyReject, dialogBox(r.Left-px(88), r.Top, px(80), px(32)), "取消", 0},
		{hostKeyAccept, r, "接受", widget.Primary},
	}
}

func (v *hostKeyView) Draw(f *host.Frame) {
	b, c, px, pr := f.Bounds, f.Theme, f.Px, v.prompt
	left, right, y := b.Left+px(20), b.Right-px(20), b.Top+px(12)
	prop := func(label, value string) {
		f.Text(dialogBox(left, y, px(62), px(24)), gfx.FontBody, c.Muted, label, gfx.AlignLeft)
		f.Text(dialogBox(left+px(64), y, right-left-px(64), px(24)), gfx.FontMono, c.Text, value, gfx.AlignLeft)
		y += px(26)
	}
	prop("主机", pr.host+":"+pr.port)
	prop("算法", pr.algorithm)
	f.Text(dialogBox(left, y, right-left, px(24)), gfx.FontBody, c.Muted, "SHA256 指纹", gfx.AlignLeft)
	block := gfx.Rect{Left: left, Top: y + px(27), Right: right, Bottom: b.Bottom - px(122)}
	widget.Panel(f, block, px(8), c.Border, c.Panel)
	view := gfx.Rect{Left: left + px(10), Top: block.Top + px(8), Right: right - px(6), Bottom: block.Bottom - px(6)}
	v.drawWrapped(f, view, gfx.FontMono, func(width int32, measure func(string) int32) []string {
		return wrapFingerprint(pr.fingerprint, width, measure)
	})
	hint, ink := "首次连接此主机。请核对指纹后决定是否信任。", c.Muted
	if pr.changed {
		hint, ink = "服务器密钥与已记录不一致，连接被阻断；需独立人工验证，不提供就地接受。", c.Danger
	}
	f.Fonts.Font(gfx.FontBody).DrawWrapped(f.DC, dialogBox(left, block.Bottom+px(8), right-left, px(58)), ink, hint)
	for _, button := range hostKeyButtons(pr.changed, b.Right, b.Bottom, px) {
		dialogButton(f, button.cmd, button.rect, button.label, button.style)
	}
}

func (v *hostKeyView) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if v.d.modal.winuiWin != w || v.d.app.ssh.prompt != v.prompt {
		return
	}
	switch cmd {
	case hostKeyReject:
		v.d.rejectHostKey()
	case hostKeyAccept:
		if !v.prompt.changed {
			v.d.confirmHostKey()
		}
	}
}

// wrapFingerprint 把指纹按字符宽度切成多行（保留完整内容，不截断）。
func wrapFingerprint(fp string, maxW int32, measure func(string) int32) []string {
	fp = strings.TrimSpace(fp)
	if fp == "" {
		return nil
	}
	if maxW <= 0 {
		return []string{fp}
	}
	return wrapTextByMeasure(fp, maxW, false, measure)
}
