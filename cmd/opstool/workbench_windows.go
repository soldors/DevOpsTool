package main

import (
	"fmt"
	"time"

	"github.com/twgh/xcgui/wapi"
)

const (
	workspaceRail    = 0x0f1927
	workspaceCard    = 0x172538
	workspaceTabs    = 0x101a28
	workspacePanel   = 0x151f2f
	workspaceCurrent = 0x1c304a
	workspaceSuccess = 0x62d6ac
	workspaceWarning = 0xffca7f
)

type workbenchLayout struct {
	sidebar, tabs, toolbar, editor, diagnostics, footer wapi.RECT
}

type probeResult struct {
	delivered int
	elapsed   time.Duration
	complete  bool
}

func box(x, y, width, height int32) wapi.RECT {
	return wapi.RECT{Left: x, Top: y, Right: x + width, Bottom: y + height}
}

func moveControl(hwnd uintptr, rect wapi.RECT) {
	wapi.MoveWindow(hwnd, rect.Left, rect.Top, rect.Right-rect.Left, rect.Bottom-rect.Top, true)
}

func (d *nativeWindow) workbenchLayout(rect wapi.RECT) workbenchLayout {
	p := d.px
	footerTop := max(p(titleHeight), rect.Bottom-p(29))
	w := workbenchLayout{footer: box(1, footerTop, max(0, rect.Right-2), max(0, rect.Bottom-footerTop-1))}
	left := int32(1)
	if rect.Right >= p(740) && rect.Bottom >= p(410) {
		left = p(220)
		w.sidebar = box(1, p(titleHeight), left-1, footerTop-p(titleHeight))
	}
	width := max(0, rect.Right-left-1)
	w.tabs = box(left, p(titleHeight), width, p(43))
	w.toolbar = box(left, w.tabs.Bottom, width, p(51))
	editorTop, editorBottom := w.toolbar.Bottom+p(4), footerTop-p(16)
	if rect.Bottom >= p(469) {
		w.diagnostics = box(left+p(18), footerTop-p(113), max(0, width-p(36)), p(97))
		editorBottom = w.diagnostics.Top - p(14)
	}
	w.editor = box(left+p(18), editorTop, max(0, width-p(36)), max(0, editorBottom-editorTop))
	return w
}

func (d *nativeWindow) paintWorkbench(dc uintptr) {
	w, p, px := d.workspace, d.painter, d.px
	p.fill(dc, w.tabs, workspaceTabs)
	p.fill(dc, box(w.tabs.Left, w.tabs.Bottom-1, w.tabs.Right-w.tabs.Left, 1), chromeLine)
	if w.sidebar.Right > 0 {
		p.fill(dc, w.sidebar, workspaceRail)
		p.fill(dc, box(w.sidebar.Right-1, w.sidebar.Top, 1, w.sidebar.Bottom-w.sidebar.Top), chromeLine)
		drawNativeText(dc, box(px(20), px(65), px(179), px(31)), p.title, chromeText, "工作区", 0)

		card := box(px(12), px(108), w.sidebar.Right-px(24), px(62))
		p.fill(dc, card, workspaceCard)
		p.frame(dc, card, chromeLine)
		p.fill(dc, box(px(23), px(123), px(30), px(30)), workspaceCurrent)
		p.frame(dc, box(px(31), px(132), px(14), px(12)), chromeLink)
		p.stroke(dc, px(32), px(136), px(44), px(136), chromeLink)
		drawNativeText(dc, box(px(63), px(117), px(137), px(22)), p.strong, chromeText, "本地示例", 0)
		drawNativeText(dc, box(px(63), px(140), px(137), px(21)), p.small, chromeMuted, "离线工作区", 0)
		drawNativeText(dc, box(px(21), px(182), px(179), px(22)), p.small, chromeMuted, "查询脚本", 0)
	}
	drawNativeText(dc, box(w.toolbar.Left+px(19), w.toolbar.Top, px(145), w.toolbar.Bottom-w.toolbar.Top), p.title, chromeText, "查询编辑器", 0)
	if w.editor.Bottom > w.editor.Top {
		p.frame(dc, wapi.RECT{Left: w.editor.Left - 1, Top: w.editor.Top - 1, Right: w.editor.Right + 1, Bottom: w.editor.Bottom + 1}, chromeLine)
	}
	if w.diagnostics.Bottom > w.diagnostics.Top {
		d.paintDiagnostics(dc, w.diagnostics)
	}
	p.fill(dc, box(w.footer.Left, w.footer.Top-1, w.footer.Right-w.footer.Left, 1), chromeLine)
}

func (d *nativeWindow) paintDiagnostics(dc uintptr, rect wapi.RECT) {
	p, px := d.painter, d.px
	x, y := rect.Left, rect.Top
	width := rect.Right - x
	p.fill(dc, rect, workspacePanel)
	p.frame(dc, rect, chromeLine)
	drawNativeText(dc, box(x+px(15), y+px(7), px(140), px(29)), p.strong, chromeText, "界面诊断", 0)
	p.fill(dc, box(x+1, y+px(41), width-2, 1), chromeLine)

	label, color := "待自检", uint32(chromeMuted)
	count, elapsed := "—", "—"
	switch {
	case !d.started.IsZero():
		label, color = "自检中", chromeLink
	case d.probe.complete:
		label, color = "自检通过", workspaceSuccess
		if d.probe.delivered != postCount {
			label, color = "投递未完成", workspaceWarning
		}
		count = fmt.Sprintf("%d / %d", d.probe.delivered, postCount)
		elapsed = d.probe.elapsed.Round(time.Millisecond).String()
	}
	badgeX := rect.Right - px(112)
	p.fill(dc, box(badgeX, y+px(19), px(6), px(6)), color)
	drawNativeText(dc, box(badgeX+px(14), y+px(7), px(87), px(29)), p.small, color, label, 0)

	col2 := x + width/2
	p.fill(dc, box(col2, y+px(52), 1, px(35)), chromeLine)
	for _, metric := range [...]struct {
		left        int32
		label, data string
	}{{x, "成功投递", count}, {col2, "总耗时", elapsed}} {
		drawNativeText(dc, box(metric.left+px(15), y+px(48), px(120), px(19)), p.small, chromeMuted, metric.label, 0)
		drawNativeText(dc, box(metric.left+px(15), y+px(68), px(150), px(22)), p.title, chromeText, metric.data, 0)
	}
}

func (d *nativeWindow) drawWorkbenchControl(item *drawItem, id int) bool {
	p, px := d.painter, d.px
	dc, rect := item.dc, item.rect
	width := rect.Right - rect.Left
	if id == nativeStatus {
		p.fill(dc, rect, chromeTitle)
		p.fill(dc, box(rect.Left+px(13), rect.Top+px(11), px(6), px(6)), chromeLink)
		end := rect.Right - px(111)
		leftText := rect
		leftText.Left, leftText.Right = rect.Left+px(29), end-px(12)
		drawNativeText(dc, leftText, p.small, chromeMuted, d.statusText, 0)
		p.fill(dc, box(end, rect.Top+px(8), 1, px(12)), chromeLine)
		drawNativeText(dc, box(end+px(12), rect.Top, px(99), rect.Bottom-rect.Top), p.small, chromeMuted, "SQL   ·   UTF-8", 0)
		return true
	}
	if id == nativeTest || id == nativePopup {
		background, label := uint32(chromeAccent), "界面自检"
		if id == nativePopup {
			background, label = chromeButton, "说明"
		} else if !d.started.IsZero() {
			background, label = chromePressed, "自检中"
		}
		p.fill(dc, rect, controlBackground(item.state, background))
		border := uint32(chromeLine)
		if item.state&odsFocus != 0 {
			border = chromeLink
		}
		p.frame(dc, rect, border)
		if id == nativeTest {
			drawNativeText(dc, box(rect.Left+px(13), rect.Top, width-px(54), rect.Bottom-rect.Top), p.strong, chromeText, label, 0)
			key := box(rect.Right-px(34), rect.Top+px(7), px(24), px(18))
			p.fill(dc, key, chromePressed)
			drawNativeText(dc, key, p.small, chromeText, "F5", dtCenter)
		} else {
			drawNativeText(dc, rect, p.text, chromeText, label, dtCenter)
		}
		return true
	}
	index, background := id-nativeTabFirst, uint32(workspaceTabs)
	sidebar := id >= nativeFileFirst && id < nativeFileFirst+len(scriptNames)
	if sidebar {
		index, background = id-nativeFileFirst, workspaceRail
	}
	if index < 0 || index >= len(scriptNames) {
		return false
	}
	active := index == d.active
	text, iconColor := uint32(chromeMuted), uint32(chromeMuted)
	if active {
		background, text, iconColor = workspaceCurrent, chromeText, chromeLink
	}
	p.fill(dc, rect, controlBackground(item.state, background))
	if item.state&odsFocus != 0 {
		p.frame(dc, rect, chromeLink)
	}
	if active && sidebar {
		p.fill(dc, box(rect.Left, rect.Top+px(6), px(2), rect.Bottom-rect.Top-px(12)), chromeLink)
	} else if active {
		p.fill(dc, box(rect.Left, rect.Bottom-px(2), width, px(2)), chromeLink)
	}
	x, y := rect.Left+px(12), rect.Top+(rect.Bottom-rect.Top-px(14))/2
	p.frame(dc, box(x, y, px(11), px(14)), iconColor)
	p.stroke(dc, x+px(3), y+px(5), x+px(8), y+px(5), iconColor)
	p.stroke(dc, x+px(3), y+px(9), x+px(8), y+px(9), iconColor)
	drawNativeText(dc, box(rect.Left+px(33), rect.Top, width-px(42), rect.Bottom-rect.Top), p.text, text, scriptNames[index], 0)
	return true
}

func controlBackground(state uint32, color uint32) uint32 {
	if state&odsSelected != 0 {
		return chromePressed
	}
	if state&odsHotLight != 0 {
		return chromeHover
	}
	return color
}
