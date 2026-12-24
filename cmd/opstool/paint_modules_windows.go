package main

// D14–D19 · 非 SQL 模块页面：API、SSH、SQL 追踪、审计、资产。
// 各模块共享顶部 context（标题 + 徽标）与工具栏；详细交互在后续轮次完善。

import "github.com/twgh/xcgui/wapi"

// moduleContext 绘制模块通用标题区，返回内容起点 y。
func (d *nativeWindow) moduleContext(dc uintptr, r wapi.RECT, title, sub string) int32 {
	p, c, px := d.painter, d.painter.col(), d.px
	ctxH := px(uiV4ContextHeight)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, ctxH), c.Rail)
	p.textLeft(dc, box(r.Left+px(uiV4ContextPadX), r.Top+px(uiV4TitleY), r.Right-r.Left-px(40), px(uiV4TitleH)), p.pageTitle, c.Text, title)
	p.textLeft(dc, box(r.Left+px(uiV4ContextPadX), r.Top+px(uiV4SubY), r.Right-r.Left-px(40), px(uiV4SubH)), p.table, c.Muted, sub)
	p.hLine(dc, r.Left, r.Top+ctxH-1, r.Right-r.Left, c.Border)
	return r.Top + ctxH
}

func (d *nativeWindow) paintModule(dc uintptr, l layout) {
	r := l.workArea
	d.painter.fillRect(dc, r, d.ideMainBg())
	switch d.app.module {
	case moduleHome:
		d.paintHome(dc, r)
	case moduleAPI:
		d.paintAPI(dc, r)
		if d.app.api.authModal && d.modal.kind != modalAPIAuth {
			d.paintAuthModal(dc, r)
		}
	case moduleSSH:
		d.paintSSH(dc, r)
	case moduleTrace:
		d.paintTracer(dc, r)
	case moduleAudit:
		d.paintAudit(dc, r)
	case moduleAssets:
		d.paintAssets(dc, r)
	}
}
