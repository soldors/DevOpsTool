package main

// ssh_hostkey_modal_windows.go · 「确认主机指纹」统一模态弹窗。
//
// 旧实现是把整个 SSH 工作区抹成灰底再自绘一张卡片：底层被覆盖、侧栏原生搜索
// EDIT 暴露成左上角灰色残框、指纹超宽时被裁剪成省略号、状态栏文案语义不通。
// 现改为与「新建数据库连接 / 新建 SSH 主机」完全同源的 ModalDialogFrame：
// 半透明遮罩保留底层工作区、居中圆角卡片、标题分隔线 + 右上 ×、Esc 取消。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// hostKeyModalWidth 返回指纹确认卡片宽度。
func (d *nativeWindow) hostKeyModalWidth() int32 { return d.px(560) }

// hostKeyModalHeight 返回指纹确认卡片高度（含指纹块与按钮）。
func (d *nativeWindow) hostKeyModalHeight() int32 { return d.px(356) }

// openHostKeyModal 打开指纹确认模态（改版后唯一入口）。
func (d *nativeWindow) openHostKeyModal() bool {
	pr := d.app.ssh.prompt
	if !pr.open {
		return false
	}
	if d.hwnd == 0 || !ensureModalClass(d.instance) {
		return false // 无窗口（纯逻辑测试）：仅保留状态
	}
	title := "确认主机指纹"
	if pr.changed {
		title = "主机指纹已变化（已阻断）"
	}
	ok := d.openModalFrame(modalHostKey, title, d.hostKeyModalWidth(), d.hostKeyModalHeight(), nil)
	if !ok {
		return false
	}
	// 打开即隐藏底层侧栏原生搜索框，消除左上角幽灵残框。
	d.hideSidebarFilterEdits()
	wapi.SetForegroundWindow(d.modal.hwnd)
	return true
}

// paintHostKeyModal 绘制指纹确认卡片内容（底色/圆角/× 由 paintModal 统一负责）。
func (d *nativeWindow) paintHostKeyModal(dc uintptr, r wapi.RECT) {
	p, c, pal, px := d.painter, d.painter.col(), d.ws(), d.px
	pr := d.app.ssh.prompt
	m := &d.modal

	// 标题 + 分隔线（× 由 paintModal 统一绘制）。
	p.textLeft(dc, box(px(24), px(18), r.Right-px(72), px(30)), p.panelTitle, pal.Text, m.title)
	drawCrispHLine(p, dc, px(20), m.sshHeaderH, r.Right-px(20), pal.Border)

	y := m.sshHeaderH + px(16)
	prop := func(k, v string) {
		p.textLeft(dc, box(px(24), y, px(84), px(22)), p.table, pal.Text2, k)
		p.textLeft(dc, box(px(24)+px(88), y, r.Right-px(48)-px(88), px(22)), p.code, pal.Text, v)
		y += px(26)
	}
	prop("主机", pr.host+":"+pr.port)
	prop("算法", pr.algorithm)

	// 指纹独立等宽浅底区块：完整显示（必要时换行），绝不用省略号截断。
	y += px(6)
	p.textLeft(dc, box(px(24), y, r.Right-px(48), px(18)), p.table, pal.Text2, "SHA256 指纹")
	y += px(22)
	blockW := r.Right - px(48)
	blockH := px(76)
	block := box(px(24), y, blockW, blockH)
	aaFillRoundRect(dc, p, block, px(8), pal.Surface2)
	aaStrokeRoundRect(dc, p, block, px(8), pal.Border, 1)
	lines := wrapFingerprint(pr.fingerprint, blockW-px(20), func(s string) int32 {
		return textWidth(dc, p.code, s)
	})
	ly := block.Top + px(8)
	for _, line := range lines {
		if ly+px(18) > block.Bottom {
			break
		}
		p.textLeft(dc, box(block.Left+px(10), ly, blockW-px(20), px(18)), p.code, pal.Text, line)
		ly += px(18)
	}
	y = block.Bottom + px(12)

	hint := "首次连接此主机。请核对指纹后决定是否信任。"
	ink := pal.Text3
	if pr.changed {
		hint = "服务器密钥与已记录不一致，连接被阻断；需独立人工验证，不提供就地接受。"
		ink = pal.RedHard
	}
	p.textWrapped(dc, box(px(24), y, r.Right-px(48), px(40)), p.table, ink, hint)

	// Footer 按钮：取消（左）/ 接受（右，仅首次连接）。
	footerTop := m.height - m.sshFooterH
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	btnY := footerTop + (m.sshFooterH-px(32))/2
	m.sshFooterBtns = map[string]wapi.RECT{}
	if pr.changed {
		okR := box(r.Right-px(24)-px(96), btnY, px(96), px(32))
		drawSecondaryButton(dc, p, c, okR, "知道了", true, d.hoverIn(okR))
		m.sshFooterBtns["ok"] = okR
		// 唯一出口即「关闭」：沿用既有 hostkey-reject 动作语义。
		d.hits.addFocus(okR, act("hostkey-reject", "", 0), "关闭")
		return
	}
	acceptR := box(r.Right-px(24)-px(96), btnY, px(96), px(32))
	p.roundRect(dc, acceptR, px(radiusControl), c.Primary)
	p.textCenter(dc, acceptR, p.bodyStrong, c.PrimaryText, "接受")
	m.sshFooterBtns["accept"] = acceptR
	d.hits.addFocus(acceptR, act("hostkey-confirm", "", 0), "接受指纹")
	cancelR := box(acceptR.Left-px(8)-px(80), btnY, px(80), px(32))
	drawSecondaryButton(dc, p, c, cancelR, "取消", true, d.hoverIn(cancelR))
	m.sshFooterBtns["cancel"] = cancelR
	d.hits.addFocus(cancelR, act("hostkey-reject", "", 0), "取消")
}

// wrapFingerprint 把指纹按字符宽度切成多行（保留完整内容，不截断）。
func wrapFingerprint(fp string, maxW int32, measure func(string) int32) []string {
	fp = strings.TrimSpace(fp)
	if fp == "" {
		return nil
	}
	if maxW <= 0 || measure(fp) <= maxW {
		return []string{fp}
	}
	runes := []rune(fp)
	var out []string
	start := 0
	for i := 1; i <= len(runes); i++ {
		if measure(string(runes[start:i])) > maxW {
			out = append(out, string(runes[start:i-1]))
			start = i - 1
		}
	}
	if start < len(runes) {
		out = append(out, string(runes[start:]))
	}
	return out
}

// hostKeyModalClick 处理指纹确认卡片的按钮点击。
func (d *nativeWindow) hostKeyModalClick(x, y int32) bool {
	m := &d.modal
	if r, ok := m.sshFooterBtns["accept"]; ok && inside(r, x, y) {
		d.closeModal()
		d.confirmHostKey()
		return true
	}
	for _, key := range []string{"cancel", "ok"} {
		if r, ok := m.sshFooterBtns[key]; ok && inside(r, x, y) {
			d.closeModal()
			d.rejectHostKey()
			return true
		}
	}
	return false
}
