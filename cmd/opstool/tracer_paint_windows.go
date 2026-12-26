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
func (d *nativeWindow) tracerFrame(r wapi.RECT) (side, main wapi.RECT) {
	sideW := d.ideBrowserWidth(r, d.app.tracer.sideW)
	if d.explorerCollapsed {
		sideW = 0
		d.sidebarFilter.target.field = wapi.RECT{}
	}
	side = box(r.Left, r.Top, sideW, r.Bottom-r.Top)
	main = box(side.Right, r.Top, r.Right-side.Right, r.Bottom-r.Top)
	return
}

func (d *nativeWindow) paintTracer(dc uintptr, r wapi.RECT) {
	if !d.app.tracer.enabled {
		d.paintTrace(dc, r)
		return
	}
	p, pal := d.painter, d.ws()
	p.fillRect(dc, r, pal.Bg)
	side, main := d.tracerFrame(r)
	d.sidebarFilter.quick.field = wapi.RECT{}
	if !blockedRect(side) {
		d.paintTracerSidebar(dc, side)
	}
	d.paintTracerWorkspace(dc, main)
	d.syncSidebarFilterEdits()
	if !blockedRect(side) {
		hit := d.ideDividerHitRect(side.Right, side.Top, side.Bottom, true)
		d.paintIDEDivider(dc, side.Right, side.Top, side.Bottom, true, d.explorerDragging || d.hoverIn(hit))
		d.hits.add(hit, act("trace-side-resize", "", 0), "拖动调整追踪侧栏宽度")
	}
}

// paintTracerSidebar 绘制左侧「追踪目标」浏览器。
func (d *nativeWindow) paintTracerSidebar(dc uintptr, side wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	_, _, _, footer := d.v4Geometry(side)
	body := side
	body.Bottom = footer.Top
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
	d.paintTracerSearch(dc, search, traceTargetEdit)

	y := search.Bottom + px(8)
	// 目标页签：类型快筛胶囊（全部 / MS / OR / MY / PG / 本机）。
	if s.sidebarTab == 0 {
		pills := []struct{ key, label string }{{"", "全部"}, {"ms", "MS"}, {"or", "OR"}}
		hasMy, hasPG := false, false
		for _, t := range d.tracerTargets() {
			hasMy = hasMy || t.engine == tracer.EngineMySQL
			hasPG = hasPG || t.engine == tracer.EnginePostgres
		}
		if (hasMy && hasPG) || s.engineFilter == "my" {
			pills = append(pills, struct{ key, label string }{"my", "MY"})
		}
		if (hasMy && hasPG) || s.engineFilter == "pg" {
			pills = append(pills, struct{ key, label string }{"pg", "PG"})
		}
		if d.app.settings.LocalOracle.Disabled {
			// 本机入口关闭时不追加。
		} else {
			pills = append(pills, struct{ key, label string }{"local", "本机"})
		}
		gap := px(6)
		n := int32(len(pills))
		w := min(px(52), (search.Right-search.Left-gap*(n-1))/max(1, n))
		if w < px(24) {
			w = px(24)
		}
		x := search.Left
		for _, it := range pills {
			if x+w > search.Right && x > search.Left {
				x = search.Left
				y += px(tracerPillH) + px(4)
			}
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
			x = rect.Right + gap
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

	d.paintSidebarSegments(dc, side, footer, d.ideSidePanel(), s.sidebarTab, [3]sidebarSegment{
		{"目标", v4DatabaseIcon, act("tracer-sidebar-tab", "", 0)},
		{"模板", v4FavoriteSegmentIcon, act("tracer-sidebar-tab", "", 1)},
		{"记录", v4ClockIcon, act("tracer-sidebar-tab", "", 2)},
	})
}

func (d *nativeWindow) tracerSearchPlaceholder() string {
	switch d.app.tracer.sidebarTab {
	case 1:
		return "筛选追踪模板..."
	case 2:
		return "筛选历史记录..."
	}
	return "搜索连接、进程或 PID…"
}

type traceSideRow struct {
	group  string
	title  string
	index  int
	height int32
}

func (d *nativeWindow) paintTracerTargets(dc uintptr, list wapi.RECT) {
	s := &d.app.tracer
	p, pal, px := d.painter, d.ws(), d.px
	s.targetsView = list
	targets := d.tracerFilteredTargets()
	rows := make([]traceSideRow, 0, len(targets)+len(s.oci.rows)+3)
	header := func(key, title string, count int) {
		rows = append(rows, traceSideRow{key, title + " (" + itoa(count) + ")", -1, px(34)})
	}
	card := func(key string, i int) { rows = append(rows, traceSideRow{key, "", i, px(tracerTargetRowH)}) }
	if s.engineFilter != "local" {
		header("db", "数据库连接", len(targets))
		if !s.dbClosed {
			for i := range targets {
				card("db", i)
			}
		}
	}
	policy := d.app.settings.LocalOracle
	if !policy.Disabled && (s.engineFilter == "" || s.engineFilter == "local") {
		kw := lowerTrim(s.search)
		n := len(rows)
		header("local", "本机客户端", 0)
		for i, c := range s.oci.rows {
			if kw == "" || strings.Contains(lowerTrim(c.label()+" "+c.arch+" OCI"), kw) {
				card("local", i)
			}
		}
		if policy.showsSelf() && strings.Contains("opstool.exe 本机 sql 当前进程 仅本机 oracle", kw) {
			card("local", -1)
		}
		count := len(rows) - n - 1
		rows[n].title = "本机客户端 (" + itoa(count) + ")"
		if s.oci.loading {
			rows[n].title = "本机客户端 · 刷新中"
		}
		if s.localClosed {
			rows = rows[:n+1]
		}
		// 「网络捕获」独立分组：两个固定网络入口不再混入本机扫描客户端计数。
		nNet := len(rows)
		header("net", "网络捕获", 0)
		if !s.netClosed {
			if kw == "" || strings.Contains(tracerNetSniffSearch, kw) {
				rows = append(rows, traceSideRow{group: "net", index: 0, height: px(tracerTargetRowH)})
			}
			if kw == "" || strings.Contains(tracerNetProxySearch, kw) {
				rows = append(rows, traceSideRow{group: "net", index: 1, height: px(tracerTargetRowH)})
			}
		}
		rows[nNet].title = "网络捕获 (" + itoa(len(rows)-nNet-1) + ")"
	}
	// 以整行为滚动单位，末页从底部回算，避免末张卡片被页脚截断。
	room := list.Bottom - list.Top
	s.targetMax = len(rows)
	for s.targetMax > 0 && rows[s.targetMax-1].height <= room {
		s.targetMax--
		room -= rows[s.targetMax].height
	}
	s.targetOffset = min(s.targetOffset, s.targetMax)
	y := list.Top
	for _, item := range rows[s.targetOffset:] {
		if y+item.height > list.Bottom {
			break
		}
		row := box(list.Left+px(v4ContentPadH), y, list.Right-list.Left-px(2*v4ContentPadH), item.height)
		y += item.height
		if item.title != "" {
			closed := s.dbClosed
			if item.group == "local" {
				closed = s.localClosed
				ref := box(row.Right-px(28), row.Top+px(5), px(24), px(24))
				if d.hoverIn(ref) {
					aaFillRoundRect(dc, p, ref, px(RadiusControl), p.col().Hover)
				}
				d.drawTracerGlyph(dc, insetRect(ref, px(6), px(6)), tracerGlyphRefresh, pal.Text2)
				d.hits.addFocus(ref, act("tracer-oci", "", 0), "刷新本机客户端")
				row.Right = ref.Left
			}
			if item.group == "net" {
				closed = s.netClosed
			}
			drawChevron(dc, p, row.Left+px(12), (row.Top+row.Bottom)/2, px(4), !closed, pal.Text2)
			label := row
			label.Left += px(24)
			p.textLeft(dc, label, p.bodyStrong, pal.Text2, item.title)
			d.hits.addFocus(row, act("tracer-group", item.group, 0), item.title)
			continue
		}
		if item.group == "net" {
			d.paintTracerNetEntry(dc, row, item.index)
			continue
		}
		if item.group == "local" {
			d.paintTracerClient(dc, row, item.index)
			continue
		}
		i := item.index
		t := targets[i]
		rowH := item.height
		selected := s.hostSel == i && !s.oci.self && s.oci.selected.pid == 0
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
		switch t.engine {
		case tracer.EngineOracle:
			badgeFill = blendColor(pal.Accent, d.painter.col().Danger, 0.55)
		case tracer.EngineMySQL:
			badgeFill = blendColor(pal.Accent, d.painter.col().Success, 0.55)
		case tracer.EnginePostgres:
			badgeFill = blendColor(pal.Accent, d.painter.col().Warning, 0.55)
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

	}
	if s.targetMax > 0 {
		h := list.Bottom - list.Top
		thumb := max(px(16), h*int32(len(rows)-s.targetMax)/int32(len(rows)))
		top := list.Top + (h-thumb)*int32(s.targetOffset)/int32(s.targetMax)
		aaFillRoundRect(dc, p, box(list.Right-px(6), top, px(4), thumb), px(2), pal.Text3)
	}
}

// tracerOCIClientState 按 pid + created 匹配本机 OCI 会话的录制/暂停态。
func (d *nativeWindow) tracerOCIClientState(c ociClient) (recording, paused bool) {
	for _, sess := range d.app.tracer.sessions {
		if sess.mode != tracer.ModeLocalOCI || sess.client.pid != c.pid || sess.client.created != c.created {
			continue
		}
		switch sess.status {
		case tracerRecording:
			recording = true
		case tracerPaused:
			paused = true
		}
	}
	return
}

// tracerNetEntryState 返回网络嗅探 / TNS 代理入口的录制/暂停态。
func (d *nativeWindow) tracerNetEntryState(kind string) (recording, paused bool) {
	mode := tracer.ModeOracleSniff
	if kind == "proxy" {
		mode = tracer.ModeOracleProxy
	}
	for _, sess := range d.app.tracer.sessions {
		if sess.mode != mode {
			continue
		}
		switch sess.status {
		case tracerRecording:
			recording = true
		case tracerPaused:
			paused = true
		}
	}
	return
}

func (d *nativeWindow) paintTracerClient(dc uintptr, row wapi.RECT, i int) {
	p, pal, px := d.painter, d.ws(), d.px
	o := &d.app.tracer.oci
	name, sub, key := "OpsTool 本机 SQL", "当前进程 · 仅本机", "self"
	selected, fill := o.self, pal.Text3
	if i >= 0 {
		c := o.rows[i]
		name, sub, key = c.name, "PID "+strconv.FormatUint(uint64(c.pid), 10)+" · "+c.arch, c.label()
		selected, fill = o.selected == c, pal.Accent
	}
	if selected {
		aaFillRoundRect(dc, p, row, px(8), pal.AccentSoft)
	} else if d.hoverIn(row) {
		aaFillRoundRect(dc, p, row, px(8), p.col().Hover)
	}
	badge := d.paintSidebarBadgeOnly(dc, row, row.Left+px(8), "OC", fill)
	x := badge.Right + px(10)
	w := row.Right - px(4) - x
	title := box(x, row.Top+px(9), w, px(18))
	if i >= 0 {
		title.Right -= px(40)
		tag := box(min(title.Right, x+textWidth(dc, p.bodyStrong, name))+px(4), title.Top, px(36), px(18))
		aaFillRoundRect(dc, p, tag, px(RadiusControl), blendColor(d.ideSideBg(), p.col().Success, 0.15))
		p.textCenter(dc, tag, p.badge, p.col().Success, "OCI")
	}
	p.textLeft(dc, title, p.bodyStrong, pal.Text, name)
	p.textLeft(dc, box(x, row.Top+px(27), w, px(16)), p.status, p.col().Muted, sub)
	if i >= 0 {
		if recording, paused := d.tracerOCIClientState(o.rows[i]); recording || paused {
			dotColor := d.painter.col().Success
			if paused && !recording {
				dotColor = d.painter.col().Warning
			}
			p.dot(dc, row.Right-px(10), row.Top+px(18), px(3), dotColor)
		}
	}
	d.hits.addFocus(row, act("tracer-client", key, i), name+" · "+sub)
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
	if s.records == nil && !s.recordsLoading {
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
	p.fillRect(dc, tabs, p.col().TabStripBg)
	p.hLine(dc, tabs.Left, tabs.Bottom-1, tabs.Right-tabs.Left, pal.Border)
	d.paintTracerTabs(dc, tabs)

	body := box(main.Left, tabs.Bottom, main.Right-main.Left, main.Bottom-tabs.Bottom)
	h := d.tracerToolbarHeight(body.Right - body.Left)
	d.paintTracerToolbar(dc, box(body.Left, body.Top, body.Right-body.Left, h))
	body.Top += h
	if sess.engine == tracer.EngineOracle && body.Bottom-body.Top > px(100) {
		d.paintOracleDiagnosticBar(dc, box(body.Left, body.Top, body.Right-body.Left, px(30)), sess)
		body.Top += px(30)
	}
	if sess.apiWindow.valid() {
		bar := box(body.Left, body.Top, body.Right-body.Left, px(26))
		p.fillRect(dc, bar, pal.Surface2)
		clearR := box(bar.Right-px(98), bar.Top, px(94), px(26))
		p.textLeft(dc, box(bar.Left+px(10), bar.Top, max(0, clearR.Left-bar.Left-px(14)), px(26)), p.status, pal.Accent, "API "+sess.apiWindow.label()+" ±1 秒 · 仅按时间匹配")
		p.textRight(dc, clearR, p.status, pal.Accent, "清除时段 ×")
		d.hits.addFocus(clearR, act("tracer-api-clear", "", 0), "清除 API 时间范围")
		body.Top = bar.Bottom
	}
	if !blockedRect(body) {
		d.paintTracerSplit(dc, body)
	}
}

// paintTracerTabs 绘制多会话标签（状态点 + 引擎徽标 + 条数 + ×）。
func (d *nativeWindow) paintTracerTabs(dc uintptr, tabs wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	x := tabs.Left + px(PaneContentPad)
	if len(s.sessions) == 0 {
		return
	}
	right, gap := tabs.Right-px(PaneContentPad), px(4)
	type tabSize struct {
		label         string
		badgeW, width int32
	}
	sizes := make([]tabSize, len(s.sessions))
	total := -gap
	for i, sess := range s.sessions {
		label := sess.connName
		count := sess.eventCount()
		if count > 0 {
			label += " (" + tracerCountShort(count) + ")"
		}
		badgeW := max(px(22), textWidth(dc, p.badge, sess.engine.Badge())+px(6))
		tw := min(px(220), badgeW+textWidth(dc, p.bodyStrong, label)+px(56))
		sizes[i] = tabSize{label, badgeW, tw}
		total += tw + gap
	}
	if total > right-x {
		right = d.paintTracerTabControls(dc, tabs, right) - gap
	}
	available := right - x
	if available < px(80) {
		return
	}
	// 从当前标签向左找能完整放下的最早一项，再向右补齐。
	first := max(0, min(s.active, len(sizes)-1))
	used := sizes[first].width
	for first > 0 && used+gap+sizes[first-1].width <= available {
		first--
		used += gap + sizes[first].width
	}
	for i := first; i < len(sizes); i++ {
		sess := s.sessions[i]
		label, badgeW := sizes[i].label, sizes[i].badgeW
		tr := d.workspaceTabRect(tabs, x, min(available, sizes[i].width))
		if tr.Right > right {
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
		badge := box(tr.Left+px(17), tr.Top+(tr.Bottom-tr.Top-px(16))/2, badgeW, px(16))
		fill := pal.Accent
		switch sess.engine {
		case tracer.EngineOracle:
			fill = blendColor(pal.Accent, d.painter.col().Danger, 0.55)
		case tracer.EngineMySQL:
			fill = blendColor(pal.Accent, d.painter.col().Success, 0.55)
		case tracer.EnginePostgres:
			fill = blendColor(pal.Accent, d.painter.col().Warning, 0.55)
		}
		aaFillRoundRect(dc, p, badge, px(3), fill)
		p.textCenter(dc, badge, p.badge, pal.AccentOnFill, sess.engine.Badge())
		textLeft := badge.Right + px(6)
		textW := tr.Right - px(26) - textLeft
		p.textLeft(dc, box(textLeft, tr.Top, textW, tr.Bottom-tr.Top), font, tc, label)
		// 先登记切换区，再登记 ×（× 命中优先，绝不被标签吞掉）。
		d.hits.addFocus(tr, act("tracer-tab", "", i), sess.connName)
		cl := box(tr.Right-px(20), tr.Top+(tr.Bottom-tr.Top-px(18))/2, px(18), px(18))
		if active || d.hoverIn(tr) {
			ink := pal.Text3
			if d.hoverIn(cl) {
				aaFillRoundRect(dc, p, cl, px(4), pal.Surface3)
				ink = pal.RedHard
			}
			drawCloseCross(dc, p, insetRect(cl, px(5), px(5)), ink)
			d.hits.add(cl, act("tracer-tab-close", "", i), "关闭追踪标签")
		}
		x = tr.Right + px(4)
	}
}

func (d *nativeWindow) paintTracerTabControls(dc uintptr, bar wapi.RECT, right int32) int32 {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	button := func(glyph, hint string, a action, enabled bool) {
		right -= px(24)
		r := box(right, bar.Bottom-px(29), px(24), px(26))
		ink := p.col().Muted
		if enabled {
			ink = pal.Text
			if d.hoverIn(r) {
				aaFillRoundRect(dc, p, r, px(4), pal.Surface3)
				ink = pal.Accent
			}
			d.hits.addFocus(r, a, hint)
		}
		p.textCenter(dc, r, p.body, ink, glyph)
	}
	button("⋯", "更多追踪标签", act("tracer-tabs-all", "", 0), true)
	if right-bar.Left >= px(150) {
		button("›", "下一个追踪标签", act("tracer-tab-step", "", 1), s.active+1 < len(s.sessions))
		button("‹", "上一个追踪标签", act("tracer-tab-step", "", -1), s.active > 0)
	}
	return right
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

func (d *nativeWindow) paintTracerSplit(dc uintptr, area wapi.RECT) {
	s := &d.app.tracer
	v := &s.view
	v.area = area
	height := area.Bottom - area.Top
	// 默认优先展示事件，宽屏最大化后避免详情区随窗口无限增高。
	topHeight := height - 1 - min(d.px(180), height*22/100)
	if s.splitRatio > 0 {
		topHeight = int32(float64(height)*s.splitRatio + 0.5)
	}
	edge := area.Top + d.tracerSplitHeight(area, topHeight)
	top, bottom := area, area
	top.Bottom, bottom.Top = edge, edge+1
	v.table, v.detail = top, bottom
	v.split = d.ideDividerHitRect(edge, area.Left, area.Right, false)
	sess := s.activeSession()
	if sess == nil {
		return
	}
	if v.sessionID != sess.id {
		v.sessionID = sess.id
		v.selectedID = ""
		s.scroll, s.follow = 0, sess.status != tracerReplay
		v.sql.Pos, v.hbar.Pos = 0, 0
	}
	events := d.tracerVisibleEvents()
	if v.selectedID != "" && (s.selected < 0 || s.selected >= len(events) || events[s.selected].ID != v.selectedID) {
		s.selected = -1
		for i := range events {
			if events[i].ID == v.selectedID {
				s.selected = i
				break
			}
		}
	}
	if s.selected >= 0 && s.selected < len(events) {
		v.selectedID = events[s.selected].ID
	} else {
		v.selectedID = ""
	}

	if !blockedRect(top) {
		d.paintTracerTable(dc, top, events)
	}
	v.sql.Visible = false
	v.topBar.Visible = false
	if !blockedRect(bottom) {
		clip := clipToRect(dc, bottom)
		d.paintTracerDetails(dc, bottom, events)
		restoreClip(dc, clip)
	}
	d.paintIDEDivider(dc, edge, area.Left, area.Right, false, s.splitDrag || d.hoverIn(v.split))
	d.hits.add(v.split, act("tracer-split", "", 0), "拖动调整上下分栏")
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
	if engine == tracer.EngineMySQL || engine == tracer.EnginePostgres {
		base = append(base,
			tracerColumn{key: "sid", label: "会话 ID", w: px(70), right: true},
			tracerColumn{key: "db", label: "库", w: px(96)},
			tracerColumn{key: "machine", label: "客户端", w: px(132)},
			tracerColumn{key: "state", label: "状态/等待", w: px(110)},
			tracerColumn{key: "blocker", label: "阻塞者", w: px(70), right: true},
			tracerColumn{key: "sql", label: "SQL 摘要", w: 0},
		)
		return base
	}
	if s := d.app.tracer.activeSession(); s != nil && s.mode == tracer.ModeLocalOracle {
		base = append(base, tracerColumn{key: "clientpid", label: "PID", w: px(70)}, tracerColumn{key: "db", label: "数据库", w: px(106)}, tracerColumn{key: "clientstate", label: "结果", w: px(84)})
	} else if s != nil && isTracerNetMode(s.mode) {
		base = append(base,
			tracerColumn{key: "clientpid", label: "PID", w: px(70)},
			tracerColumn{key: "app", label: "程序", w: px(140)},
			tracerColumn{key: "route", label: "流向(目标)", w: px(210)},
		)
	} else if s != nil && s.mode == tracer.ModeLocalOCI {
		base = append(base,
			tracerColumn{key: "clientpid", label: "PID", w: px(70)},
			tracerColumn{key: "app", label: "程序", w: px(140)},
			tracerColumn{key: "db", label: "服务", w: px(110)},
			tracerColumn{key: "rows", label: "行数", w: px(64), right: true},
			tracerColumn{key: "clientstate", label: "结果", w: px(84)},
		)
	} else if s != nil && s.mode == tracer.ModeSessionV {
		base = append(base, tracerColumn{key: "sid", label: "SID", w: px(60)}, tracerColumn{key: "machine", label: "客户端主机", w: px(144)}, tracerColumn{key: "app", label: "程序", w: px(114)}, tracerColumn{key: "module", label: "Module", w: px(110)}, tracerColumn{key: "sqlid", label: "SQL_ID", w: px(108)})
	} else if engine == tracer.EngineOracle {
		base = append(base,
			tracerColumn{key: "exec", label: "次数", w: px(56), right: true},
			tracerColumn{key: "avg", label: "均耗(ms)", w: px(82), right: true},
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

// 表头与各行共用文字边界，排序命中区仍覆盖整列。
func tracerCellRect(x, y, w, h int32, cols []tracerColumn, i int, px func(int32) int32) wapi.RECT {
	var left int32
	right := px(8)
	if cols[i].right {
		right = px(14)
	} else if i > 0 && cols[i-1].right {
		left = px(6)
	}
	return box(x+left, y, max(0, w-left-right), h)
}

func tracerEmptyText(status tracerRunStatus) (string, string) {
	switch status {
	case tracerRecording:
		return "等待事件…", "正在实时监听，触发目标库或客户端查询后将自动展示"
	case tracerPaused:
		return "采集已暂停", "点击上方「开始」恢复事件接收"
	case tracerStopped:
		return "追踪已停止", "点击工具栏「开始」继续采集，或关闭标签"
	}
	return "等待事件…", "双击左侧目标或点击上方「开始」采集"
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
	v := &s.view
	rowH := px(tracerRowH)
	bodyTop := r.Top + headerH
	v.vbar.Vertical = true
	v.vbar.SetDPI(d.dpi)
	v.hbar.SetDPI(d.dpi)
	rail := px(10)
	totalW := fixed + px(184)
	if totalW > r.Right-r.Left-rail {
		r.Bottom -= rail
	}
	visible := max(0, int((r.Bottom-bodyTop)/rowH))
	if visible == 0 {
		v.vbar.Visible = false
		v.hbar.Visible = false
		return
	}
	if s.follow {
		s.scroll = max(0, len(events)-visible)
	}
	v.vbar.SetMetrics(int64(visible), int64(len(events)), int64(s.scroll))
	s.scroll = int(v.vbar.Pos)
	start := s.scroll
	if v.vbar.Visible {
		r.Right -= rail
		v.vbar.SetTrack(box(r.Right, bodyTop, rail, r.Bottom-bodyTop))
	}
	v.hbar.SetMetrics(int64(r.Right-r.Left), int64(totalW), v.hbar.Pos)
	if v.hbar.Visible {
		v.hbar.SetTrack(box(r.Left, r.Bottom, r.Right-r.Left, rail))
	}
	defer d.drawTraceBars(dc, &v.vbar, &v.hbar)
	saved := clipToRect(dc, r)
	defer restoreClip(dc, saved)
	flexW := max(px(160), r.Right-r.Left-fixed-px(24))
	x := r.Left + px(12) - int32(v.hbar.Pos)
	for i, c := range cols {
		w := c.w
		if w == 0 {
			w = flexW
		}
		if i > 0 && x > r.Left+px(12) {
			drawCrispVLine(p, dc, x-1, r.Top, headerH, d.painter.col().SoftBorder)
		}
		txt := tracerCellRect(x, r.Top, w, headerH, cols, i, px)
		label := c.label
		if c.key == tracerActiveSortKey(s) {
			if s.sortDir < 0 {
				label += " ↓"
			} else {
				label += " ↑"
			}
		}
		if c.right {
			p.textRight(dc, txt, p.tableHead, d.painter.col().Muted, label)
		} else {
			p.textLeft(dc, txt, p.tableHead, d.painter.col().Muted, label)
		}
		if hit := intersectRect(r, box(x, r.Top, w, headerH)); !blockedRect(hit) && tracerSortableKey(c.key) {
			d.hits.add(hit, act("tracer-sort", c.key, i), "按 "+c.label+" 排序")
		}
		x += w
	}

	if len(events) == 0 {
		if sess.mode == tracer.ModeOracleProxy && sess.status == tracerRecording && sess.ring.Len() == 0 {
			d.paintTracerProxyGuide(dc, r, bodyTop, sess)
			return
		}
		msg, sub := tracerEmptyText(sess.status)
		if sess.status == tracerStarting {
			msg, sub = "正在验证采集权限…", "首次采样成功后开始录制"
		} else if sess.ring.Len() > 0 || len(sess.replay) > 0 {
			msg, sub = "没有匹配的事件", "调整筛选条件后再试"
		} else if sess.status == tracerFailed {
			msg, sub = "采集失败", sess.lastErr
		}
		if sess.status == tracerRecording && sess.engine == tracer.EngineOracle {
			switch {
			case sess.mode == tracer.ModeLocalOCI && sess.ring.Len() == 0:
				msg, sub = "等待本机 OCI 调用", "请在目标进程执行 Oracle 操作；本机 OCI Hook 会实时显示 SQL、绑定变量、耗时与事务"
			case sess.mode == tracer.ModeOracleSniff && sess.ring.Len() == 0:
				msg, sub = "等待网络嗅探事件", "请使用客户端执行 Oracle 查询；仅捕获非回环明文 TNS 流量，需要管理员权限"
			case sess.mode == tracer.ModeOracleProxy && sess.ring.Len() == 0:
				msg, sub = "等待 TNS 代理连接", "客户端请改连 "+d.tracerNetListenAddr(sess)+" 后执行 Oracle 查询"
			case sess.machine != nil && sess.ring.Len() == 0:
				msg, sub = "等待本机活跃会话", "请在本机执行查询。短 SQL 可能漏采，中间件连接显示的是服务器主机名"
			case sess.mode == tracer.ModeSQLV && (s.filter.ClientIP != "" || s.filter.ClientHost != ""):
				sub = "共享 SQL 可能没有唯一客户端，请点击上方「本机会话」"
			case sess.mode == tracer.ModeSessionV && s.filter.ClientHost != "":
				msg = "尚未匹配到该主机的会话"
				sub = "请核对 Oracle 返回的客户端主机。短 SQL 可能漏采，中间件连接显示服务器名。"
			case s.filter.ClientIP != "":
				sub = "Oracle 通常只提供主机名，请核对客户端主机条件"
			}
		}
		room := r.Bottom - bodyTop
		drawRichEmptyState(dc, p, d.painter.col(), box(r.Left, bodyTop, r.Right-r.Left, max(0, room)), msg, sub, "", px,
			func(dc uintptr, icon wapi.RECT, ink uint32) { d.drawTracerGlyph(dc, icon, tracerGlyphRadar, ink) })
		return
	}
	for i := start; i < len(events) && i < start+visible; i++ {
		ev := events[i]
		y := bodyTop + int32(i-start)*rowH
		row := box(r.Left, y, r.Right-r.Left, rowH)
		if i == s.selected {
			p.fillRect(dc, row, pal.AccentSoft)
		} else if i%2 == 1 {
			p.fillRect(dc, row, d.painter.col().GridStripe)
		}
		cx := r.Left + px(12) - int32(v.hbar.Pos)
		for j, c := range cols {
			w := c.w
			if w == 0 {
				w = flexW
			}
			if j > 0 && cx > r.Left+px(12) {
				drawCrispVLine(p, dc, cx-1, y, rowH, d.painter.col().SoftBorder)
			}
			cell := tracerCellRect(cx, y, w, rowH, cols, j, px)
			tracerDrawCell(dc, p, d.painter.col(), cell, c, ev, c.right)
			cx += w
		}
		d.hits.addFocus(row, act("tracer-row", "", i), "事件行")
	}

}

// paintTracerProxyGuide 在 TNS 代理已就绪但尚无事件时展示结构化接入引导卡片，
// 替代单行灰字：转发链路、活跃连接数、说明与两个可点击复制按钮同屏呈现。
func (d *nativeWindow) paintTracerProxyGuide(dc uintptr, area wapi.RECT, bodyTop int32, sess *tracerSession) {
	p, pal, px := d.painter, d.ws(), d.px
	avail := area.Right - area.Left
	cardW := min(avail-px(48), px(640))
	if cardW < px(280) {
		cardW = avail - px(24)
	}
	if cardW <= 0 {
		return
	}
	cardH := px(208)
	x := area.Left + (avail-cardW)/2
	room := area.Bottom - bodyTop
	y := bodyTop + max(px(10), (room-cardH)/2)
	if y+cardH > area.Bottom {
		y = max(bodyTop, area.Bottom-cardH-px(6))
	}
	card := box(x, y, cardW, cardH)
	aaFillRoundRect(dc, p, card, px(RadiusModal), pal.Surface2)
	aaStrokeRoundRect(dc, p, card, px(RadiusModal), pal.Border, 1)
	pad := px(22)
	tx := card.Left + pad
	tw := cardW - 2*pad
	p.textLeft(dc, box(tx, card.Top+px(16), tw, px(22)), p.bodyStrong, pal.Text, "TNS 代理已就绪，等待客户端接入")
	listen := d.tracerNetListenAddr(sess)
	if listen == "" && sess.netCfg != nil {
		listen = "127.0.0.1:" + strconv.Itoa(sess.netCfg.ListenPort)
	}
	target := "目标数据库"
	if sess.netCfg != nil {
		target = sess.netCfg.TargetHost + ":" + strconv.Itoa(sess.netCfg.TargetPort)
	}
	p.textLeft(dc, box(tx, card.Top+px(46), tw, px(24)), p.code, pal.Accent, listen+"  →  "+target)
	active := d.tracerNetProxyConnCount(sess)
	p.textLeft(dc, box(tx, card.Top+px(74), tw, px(18)), p.status, pal.Text3, "当前活跃连接 "+itoa(active))
	desc := "请将客户端连接地址改为上述本地地址并重连；如不想修改客户端配置，请改用左侧「本机 OCI」或「网络嗅探」。"
	dy := card.Top + px(98)
	for _, line := range wrapTracerText(dc, p.table, desc, tw) {
		p.textLeft(dc, box(tx, dy, tw, px(18)), p.table, pal.Text2, line)
		dy += px(18)
	}
	by := card.Bottom - px(16) - px(30)
	btnH := px(30)
	w1 := textWidth(dc, p.bodyStrong, "复制监听地址") + px(28)
	b1 := box(tx, by, w1, btnH)
	bg := pal.Accent
	if d.hoverIn(b1) {
		bg = pal.AccentHover
	}
	aaFillRoundRect(dc, p, b1, px(7), bg)
	p.textCenter(dc, b1, p.bodyStrong, p.col().PrimaryText, "复制监听地址")
	d.hits.addFocus(b1, act("tracer-net-copy", "", 0), "复制监听地址")
	w2 := textWidth(dc, p.bodyStrong, "复制 tnsnames 片段") + px(28)
	b2 := box(b1.Right+px(8), by, w2, btnH)
	if d.hoverIn(b2) {
		aaFillRoundRect(dc, p, b2, px(7), p.col().Hover)
	}
	aaStrokeRoundRect(dc, p, b2, px(7), pal.Border, 1)
	p.textCenter(dc, b2, p.bodyStrong, pal.Text2, "复制 tnsnames 片段")
	d.hits.addFocus(b2, act("tracer-net-copy-tns", "", 0), "复制 tnsnames 片段")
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
		text = tracer.OracleCommand(ev)
		ink = tracerKindColor(c, ev.Kind)
	case "dur":
		if ev.OracleSample == tracer.OraclePreviousSample {
			text = "—"
			break
		}
		text = formatFloat1(ev.DurationMS)
		switch {
		case ev.Error || ev.ComparisonMS() >= 2000:
			ink = c.Danger
		case ev.ComparisonMS() >= 500:
			ink = c.Warning
		}
	case "exec":
		if ev.Executions > 0 {
			text = itoa64(ev.Executions)
		}
	case "avg":
		if ev.Executions > 0 {
			text = formatFloat1(ev.ComparisonMS())
		}
	case "cpu":
		text = formatFloat1(ev.CPUMS)
	case "reads":
		if ev.OracleSample == "会话采样" {
			text = "—"
		} else if ev.Engine == tracer.EngineOracle {
			text = itoa64(ev.DiskReads)
		} else {
			text = itoa64(ev.LogicalReads)
		}
	case "gets":
		if ev.OracleSample == "会话采样" {
			text = "—"
		} else {
			text = itoa64(ev.BufferGets)
		}
	case "db":
		text = ev.Database
		ink = c.Muted
	case "schema":
		text = ev.Schema
		ink = c.Muted
	case "spid":
		text = itoa64(ev.SPID)
		ink = c.Muted
	case "sid":
		text = ev.SessionID
		ink = c.Muted
	case "machine":
		text = ev.ClientHost
	case "clientpid":
		text = itoa(ev.ClientPID)
	case "clientstate":
		text = ev.Raw["result"]
	case "route":
		text = ev.Raw["route"]
		if text == "" {
			text = ev.Database
		}
		ink = c.Muted
	case "rows":
		text = itoa64(ev.RowCount)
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
	case "state":
		text = ev.WaitType
		if text == "" {
			text = ev.Raw["state"]
		}
		ink = c.Muted
	case "blocker":
		text = ev.Blocker
		ink = c.Muted
	}
	if text == "" {
		return
	}
	font := p.table
	switch col.key {
	case "time", "dur", "exec", "avg", "cpu", "reads", "gets", "spid", "clientpid", "rows":
		font = p.tableMono
	}
	if right {
		p.textRight(dc, rect, font, ink, text)
	} else {
		p.textLeft(dc, rect, font, ink, text)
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

// paintTracerDetails 绘制下半区详情（4 子页签 + 右侧动作按钮）。
func (d *nativeWindow) paintTracerDetails(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	p.fillRect(dc, r, pal.Surface)
	headH := px(34)
	head := box(r.Left, r.Top, r.Right-r.Left, headH)
	p.fillRect(dc, head, pal.Surface2)
	p.hLine(dc, head.Left, head.Bottom-1, head.Right-head.Left, pal.Border)

	d.paintTracerDetailHeaderFor(dc, head, events)
	body := box(r.Left, head.Bottom, r.Right-r.Left, r.Bottom-head.Bottom)

	if sess := s.activeSession(); sess != nil && sess.engine == tracer.EngineOracle && sess.diag.open {
		d.paintOracleDiagnostic(dc, body, sess)
		return
	}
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

type sqlDetailLine struct {
	text string
	kind uint8 // 0=SQL, 1=绑定位标题, 2=绑定参数, 3=错误, 4=无 SQL 说明
}

// paintTracerSQLDetail 等宽展示完整 SQL，并在其下方紧凑列出绑定参数。
// 用户可在标题栏切换原文/带参预览，无需切到「绑定参数 / 上下文」页签。
func (d *nativeWindow) paintTracerSQLDetail(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	ev, ok := d.tracerSelectedEvent(events)
	if !ok {
		p.textCenter(dc, box(r.Left, r.Top+px(30), r.Right-r.Left, px(20)), p.table, pal.Text3, "选择上方事件查看完整 SQL")
		return
	}
	pad := px(14)
	y := r.Top + px(10)
	lineH := px(18)
	// 执行摘要行。
	summary := tracer.EventTime(ev.At) + " · " + tracer.OracleCommand(ev) + " · " + formatFloat1(ev.DurationMS) + "ms"
	if ev.Engine == tracer.EngineOracle {
		if ev.OracleSample == tracer.OraclePreviousSample {
			summary = tracer.EventTime(ev.At) + " · 耗时未知"
		}
		summary += " · " + ev.OracleSample
		if ev.InstanceID > 0 {
			summary += " · 实例 " + itoa64(ev.InstanceID)
		}
		if ev.Executions > 0 {
			summary += " · " + itoa64(ev.Executions) + " 次 · 平均 " + formatFloat1(ev.ComparisonMS()) + " ms"
		}
		if ev.SPID != 0 {
			summary += " · SID " + itoa64(ev.SPID)
		}
	} else if ev.SPID != 0 {
		summary += " · SPID " + itoa64(ev.SPID)
	}
	if ev.SQLID != "" {
		summary += " · " + ev.SQLID
	}
	preview := s.sqlPreview && len(ev.Params) > 0
	if preview {
		summary += " · 带参预览"
	}
	p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, lineH), p.status, d.painter.col().Muted, summary)
	y += lineH + px(6)
	width := r.Right - r.Left - pad*2
	text := ev.SQL
	textKind := uint8(0)
	if text == "" && ev.Engine == tracer.EngineOracle && (ev.OracleSample == "增量" || ev.OracleSample == "游标累计") {
		text = "尚未取得完整 SQL 正文，已保留游标计数。可在「Oracle 诊断 → 采集完整性」查看补取状态。"
		textKind = 4
	}
	if preview {
		text = tracerFormatSQLWithParams(ev)
	}
	lines := make([]sqlDetailLine, 0, 8)
	add := func(v string, kind uint8) {
		font := p.code
		if kind == 3 || kind == 4 {
			font = p.table
		}
		for _, line := range wrapTracerText(dc, font, v, width) {
			lines = append(lines, sqlDetailLine{text: line, kind: kind})
		}
	}
	add(text, textKind)
	if len(ev.Params) > 0 {
		lines = append(lines, sqlDetailLine{})
		add("绑定参数（"+itoa(len(ev.Params))+"）", 1)
		for _, prm := range ev.Params {
			add(prm.Name+" = "+prm.Value+" ("+prm.Type+")", 2)
		}
	}
	if ev.Error && ev.Raw["message"] != "" {
		add("错误："+ev.Raw["message"], 3)
	}
	if ev.Engine == tracer.EngineOracle && ev.SQL == "" && ev.SQLID != "" {
		if sess := d.app.tracer.activeSession(); sess != nil {
			if _, ok := sess.impl.(*tracer.OracleEngine); ok {
				lines = append(lines, sqlDetailLine{text: "立即补取完整 SQL", kind: 5})
			}
		}
	}
	count := int((r.Bottom - y - px(4)) / lineH)
	if count <= 0 {
		return
	}
	bar := &d.app.tracer.view.sql
	bar.Vertical = true
	bar.SetDPI(d.dpi)
	bar.SetMetrics(int64(count), int64(len(lines)), bar.Pos)
	if bar.Visible {
		bar.SetTrack(box(r.Right-px(10), y, px(10), r.Bottom-y))
		d.drawTraceBars(dc, bar)
	}
	for i := int(bar.Pos); i < min(len(lines), int(bar.Pos)+count); i++ {
		ln := lines[i]
		if ln.kind == 5 {
			bw := textWidth(dc, p.status, ln.text) + px(22)
			br := box(r.Left+pad, y, bw, px(22))
			d.drawAPIGhostButton(dc, br, ln.text, apiGhostButtonStyle{hover: d.hoverIn(br)})
			d.hits.addFocus(br, act("tracer-oracle-fetch-sql", ev.SQLID, 0), "立即补取完整 SQL")
			y += lineH
			continue
		}
		font, ink := p.code, pal.Text
		switch ln.kind {
		case 1:
			font, ink = p.status, p.col().Muted
		case 2:
			ink = pal.Text
		case 3:
			font, ink = p.table, p.col().Danger
		case 4:
			font = p.table
		}
		p.textLeft(dc, box(r.Left+pad, y, width, lineH), font, ink, ln.text)
		y += lineH
	}
}

// wrapTracerText 按像素宽度折行（等宽字体）。
func wrapTracerText(dc uintptr, font uintptr, text string, width int32) []string {
	if strings.TrimSpace(text) == "" {
		return []string{"（空）"}
	}
	return wrapTextByMeasure(text, width, true, func(s string) int32 {
		return textWidth(dc, font, s)
	})
}

// paintTracerParams 展示绑定参数与执行上下文。
func (d *nativeWindow) paintTracerParams(dc uintptr, r wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	ev, ok := d.tracerSelectedEvent(events)
	if !ok {
		p.textCenter(dc, box(r.Left, r.Top+px(30), r.Right-r.Left, px(20)), p.table, pal.Text3, "选择上方事件查看绑定参数")
		return
	}
	if ev.Engine == tracer.EngineOracle {
		d.paintOracleParams(dc, r, ev)
		return
	}
	pad := px(14)
	lineH := px(20)
	y := r.Top + px(10)
	rows := [][2]string{
		{"客户端主机", ev.ClientHost},
		{"客户端 IP", ev.ClientIP},
		{"应用 / Module", firstNonEmpty(ev.AppName, ev.Module)},
		{"登录名", ev.Login},
		{"数据库 / Schema", firstNonEmpty(ev.Database, ev.Schema)},
		{"会话", firstNonEmpty(ev.SessionID, itoa64(ev.SPID))},
		{"CPU / 逻辑读", formatFloat1(ev.CPUMS) + " ms / " + itoa64(max(ev.LogicalReads, ev.BufferGets))},
		{"物理读 / 写入", itoa64(max(ev.PhysicalReads, ev.DiskReads)) + " / " + itoa64(ev.Writes)},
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

// paintTracerTopSQL 展示按指纹聚合的 Top SQL（稳定排序副本 + 可视窗口 + 滚动条）。
func (d *nativeWindow) paintTracerTopSQL(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	v := &s.view
	top := d.tracerTopSQLSorted()
	if sess := s.activeSession(); sess != nil && sess.engine == tracer.EngineOracle {
		if sess.mode == tracer.ModeSessionV && len(top) == 0 {
			p.textCenter(dc, r, p.table, pal.Text3, "活跃会话为即时采样。请使用 V$SQL 增量模式统计执行次数和平均耗时。")
			return
		}
	}
	headerH := px(28)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), pal.Surface2)
	type topCol struct {
		key, label string
		w          int32
		right      bool
	}
	sess := s.activeSession()
	hideLogical := sess != nil && (sess.mode == tracer.ModeLocalOCI || sess.mode == tracer.ModeLocalOracle || isTracerNetMode(sess.mode))
	cols := []topCol{
		{"calls", "执行次数", px(80), true},
		{"total", "总耗时(ms)", px(96), true},
		{"avg", "平均(ms)", px(88), true},
		{"max", "最大(ms)", px(88), true},
	}
	if !hideLogical {
		cols = append(cols, topCol{"logical", "总逻辑读", px(96), true})
	}
	cols = append(cols, topCol{"errors", "异常", px(56), true}, topCol{"", "SQL 摘要", 0, false})
	if sess != nil && sess.engine == tracer.EngineOracle {
		cols[3].label = "峰值均耗"
	}
	rowH := px(tracerRowH)
	bodyTop := r.Top + headerH
	bodyH := max(0, r.Bottom-bodyTop)
	visible := 0
	if rowH > 0 {
		visible = max(0, int(bodyH/rowH))
	}
	v.topBar.Vertical = true
	v.topBar.SetDPI(d.dpi)
	v.topBar.SetMetrics(int64(visible), int64(len(top)), v.topBar.Pos)
	contentRight := r.Right
	if v.topBar.Visible {
		rail := px(10)
		v.topBar.SetTrack(box(r.Right-rail, bodyTop, rail, bodyH))
		contentRight -= rail
	}
	fixed := int32(0)
	for _, c := range cols {
		fixed += c.w
	}
	flex := contentRight - r.Left - fixed - px(24)
	if flex < px(160) {
		flex = px(160)
	}
	sortKey, sortDesc := tracerTopSortState(s)
	x := r.Left + px(12)
	for _, c := range cols {
		w := c.w
		if w == 0 {
			w = flex
		}
		label := c.label
		if c.key != "" && c.key == sortKey {
			if sortDesc {
				label += " ↓"
			} else {
				label += " ↑"
			}
		}
		if c.right {
			p.textRight(dc, box(x, r.Top, w-px(8), headerH), p.tableHead, d.painter.col().Muted, label)
		} else {
			p.textLeft(dc, box(x, r.Top, w-px(8), headerH), p.tableHead, d.painter.col().Muted, label)
		}
		if c.key != "" {
			if hit := intersectRect(r, box(x, r.Top, w, headerH)); !blockedRect(hit) {
				d.hits.add(hit, act("tracer-top-sort", c.key, 0), "按 "+c.label+" 排序")
			}
		}
		x += w
	}
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, pal.Border)
	if len(top) == 0 {
		p.textCenter(dc, box(r.Left, r.Top+px(50), r.Right-r.Left, px(20)), p.table, pal.Text3, "暂无聚合数据")
		return
	}
	start := int(v.topBar.Pos)
	if start < 0 {
		start = 0
	}
	if start > len(top) {
		start = len(top)
	}
	clip := clipToRect(dc, box(r.Left, bodyTop, contentRight-r.Left, bodyH))
	y := bodyTop
	for i := start; i < len(top) && i < start+visible; i++ {
		t := top[i]
		row := box(r.Left, y, contentRight-r.Left, rowH)
		if i%2 == 1 {
			p.fillRect(dc, row, blendColor(pal.Surface, pal.Surface2, 0.5))
		}
		cx := r.Left + px(12)
		type topVal struct {
			text string
			ink  uint32
		}
		vals := []topVal{
			{itoa64(t.Calls), pal.Text},
			{formatFloat1(t.TotalMS), tracerSlowInk(d.painter.col(), t.TotalMS)},
			{formatFloat1(t.AvgMS()), pal.Text2},
			{formatFloat1(t.MaxMS), tracerSlowInk(d.painter.col(), t.MaxMS)},
		}
		if !hideLogical {
			vals = append(vals, topVal{itoa64(t.TotalLogical), pal.Text2})
		}
		vals = append(vals, topVal{itoa64(t.Errors), condU32(t.Errors > 0, d.painter.col().Danger, pal.Text3)})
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
	restoreClip(dc, clip)
	if v.topBar.Visible {
		d.drawTraceBars(dc, &v.topBar)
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
	if ev.Engine == tracer.EngineOracle && ev.OracleSample != "" {
		if ev.OracleSample == "本机 OCI" || ev.OracleSample == "网络嗅探" || ev.OracleSample == "TNS 代理" {
			lines := tracerCaptureContextLines(ev)
			d.paintOracleLines(dc, r, lines)
			return
		}
		text := "等待事件  " + firstNonEmpty(ev.WaitType, "无") + "   阻塞链（阻塞者 → 等待者）  " + firstNonEmpty(ev.Blocker, "无")
		d.paintOracleLines(dc, r, wrapTracerText(dc, p.table, text, r.Right-r.Left-2*pad))
		return
	}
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

// tracerCaptureContextLines 把本机 OCI / 网络捕获事件的结构化上下文拼成
// 键值对行（这些事件没有服务端阻塞链，阻塞/属性页签仍应给出可读信息）。
func tracerCaptureContextLines(ev tracer.TraceEvent) []string {
	rows := [][2]string{
		{"采集模式", ev.OracleSample},
		{"进程名 / PID", firstNonEmpty(ev.AppName, "—") + " / " + itoa(ev.ClientPID)},
		{"客户端主机 / IP", firstNonEmpty(ev.ClientHost, "—") + " / " + firstNonEmpty(ev.ClientIP, "—")},
		{"连接路由", firstNonEmpty(ev.Raw["route"], "—")},
		{"服务 / 库名", firstNonEmpty(ev.Database, "—")},
		{"用户名", firstNonEmpty(ev.Login, "—")},
		{"执行状态 / 行数", condStr(ev.Error, "失败", "成功") + " / " + itoa64(ev.RowCount)},
	}
	if ev.Raw["oraCode"] != "" {
		rows = append(rows, [2]string{"错误码", ev.Raw["oraCode"]})
	}
	if ev.Raw["message"] != "" {
		rows = append(rows, [2]string{"错误消息", ev.Raw["message"]})
	}
	lines := make([]string, 0, len(rows))
	for _, kv := range rows {
		lines = append(lines, kv[0]+"："+kv[1])
	}
	return lines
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
	if s.oci.self || (s.engineFilter == "local" && s.oci.selected.pid == 0) {
		p.textCenter(dc, box(r.Left, iconR.Bottom+px(16), r.Right-r.Left, px(24)), p.pageTitle, pal.Text, "本机客户端")
		hint := "双击左侧进程，按主机与 PID 采样。"
		if s.oci.self {
			hint = "双击 OpsTool 本机 SQL 追踪当前程序。"
		} else if len(s.oci.rows) == 0 {
			hint = "未检测到符合条件的 OCI 客户端，请刷新本机客户端列表。"
			if d.app.settings.LocalOracle.showsSelf() {
				hint = "双击 OpsTool 本机 SQL 追踪当前程序。"
			} else if s.oci.loading {
				hint = "正在检测本机客户端…"
			}
		}
		p.textCenter(dc, box(r.Left, iconR.Bottom+px(48), r.Right-r.Left, px(20)), p.table, pal.Text2, hint)
		return
	}
	if c := s.oci.selected; c.pid != 0 {
		p.textCenter(dc, box(r.Left, iconR.Bottom+px(16), r.Right-r.Left, px(24)), p.pageTitle, pal.Text, c.label())
		p.textCenter(dc, box(r.Left, iconR.Bottom+px(48), r.Right-r.Left, px(20)), p.table, pal.Text2, c.arch+" · "+c.account+" · 已加载 oci.dll · 未采集 SQL")
		p.textCenter(dc, box(r.Left, iconR.Bottom+px(74), r.Right-r.Left, px(20)), p.status, pal.Text2, "双击左侧进程，通过 Oracle 连接按本机与 PID 采样。")
		p.textCenter(dc, box(r.Left+px(10), iconR.Bottom+px(100), r.Right-r.Left-px(20), px(20)), p.status, pal.Text2, c.path)
		btn := box(cx-px(72), iconR.Bottom+px(138), px(144), px(32))
		aaFillRoundRect(dc, p, btn, px(RadiusControl), pal.Accent)
		p.textCenter(dc, btn, p.bodyStrong, pal.AccentOnFill, "重新检测 · F5")
		d.hits.addFocus(btn, act("tracer-oci", "", 0), "重新检测")
		return
	}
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
		v4RefreshIcon(dc, insetRect(r, -d.px(2), -d.px(2)), color)
	default: // radar
		aaCircleStroke(dc, cx, cy, rad, color, 1.6)
		aaCircleStroke(dc, cx, cy, rad/2, color, 1.2)
		aaLine(dc, cx, cy, cx+rad*7/10, cy-rad*7/10, color, 1.6)
	}
}

// tracerThresholdText 把耗时阈值渲染为下拉文案。
func tracerThresholdText(ms float64) string {
	if ms <= 0 {
		return "全部耗时"
	}
	if ms >= 1000 {
		return "≥" + strconv.FormatFloat(ms/1000, 'f', -1, 64) + "s"
	}
	return "≥" + strconv.FormatFloat(ms, 'f', -1, 64) + "ms"
}

// sortStrings 稳定排序字符串切片（属性键展示用）。
func sortStrings(list []string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func (d *nativeWindow) paintTracerSearch(dc uintptr, r wapi.RECT, kind string) {
	d.sidebarFilter.traceEdit(kind).field = r
	d.hits.addFocus(r, act(kind, "", 0), d.sidebarFilterCue(kind))
	d.paintExplorerSearch(dc, r, d.ideSidePanel(), kind, kind+"-clear")
}
func (d *nativeWindow) tracerFilterChanged() {
	s := &d.app.tracer
	if sess := s.activeSession(); sess != nil {
		sess.filter = s.filter
		if sess.mode == tracer.ModeSessionV && sess.machine == nil {
			if oe, ok := sess.impl.(*tracer.OracleEngine); ok {
				oe.SetRecentHost(oracleMachineName(s.filter.ClientHost))
			}
		}
	}
	s.scroll, s.selected = 0, -1
	s.view.selectedID = ""
	s.view.sql.Pos = 0
	d.invalidate()
}
