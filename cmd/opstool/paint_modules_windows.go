package main

// D14–D19 · 非 SQL 模块页面：API、SSH、SQL 追踪、审计、资产。
// 各模块共享顶部 context（标题 + 徽标）与工具栏；详细交互在后续轮次完善。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// moduleContext 绘制模块通用标题区，返回内容起点 y。
func (d *nativeWindow) moduleContext(dc uintptr, r wapi.RECT, title, sub string) int32 {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	ctxH := px(uiV4ContextHeight)
	p.textLeft(dc, box(r.Left+px(uiV4ContextPadX), r.Top+px(uiV4TitleY), r.Right-r.Left-px(120), px(uiV4TitleH)), p.pageTitle, c.Text, title)
	p.textLeft(dc, box(r.Left+px(uiV4ContextPadX), r.Top+px(uiV4SubY), r.Right-r.Left-px(40), px(uiV4SubH)), p.table, c.Muted, sub)
	// 详情按钮（分栏图形图标 + 可读名称）
	insp := box(r.Right-px(108), r.Top+px(16), px(88), px(28))
	drawSecondaryButton(dc, p, c, insp, "查看详情", true, d.hoverIn(insp))
	iconDetail(dc, p, box(insp.Left+px(10), insp.Top+(insp.Bottom-insp.Top-px(14))/2, px(14), px(14)), c.Text)
	d.hits.addFocus(insp, act("inspector", "", 0), "查看详情")
	p.hLine(dc, r.Left, r.Top+ctxH-1, r.Right-r.Left, c.Border)
	return r.Top + ctxH
}

func (d *nativeWindow) paintModule(dc uintptr, l layout) {
	p, c := d.painter, d.painter.col()
	r := l.workArea
	p.fillRect(dc, r, c.Canvas)
	switch d.app.module {
	case moduleAPI:
		d.paintAPI(dc, r)
		if d.app.api.authModal {
			d.paintAuthModal(dc, r)
		}
	case moduleSSH:
		d.paintSSH(dc, r)
	case moduleTrace:
		d.paintTrace(dc, r)
	case moduleAudit:
		d.paintAudit(dc, r)
	case moduleAssets:
		d.paintAssets(dc, r)
	}
}

// 各模块具体绘制见 paint_modules_impl_windows.go。这里保留分发。
var _ = fmt.Sprintf
var _ = strings.TrimSpace
var _ = wapi.RECT{}
