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
	p.textLeft(dc, box(iconR.Right+px(10), bar.Top, px(96), bar.Bottom-bar.Top), p.brand, c.Text, "OpsTool")

	rightEdge := bar.Right - px(12)
	capW := px(43) // 参考图窗口按钮 43 逻辑宽
	// 右侧自绘窗口按钮（关闭/最大化/最小化）。
	winLeft := rightEdge - 3*capW
	// 设置按钮：两个并列的图标按钮（再增加一个设置按钮）。
	btnSize := px(28)
	settings2 := box(winLeft-px(8)-btnSize, bar.Top+(bar.Bottom-bar.Top-btnSize)/2, btnSize, btnSize)
	settings1 := box(settings2.Left-px(4)-btnSize, bar.Top+(bar.Bottom-bar.Top-btnSize)/2, btnSize, btnSize)
	navRight := settings1.Left - px(10) // 导航可用的右边界
	x := iconR.Right + px(112)
	spacePerModule := (navRight - x - px(8)) / int32(len(moduleOrder))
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
			p.hLine(dc, r.Left+px(9), bar.Bottom-px(2), r.Right-r.Left-px(18), c.Accent)
		}
		txtColor := c.Muted
		if active {
			txtColor = c.Text
		}
		if d.hoverIn(r) {
			p.fillRect(dc, r, c.Hover)
			if active {
				p.hLine(dc, r.Left+px(9), bar.Bottom-px(2), r.Right-r.Left-px(18), c.Accent)
			}
		}
		if w >= px(27) {
			drawModuleGlyph(dc, p, box(r.Left+px(6), r.Top+(navH-px(18))/2, px(18), px(18)), m, txtColor)
		}
		label := m.label()
		if w < px(moduleNavWidth(m)) {
			label = [...]string{"SQL", "API", "SSH", "追踪", "审计", "资产"}[m]
		}
		if w >= px(48) {
			p.textLeft(dc, box(r.Left+px(30), r.Top, w-px(34), navH), p.table, txtColor, label)
		}
		d.hits.addFocus(r, act("module", "", int(m)), m.label())
		x = r.Right
	}

	// 右侧窗口控制按钮（自绘）
	for i, kind := range []string{"close", "max", "min"} {
		r := box(rightEdge-int32(i+1)*capW, bar.Top+px(4), capW-px(4), (bar.Bottom-bar.Top)-px(8))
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
	// 两个设置按钮（齿轮图标，均可聚焦）。
	for idx, b := range []wapi.RECT{settings1, settings2} {
		if d.hoverIn(b) {
			p.roundRect(dc, b, px(radiusControl), c.Hover)
		}
		gearSize := px(iconDefault)
		gear := box((b.Left+b.Right-gearSize)/2, (b.Top+b.Bottom-gearSize)/2, gearSize, gearSize)
		drawGearGlyph(dc, p, gear, c.Muted)
		label := "设置"
		if idx == 1 {
			label = "设置（更多）"
		}
		d.hits.addFocus(b, act("settings", "", idx), label)
	}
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
	iconSettings(dc, p, r, color)
}

func drawSearchGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2-1, (r.Top+r.Bottom)/2-1
	p.roundFrame(dc, box(cx-5, cy-5, 9, 9), 4, color, 1)
	p.stroke(dc, cx+3, cy+3, cx+7, cy+7, color)
}

// drawModuleGlyph 绘制模块图标（线性，跟随前景色）。使用同源 24 网格与缩放描边，
// 在高 DPI 下保持清晰（drawModuleGlyph 的线条宽度随图标尺寸缩放）。
func drawModuleGlyph(dc uintptr, p nativePainter, r wapi.RECT, m module, color uint32) {
	i := newIcon(p, r)
	switch m {
	case moduleSQL:
		iconDatabase(dc, p, r, color)
	case moduleAPI:
		// 尖括号 + 斜线（接口）网格坐标。
		i.line(dc, p, 9, 7, 4, 12, color)
		i.line(dc, p, 4, 12, 9, 17, color)
		i.line(dc, p, 15, 7, 20, 12, color)
		i.line(dc, p, 20, 12, 15, 17, color)
		i.line(dc, p, 13, 6, 11, 18, color)
	case moduleSSH:
		// 终端框 + 提示符 “>”。
		i.rect(dc, p, 3, 5, 21, 19, color)
		i.line(dc, p, 7, 10, 10, 12, color)
		i.line(dc, p, 10, 12, 7, 14, color)
		i.line(dc, p, 12, 14, 16, 14, color)
	case moduleTrace:
		// 时钟。
		p.roundFrame(dc, box(i.x(4), i.y(4), i.x(20)-i.x(4), i.y(20)-i.y(4)), int32(float64(i.size)*0.5), color, i.pen())
		i.line(dc, p, 12, 8, 12, 12, color)
		i.line(dc, p, 12, 12, 15, 14, color)
	case moduleAudit:
		// 盾牌。
		i.line(dc, p, 12, 4, 12, 20, color)
		i.line(dc, p, 6, 5, 6, 13, color)
		i.line(dc, p, 18, 5, 18, 13, color)
		i.line(dc, p, 6, 5, 12, 4, color)
		i.line(dc, p, 18, 5, 12, 4, color)
		i.line(dc, p, 6, 13, 12, 20, color)
		i.line(dc, p, 18, 13, 12, 20, color)
	case moduleAssets:
		// 文件夹。
		i.line(dc, p, 4, 7, 4, 19, color)
		i.line(dc, p, 4, 7, 10, 7, color)
		i.line(dc, p, 10, 7, 12, 9, color)
		i.line(dc, p, 12, 9, 20, 9, color)
		i.line(dc, p, 20, 9, 20, 19, color)
		i.line(dc, p, 4, 19, 20, 19, color)
	}
}

func drawDBGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconDatabase(dc, p, r, color)
}

func fmtElapsed(ms int64) string { return fmt.Sprintf("%d ms", ms) }
