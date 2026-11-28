package main

// D02/D03/D20 · 外壳绘制：顶栏（产品名、模块导航、主题、设置）、底部状态栏、
// 以及非 SQL 模块的外框。全部尺寸来自 theme_windows.go 的布局常量。

import (
	"fmt"
	"runtime"
	"time"

	"github.com/twgh/xcgui/wapi"
)

var topBarLabels = [...]string{"SQL", "API", "SSH", "追踪", "审计", "资产"}

const (
	topBarTabInset    = 11
	topBarTabIcon     = 15
	topBarTabLabelGap = 6
	topBarTabMinRight = 4
)

// Measure both weights when the fonts are built, so selection keeps the same layout.
func measureTopBarLabels(regular, selected uintptr) [len(moduleOrder)]int32 {
	var widths [len(moduleOrder)]int32
	dc, _, _ := createCompatibleDC.Call(0)
	if dc != 0 {
		defer deleteDC.Call(dc)
		for _, m := range moduleOrder {
			label := topBarLabels[m]
			widths[m] = max(textWidth(dc, regular, label), textWidth(dc, selected, label))
		}
	}
	return widths
}

// paintTopBar 绘制顶栏（原型 .titlebar：52 高、27 品牌标、33 高胶囊页签、32 图标、43 全高窗控）。
func (d *nativeWindow) paintTopBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	bar := l.topBar
	p.fillRect(dc, bar, c.Rail)
	p.hLine(dc, bar.Left, bar.Bottom-1, bar.Right-bar.Left, c.Border)

	// 品牌：27×27 圆角标 + 13px 半粗名称（原型 .brand / .logo / .brand-name）。
	iconR := box(bar.Left+px(16), bar.Top+(bar.Bottom-bar.Top-px(27))/2, px(27), px(27))
	drawBrandGlyph(dc, p, iconR, c.Primary, c.PrimaryText)
	p.textLeft(dc, box(iconR.Right+px(9), bar.Top, px(64), bar.Bottom-bar.Top), p.bodyStrong, c.Text, "OpsTool")

	themeButton, settingsButton, captions := d.topBarControls(bar)
	// 全局侧栏开关：位于主题按钮左侧（VS Code 风格）。
	toggleSize := px(28)
	toggleY := bar.Top + (bar.Bottom-bar.Top-toggleSize)/2
	leftToggle := box(themeButton.Left-px(18)-toggleSize, toggleY, toggleSize, toggleSize)
	rightToggle := box(leftToggle.Left-px(4)-toggleSize, toggleY, toggleSize, toggleSize)
	p.vLine(dc, themeButton.Left-px(10), bar.Top+px(16), px(16), c.SoftBorder)
	drawSidebarToggle := func(r wapi.RECT, left bool, active bool) {
		if active {
			p.roundRect(dc, r, px(6), c.Selected)
		} else if d.hoverIn(r) {
			p.roundRect(dc, r, px(6), c.Hover)
		}
		frame := box(r.Left+px(7), r.Top+px(7), px(14), px(14))
		ink := c.Muted
		if active {
			ink = c.Accent
		} else if d.hoverIn(r) {
			ink = c.Text
		}
		p.roundFrame(dc, frame, px(2), ink, 1)
		barW := px(4)
		barR := box(frame.Left+px(1), frame.Top+px(1), barW, (frame.Bottom-frame.Top)-px(2))
		if !left {
			barR.Left = frame.Right - px(1) - barW
		}
		if active {
			p.roundRect(dc, barR, px(1), ink)
		} else {
			p.vLine(dc, barR.Left+barW/2, barR.Top, barR.Bottom-barR.Top, ink)
		}
	}
	drawSidebarToggle(leftToggle, true, !d.explorerCollapsed)
	drawSidebarToggle(rightToggle, false, d.app.inspector)
	d.hits.addFocus(leftToggle, act("toggle-left", "", 0), condStr(!d.explorerCollapsed, "收起左侧栏 (Ctrl+B)", "展开左侧栏 (Ctrl+B)"))
	d.hits.addFocus(rightToggle, act("toggle-right", "", 0), condStr(d.app.inspector, "收起详情侧栏 (Ctrl+Shift+B)", "展开详情侧栏 (Ctrl+Shift+B)"))
	for i, r := range d.topBarModules(bar, themeButton.Left) {
		w := r.Right - r.Left
		if w <= 0 {
			break
		}
		m := moduleOrder[i]
		active := m == d.app.module
		switch {
		case active:
			// 原型 .tb-tab.active：surface 胶囊 + 1px 边框（近似 box-shadow 外圈）
			p.roundRect(dc, r, px(radiusPanel), c.Panel)
			p.roundFrame(dc, r, px(radiusPanel), c.Border, 1)
		case d.hoverIn(r):
			p.roundRect(dc, r, px(radiusPanel), c.Hover)
		}
		txtColor, font := c.Muted, p.table
		if active {
			txtColor, font = c.Accent, p.tableHead
		}
		iconBox := box(r.Left+px(topBarTabInset), r.Top+(r.Bottom-r.Top-px(topBarTabIcon))/2, px(topBarTabIcon), px(topBarTabIcon))
		if w >= px(38) {
			drawModuleGlyph(dc, p, iconBox, m, txtColor)
		}
		textLeft := iconBox.Right + px(topBarTabLabelGap)
		textRight := r.Right - px(topBarTabMinRight)
		if textRight-textLeft >= p.topBarLabelWidths[m]+1 {
			p.textLeft(dc, box(textLeft, r.Top, textRight-textLeft, r.Bottom-r.Top), font, txtColor, topBarLabels[m])
		}
		if active {
			// 原型 ::after：左右内缩 9、底部留 3、高 2
			insetX := min(px(9), w/4)
			p.fillRect(dc, box(r.Left+insetX, r.Bottom-px(5), w-2*insetX, px(2)), c.Accent)
		}
		d.hits.addFocus(r, act("module", "", int(m)), m.label())
	}

	// 右侧：32×32 圆角图标按钮（原型 .tb-icon），图标 16px。
	if d.hoverIn(themeButton) {
		p.roundRect(dc, themeButton, px(radiusPanel), c.Hover)
	}
	iconTheme(dc, p, centeredSquare(themeButton, px(16)), d.app.theme.dark, c.Muted)
	d.hits.addFocus(themeButton, act("theme", "", 0), "切换主题")
	if d.hoverIn(settingsButton) {
		p.roundRect(dc, settingsButton, px(radiusPanel), c.Hover)
	}
	iconSettings(dc, p, centeredSquare(settingsButton, px(16)), c.Muted)
	d.hits.addFocus(settingsButton, act("settings", "", 0), "设置")

	// 原型 .tb-sep：1×20 分隔线，左右各 6。
	sepX := captions[0].Left - px(7)
	p.vLine(dc, sepX, bar.Top+(bar.Bottom-bar.Top-px(20))/2, px(20), c.Border)

	// 原型 .win-btn：43 宽全高；关闭悬停 #E81123 红底白字。
	for i, item := range [...]struct{ kind, label string }{
		{"min", "最小化"}, {"max", "最大化"}, {"close", "关闭"},
	} {
		r := captions[i]
		color := c.Muted
		if d.hoverIn(r) {
			bg := c.Hover
			if item.kind == "close" {
				bg = rgb(0xE8, 0x11, 0x23)
				color = rgb(0xFF, 0xFF, 0xFF)
			}
			p.fillRect(dc, r, bg)
		}
		if item.kind == "max" && d.maximized {
			item.label = "还原"
		}
		drawCaptionIcon(dc, p, centeredSquare(r, px(14)), item.kind, color, d.maximized)
		d.hits.add(r, act("caption", item.kind, 0), item.label)
	}
}

// topBarModules 返回六个模块页签的胶囊矩形（原型 .tb-tab：高 33、间隙 2、垂直居中）。
func (d *nativeWindow) topBarModules(bar wapi.RECT, controlsLeft int32) [len(moduleOrder)]wapi.RECT {
	px := d.px
	left := bar.Left + px(16) + px(27) + px(9) + px(64) + px(14)
	gap := px(2)
	count := int32(len(moduleOrder))
	available := max(0, controlsLeft-left-px(12)-gap*(count-1))
	labelOffset := px(topBarTabInset) + px(topBarTabIcon) + px(topBarTabLabelGap)
	var widths [len(moduleOrder)]int32
	var total int32
	for _, m := range moduleOrder {
		// Reserve one extra physical pixel for glyph overhang.
		labelWidth := d.painter.topBarLabelWidths[m]
		widths[m] = labelOffset + labelWidth + 1
		if labelWidth == 0 {
			widths[m] = px(moduleNavWidth(m)) - px(topBarTabInset)
		}
		total += widths[m]
	}
	// Compact windows use the trailing padding to keep the labels visible.
	padding := min(px(topBarTabInset), max(px(topBarTabMinRight), (available-total)/count))
	compactWidth := total+padding*count > available
	var tabs [len(moduleOrder)]wapi.RECT
	tabH := px(33)
	top := bar.Top + (bar.Bottom-bar.Top-tabH)/2
	for index, m := range moduleOrder {
		w := widths[m] + padding
		if compactWidth {
			// A small monitor can force the window below its nominal minimum width.
			w = available / count
		}
		tabs[index] = box(left, top, w, tabH)
		left = tabs[index].Right + gap
	}
	return tabs
}

func (d *nativeWindow) topBarControls(bar wapi.RECT) (theme, settings wapi.RECT, captions [3]wapi.RECT) {
	px := d.px
	buttonW := px(43)
	left := bar.Right - px(6) - int32(len(captions))*buttonW
	for i := range captions {
		// 窗控全高；底部分隔线由顶栏 border 统一绘制（原型切成整块 43×52）。
		captions[i] = box(left+int32(i)*buttonW, bar.Top, buttonW, bar.Bottom-bar.Top)
	}
	option := px(32)
	y := bar.Top + (bar.Bottom-bar.Top-option)/2
	settings = box(captions[0].Left-px(13)-option, y, option, option)
	theme = box(settings.Left-px(4)-option, y, option, option)
	return
}
func centeredSquare(r wapi.RECT, edge int32) wapi.RECT {
	return box(r.Left+(r.Right-r.Left-edge)/2, r.Top+(r.Bottom-r.Top-edge)/2, edge, edge)
}

func moduleNavWidth(m module) int32 {
	switch m {
	case moduleSQL:
		return 70
	case moduleAPI:
		return 66
	case moduleSSH:
		return 67
	case moduleTrace:
		return 73
	case moduleAudit:
		return 73
	case moduleAssets:
		return 73
	}
	return 70
}

func (d *nativeWindow) hoverIn(r wapi.RECT) bool {
	hover := d.paintHover
	hover.regions = append(hover.regions, r)
	return hover.active && inside(r, hover.x, hover.y)
}

// paintStatusBar 绘制底部状态栏：只显示有来源的当前工作状态与必要错误。
func (d *nativeWindow) paintStatusBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	bar := l.statusBar
	p.fillRect(dc, bar, c.Rail)
	p.hLine(dc, bar.Left, bar.Top, bar.Right-bar.Left, c.Border)
	mid := (bar.Top + bar.Bottom) / 2
	x := bar.Left + px(14)

	// 连接 / 目标（仅 SQL 有真实连接；其他模块不臆造在线状态）。
	connText := ""
	if d.app.module == moduleSQL {
		if s := d.app.currentSession(); s != nil {
			if a := d.app.assetFor(s.assetID); a != nil {
				connText = a.name
				p.dot(dc, x+px(3), mid, px(3), c.Success)
			} else {
				connText = "未绑定连接"
				p.dot(dc, x+px(3), mid, px(3), c.Muted)
			}
		} else {
			connText = "无活动脚本"
			p.dot(dc, x+px(3), mid, px(3), c.Muted)
		}
	}
	if connText != "" {
		txt := box(x+px(12), bar.Top, px(240), bar.Bottom-bar.Top)
		p.textLeft(dc, txt, p.status, c.Muted, connText)
		x = txt.Right + px(8)
		p.vLine(dc, x, mid-px(6), px(12), c.SoftBorder)
		x += px(22)
	}

	// 任务/错误：SQL 用真实任务状态；其余显示 statusMsg（仅在有错误时）。
	if d.app.module == moduleSQL {
		taskText := "空闲"
		if s := d.app.currentSession(); s != nil {
			taskText = statusBarTask(s.status)
		}
		p.textLeft(dc, box(x, bar.Top, px(220), bar.Bottom-bar.Top), p.status, c.Muted, taskText)
		x += px(220)
		if d.exportUI.busy() {
			if text := exportProgressLabel(d.exportUI); text != "" {
				w := min(px(160), max(0, bar.Right-x-px(12)))
				if w > 0 {
					p.textLeft(dc, box(x, bar.Top, w, bar.Bottom-bar.Top), p.status, c.Muted, text)
					x += w
				}
			}
		}
	}
	if d.app.statusMsg != "" && d.started.IsZero() {
		p.textLeft(dc, box(x, bar.Top, px(320), bar.Bottom-bar.Top), p.status, c.Muted, d.app.statusMsg)
	}
	// 右侧：内存占用 + 版本号。
	version := "OpsTool v1.0.0"
	mem := fmt.Sprintf("内存 %d MB", processMemoryMB())
	vw := textWidth(dc, p.status, version)
	mw := textWidth(dc, p.status, mem)
	p.textRight(dc, box(bar.Right-px(16)-vw, bar.Top, vw, bar.Bottom-bar.Top), p.status, c.Muted, version)
	vx := bar.Right - px(16) - vw - px(14)
	p.vLine(dc, vx, mid-px(6), px(12), c.SoftBorder)
	p.textRight(dc, box(vx-px(14)-mw, bar.Top, mw, bar.Bottom-bar.Top), p.status, c.Muted, mem)
}

func statusBarTask(s status) string {
	switch s {
	case statusRunning:
		return "查询执行中"
	case statusCanceling:
		return "正在取消查询"
	case statusConnecting:
		return "连接中"
	case statusDone:
		return "上次执行成功"
	case statusFailed:
		return "上次执行失败"
	case statusCanceled:
		return "上次已取消"
	case statusTimeout:
		return "上次超时"
	}
	return "空闲"
}

func (d *nativeWindow) paintToast(dc uintptr, l layout) {
	if !d.app.toastVisible(time.Now()) {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	dc0 := dc
	text := d.app.toast
	w, _ := textSize(dc, p.table, text)
	pad := px(16)
	bw := w + pad*2
	if bw > l.client.Right-px(40) {
		bw = l.client.Right - px(40)
	}
	r := box((l.client.Right-bw)/2, l.statusBar.Top-px(38)-px(34), bw, px(34))
	aaFillRoundRect(dc0, p, box(r.Left+px(2), r.Top+px(3), r.Right-r.Left, r.Bottom-r.Top), px(8), blendColor(c.Text, c.Canvas, 0.25))
	aaFillRoundRect(dc0, p, r, px(8), c.Text)
	p.textCenter(dc0, r, p.body, c.Canvas, text)
}

// drawBrandGlyph uses the same scalable strokes as the module icons.
func drawBrandGlyph(dc uintptr, p nativePainter, r wapi.RECT, fill, fg uint32) {
	p.paintIcon(dc, r, shapeBrandBadge, fill, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		p.roundRect(dc, r, i.size*3/10, ink)
	})
	p.paintIcon(dc, r, shapeBrandPrompt, fg, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{6, 7}, iconPoint{11, 12}, iconPoint{6, 17})
		i.line(dc, p, 13, 17, 18, 17, ink)
	})
}

func drawCaptionIcon(dc uintptr, p nativePainter, r wapi.RECT, kind string, color uint32, maximized bool) {
	var shape iconShape
	switch kind {
	case "min":
		shape = shapeCaptionMin
	case "max":
		shape = shapeCaptionMax
		if maximized {
			shape = shapeCaptionRestore
		}
	case "close":
		shape = shapeCaptionClose
	default:
		return
	}
	p.paintIcon(dc, r, shape, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		switch shape {
		case shapeCaptionMin:
			i.line(dc, p, 5, 15, 19, 15, ink)
		case shapeCaptionMax:
			i.rect(dc, p, 5, 5, 19, 19, ink)
		case shapeCaptionRestore:
			i.path(dc, p, ink, iconPoint{8, 7}, iconPoint{8, 4}, iconPoint{20, 4}, iconPoint{20, 16}, iconPoint{17, 16})
			i.rect(dc, p, 4, 8, 16, 20, ink)
		case shapeCaptionClose:
			i.line(dc, p, 5, 5, 19, 19, ink)
			i.line(dc, p, 19, 5, 5, 19, ink)
		}
	})
}

func drawSearchGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeSearch, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.ellipse(dc, p, 4, 4, 15, 15, ink)
		i.line(dc, p, 14, 14, 20, 20, ink)
	})
}

func drawModuleGlyph(dc uintptr, p nativePainter, r wapi.RECT, m module, color uint32) {
	if m == moduleSQL {
		iconDatabase(dc, p, r, color)
		return
	}
	p.paintIcon(dc, r, shapeModuleBase+iconShape(m), color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintModuleIcon(dc, p, r, m, ink)
	})
}

func paintModuleIcon(dc uintptr, p nativePainter, r wapi.RECT, m module, color uint32) {
	i := newIcon(p, r)
	switch m {
	case moduleAPI:
		i.path(dc, p, color, iconPoint{8, 6}, iconPoint{3, 12}, iconPoint{8, 18})
		i.path(dc, p, color, iconPoint{16, 6}, iconPoint{21, 12}, iconPoint{16, 18})
		i.line(dc, p, 14, 5, 10, 19, color)
	case moduleSSH:
		i.rect(dc, p, 3, 5, 21, 19, color)
		i.path(dc, p, color, iconPoint{7, 9}, iconPoint{10, 12}, iconPoint{7, 15})
		i.line(dc, p, 13, 15, 17, 15, color)
	case moduleTrace:
		i.ellipse(dc, p, 3, 3, 21, 21, color)
		i.path(dc, p, color, iconPoint{12, 7}, iconPoint{12, 12}, iconPoint{16, 14})
	case moduleAudit:
		i.path(dc, p, color, iconPoint{12, 3}, iconPoint{5, 6}, iconPoint{5, 12}, iconPoint{7, 16}, iconPoint{12, 21}, iconPoint{17, 16}, iconPoint{19, 12}, iconPoint{19, 6}, iconPoint{12, 3})
		i.path(dc, p, color, iconPoint{9, 12}, iconPoint{11, 14}, iconPoint{15, 10})
	case moduleAssets:
		i.path(dc, p, color, iconPoint{3, 19}, iconPoint{3, 6}, iconPoint{10, 6}, iconPoint{12, 8}, iconPoint{21, 8}, iconPoint{21, 19}, iconPoint{3, 19})
	}
}

func drawDBGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconDatabase(dc, p, r, color)
}

func fmtElapsed(ms int64) string { return fmt.Sprintf("%d ms", ms) }

// processMemoryMB 返回当前进程内存占用（MB，粗略取自 Go 堆）。
func processMemoryMB() uint64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.Sys / (1024 * 1024)
}
