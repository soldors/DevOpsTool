package main

// D02/D03/D20 · 外壳绘制：顶栏（产品名、模块导航、快速查找、设置）、底部状态栏、
// 以及非 SQL 模块的外框。全部尺寸来自 theme_windows.go 的布局常量。

import (
	"fmt"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// paintTopBar 绘制 52 逻辑像素顶栏。
func (d *nativeWindow) paintTopBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	bar := l.topBar
	p.fillRect(dc, bar, c.Rail)
	p.hLine(dc, bar.Left, bar.Bottom-1, bar.Right-bar.Left, c.Border)

	// 产品标识
	iconR := box(bar.Left+px(14), bar.Top+(bar.Bottom-bar.Top-px(20))/2, px(20), px(20))
	drawBrandGlyph(dc, p, iconR, c.Accent, c.PrimaryText)
	p.textLeft(dc, box(iconR.Right+px(10), bar.Top, px(96), bar.Bottom-bar.Top), p.pageTitle, c.Text, "OpsTool")

	rightEdge := bar.Right - px(12)
	capW := px(40)
	settings := box(rightEdge-3*capW-px(38), bar.Top+px(12), px(28), px(28))
	findWidth := px(140)
	if l.width < 1180 {
		findWidth = px(28)
	}
	find := box(settings.Left-findWidth-px(10), bar.Top+px(12), findWidth, px(28))
	badge := box(find.Left-px(84), bar.Top+px(14), px(74), px(24))
	x := iconR.Right + px(112)
	spacePerModule := (badge.Left - x - px(8)) / int32(len(moduleOrder))
	navH := bar.Bottom - bar.Top
	for _, m := range moduleOrder {
		w := min(px(moduleNavWidth(m)), spacePerModule)
		if w <= 0 {
			break
		}
		r := box(x, bar.Top, w, navH)
		active := m == d.app.module
		if active {
			p.fillRect(dc, box(r.Left, bar.Top, r.Right-r.Left, bar.Bottom-bar.Top), c.Panel)
			p.hLine(dc, r.Left, bar.Bottom-px(2), r.Right-r.Left, c.Accent)
		}
		txtColor := c.Muted
		if active {
			txtColor = c.Text
		}
		if d.hoverIn(r) {
			p.fillRect(dc, r, c.Hover)
			if active {
				p.hLine(dc, r.Left, bar.Bottom-px(2), r.Right-r.Left, c.Accent)
			}
		}
		if w >= px(27) {
			drawModuleGlyph(dc, p, box(r.Left+px(6), r.Top+(navH-px(16))/2, px(16), px(16)), m, txtColor)
		}
		label := m.label()
		if w < px(moduleNavWidth(m)) {
			label = [...]string{"SQL", "API", "SSH", "追踪", "审计", "资产"}[m]
		}
		if w >= px(48) {
			p.textLeft(dc, box(r.Left+px(26), r.Top, w-px(30), navH), p.table, txtColor, label)
		}
		d.hits.addFocus(r, act("module", "", int(m)), m.label())
		x = r.Right
	}

	// 右侧：演示数据徽标 + 快速查找 + 设置 + 窗口按钮
	// 窗口控制按钮（自绘）
	for i, kind := range []string{"close", "max", "min"} {
		r := box(rightEdge-int32(i+1)*capW, bar.Top+px(6), capW-px(4), px(20)+px(12))
		if d.hoverIn(r) {
			bg := c.Hover
			if kind == "close" {
				bg = c.Danger
			}
			p.roundRect(dc, r, px(radiusControl), bg)
		}
		drawCaptionIcon(dc, p, r, kind, c.Muted, d.maximized)
		d.hits.add(r, act("caption", kind, 0), kind)
	}
	// 设置按钮
	if d.hoverIn(settings) {
		p.roundRect(dc, settings, px(radiusControl), c.Hover)
	}
	drawGearGlyph(dc, p, settings, c.Muted)
	d.hits.addFocus(settings, act("settings", "", 0), "设置")
	// 快速查找
	p.roundRect(dc, find, px(radiusControl), c.Raised)
	p.roundFrame(dc, find, px(radiusControl), c.Border, 1)
	drawSearchGlyph(dc, p, box(find.Left+px(8), find.Top+px(6), px(16), px(16)), c.Muted)
	if findWidth > px(28) {
		p.textLeft(dc, box(find.Left+px(30), find.Top, px(84), find.Bottom-find.Top), p.table, c.Muted, "快速查找")
		p.textRight(dc, box(find.Left, find.Top, find.Right-find.Left-px(10), find.Bottom-find.Top), p.status, c.DisabledText, "Ctrl K")
	}
	d.hits.addFocus(find, act("find", "", 0), "快速查找")
	// 演示数据徽标
	p.roundRect(dc, badge, px(radiusControl), c.SuccessBg)
	modeLabel := "演示数据"
	if d.live != nil && d.app.module != moduleAPI && d.app.module != moduleSSH {
		modeLabel = "实际连接"
	}
	p.textCenter(dc, badge, p.status, c.Success, modeLabel)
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

// drawBrandGlyph 用几何线条画出品牌图标（终端样式 “>”）。
func drawBrandGlyph(dc uintptr, p nativePainter, r wapi.RECT, fill, fg uint32) {
	p.roundRect(dc, r, 4, fill)
	cx := (r.Left + r.Right) / 2
	cy := (r.Top + r.Bottom) / 2
	pad := int32(4)
	p.stroke(dc, cx-pad, cy-pad, cx, cy, fg)
	p.stroke(dc, cx, cy, cx-pad, cy+pad, fg)
	p.stroke(dc, cx+1, cy+pad, cx+pad, cy+pad, fg)
}

func drawCaptionIcon(dc uintptr, p nativePainter, r wapi.RECT, kind string, color uint32, maximized bool) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	s := int32(5)
	switch kind {
	case "min":
		p.hLine(dc, cx-s, cy+3, s*2, color)
	case "max":
		if maximized {
			p.frame(dc, box(cx-s+2, cy-s+1, s*2-2, s*2-2), color)
			p.frame(dc, box(cx-s, cy-s, s*2, s*2), color)
		} else {
			p.frame(dc, box(cx-s, cy-s, s*2, s*2), color)
		}
	case "close":
		p.stroke(dc, cx-s, cy-s, cx+s, cy+s, color)
		p.stroke(dc, cx-s, cy+s, cx+s, cy-s, color)
	}
}

func drawGearGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	p.dot(dc, cx, cy, 3, color)
	p.roundFrame(dc, box(cx-6, cy-6, 12, 12), 6, color, 1)
}

func drawSearchGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2-1, (r.Top+r.Bottom)/2-1
	p.roundFrame(dc, box(cx-5, cy-5, 9, 9), 4, color, 1)
	p.stroke(dc, cx+3, cy+3, cx+7, cy+7, color)
}

// drawModuleGlyph 绘制模块图标（线性，跟随前景色）。
func drawModuleGlyph(dc uintptr, p nativePainter, r wapi.RECT, m module, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	switch m {
	case moduleSQL:
		drawDBGlyph(dc, p, r, color)
	case moduleAPI:
		// 折线 + 接口点
		p.stroke(dc, r.Left+2, cy+4, r.Left+6, cy-4, color)
		p.stroke(dc, r.Left+6, cy-4, r.Left+10, cy+3, color)
		p.stroke(dc, r.Left+10, cy+3, r.Right-2, cy-3, color)
		p.dot(dc, r.Left+2, cy+4, 1, color)
		p.dot(dc, r.Right-2, cy-3, 1, color)
	case moduleSSH:
		p.roundFrame(dc, box(r.Left+1, r.Top+2, r.Right-r.Left-2, r.Bottom-r.Top-4), 2, color, 1)
		p.stroke(dc, r.Left+4, cy-1, r.Left+7, cy+2, color)
		p.stroke(dc, r.Left+7, cy+2, r.Left+4, cy+5, color)
	case moduleTrace:
		p.roundFrame(dc, box(cx-6, cy-6, 12, 12), 6, color, 1)
		p.stroke(dc, cx, cy-3, cx, cy, color)
		p.stroke(dc, cx, cy, cx+3, cy+2, color)
	case moduleAudit:
		p.stroke(dc, cx, r.Top+1, cx, r.Bottom-1, color)
		p.roundFrame(dc, box(cx-5, r.Top+3, 10, r.Bottom-r.Top-6), 4, color, 1)
	case moduleAssets:
		p.roundFrame(dc, box(r.Left+1, r.Top+3, r.Right-r.Left-2, r.Bottom-r.Top-6), 2, color, 1)
		p.hLine(dc, r.Left+1, r.Top+6, r.Right-r.Left-2, color)
	}
}

func drawDBGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	cx := (r.Left + r.Right) / 2
	top := r.Top + 2
	p.roundFrame(dc, box(cx-6, top, 12, 4), 2, color, 1)
	p.hLine(dc, cx-6, top+7, 12, color)
	p.stroke(dc, cx-6, top+2, cx-6, r.Bottom-3, color)
	p.stroke(dc, cx+6, top+2, cx+6, r.Bottom-3, color)
	p.stroke(dc, cx-6, r.Bottom-3, cx+6, r.Bottom-3, color)
}

func fmtElapsed(ms int64) string { return fmt.Sprintf("%d ms", ms) }
