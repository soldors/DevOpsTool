package main

// D18/D19 · SSH 终端与 SFTP 文件抽屉绘制：主机上下文、连接/断开/重连、终端输出、
// 命令输入；文件抽屉含目录浏览、上级/刷新、下载进度与错误。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) paintSSH(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	s := &d.app.ssh
	status := "会话已断开"
	if s.online {
		status = "模拟会话已连接"
	}
	y := d.moduleContext(dc, r, "worker-staging-01", "ops@worker.example:22 · 经 bastion-staging")
	// 工具栏
	bx := r.Left + px(20)
	// 状态徽标
	drawMiniBadge(dc, p, c, box(bx, y+px(13), px(126), px(22)), status, condU32(s.online, c.Success, c.Muted))
	bx += px(138)
	// 断开 / 重连
	toggleLabel := "断开会话"
	if !s.online {
		toggleLabel = "重新连接"
	}
	togR := box(bx, y+px(10), px(96), px(28))
	drawSecondaryButton(dc, p, c, togR, toggleLabel, true, d.hoverIn(togR))
	d.hits.addFocus(togR, act("ssh-toggle", "", 0), toggleLabel)
	bx += px(104)
	clearR := box(bx, y+px(10), px(72), px(28))
	drawSecondaryButton(dc, p, c, clearR, "清屏", true, d.hoverIn(clearR))
	d.hits.addFocus(clearR, act("ssh-clear", "", 0), "清屏")
	bx += px(104)
	// SFTP 抽屉开关
	sftpR := box(bx, y+px(10), px(116), px(28))
	sftpLabel := "打开文件"
	if s.sftpOpen {
		sftpLabel = "收起文件"
	}
	drawSecondaryButton(dc, p, c, sftpR, sftpLabel, true, d.hoverIn(sftpR))
	d.hits.addFocus(sftpR, act("sftp-toggle", "", 0), sftpLabel)
	y += px(48)
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)

	contentBottom := r.Bottom - px(16)
	// SFTP 抽屉在右侧
	termRight := r.Right - px(20)
	if s.sftpOpen {
		drawW := px(320)
		sftpRect := box(r.Right-px(20)-drawW, y+px(12), drawW, contentBottom-y-px(12))
		termRight = sftpRect.Left - px(16)
		d.paintSFTP(dc, sftpRect)
	}
	// 终端区
	termR := box(r.Left+px(20), y+px(12), termRight-(r.Left+px(20)), contentBottom-y-px(12))
	p.roundRect(dc, termR, px(radiusPanel), c.Canvas)
	p.roundFrame(dc, termR, px(radiusPanel), c.Border, 1)
	// 输出
	lineH := px(22)
	ly := termR.Top + px(10)
	maxLines := int((termR.Bottom - termR.Bottom + termR.Bottom - termR.Top - px(52)) / lineH)
	start := 0
	if len(s.lines) > maxLines && maxLines > 0 {
		start = len(s.lines) - maxLines
	}
	for _, ln := range s.lines[start:] {
		if ly+lineH > termR.Bottom-px(40) {
			break
		}
		p.textLeft(dc, box(termR.Left+px(14), ly, termR.Right-termR.Left-px(28), lineH), p.code, sshTone(c, ln.tone), ln.value)
		ly += lineH
	}
	// 输入行
	inR := box(termR.Left+px(12), termR.Bottom-px(38), termR.Right-termR.Left-px(24), px(28))
	p.textLeft(dc, box(inR.Left, inR.Top, px(130), inR.Bottom-inR.Top), p.code, c.Accent, "ops@worker:~$")
	promptW := textWidth(dc, p.code, "ops@worker:~$")
	inputBox := box(inR.Left+promptW+px(8), inR.Top, inR.Right-inR.Left-promptW-px(16), inR.Bottom-inR.Top)
	p.roundRect(dc, inputBox, px(radiusControl), c.Rail)
	p.roundFrame(dc, inputBox, px(radiusControl), c.Border, 1)
	txt := s.input
	col := c.Text
	if txt == "" {
		txt, col = "输入 help", c.Muted
	}
	p.textLeft(dc, box(inputBox.Left+px(8), inputBox.Top, inputBox.Right-inputBox.Left-px(14), inputBox.Bottom-inputBox.Top), p.code, col, txt)
	d.hits.addFocus(inputBox, act("ssh-input", "", 0), "命令输入")
}

func sshTone(c colorToken, tone string) uint32 {
	switch tone {
	case "quiet":
		return c.DisabledText
	case "muted":
		return c.Muted
	case "good":
		return c.Success
	case "danger":
		return c.Danger
	}
	return c.Text
}

func (d *nativeWindow) paintSFTP(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	s := &d.app.ssh
	p.roundRect(dc, r, px(radiusPanel), c.Panel)
	p.roundFrame(dc, r, px(radiusPanel), c.Border, 1)
	// 标题
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(8), px(120), px(22)), p.panelTitle, c.Text, "文件传输")
	// 上级 + 刷新
	upR := box(r.Right-px(72), r.Top+px(9), px(24), px(22))
	if d.hoverIn(upR) {
		p.roundRect(dc, upR, px(4), c.Hover)
	}
	drawChevron(dc, p, (upR.Left+upR.Right)/2, (upR.Top+upR.Bottom)/2, px(4), false, c.Muted)
	d.hits.add(upR, act("sftp-up", "", 0), "上级目录")
	refreshR := box(r.Right-px(42), r.Top+px(9), px(24), px(22))
	if d.hoverIn(refreshR) {
		p.roundRect(dc, refreshR, px(4), c.Hover)
	}
	drawRefreshGlyph(dc, p, box(refreshR.Left+px(5), refreshR.Top+px(4), px(14), px(14)), c.Muted)
	d.hits.add(refreshR, act("sftp-refresh", "", 0), "刷新")
	// 路径
	pathR := box(r.Left+px(14), r.Top+px(38), r.Right-r.Left-px(28), px(26))
	p.roundRect(dc, pathR, px(radiusControl), c.Raised)
	p.textLeft(dc, box(pathR.Left+px(8), pathR.Top, pathR.Right-pathR.Left-px(14), pathR.Bottom-pathR.Top), p.code, c.Muted, s.sftpPath)
	// 文件列表
	ly := pathR.Bottom + px(8)
	rowH := px(32)
	for i, e := range s.sftpEntries {
		rowR := box(r.Left+px(10), ly, r.Right-r.Left-px(20), rowH)
		if d.hoverIn(rowR) {
			p.roundRect(dc, rowR, px(4), c.Hover)
		}
		if e.isDir {
			drawFolderGlyph(dc, p, box(rowR.Left+px(8), rowR.Top+px(9), px(14), px(14)), c.Warning)
			p.textLeft(dc, box(rowR.Left+px(30), rowR.Top, rowR.Right-rowR.Left-px(110), rowH), p.code, c.Text, e.name+"/")
		} else {
			drawFileGlyph(dc, p, box(rowR.Left+px(8), rowR.Top+px(9), px(14), px(14)), c.Muted)
			p.textLeft(dc, box(rowR.Left+px(30), rowR.Top, rowR.Right-rowR.Left-px(160), rowH), p.code, c.Text, e.name)
			p.textRight(dc, box(rowR.Right-px(150), rowR.Top, px(50), rowH), p.status, c.Muted, formatBytes(e.size))
			dl := box(rowR.Right-px(90), rowR.Top+px(5), px(80), px(22))
			drawSecondaryButton(dc, p, c, dl, "下载", true, d.hoverIn(dl))
			d.hits.add(dl, act2("sftp-download", e.name, ""), "下载 "+e.name)
		}
		d.hits.add(rowR, act2("sftp-row", e.name, ""), e.name)
		ly += rowH
		_ = i
	}
	// 传输进度
	if s.sftpTrans != nil {
		t := s.sftpTrans
		pr := box(r.Left+px(12), r.Bottom-px(64), r.Right-r.Left-px(24), px(52))
		p.roundRect(dc, pr, px(radiusControl), c.Raised)
		if t.err != "" {
			p.textLeft(dc, box(pr.Left+px(10), pr.Top+px(6), pr.Right-pr.Left-px(20), px(20)), p.table, c.Danger, "下载失败："+t.err)
		} else {
			p.textLeft(dc, box(pr.Left+px(10), pr.Top+px(6), pr.Right-pr.Left-px(110), px(20)), p.table, c.Text, "正在下载 "+t.name)
			p.textRight(dc, box(pr.Left, pr.Top+px(6), pr.Right-pr.Left-px(10), px(20)), p.table, c.Muted, fmt.Sprintf("%d%%", int(t.progress*100)))
			bar := box(pr.Left+px(10), pr.Top+px(30), pr.Right-pr.Left-px(80), px(8))
			p.roundRect(dc, bar, 4, c.Border)
			fill := box(bar.Left, bar.Top, int32(float64(bar.Right-bar.Left)*t.progress), 8)
			if fill.Right > fill.Left {
				p.roundRect(dc, fill, 4, c.Accent)
			}
			cancel := box(pr.Right-px(66), pr.Top+px(26), px(56), px(22))
			drawSecondaryButton(dc, p, c, cancel, "取消", true, d.hoverIn(cancel))
			d.hits.add(cancel, act("sftp-cancel", "", 0), "取消下载")
		}
	}
}

func drawRefreshGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	p.roundFrame(dc, box(cx-6, cy-6, 12, 12), 6, color, 1)
	p.stroke(dc, cx+2, cy-6, cx+6, cy-4, color)
}

func drawFolderGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.roundFrame(dc, box(r.Left, r.Top+3, r.Right-r.Left, r.Bottom-r.Top-4), 2, color, 1)
	p.hLine(dc, r.Left+2, r.Top+3, 5, color)
}

func formatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

var _ = strings.TrimSpace
var _ = wapi.RECT{}
