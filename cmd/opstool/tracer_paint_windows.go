package main

// tracer_paint_windows.go · 追踪模块绘制（贴边无外框 + 上下分栏 + 四页签详情）。
//
// 复用：drawSearchField / drawSelect / aaFillRoundRect / v4TabRect /
// paintSQLSplitterHandle / drawEmptyState 等既有原语，视觉与 SQL/API/SSH 一致。

import (
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
)

const (
	tracerHeaderH    = 40
	tracerSearchH    = 30
	tracerPillH      = 24
	tracerTabbarH    = sessionBarHeight
	tracerToolbarH   = 44
	tracerRowH       = 28
	tracerStatusH    = 28
	tracerTargetRowH = 52
)

// paintTracer 是追踪模块入口：激活后走新工作台，否则保留旧「本地执行记录」视图。
func (d *nativeWindow) paintTracer(dc uintptr, r wapi.RECT) {
	if !d.app.tracer.enabled {
		d.paintTrace(dc, r)
		return
	}
	p, pal := d.painter, d.ws()
	p.fillRect(dc, r, pal.Bg)
	sideW := d.ideBrowserWidth(r, d.app.tracer.sideW)
	side := box(r.Left, r.Top, sideW, r.Bottom-r.Top)
	main := box(side.Right, r.Top, r.Right-side.Right, r.Bottom-r.Top)
	d.paintTracerSidebar(dc, side)
	d.paintTracerWorkspace(dc, main)
	hit := d.ideDividerHitRect(side.Right, side.Top, side.Bottom, true)
	d.paintIDEDivider(dc, side.Right, side.Top, side.Bottom, true, d.explorerDragging || d.hoverIn(hit))
	d.hits.add(hit, act("trace-side-resize", "", 0), "拖动调整追踪侧栏宽度")
}

// paintTracerSidebar 绘制左侧「追踪目标」浏览器。
func (d *nativeWindow) paintTracerSidebar(dc uintptr, side wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	tabsH := px(v4TabbarPadV*2 + v4TabBtnH)
	body := box(side.Left, side.Top, side.Right-side.Left, side.Bottom-side.Top-tabsH)
	p.fillRect(dc, body, d.ideSideBg())

	// 标题行：▎追踪目标 + ↻ 刷新 + ＋ 新建。
	header := box(body.Left, body.Top, body.Right-body.Left, px(tracerHeaderH))
	bar := box(header.Left+px(14), header.Top+(px(tracerHeaderH)-px(11))/2, px(3), px(11))
	aaFillRoundRect(dc, p, bar, px(2), pal.Accent)
	p.textLeft(dc, box(bar.Right+px(8), header.Top, header.Right-bar.Right-px(92), px(tracerHeaderH)),
		p.panelTitle, pal.Text, "追踪目标")
	refR := box(header.Right-px(10)-px(44), header.Top+(px(tracerHeaderH)-px(24))/2, px(22), px(24))
	addR := box(refR.Right+px(2), refR.Top, px(22), px(24))
	if d.hoverIn(refR) {
		p.roundRect(dc, refR, px(5), d.painter.col().Hover)
	}
	d.drawTracerGlyph(dc, box(refR.Left+px(5), refR.Top+px(6), px(12), px(12)), tracerGlyphRefresh, pal.Text2)
	d.hits.addFocus(refR, act("tracer-refresh", "", 0), "刷新连接")
	if d.hoverIn(addR) {
		p.roundRect(dc, addR, px(5), d.painter.col().Hover)
	}
	d.drawTracerGlyph(dc, box(addR.Left+px(5), addR.Top+px(6), px(12), px(12)), tracerGlyphPlus, pal.Text2)
	d.hits.addFocus(addR, act("tracer-new-target", "", 0), "新建追踪模板")

	// 搜索框。
	search := box(header.Left+px(v4SearchPadH), header.Bottom+px(4), header.Right-header.Left-px(2*v4SearchPadH), px(tracerSearchH))
	colors := p.col()
	colors.Canvas = d.ideSearchFill()
	drawSearchField(dc, p, colors, search, s.search, d.tracerSearchPlaceholder())
	d.hits.addFocus(search, act("tracer-search", "", 0), "搜索")
	d.app.ssh.filterRect = wapi.RECT{} // 避免与 SSH 搜索框矩形混用

	y := search.Bottom + px(8)
	// 目标页签：类型快筛胶囊（全部 / MS / OR）。
	if s.sidebarTab == 0 {
		pills := []struct{ key, label string }{{"", "全部"}, {"ms", "MS"}, {"or", "OR"}}
		x := search.Left
		for _, it := range pills {
			w := px(48)
			rect := box(x, y, w, px(tracerPillH))
			active := s.engineFilter == it.key
			fill, fg, border := pal.Surface2, pal.Text2, pal.Border
			if active {
				fill, fg, border = pal.AccentSoft, pal.Accent, blendColor(pal.AccentSoft, pal.Accent, 0.35)
			}
			aaFillRoundRect(dc, p, rect, px(6), fill)
			aaStrokeRoundRect(dc, p, rect, px(6), border, 1)
			p.textCenter(dc, rect, p.status, fg, it.label)
			d.hits.addFocus(rect, act("tracer-engine-filter", it.key, 0), "按类型筛选")
			x = rect.Right + px(6)
		}
		y += px(tracerPillH) + px(8)
	}

	list := box(body.Left, y, body.Right-body.Left, body.Bottom-y-px(4))
	switch s.sidebarTab {
	case 0:
		d.paintTracerTargets(dc, list)
	case 1:
		d.paintTracerTemplates(dc, list)
	default:
		d.paintTracerRecords(dc, list)
	}

	// 底部三页签（复用既有 v4 三段式）。
	tabbar := box(side.Left, side.Bottom-tabsH, side.Right-side.Left, tabsH)
	p.fillRect(dc, tabbar, pal.Surface2)
	p.hLine(dc, tabbar.Left, tabbar.Top, tabbar.Right-tabbar.Left, pal.Border)
	labels := []string{"目标", "模板", "记录"}
	for i, label := range labels {
		rect := d.v4TabRect(side, i)
		active := s.sidebarTab == i
		fill, border, fg := pal.Surface, pal.BorderStrong, pal.Text2
		if active {
			fill, border, fg = pal.AccentSoft, blendColor(pal.AccentSoft, pal.Accent, 0.35), pal.Accent
		}
		aaFillRoundRect(dc, p, rect, px(7), fill)
		aaStrokeRoundRect(dc, p, rect, px(7), border, 1)
		p.textCenter(dc, rect, p.status, fg, label)
		d.hits.addFocus(rect, act("tracer-sidebar-tab", "", i), label)
	}
}

func (d *nativeWindow) tracerSearchPlaceholder() string {
	switch d.app.tracer.sidebarTab {
	case 1:
		return "筛选追踪模板..."
	case 2:
		return "筛选历史记录..."
	}
	return "筛选连接名称 / 地址"
}

// paintTracerTargets 绘制连接列表（24×24 引擎徽标 + 在线点 + ··· 菜单）。
func (d *nativeWindow) paintTracerTargets(dc uintptr, list wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	targets := d.tracerFilteredTargets()
	if len(targets) == 0 {
		msg, sub := "没有可追踪的连接", "先在 SQL 模块中新建 SQL Server 或 Oracle 连接"
		if len(d.tracerTargets()) > 0 {
			msg, sub = "没有匹配的连接", "调整筛选关键字或类型后再试"
		}
		p.textCenter(dc, box(list.Left, list.Top+px(40), list.Right-list.Left, px(20)), p.bodyStrong, pal.Text2, msg)
		p.textCenter(dc, box(list.Left+px(12), list.Top+px(64), list.Right-list.Left-px(24), px(20)), p.table, pal.Text3, sub)
		return
	}
	y := list.Top
	rowH := px(tracerTargetRowH)
	for i, t := range targets {
		if y+rowH > list.Bottom {
			break
		}
		row := box(list.Left+px(v4ContentPadH), y, list.Right-list.Left-px(2*v4ContentPadH), rowH)
		selected := s.hostSel == i
		// 行的实际底色：常态透明、悬停浅底、选中强调浅底；也是状态点镂空描边取色来源。
		rowFill := pal.Surface
		if selected {
			rowFill = pal.AccentSoft
			aaFillRoundRect(dc, p, row, px(8), rowFill)
		} else if d.hoverIn(row) {
			rowFill = d.painter.col().Hover
			aaFillRoundRect(dc, p, row, px(8), rowFill)
		}
		badgeFill := pal.Accent
		if t.engine == tracer.EngineOracle {
			badgeFill = blendColor(pal.Accent, d.painter.col().Danger, 0.55)
		}
		// 徽标与在线/暂停状态点走公共入口（与 SSH / SQL 同源同尺寸）。
		dotColor, dotOn := uint32(0), false
		if running, paused := d.tracerTargetState(t.assetID); running || paused {
			dotOn = true
			dotColor = d.painter.col().Success
			if paused && !running {
				dotColor = d.painter.col().Warning
			}
		}
		badge := d.paintSidebarBadge(dc, row, row.Left+px(8), t.engine.Badge(), badgeFill,
			rowFill, dotColor, dotOn)
		textX := badge.Right + px(10)
		textR := row.Right - px(34) - textX
		p.textLeft(dc, box(textX, row.Top+px(9), textR, px(18)), p.bodyStrong, pal.Text, t.name)
		sub := t.host + ":" + t.port
		if t.database != "" {
			sub += " · " + t.database
		}
		p.textLeft(dc, box(textX, row.Top+px(27), textR, px(16)), p.status, d.painter.col().Muted, sub)
		// ··· 菜单按钮。
		more := box(row.Right-px(26), row.Top+(rowH-px(20))/2, px(20), px(20))
		if d.hoverIn(more) || selected {
			p.roundRect(dc, more, px(4), d.painter.col().Hover)
		}
		for k := 0; k < 3; k++ {
			p.dot(dc, more.Left+px(6)+int32(k)*px(4), more.Top+px(10), px(1), d.painter.col().Muted)
		}
		d.hits.addFocus(row, act("tracer-target", t.assetID, i), t.name)
		d.hits.add(more, act("tracer-target-menu", t.assetID, i), "连接菜单 "+t.name)
		y += rowH
	}
}

// paintTracerTemplates 绘制模板列表。
func (d *nativeWindow) paintTracerTemplates(dc uintptr, list wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	kw := lowerTrim(s.search)
	y := list.Top
	rowH := px(56)
	for i, tpl := range s.templates {
		if kw != "" && !strings.Contains(strings.ToLower(tpl.Name+" "+tpl.Desc), kw) {
			continue
		}
		if y+rowH > list.Bottom {
			break
		}
		row := box(list.Left+px(v4ContentPadH), y, list.Right-list.Left-px(2*v4ContentPadH), rowH)
		if d.hoverIn(row) {
			aaFillRoundRect(dc, p, row, px(8), d.painter.col().Hover)
		}
		p.textLeft(dc, box(row.Left+px(10), row.Top+px(8), row.Right-row.Left-px(20), px(18)),
			p.bodyStrong, pal.Text, tpl.Name)
		p.textLeft(dc, box(row.Left+px(10), row.Top+px(28), row.Right-row.Left-px(20), px(16)),
			p.status, d.painter.col().Muted, tpl.Desc)
		d.hits.addFocus(row, act("tracer-template", "", i), tpl.Name)
		y += rowH
	}
	if y == list.Top {
		p.textCenter(dc, box(list.Left, list.Top+px(40), list.Right-list.Left, px(20)), p.body, pal.Text3, "暂无匹配模板")
	}
}

// paintTracerRecords 绘制历史快照列表。
func (d *nativeWindow) paintTracerRecords(dc uintptr, list wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	kw := lowerTrim(s.search)
	if s.records == nil {
		d.tracerReloadRecords()
	}
	y := list.Top
	rowH := px(56)
	shown := 0
	for i, rec := range s.records {
		name := rec.Name
		if name == "" {
			name = "未命名快照"
		}
		if kw != "" && !strings.Contains(strings.ToLower(name+" "+rec.Host), kw) {
			continue
		}
		if y+rowH > list.Bottom {
			break
		}
		row := box(list.Left+px(v4ContentPadH), y, list.Right-list.Left-px(2*v4ContentPadH), rowH)
		if d.hoverIn(row) {
			aaFillRoundRect(dc, p, row, px(8), d.painter.col().Hover)
		}
		badge := box(row.Left+px(8), row.Top+px(8), px(24), px(24))
		fill := pal.Accent
		if rec.Engine == tracer.EngineOracle {
			fill = blendColor(pal.Accent, d.painter.col().Danger, 0.55)
		}
		aaFillRoundRect(dc, p, badge, px(6), fill)
		p.textCenter(dc, badge, p.badge, pal.AccentOnFill, rec.Engine.Badge())
		textX := badge.Right + px(10)
		p.textLeft(dc, box(textX, row.Top+px(8), row.Right-textX-px(10), px(18)), p.bodyStrong, pal.Text, name)
		sub := rec.SavedAt.Format("01-02 15:04") + " · " + itoa(rec.Events) + " 条"
		if rec.Err != "" {
			sub = "快照损坏：" + rec.Err
		}
		p.textLeft(dc, box(textX, row.Top+px(28), row.Right-textX-px(10), px(16)), p.status, d.painter.col().Muted, sub)
		d.hits.addFocus(row, act("tracer-record", rec.Path, i), name)
		y += rowH
		shown++
	}
	if shown == 0 {
		p.textCenter(dc, box(list.Left, list.Top+px(40), list.Right-list.Left, px(20)), p.body, pal.Text3, "暂无历史快照")
		p.textCenter(dc, box(list.Left+px(12), list.Top+px(64), list.Right-list.Left-px(24), px(18)), p.table, pal.Text3, "录制中点击「保存快照」即可留存")
	}
}

// tracerTargetState 返回该连接是否有录制中/暂停的标签。
func (d *nativeWindow) tracerTargetState(assetID string) (running, paused bool) {
	for _, sess := range d.app.tracer.sessionsOf(assetID) {
		switch sess.status {
		case tracerRecording:
			running = true
		case tracerPaused:
			paused = true
		}
	}
	return
}

// paintTracerWorkspace 绘制右侧工作区（标签栏 + 工具栏 + 分栏）。
func (d *nativeWindow) paintTracerWorkspace(dc uintptr, main wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	sess := s.activeSession()
	if sess == nil {
		p.fillRect(dc, main, pal.Surface)
		d.paintTracerWelcome(dc, main)
		return
	}
	p.fillRect(dc, main, pal.Surface)
	// 顶部会话标签栏。
	tabH := px(tracerTabbarH)
	tabs := box(main.Left, main.Top, main.Right-main.Left, tabH)
	p.fillRect(dc, tabs, pal.Surface2)
	p.hLine(dc, tabs.Left, tabs.Bottom-1, tabs.Right-tabs.Left, pal.Border)
	d.paintTracerTabs(dc, tabs)

	body := box(main.Left, tabs.Bottom, main.Right-main.Left, main.Bottom-tabs.Bottom)
	d.paintTracerToolbar(dc, box(body.Left, body.Top, body.Right-body.Left, px(tracerToolbarH)))
	d.paintTracerSplit(dc, box(body.Left, body.Top+px(tracerToolbarH), body.Right-body.Left, body.Bottom-body.Top-px(tracerToolbarH)))
}

// paintTracerTabs 绘制多会话标签（状态点 + 引擎徽标 + 条数 + ×）。
func (d *nativeWindow) paintTracerTabs(dc uintptr, tabs wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	x := tabs.Left + px(PaneContentPad)
	for i, sess := range s.sessions {
		label := sess.connName
		count := sess.ring.Len()
		if count > 0 {
			label += " (" + tracerCountShort(count) + ")"
		}
		tw := px(30) + textWidth(dc, p.bodyStrong, label) + px(44)
		tr := d.workspaceTabRect(tabs, x, tw)
		if tr.Right > tabs.Right-px(10) {
			break
		}
		active := i == s.active
		font, tc := d.paintWorkspaceTab(dc, tr, active)
		dot := d.painter.col().Muted
		switch sess.status {
		case tracerRecording:
			dot = d.painter.col().Success
		case tracerPaused:
			dot = d.painter.col().Warning
		case tracerReplay:
			dot = pal.Accent
		}
		p.dot(dc, tr.Left+px(11), (tr.Top+tr.Bottom)/2, px(3), dot)
		badge := box(tr.Left+px(17), tr.Top+(tr.Bottom-tr.Top-px(14))/2, px(14), px(14))
		fill := pal.Accent
		if sess.engine == tracer.EngineOracle {
			fill = blendColor(pal.Accent, d.painter.col().Danger, 0.55)
		}
		aaFillRoundRect(dc, p, badge, px(3), fill)
		lbl := label
		if textWidth(dc, p.badge, sess.engine.Badge()) > badge.Right-badge.Left {
			lbl = label
		}
		p.textCenter(dc, badge, p.badge, pal.AccentOnFill, sess.engine.Badge())
		textLeft := badge.Right + px(6)
		textW := tr.Right - px(26) - textLeft
		p.textLeft(dc, box(textLeft, tr.Top, textW, tr.Bottom-tr.Top), font, tc, lbl)
		// 先登记切换区，再登记 ×（× 命中优先，绝不被标签吞掉）。
		d.hits.addFocus(tr, act("tracer-tab", "", i), sess.connName)
		cl := box(tr.Right-px(22), tr.Top+(tr.Bottom-tr.Top-px(14))/2, px(14), px(14))
		if active || d.hoverIn(tr) {
			drawCloseCross(dc, p, cl, d.painter.col().Muted)
		}
		d.hits.add(cl, act("tracer-tab-close", "", i), "关闭追踪标签")
		x = tr.Right + px(4)
	}
}

// drawCloseCross 绘制 × 关闭图标。
func drawCloseCross(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	aaLine(dc, r.Left, r.Top, r.Right, r.Bottom, color, 1.2)
	aaLine(dc, r.Left, r.Bottom, r.Right, r.Top, color, 1.2)
}

// tracerCountShort 把条数简写为 1.2k。
func tracerCountShort(n int) string {
	if n < 1000 {
		return itoa(n)
	}
	return formatFloat1(float64(n)/1000) + "k"
}

func formatFloat1(v float64) string {
	whole := int(v)
	frac := int((v-float64(whole))*10 + 0.5)
	if frac >= 10 {
		whole++
		frac = 0
	}
	return itoa(whole) + "." + itoa(frac)
}

// paintTracerToolbar 绘制控制与快筛工具条。
func (d *nativeWindow) paintTracerToolbar(dc uintptr, bar wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	sess := s.activeSession()
	p.fillRect(dc, bar, pal.Surface)
	p.hLine(dc, bar.Left, bar.Bottom-1, bar.Right-bar.Left, pal.Border)
	y := bar.Top + px(8)
	h := px(28)
	x := bar.Left + px(PaneContentPad)

	// 状态胶囊。
	dotColor := d.painter.col().Muted
	switch sess.status {
	case tracerRecording:
		dotColor = d.painter.col().Success
	case tracerPaused:
		dotColor = d.painter.col().Warning
	case tracerReplay:
		dotColor = pal.Accent
	case tracerFailed:
		dotColor = d.painter.col().Danger
	}
	statusLabel := sess.status.label()
	sw := px(20) + textWidth(dc, p.status, statusLabel)
	pill := box(x, y, sw, h)
	aaFillRoundRect(dc, p, pill, px(6), pal.Surface2)
	p.dot(dc, pill.Left+px(9), (pill.Top+pill.Bottom)/2, px(3), dotColor)
	p.textLeft(dc, box(pill.Left+px(16), pill.Top, sw-px(20), h), p.status, pal.Text2, statusLabel)
	x = pill.Right + px(8)

	// 开始 / 暂停 / 停止。
	x = d.tracerToolBtn(dc, x, y, h, "开始", act("tracer-start", "", 0), sess.status != tracerRecording)
	if sess.status == tracerPaused {
		x = d.tracerToolBtn(dc, x, y, h, "继续", act("tracer-resume", "", 0), true)
	} else {
		x = d.tracerToolBtn(dc, x, y, h, "暂停", act("tracer-pause", "", 0), sess.status == tracerRecording)
	}
	x = d.tracerToolBtn(dc, x, y, h, "停止", act("tracer-stop", "", 0),
		sess.status == tracerRecording || sess.status == tracerPaused)
	// 采集模式下拉（录制中禁用）。
	modeW := px(132)
	modeR := box(x, y, modeW, h)
	drawSelect(dc, p, d.painter.col(), modeR, tracer.ModeLabel(sess.engine, sess.mode),
		sess.status == tracerRecording, d.hoverIn(modeR))
	d.hits.addFocus(modeR, act("tracer-mode", "", 0), "采集模式")
	x = modeR.Right + px(8)
	x = d.tracerToolBtn(dc, x, y, h, "清屏", act("tracer-clear", "", 0), true)
	x = d.tracerToolBtn(dc, x, y, h, "滚底", act("tracer-follow", "", 0), true)
	x = d.tracerToolBtn(dc, x, y, h, "保存快照", act("tracer-snapshot", "", 0), sess.ring.Len() > 0)
	x = d.tracerToolBtn(dc, x, y, h, "导出 CSV", act("tracer-export", "", 0), sess.ring.Len() > 0)

	// 右区：快筛搜索 + 耗时 + 仅慢/错 + 高级过滤。
	right := bar.Right - px(12)
	advW := px(96)
	adv := box(right-advW, y, advW, h)
	drawSelect(dc, p, d.painter.col(), adv, "高级过滤", false, d.hoverIn(adv))
	d.hits.addFocus(adv, act("tracer-advanced", "", 0), "高级过滤")
	right = adv.Left - px(8)

	slowW := px(84)
	slowR := box(right-slowW, y, slowW, h)
	drawSelect(dc, p, d.painter.col(), slowR, "仅慢/错", s.filter.SlowOnly || s.filter.ErrorOnly, d.hoverIn(slowR))
	d.hits.addFocus(slowR, act("tracer-slow-toggle", "", 0), "仅慢/错")
	right = slowR.Left - px(8)

	thW := px(104)
	thR := box(right-thW, y, thW, h)
	drawSelect(dc, p, d.painter.col(), thR, tracerThresholdText(s.filter.MinDurationMS), false, d.hoverIn(thR))
	d.hits.addFocus(thR, act("tracer-threshold2", "", 0), "耗时筛选")
	right = thR.Left - px(8)

	searchW := min(px(260), max(px(140), right-bar.Left-px(320)))
	if searchW > 0 {
		sr := box(right-searchW, y, searchW, h)
		drawSearchField(dc, p, d.painter.col(), sr, s.filter.Keyword, "筛选 SQL / 库 / 会话")
		d.hits.addFocus(sr, act("tracer-quick-search", "", 0), "快速筛选")
	}
}

// tracerToolBtn 绘制一个无框工具按钮并登记命中，返回下一个 x。
func (d *nativeWindow) tracerToolBtn(dc uintptr, x, y, h int32, label string, a action, enabled bool) int32 {
	p, pal, px := d.painter, d.ws(), d.px
	w := px(16) + textWidth(dc, p.status, label) + px(12)
	r := box(x, y, w, h)
	ink := pal.Text2
	if !enabled {
		ink = pal.Text3
	}
	if enabled && d.hoverIn(r) {
		p.roundRect(dc, r, px(5), d.painter.col().Hover)
	}
	ir := box(r.Left+px(3), r.Top+(h-px(IconGridSize))/2, px(IconGridSize), px(IconGridSize))
	switch a.kind {
	case "tracer-stop":
		aaFillRoundRect(dc, p, insetRect(ir, px(3), px(3)), px(2), ink)
	case "tracer-pause":
		for _, dx := range []int32{4, 10} {
			aaFillRoundRect(dc, p, box(ir.Left+px(dx), ir.Top+px(3), px(2), px(10)), px(1), ink)
		}
	case "tracer-clear":
		drawSSHClearIcon(dc, p, ir, ink)
	default:
		icon := menuIconPlay
		switch a.kind {
		case "tracer-follow":
			icon = menuIconExpand
		case "tracer-snapshot":
			icon = menuIconBookmark
		case "tracer-export":
			icon = menuIconExport
		}
		d.drawMenuIcon(dc, ir, explorerMenuEntry{icon: icon}, ink)
	}
	p.textLeft(dc, box(r.Left+px(22), r.Top, w-px(24), h), p.status, ink, label)
	if enabled {
		d.hits.addFocus(r, a, label)
	}
	return r.Right + px(4)
}

// paintTracerSplit 绘制上下分栏（事件表 | 详情）。
func (d *nativeWindow) paintTracerSplit(dc uintptr, area wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	splitH := px(7)
	ratio := s.splitRatio
	if ratio < 0.25 {
		ratio = 0.25
	}
	if ratio > 0.82 {
		ratio = 0.82
	}
	topH := int32(float64(area.Bottom-area.Top-splitH) * ratio)
	top := box(area.Left, area.Top, area.Right-area.Left, topH)
	split := box(area.Left, top.Bottom, area.Right-area.Left, splitH)
	bottom := box(area.Left, split.Bottom, area.Right-area.Left, area.Bottom-split.Bottom)

	sess := s.activeSession()
	if sess == nil {
		return
	}
	events := d.tracerEventsInto(sess.frameEvents[:0])
	defer func() { clear(events); sess.frameEvents = events[:0] }()
	d.paintTracerTable(dc, top, events)
	p.fillRect(dc, split, pal.Surface)
	d.paintSQLSplitterHandle(dc, split, pal, false, s.splitDrag)
	d.hits.add(split, act("tracer-split", "", 0), "拖动调整上下分栏")
	d.paintTracerDetails(dc, bottom, events)
}

// tracerColumns 返回当前引擎的列定义（w=0 表示弹性列）。
type tracerColumn struct {
	key   string
	label string
	w     int32
	right bool
}

func (d *nativeWindow) tracerColumns(engine tracer.Engine) []tracerColumn {
	px := d.px
	base := []tracerColumn{
		{key: "time", label: "时间", w: px(96)},
		{key: "kind", label: "类型", w: px(74)},
		{key: "dur", label: "耗时(ms)", w: px(84), right: true},
	}
	if engine == tracer.EngineOracle {
		base = append(base,
			tracerColumn{key: "gets", label: "缓冲读", w: px(80), right: true},
			tracerColumn{key: "reads", label: "磁盘读", w: px(74), right: true},
			tracerColumn{key: "schema", label: "Schema", w: px(96)},
			tracerColumn{key: "sid", label: "SID", w: px(60), right: true},
			tracerColumn{key: "sqlid", label: "SQL_ID", w: px(108)},
			tracerColumn{key: "module", label: "Module", w: px(110)},
		)
	} else {
		base = append(base,
			tracerColumn{key: "cpu", label: "CPU(ms)", w: px(80), right: true},
			tracerColumn{key: "reads", label: "逻辑读", w: px(80), right: true},
			tracerColumn{key: "db", label: "数据库", w: px(96)},
			tracerColumn{key: "spid", label: "SPID", w: px(64), right: true},
			tracerColumn{key: "app", label: "应用名", w: px(110)},
		)
	}
	base = append(base, tracerColumn{key: "sql", label: "SQL 摘要", w: 0})
	return base
}

// paintTracerTable 绘制高密度事件表（虚拟滚动 + 表头排序）。
func (d *nativeWindow) paintTracerTable(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	sess := s.activeSession()

	cols := d.tracerColumns(sess.engine)
	headerH := px(30)
	p.fillRect(dc, r, pal.Surface)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), pal.Surface2)
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, pal.Border)

	fixed := int32(0)
	for _, c := range cols {
		fixed += c.w
	}
	flexW := (r.Right - r.Left) - fixed - px(24)
	if flexW < px(160) {
		flexW = px(160)
	}
	x := r.Left + px(12)
	for i, c := range cols {
		w := c.w
		if w == 0 {
			w = flexW
		}
		txt := box(x, r.Top, w-px(8), headerH)
		label := c.label
		if (i == 0 && s.sortCol == 0) || (i == 2 && s.sortCol == 1) {
			if s.sortDir < 0 {
				label += " ↓"
			} else if c.key == "time" || c.key == "dur" {
				label += " ↑"
			}
		}
		if c.right {
			p.textRight(dc, txt, p.tableHead, d.painter.col().Muted, label)
		} else {
			p.textLeft(dc, txt, p.tableHead, d.painter.col().Muted, label)
		}
		d.hits.add(box(x, r.Top, w, headerH), act("tracer-sort", c.key, i), "按 "+c.label+" 排序")
		x += w
	}

	rowH := px(tracerRowH)
	bodyTop := r.Top + headerH
	visible := int((r.Bottom - bodyTop) / rowH)
	if visible <= 0 {
		return
	}
	start := 0
	if len(events) > visible {
		if s.follow {
			start = len(events) - visible
		} else {
			start = min(s.scroll, max(0, len(events)-visible))
		}
	}
	if len(events) == 0 {
		msg := "等待事件…"
		sub := "双击左侧连接即可开始采集"
		if sess.status == tracerStopped || sess.status == tracerIdle {
			msg, sub = "追踪已停止", "点击工具栏「开始」继续采集，或关闭标签"
		} else if sess.status == tracerFailed {
			msg, sub = "采集失败", sess.lastErr
		} else if s.filter.Keyword != "" || s.filter.MinDurationMS > 0 || s.filter.SlowOnly {
			msg, sub = "没有匹配的事件", "调整右侧快筛条件后再试"
		}
		p.textCenter(dc, box(r.Left, bodyTop+px(40), r.Right-r.Left, px(20)), p.bodyStrong, pal.Text2, msg)
		p.textCenter(dc, box(r.Left+px(20), bodyTop+px(64), r.Right-r.Left-px(40), px(18)), p.table, pal.Text3, sub)
		return
	}
	for i := start; i < len(events) && i < start+visible; i++ {
		ev := events[i]
		y := bodyTop + int32(i-start)*rowH
		row := box(r.Left, y, r.Right-r.Left, rowH)
		if i == s.selected {
			p.fillRect(dc, row, pal.AccentSoft)
		} else if i%2 == 1 {
			p.fillRect(dc, row, blendColor(pal.Surface, pal.Surface2, 0.5))
		}
		cx := r.Left + px(12)
		for _, c := range cols {
			w := c.w
			if w == 0 {
				w = flexW
			}
			cell := box(cx, y, w-px(8), rowH)
			tracerDrawCell(dc, p, d.painter.col(), cell, c, ev, c.right)
			cx += w
		}
		d.hits.addFocus(row, act("tracer-row", "", i), "事件行")
	}
	// 暂停/停止时给出顶部提示条。
	if sess.status == tracerPaused {
		p.textRight(dc, box(r.Left, r.Top, r.Right-r.Left-px(14), headerH), p.status, d.painter.col().Warning, "已暂停采集 · 点击「暂停」恢复")
	}
}

// tracerDrawCell 绘制一个表格单元格。
func tracerDrawCell(dc uintptr, p nativePainter, c colorToken, rect wapi.RECT, col tracerColumn,
	ev tracer.TraceEvent, right bool) {
	text := ""
	ink := c.Text
	switch col.key {
	case "time":
		text = tracer.EventTime(ev.At)
		ink = c.Muted
	case "kind":
		text = string(ev.Kind)
		ink = tracerKindColor(c, ev.Kind)
	case "dur":
		text = formatFloat1(ev.DurationMS)
		switch {
		case ev.Error || ev.DurationMS >= 2000:
			ink = c.Danger
		case ev.DurationMS >= 500:
			ink = c.Warning
		}
	case "cpu":
		text = formatFloat1(ev.CPUMS)
	case "reads":
		if ev.Engine == tracer.EngineOracle {
			text = itoa64(ev.BufferGets)
		} else {
			text = itoa64(ev.LogicalReads)
		}
	case "gets":
		text = itoa64(ev.BufferGets)
	case "db":
		text = ev.Database
		ink = c.Muted
	case "schema":
		text = ev.Schema
		ink = c.Muted
	case "spid":
		text = itoa64(constrainInt(ev.SPID))
		ink = c.Muted
	case "sid":
		text = ev.SessionID
		ink = c.Muted
	case "app":
		text = ev.AppName
		ink = c.Muted
	case "module":
		text = ev.Module
		ink = c.Muted
	case "sqlid":
		text = ev.SQLID
		ink = c.Muted
	case "sql":
		text = ev.Summary(220)
		if ev.Error {
			ink = c.Danger
		}
	}
	if text == "" {
		return
	}
	if right {
		p.textRight(dc, rect, p.table, ink, text)
	} else {
		p.textLeft(dc, rect, p.table, ink, text)
	}
}

// tracerKindColor 返回事件类型的语义色。
func tracerKindColor(c colorToken, k tracer.EventKind) uint32 {
	switch k {
	case tracer.KindError, tracer.KindDeadlock:
		return c.Danger
	case tracer.KindLock:
		return c.Warning
	case tracer.KindRPC:
		return c.Accent
	case tracer.KindBatch:
		return c.Success
	}
	return c.Muted
}

func itoa64(v int64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatInt(v, 10)
}

func constrainInt(v int64) int64 { return v }

// paintTracerDetails 绘制下半区详情（4 子页签 + 右侧动作按钮）。
func (d *nativeWindow) paintTracerDetails(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	p.fillRect(dc, r, pal.Surface)
	headH := px(34)
	head := box(r.Left, r.Top, r.Right-r.Left, headH)
	p.fillRect(dc, head, pal.Surface2)
	p.hLine(dc, head.Left, head.Bottom-1, head.Right-head.Left, pal.Border)

	labels := []string{"SQL 详情", "绑定参数 / 上下文", "Top SQL 聚合", "阻塞 / 属性"}
	x := head.Left + px(10)
	for i, label := range labels {
		w := textWidth(dc, p.body, label) + px(20)
		tab := box(x, head.Top+px(5), w, headH-px(10))
		active := s.detailTab == i
		if active {
			aaFillRoundRect(dc, p, tab, px(5), pal.Surface)
			p.fillRect(dc, box(tab.Left+px(6), tab.Bottom-px(2), tab.Right-tab.Left-px(12), px(2)), pal.Accent)
		}
		fg := pal.Text2
		if active {
			fg = pal.Text
		}
		p.textCenter(dc, tab, p.body, fg, label)
		d.hits.addFocus(tab, act("tracer-detail-tab", "", i), label)
		x = tab.Right + px(4)
	}

	// 右侧同基线动作按钮。
	acts := []struct{ kind, glyph, label string }{
		{"tracer-copy-sql", "⧉", "复制 SQL"},
		{"tracer-format", "≡", "格式化"},
		{"tracer-open-sql", "↗", "在 SQL 编辑器中打开"},
		{"tracer-explain", "◫", "查看执行计划"},
	}
	bx := head.Right - px(10)
	for i := len(acts) - 1; i >= 0; i-- {
		a := acts[i]
		w := px(18) + textWidth(dc, p.status, a.label)
		btn := box(bx-w, head.Top+px(5), w, headH-px(10))
		hover := d.hoverIn(btn)
		if hover {
			aaFillRoundRect(dc, p, btn, px(RadiusControl), d.painter.col().Hover)
		}
		p.textLeft(dc, box(btn.Left+px(7), btn.Top, w-px(12), btn.Bottom-btn.Top), p.status, pal.Text2,
			a.glyph+" "+a.label)
		d.hits.addFocus(btn, act(a.kind, "", 0), a.label)
		bx = btn.Left - px(4)
	}

	body := box(r.Left, head.Bottom, r.Right-r.Left, r.Bottom-head.Bottom)

	switch s.detailTab {
	case 0:
		d.paintTracerSQLDetail(dc, body, events)
	case 1:
		d.paintTracerParams(dc, body, events)
	case 2:
		d.paintTracerTopSQL(dc, body)
	default:
		d.paintTracerBlocking(dc, body, events)
	}
}

// paintTracerSQLDetail 等宽展示完整 SQL。
func (d *nativeWindow) paintTracerSQLDetail(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	ev, ok := d.tracerSelectedEvent(events)
	if !ok {
		p.textCenter(dc, box(r.Left, r.Top+px(30), r.Right-r.Left, px(20)), p.table, pal.Text3, "选择上方事件查看完整 SQL")
		return
	}
	pad := px(14)
	y := r.Top + px(10)
	lineH := px(18)
	// 执行摘要行。
	summary := tracer.EventTime(ev.At) + " · " + string(ev.Kind) + " · " + formatFloat1(ev.DurationMS) + "ms"
	if ev.SPID != 0 {
		summary += " · SPID " + itoa64(ev.SPID)
	}
	if ev.SQLID != "" {
		summary += " · " + ev.SQLID
	}
	p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.status, d.painter.col().Muted, summary)
	y += lineH + px(6)
	lines := wrapTracerText(dc, p.code, ev.SQL, r.Right-r.Left-pad*2)
	maxLines := int((r.Bottom - y - px(8)) / lineH)
	for i, ln := range lines {
		if i >= maxLines {
			break
		}
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.code, pal.Text, ln)
		y += lineH
	}
	if ev.Error && ev.Raw != nil {
		if msg := ev.Raw["message"]; msg != "" {
			p.textLeft(dc, box(r.Left+pad, y+px(4), r.Right-r.Left-pad*2, lineH), p.table, d.painter.col().Danger,
				"错误："+msg)
		}
	}
}

// wrapTracerText 按像素宽度折行（等宽字体）。
func wrapTracerText(dc uintptr, font uintptr, text string, width int32) []string {
	if strings.TrimSpace(text) == "" {
		return []string{"（空）"}
	}
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		raw = strings.TrimRight(raw, "\r")
		if raw == "" {
			out = append(out, "")
			continue
		}
		runes := []rune(raw)
		start := 0
		for start < len(runes) {
			end := len(runes)
			for end > start {
				if textWidth(dc, font, string(runes[start:end])) <= width {
					break
				}
				end--
			}
			if end == start {
				end = start + 1
			}
			out = append(out, string(runes[start:end]))
			start = end
		}
	}
	return out
}

// paintTracerParams 展示绑定参数与执行上下文。
func (d *nativeWindow) paintTracerParams(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	ev, ok := d.tracerSelectedEvent(events)
	if !ok {
		p.textCenter(dc, box(r.Left, r.Top+px(30), r.Right-r.Left, px(20)), p.table, pal.Text3, "选择上方事件查看绑定参数")
		return
	}
	pad := px(14)
	lineH := px(20)
	y := r.Top + px(10)
	rows := [][2]string{
		{"客户端主机", ev.ClientHost},
		{"应用 / Module", firstNonEmpty(ev.AppName, ev.Module)},
		{"登录名", ev.Login},
		{"数据库 / Schema", firstNonEmpty(ev.Database, ev.Schema)},
		{"会话", firstNonEmpty(ev.SessionID, itoa64(ev.SPID))},
		{"CPU / 逻辑读", formatFloat1(ev.CPUMS) + " ms / " + itoa64(maxI64(ev.LogicalReads, ev.BufferGets))},
		{"物理读 / 写入", itoa64(maxI64(ev.PhysicalReads, ev.DiskReads)) + " / " + itoa64(ev.Writes)},
		{"影响行数", itoa64(ev.RowCount)},
	}
	colW := (r.Right - r.Left - pad*2) / 2
	for i, kv := range rows {
		col := int32(i % 2)
		row := int32(i / 2)
		x := r.Left + pad + col*colW
		yy := y + row*lineH
		p.textLeft(dc, box(x, yy, px(96), lineH), p.status, d.painter.col().Muted, kv[0])
		p.textLeft(dc, box(x+px(100), yy, colW-px(110), lineH), p.table, pal.Text, firstNonEmpty(kv[1], "—"))
	}
	y += lineH*int32((len(rows)+1)/2) + px(10)
	p.hLine(dc, r.Left+pad, y, r.Right-r.Left-pad*2, pal.Border)
	y += px(8)
	p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.status, d.painter.col().Muted,
		"绑定参数（"+itoa(len(ev.Params))+"）")
	y += lineH
	if len(ev.Params) == 0 {
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.table, pal.Text3,
			"该事件没有捕获到绑定参数（SQL Server 见 RPC 语句，Oracle 需 V$SQL_BIND_CAPTURE 权限）")
		return
	}
	for _, prm := range ev.Params {
		if y+lineH > r.Bottom-px(6) {
			break
		}
		p.textLeft(dc, box(r.Left+pad, y, px(150), lineH), p.code, pal.Accent, prm.Name)
		p.textLeft(dc, box(r.Left+pad+px(156), y, px(110), lineH), p.status, d.painter.col().Muted, prm.Type)
		p.textLeft(dc, box(r.Left+pad+px(272), y, r.Right-r.Left-pad*2-px(272), lineH), p.code, pal.Text, prm.Value)
		y += lineH
	}
}

// paintTracerTopSQL 展示按指纹聚合的 Top SQL。
func (d *nativeWindow) paintTracerTopSQL(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	top := d.tracerTopSQL()
	headerH := px(28)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), pal.Surface2)
	cols := []struct {
		label string
		w     int32
		right bool
	}{
		{"执行次数", px(80), true},
		{"总耗时(ms)", px(96), true},
		{"平均(ms)", px(88), true},
		{"最大(ms)", px(88), true},
		{"总逻辑读", px(96), true},
		{"异常", px(56), true},
		{"SQL 摘要", 0, false},
	}
	fixed := int32(0)
	for _, c := range cols {
		fixed += c.w
	}
	flex := (r.Right - r.Left) - fixed - px(24)
	if flex < px(160) {
		flex = px(160)
	}
	x := r.Left + px(12)
	for _, c := range cols {
		w := c.w
		if w == 0 {
			w = flex
		}
		if c.right {
			p.textRight(dc, box(x, r.Top, w-px(8), headerH), p.tableHead, d.painter.col().Muted, c.label)
		} else {
			p.textLeft(dc, box(x, r.Top, w-px(8), headerH), p.tableHead, d.painter.col().Muted, c.label)
		}
		x += w
	}
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, pal.Border)
	if len(top) == 0 {
		p.textCenter(dc, box(r.Left, r.Top+px(50), r.Right-r.Left, px(20)), p.table, pal.Text3, "暂无聚合数据")
		return
	}
	rowH := px(tracerRowH)
	y := r.Top + headerH
	for i, t := range top {
		if y+rowH > r.Bottom {
			break
		}
		row := box(r.Left, y, r.Right-r.Left, rowH)
		if i%2 == 1 {
			p.fillRect(dc, row, blendColor(pal.Surface, pal.Surface2, 0.5))
		}
		cx := r.Left + px(12)
		vals := []struct {
			text string
			ink  uint32
		}{
			{itoa64(t.Calls), pal.Text},
			{formatFloat1(t.TotalMS), tracerSlowInk(d.painter.col(), t.TotalMS)},
			{formatFloat1(t.AvgMS()), pal.Text2},
			{formatFloat1(t.MaxMS), tracerSlowInk(d.painter.col(), t.MaxMS)},
			{itoa64(t.TotalLogical), pal.Text2},
			{itoa64(t.Errors), condU32(t.Errors > 0, d.painter.col().Danger, pal.Text3)},
		}
		for ci, c := range cols {
			w := c.w
			if w == 0 {
				w = flex
			}
			cell := box(cx, y, w-px(8), rowH)
			if ci < len(vals) {
				if c.right {
					p.textRight(dc, cell, p.table, vals[ci].ink, vals[ci].text)
				} else {
					p.textLeft(dc, cell, p.table, vals[ci].ink, vals[ci].text)
				}
			} else {
				p.textLeft(dc, cell, p.table, pal.Text, tracer.Summarize(t.Sample, 160))
			}
			cx += w
		}
		d.hits.addFocus(row, act("tracer-top-row", "", i), "Top SQL 行")
		y += rowH
	}
}

func tracerSlowInk(c colorToken, ms float64) uint32 {
	switch {
	case ms >= 2000:
		return c.Danger
	case ms >= 500:
		return c.Warning
	}
	return c.Text
}

// paintTracerBlocking 展示阻塞链与原始属性。
func (d *nativeWindow) paintTracerBlocking(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	ev, ok := d.tracerSelectedEvent(events)
	if !ok {
		p.textCenter(dc, box(r.Left, r.Top+px(30), r.Right-r.Left, px(20)), p.table, pal.Text3, "选择上方事件查看阻塞链")
		return
	}
	pad := px(14)
	lineH := px(20)
	y := r.Top + px(10)
	if ev.Deadlock != nil {
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.bodyStrong, d.painter.col().Danger, "死锁阻塞链")
		y += lineH
		v := ev.Deadlock.Victim
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.table, pal.Text,
			"受害者：SID "+v.SessionID+" · "+firstNonEmpty(v.Login, "—")+" · "+firstNonEmpty(v.Host, "—"))
		y += lineH
		for _, edge := range ev.Deadlock.Cycle {
			p.textLeft(dc, box(r.Left+pad+px(12), y, r.Right-r.Left-pad*2-px(12), lineH), p.code, d.painter.col().Warning, edge)
			y += lineH
		}
		if ev.Deadlock.Resource != "" {
			p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.table, d.painter.col().Muted,
				"冲突资源："+ev.Deadlock.Resource)
			y += lineH
		}
	} else if ev.Kind == tracer.KindLock || ev.Blocker != "" || ev.WaitType != "" {
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.bodyStrong, d.painter.col().Warning, "锁等待 / 阻塞")
		y += lineH
		if ev.Blocker != "" {
			p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.table, pal.Text,
				"阻塞者 → 等待者："+ev.Blocker+" → SID "+firstNonEmpty(ev.SessionID, itoa64(ev.SPID)))
			y += lineH
		}
		if ev.WaitType != "" {
			p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.table, pal.Text2,
				"等待："+ev.WaitType)
			y += lineH
		}
	} else {
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.table, pal.Text3,
			"该事件不是锁等待/死锁；下面是完整原始属性")
		y += lineH
	}
	y += px(6)
	p.hLine(dc, r.Left+pad, y, r.Right-r.Left-pad*2, pal.Border)
	y += px(8)
	if len(ev.Raw) == 0 {
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.table, pal.Text3, "无原始属性")
		return
	}
	keys := make([]string, 0, len(ev.Raw))
	for k := range ev.Raw {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		if y+lineH > r.Bottom-px(6) {
			break
		}
		p.textLeft(dc, box(r.Left+pad, y, px(180), lineH), p.status, d.painter.col().Muted, k)
		p.textLeft(dc, box(r.Left+pad+px(186), y, r.Right-r.Left-pad*2-px(186), lineH), p.table, pal.Text,
			tracer.Summarize(ev.Raw[k], 300))
		y += lineH
	}
}

// paintTracerWelcome 绘制 0 会话欢迎页（1:1 对齐 SQL/SSH 空态）。
func (d *nativeWindow) paintTracerWelcome(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	cx, cy := (r.Left+r.Right)/2, r.Top+(r.Bottom-r.Top)/3
	iconR := box(cx-px(26), cy-px(96), px(52), px(52))
	aaFillRoundRect(dc, p, iconR, px(12), pal.Surface2)
	aaStrokeRoundRect(dc, p, iconR, px(12), pal.Border, 1)
	d.drawTracerGlyph(dc, box(iconR.Left+px(14), iconR.Top+px(14), px(24), px(24)), tracerGlyphRadar, pal.Accent)
	p.textCenter(dc, box(r.Left, iconR.Bottom+px(16), r.Right-r.Left, px(24)), p.pageTitle, pal.Text,
		"没有运行的追踪会话")
	p.textCenter(dc, box(r.Left, iconR.Bottom+px(44), r.Right-r.Left, px(20)), p.table, d.painter.col().Muted,
		"双击左侧 SQL Server / Oracle 连接开始抓包，或直接从下方预设启动")

	targets := d.tracerFilteredTargets()
	btnY := iconR.Bottom + px(78)
	if len(targets) > 0 {
		target := targets[min(s.hostSel, len(targets)-1)]
		btnW := px(120)
		btn := box(cx-px(6)-btnW, btnY, btnW, px(32))
		hover := d.hoverIn(btn)
		bg := pal.Accent
		if hover {
			bg = pal.AccentHover
		}
		aaFillRoundRect(dc, p, btn, px(7), bg)
		p.textCenter(dc, btn, p.bodyStrong, pal.AccentOnFill, "▶ 开始追踪")
		d.hits.addFocus(btn, act("tracer-start", "", 0), "开始追踪")
		second := box(cx+px(6), btnY, px(150), px(32))
		hover2 := d.hoverIn(second)
		aaFillRoundRect(dc, p, second, px(7), condU32(hover2, d.painter.col().Hover, pal.Surface2))
		aaStrokeRoundRect(dc, p, second, px(7), pal.Border, 1)
		p.textCenter(dc, second, p.body, pal.Text2, "⚙ 配置过滤并启动")
		d.hits.addFocus(second, act("tracer-start-filtered", "", 0), "配置过滤并启动")
		caps := box(cx-px(120), btnY+px(42), px(240), px(22))
		p.fillRect(dc, caps, pal.Surface2)
		p.textCenter(dc, caps, p.status, d.painter.col().Muted,
			"• 当前目标: "+target.name+" ("+target.engine.Label()+")")
	} else {
		btn := box(cx-px(80), btnY, px(160), px(32))
		hover := d.hoverIn(btn)
		bg := pal.Accent
		if hover {
			bg = pal.AccentHover
		}
		aaFillRoundRect(dc, p, btn, px(7), bg)
		p.textCenter(dc, btn, p.bodyStrong, pal.AccentOnFill, "+ 新建数据库连接")
		d.hits.addFocus(btn, act("tracer-new-connection", "", 0), "新建数据库连接")
	}

	// 快捷键键帽。
	y := btnY + px(80)
	p.hLine(dc, cx-px(220), y, px(440), pal.Border)
	y += px(18)
	keys := []struct{ label, caps string }{
		{"开始 / 暂停追踪", "F5"},
		{"清空事件流", "Ctrl+L"},
		{"在 SQL 编辑器打开", "Ctrl+E"},
		{"切换左侧栏", "Ctrl+B"},
	}
	for i, kv := range keys {
		col := int32(i % 2)
		row := int32(i / 2)
		x := cx - px(220) + col*px(230)
		yy := y + row*px(30)
		p.textLeft(dc, box(x, yy, px(150), px(24)), p.table, d.painter.col().Muted, kv.label)
		capsR := box(x+px(160), yy, px(50), px(22))
		d.paintKeycap(dc, capsR, kv.caps)
	}

	// 快速模板 / 最近追踪。
	y += px(74)
	p.textLeft(dc, box(cx-px(220), y, px(440), px(20)), p.bodyStrong, pal.Text2, "快速模板 / 最近追踪")
	y += px(24)
	for i := 0; i < 4 && i < len(s.templates); i++ {
		tpl := s.templates[i]
		row := box(cx-px(220), y, px(440), px(28))
		if d.hoverIn(row) {
			aaFillRoundRect(dc, p, row, px(6), d.painter.col().Hover)
		}
		p.textLeft(dc, box(row.Left+px(8), row.Top, px(200), row.Bottom-row.Top), p.table, pal.Accent, tpl.Name)
		p.textLeft(dc, box(row.Left+px(216), row.Top, row.Right-row.Left-px(224), row.Bottom-row.Top),
			p.status, d.painter.col().Muted, tpl.Desc)
		d.hits.addFocus(row, act("tracer-template", "", i), tpl.Name)
		y += px(30)
	}
}

// 追踪图标（矢量，不依赖外部资源）。
const (
	tracerGlyphRefresh = iota
	tracerGlyphPlus
	tracerGlyphRadar
)

// drawTracerGlyph 绘制轻量矢量图标。
func (d *nativeWindow) drawTracerGlyph(dc uintptr, r wapi.RECT, kind int, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	rad := (r.Right - r.Left) / 2
	switch kind {
	case tracerGlyphPlus:
		aaLine(dc, cx-rad, cy, cx+rad, cy, color, 1.6)
		aaLine(dc, cx, cy-rad, cx, cy+rad, color, 1.6)
	case tracerGlyphRefresh:
		aaCircleStroke(dc, cx, cy, rad, color, 1.6)
		aaLine(dc, cx+rad-px2(d), cy-rad+px2(d), cx+rad, cy, color, 1.6)
		aaLine(dc, cx+rad, cy, cx+rad-px2(d), cy+px2(d), color, 1.6)
	default: // radar
		aaCircleStroke(dc, cx, cy, rad, color, 1.6)
		aaCircleStroke(dc, cx, cy, rad/2, color, 1.2)
		aaLine(dc, cx, cy, cx+rad*7/10, cy-rad*7/10, color, 1.6)
	}
}

func px2(d *nativeWindow) int32 { return d.px(2) }

// tracerThresholdText 把耗时阈值渲染为下拉文案。
func tracerThresholdText(ms float64) string {
	switch {
	case ms <= 0:
		return "全部耗时"
	case ms < 500:
		return "≥" + itoa64(int64(ms)) + "ms"
	case ms < 1000:
		return "≥500ms"
	case ms < 5000:
		return "≥1s"
	}
	return "≥5s"
}

// maxI64 返回两个 int64 的较大值。
func maxI64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// sortStrings 稳定排序字符串切片（属性键展示用）。
func sortStrings(list []string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}
