package main

// D02/D03/D20 · 外壳绘制：顶栏（产品名、模块导航、主题、设置）、底部状态栏、
// 以及非 SQL 模块的外框。全部尺寸来自 theme_windows.go 的布局常量。

import (
	"fmt"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// paintTopBar 绘制顶栏。
func (d *nativeWindow) paintTopBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	bar := l.topBar
	p.fillRect(dc, bar, c.Rail)
	p.hLine(dc, bar.Left, bar.Bottom-1, bar.Right-bar.Left, c.Border)

	// 产品标识
	iconR := box(bar.Left+px(14), bar.Top+(bar.Bottom-bar.Top-px(20))/2, px(20), px(20))
	drawBrandGlyph(dc, p, iconR, c.Accent, c.PrimaryText)
	p.textLeft(dc, box(iconR.Right+px(10), bar.Top, px(96), bar.Bottom-bar.Top), p.brand, c.Text, "OpsTool")

	themeButton, settingsButton, captions := d.topBarControls(bar)
	navH := bar.Bottom - bar.Top
	for i, r := range d.topBarModules(bar, themeButton.Left) {
		w := r.Right - r.Left
		if w <= 0 {
			break
		}
		m := moduleOrder[i]
		active := m == d.app.module
		if active {
			p.fillRect(dc, box(r.Left, bar.Top, r.Right-r.Left, bar.Bottom-bar.Top), c.Panel)
			p.hLine(dc, r.Left+min(px(9), w/4), bar.Bottom-px(2), w-2*min(px(9), w/4), c.Accent)
		}
		txtColor := c.Muted
		if active {
			txtColor = c.Text
		}
		if d.hoverIn(r) {
			p.fillRect(dc, r, c.Hover)
			if active {
				p.hLine(dc, r.Left+min(px(9), w/4), bar.Bottom-px(2), w-2*min(px(9), w/4), c.Accent)
			}
		}
		if w >= px(27) {
			drawModuleGlyph(dc, p, box(r.Left+px(6), r.Top+(navH-px(18))/2, px(18), px(18)), m, txtColor)
		}
		label := m.label()
		if w-px(34) < textWidth(dc, p.table, label) {
			label = [...]string{"SQL", "API", "SSH", "追踪", "审计", "资产"}[m]
		}
		if w >= px(48) {
			p.textLeft(dc, box(r.Left+px(30), r.Top, w-px(34), navH), p.table, txtColor, label)
		}
		d.hits.addFocus(r, act("module", "", int(m)), m.label())
	}

	for i, item := range [...]struct{ kind, label string }{
		{"min", "最小化"}, {"max", "最大化"}, {"close", "关闭"},
	} {
		r := captions[i]
		color := c.Muted
		if d.hoverIn(r) {
			bg := c.Hover
			if item.kind == "close" {
				bg = c.Danger
				color = cond(d.app.theme.dark, c.Canvas, c.PrimaryText)
			}
			p.roundRect(dc, r, px(radiusControl), bg)
		}
		if item.kind == "max" && d.maximized {
			item.label = "还原"
		}
		drawCaptionIcon(dc, p, centeredSquare(r, px(16)), item.kind, color, d.maximized)
		d.hits.add(r, act("caption", item.kind, 0), item.label)
	}
	if d.hoverIn(themeButton) {
		p.roundRect(dc, themeButton, px(radiusControl), c.Hover)
	}
	iconTheme(dc, p, centeredSquare(themeButton, px(18)), d.app.theme.dark, c.Muted)
	d.hits.addFocus(themeButton, act("theme", "", 0), "切换主题")
	if d.hoverIn(settingsButton) {
		p.roundRect(dc, settingsButton, px(radiusControl), c.Hover)
	}
	iconSettings(dc, p, centeredSquare(settingsButton, px(18)), c.Muted)
	d.hits.addFocus(settingsButton, act("settings", "", 0), "设置")
}

func (d *nativeWindow) topBarModules(bar wapi.RECT, controlsLeft int32) [len(moduleOrder)]wapi.RECT {
	px := d.px
	left := bar.Left + px(14) + px(20) + px(112)
	available := max(0, controlsLeft-left-px(10)-px(8))
	slotWidth := available / int32(len(moduleOrder))
	var tabs [len(moduleOrder)]wapi.RECT
	for index, m := range moduleOrder {
		tabs[index] = box(left, bar.Top, min(px(moduleNavWidth(m)), slotWidth), bar.Bottom-bar.Top)
		left = tabs[index].Right
	}
	return tabs
}

func (d *nativeWindow) topBarControls(bar wapi.RECT) (theme, settings wapi.RECT, captions [3]wapi.RECT) {
	px := d.px
	buttonW := px(43)
	left := bar.Right - px(12) - int32(len(captions))*buttonW
	for i := range captions {
		captions[i] = box(left+int32(i)*buttonW, bar.Top+px(6), buttonW-px(4), bar.Bottom-bar.Top-px(12))
	}
	option := px(28)
	y := bar.Top + (bar.Bottom-bar.Top-option)/2
	settings = box(left-px(8)-option, y, option, option)
	theme = box(settings.Left-px(4)-option, y, option, option)
	return
}

func centeredSquare(r wapi.RECT, edge int32) wapi.RECT {
	return box(r.Left+(r.Right-r.Left-edge)/2, r.Top+(r.Bottom-r.Top-edge)/2, edge, edge)
}

func moduleNavWidth(m module) int32 {
	switch m {
	case moduleSQL:
		return 124
	case moduleAPI:
		return 104
	case moduleSSH:
		return 108
	case moduleTrace:
		return 104
	case moduleAudit:
		return 104
	case moduleAssets:
		return 88
	}
	return 100
}

func (d *nativeWindow) hoverIn(r wapi.RECT) bool {
	hover := d.paintHover
	hover.regions = append(hover.regions, r)
	return hover.active && inside(r, hover.x, hover.y)
}

// paintStatusBar 绘制底部 28 逻辑像素状态栏。
func (d *nativeWindow) paintStatusBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	bar := l.statusBar
	p.fillRect(dc, bar, c.Rail)
	p.hLine(dc, bar.Left, bar.Top, bar.Right-bar.Left, c.Border)
	mid := (bar.Top + bar.Bottom) / 2
	x := bar.Left + px(14)

	// 连接 / 目标
	connText := "无活动脚本"
	if d.app.module == moduleSQL {
		if s := d.app.currentSession(); s != nil {
			if a := d.app.assetFor(s.assetID); a != nil {
				connText = a.name
				p.dot(dc, x+px(3), mid, px(3), c.Success)
			}
		}
	} else {
		connText = map[module]string{moduleAPI: "测试环境", moduleSSH: "worker-staging-01", moduleAudit: "本地审计", moduleTrace: "本地查询记录", moduleAssets: "本地资产"}[d.app.module]
		p.dot(dc, x+px(3), mid, px(3), c.Muted)
	}
	txt := box(x+px(12), bar.Top, px(240), bar.Bottom-bar.Top)
	p.textLeft(dc, txt, p.status, c.Muted, connText)
	x = txt.Right + px(20)

	// 任务状态
	taskText := "空闲"
	if d.app.module == moduleSQL {
		if s := d.app.currentSession(); s != nil {
			taskText = statusBarTask(s.status)
		}
	}
	p.textLeft(dc, box(x, bar.Top, px(200), bar.Bottom-bar.Top), p.status, c.Muted, taskText)
	if d.app.statusMsg != "" && d.started.IsZero() {
		p.textLeft(dc, box(x+px(120), bar.Top, px(320), bar.Bottom-bar.Top), p.status, c.Muted, d.app.statusMsg)
	}

	// 右侧：渲染模式 + 编码
	right := bar.Right - px(14)
	p.textRight(dc, box(right-px(60), bar.Top, px(60), bar.Bottom-bar.Top), p.status, c.Muted, "UTF-8")
	p.textRight(dc, box(right-px(60)-px(150), bar.Top, px(150), bar.Bottom-bar.Top), p.status, c.Muted, "GDI 预览")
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
	r := box((l.client.Right-bw)/2, l.statusBar.Top-px(48), bw, px(34))
	p.roundRect(dc0, r, px(radiusControl), c.Text)
	p.textCenter(dc0, r, p.table, c.Canvas, text)
}

// drawBrandGlyph uses the same scalable strokes as the module icons.
func drawBrandGlyph(dc uintptr, p nativePainter, r wapi.RECT, fill, fg uint32) {
	p.paintIcon(dc, r, shapeBrandBadge, fill, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		p.roundRect(dc, r, i.size/5, ink)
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
