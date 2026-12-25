package main

// D14–D19 · 非 SQL 模块页面：API、SSH、SQL 追踪、审计、资产。
// 各模块共享顶部 context（标题 + 徽标）与工具栏；详细交互在后续轮次完善。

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
