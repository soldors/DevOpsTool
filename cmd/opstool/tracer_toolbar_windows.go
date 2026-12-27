package main

import (
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
	"strings"
)

// 工具栏响应式排布。宽度按物理像素传入，断点统一用 d.px 换算成逻辑像素。
const (
	tracerToolbarWideMin = 1360 // 逻辑像素：达到后无需换行
	tracerToolbarTwoRowH = 78   // 逻辑像素：8 + 28 + 6 + 28 + 8
	tracerToolbarRowH    = 28
	tracerToolbarRowGap  = 6
	tracerToolbarPadX    = 12
	tracerToolbarPadY    = 8
)

func (d *nativeWindow) tracerToolbarHeight(width int32) int32 {
	if d.tracerToolbarTwoRows(width) {
		return d.px(tracerToolbarTwoRowH)
	}
	return d.px(tracerToolbarH)
}

// tracerToolbarTwoRows 报告该宽度是否需要两行工具带。
func (d *nativeWindow) tracerToolbarTwoRows(width int32) bool {
	return width < d.px(tracerToolbarWideMin)
}

// paintTracerToolbar 绘制控制与快筛工具条。
func (d *nativeWindow) paintTracerToolbar(dc uintptr, bar wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	sess := s.activeSession()
	p.fillRect(dc, bar, pal.Surface)
	p.hLine(dc, bar.Left, bar.Bottom-1, bar.Right-bar.Left, pal.Border)
	h := px(tracerToolbarRowH)

	if d.tracerToolbarTwoRows(bar.Right - bar.Left) {
		y := bar.Top + px(tracerToolbarPadY)
		d.paintTracerPrimaryGroup(dc, bar, bar.Left+px(tracerToolbarPadX), y, h, sess,
			bar.Right-px(tracerToolbarPadX), true)
		y += h + px(tracerToolbarRowGap)
		d.paintTracerFilterRow(dc, bar, y, h)
		return
	}

	y := bar.Top + (bar.Bottom-bar.Top-h)/2
	d.paintTracerWideRow(dc, bar, y, h, sess)
}

// paintTracerPrimaryGroup 绘制状态、采集控制和次级操作。
// limit 是可用区域右边界；showMore 为真时在 limit 内预留并绘制更多按钮。
func (d *nativeWindow) paintTracerPrimaryGroup(dc uintptr, bar wapi.RECT, x, y, h int32,
	sess *tracerSession, limit int32, showMore bool) int32 {
	p, px := d.painter, d.px
	rightLimit := limit
	moreW := int32(0)
	if showMore {
		moreW = d.tracerToolbarMoreWidth(dc)
		rightLimit -= moreW + px(4)
	}

	x = d.paintTracerStatusPill(dc, x, y, h, sess)
	x = d.tracerToolBtn(dc, x, y, h, "开始", act("tracer-start", "", 0),
		sess != nil && sess.status != tracerRecording && sess.status != tracerStarting && sess.status != tracerReplay)
	if sess != nil && sess.status == tracerPaused {
		x = d.tracerToolBtn(dc, x, y, h, "继续", act("tracer-resume", "", 0), true)
	} else {
		x = d.tracerToolBtn(dc, x, y, h, "暂停", act("tracer-pause", "", 0),
			sess != nil && sess.status == tracerRecording)
	}
	x = d.tracerToolBtn(dc, x, y, h, "停止", act("tracer-stop", "", 0),
		sess != nil && (sess.status == tracerRecording || sess.status == tracerStarting || sess.status == tracerPaused))

	if sess != nil {
		// 采集模式下拉（录制中禁用）。
		modeLabel := tracer.ModeLabel(sess.engine, sess.mode)
		modeW := d.tracerSelectWidth(dc, modeLabel, px(132))
		if x+modeW <= rightLimit {
			modeR := box(x, y, modeW, h)
			if sess.machine != nil || sess.mode == tracer.ModeLocalOracle || sess.mode == tracer.ModeLocalOCI || isTracerNetMode(sess.mode) {
				// 固定模式：只读胶囊，不画下拉箭头。
				aaFillRoundRect(dc, p, modeR, px(RadiusControl), d.ws().Surface2)
				p.textLeft(dc, box(modeR.Left+px(10), modeR.Top, modeW-px(16), h), p.status, d.ws().Text2, modeLabel)
			} else {
				drawSelect(dc, p, d.painter.col(), modeR, modeLabel,
					sess.machine != nil || sess.status == tracerRecording || sess.status == tracerStarting || sess.status == tracerReplay, d.hoverIn(modeR))
			}
			d.hits.addFocus(modeR, act("tracer-mode", "", 0), "采集模式")
			x = modeR.Right + px(8)
		}

		// 次级操作按可用宽度逐个收纳，放不下的由更多菜单承接。
		secondary := []struct {
			label, kind string
			enabled     bool
		}{
			{"清屏", "tracer-clear", true},
			{"滚底", "tracer-follow", true},
			{"保存快照", "tracer-snapshot", sess.eventCount() > 0},
			{"导出 CSV", "tracer-export", sess.eventCount() > 0},
		}
		for _, it := range secondary {
			w := d.tracerToolBtnWidth(dc, it.label)
			if x+w > rightLimit {
				continue
			}
			x = d.tracerToolBtn(dc, x, y, h, it.label, act(it.kind, "", 0), it.enabled)
		}
	}

	if showMore {
		d.tracerToolMoreBtn(dc, limit-moreW, y, h)
	}
	return x
}

// paintTracerStatusPill 绘制状态胶囊，返回下一个 x。
func (d *nativeWindow) paintTracerStatusPill(dc uintptr, x, y, h int32, sess *tracerSession) int32 {
	p, pal, px := d.painter, d.ws(), d.px
	if sess == nil {
		return x
	}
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
	return pill.Right + px(8)
}

// paintTracerFilterRow 绘制第二行的搜索与筛选，筛选不足时由更多菜单承接。
func (d *nativeWindow) paintTracerFilterRow(dc uintptr, bar wapi.RECT, y, h int32) {
	px := d.px
	left := bar.Left + px(tracerToolbarPadX)
	right := bar.Right - px(tracerToolbarPadX)
	thW, slowW, advW := d.tracerToolbarFilterWidths(dc)

	visAdv, visSlow, visTh := true, true, true
	minSearch := px(120)
	for {
		span, n := int32(0), int32(0)
		if visAdv {
			span += advW
			n++
		}
		if visSlow {
			span += slowW
			n++
		}
		if visTh {
			span += thW
			n++
		}
		if n == 0 || span+px(8)*n+minSearch <= right-left {
			break
		}
		switch {
		case visAdv:
			visAdv = false
		case visSlow:
			visSlow = false
		default:
			visTh = false
		}
	}

	searchRight := d.paintTracerFilterGroup(dc, right, y, h, visTh, visSlow, visAdv)
	if searchRight > left {
		d.paintTracerSearch(dc, box(left, y, searchRight-left, h), traceQuickEdit)
	}
}

// paintTracerFilterGroup 从右向左绘制耗时、仅慢/错和高级过滤，返回剩余右边界。
func (d *nativeWindow) paintTracerFilterGroup(dc uintptr, right, y, h int32,
	visTh, visSlow, visAdv bool) int32 {
	p, px := d.painter, d.px
	s := &d.app.tracer
	thW, slowW, advW := d.tracerToolbarFilterWidths(dc)

	if visAdv {
		r := box(right-advW, y, advW, h)
		drawSelect(dc, p, d.painter.col(), r, d.tracerAdvancedLabel(), false, d.hoverIn(r))
		d.hits.addFocus(r, act("tracer-advanced", "", 0), "高级过滤")
		right = r.Left - px(8)
	}
	if visSlow {
		r := box(right-slowW, y, slowW, h)

		drawSelect(dc, p, d.painter.col(), r, d.tracerSlowControlText(), false, d.hoverIn(r))
		d.hits.addFocus(r, act("tracer-slow-toggle", "", 0), "仅慢/错")
		right = r.Left - px(8)
	}
	if visTh {
		r := box(right-thW, y, thW, h)
		drawSelect(dc, p, d.painter.col(), r, tracerThresholdText(s.filter.MinDurationMS),
			false, d.hoverIn(r))
		d.hits.addFocus(r, act("tracer-threshold2", "", 0), "耗时筛选")
		right = r.Left - px(8)
	}
	return right
}

// paintTracerWideRow 在宽窗口用单行排布全部控件。
func (d *nativeWindow) paintTracerWideRow(dc uintptr, bar wapi.RECT, y, h int32, sess *tracerSession) {
	px := d.px
	left := bar.Left + px(tracerToolbarPadX)
	right := bar.Right - px(tracerToolbarPadX)
	thW, slowW, advW := d.tracerToolbarFilterWidths(dc)
	filterSpan := advW + slowW + thW + px(8)*3
	searchMin := px(140)

	if d.tracerToolbarPrimaryWidth(dc, sess)+px(12)+searchMin+filterSpan <= right-left {
		primaryRight := d.paintTracerPrimaryGroup(dc, bar, left, y, h, sess, right, false)
		filterLeft := d.paintTracerFilterGroup(dc, right, y, h, true, true, true)
		searchLeft := primaryRight + px(12)
		if filterLeft > searchLeft {
			d.paintTracerSearch(dc, box(searchLeft, y, filterLeft-searchLeft, h), traceQuickEdit)
		}
		return
	}

	// 极端字宽下的兜底：保留主要采集控制和搜索，其余全部进入更多菜单。
	limit := right - searchMin - px(12)
	d.paintTracerPrimaryGroup(dc, bar, left, y, h, sess, limit, true)
	searchLeft := limit + px(12)
	if right > searchLeft {
		d.paintTracerSearch(dc, box(searchLeft, y, right-searchLeft, h), traceQuickEdit)
	}
}

// tracerToolbarPrimaryWidth 返回单行状态下全部主要控件的宽度。
func (d *nativeWindow) tracerToolbarPrimaryWidth(dc uintptr, sess *tracerSession) int32 {
	p, px := d.painter, d.px
	if sess == nil {
		return 0
	}
	w := px(20) + textWidth(dc, p.status, sess.status.label()) + px(8)
	w += d.tracerToolBtnWidth(dc, "开始") + px(4)
	if sess.status == tracerPaused {
		w += d.tracerToolBtnWidth(dc, "继续") + px(4)
	} else {
		w += d.tracerToolBtnWidth(dc, "暂停") + px(4)
	}
	w += d.tracerToolBtnWidth(dc, "停止") + px(4)
	w += d.tracerSelectWidth(dc, tracer.ModeLabel(sess.engine, sess.mode), px(132)) + px(8)
	for _, label := range []string{"清屏", "滚底", "保存快照", "导出 CSV"} {
		w += d.tracerToolBtnWidth(dc, label) + px(4)
	}
	return w
}

// tracerToolbarFilterWidths 返回三个筛选下拉的当前文案宽度。
func (d *nativeWindow) tracerToolbarFilterWidths(dc uintptr) (th, slow, adv int32) {
	s := &d.app.tracer
	px := d.px
	return d.tracerSelectWidth(dc, tracerThresholdText(s.filter.MinDurationMS), px(104)),
		d.tracerSelectWidth(dc, d.tracerSlowControlText(), px(84)),
		d.tracerSelectWidth(dc, d.tracerAdvancedLabel(), px(96))
}

// tracerSelectWidth 保证下拉文字完整显示，宽度包含左右内边距和箭头。
func (d *nativeWindow) tracerSelectWidth(dc uintptr, label string, minW int32) int32 {
	return max(minW, textWidth(dc, d.painter.body, label)+d.px(34))
}

// tracerToolbarMoreWidth 返回更多按钮宽度。
func (d *nativeWindow) tracerToolbarMoreWidth(dc uintptr) int32 {
	return d.px(16) + textWidth(dc, d.painter.status, "更多") + d.px(12)
}

// tracerToolMoreBtn 绘制工具栏共用更多按钮。
func (d *nativeWindow) tracerToolMoreBtn(dc uintptr, x, y, h int32) int32 {
	p, pal, px := d.painter, d.ws(), d.px
	w := d.tracerToolbarMoreWidth(dc)
	r := box(x, y, w, h)
	if d.hoverIn(r) {
		p.roundRect(dc, r, px(5), d.painter.col().Hover)
	}
	cy := (r.Top + r.Bottom) / 2
	for i := int32(-1); i <= 1; i++ {
		p.dot(dc, r.Left+px(9)+i*px(4), cy, px(1), pal.Text2)
	}
	p.textLeft(dc, box(r.Left+px(18), r.Top, w-px(20), h), p.status, pal.Text2, "更多")
	d.hits.addFocus(r, act("tracer-toolbar-more", "", 0), "更多操作")
	return r.Right + px(4)
}

// tracerToolBtn 绘制一个无框工具按钮并登记命中，返回下一个 x。
func (d *nativeWindow) tracerToolBtn(dc uintptr, x, y, h int32, label string, a action, enabled bool) int32 {
	p, pal, px := d.painter, d.ws(), d.px
	w := d.tracerToolBtnWidth(dc, label)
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

// tracerToolBtnWidth 返回工具按钮宽度（图标 + 文字 + 内边距）。
func (d *nativeWindow) tracerToolBtnWidth(dc uintptr, label string) int32 {
	return d.px(16) + textWidth(dc, d.painter.status, label) + d.px(12)
}

// tracerDetailActionDef 描述 SQL 详情标题栏右侧动作。
type tracerDetailActionDef struct {
	kind, glyph, label string
}

var tracerDetailActionDefs = []tracerDetailActionDef{
	{"tracer-copy-sql", "⧉", "复制 SQL"},
	{"tracer-copy-sql-params", "⧉", "复制带参 SQL"},
	{"tracer-sql-preview-toggle", "⇄", "原文/带参"},
	{"tracer-format", "≡", "格式化"},
	{"tracer-open-sql", "↗", "在 SQL 编辑器中打开"},
	{"tracer-explain", "◫", "查看执行计划"},
}

func tracerActionEnabled(kind string, sess *tracerSession, ev tracer.TraceEvent, selected bool) bool {
	if sess == nil || !selected {
		return false
	}
	sql := strings.TrimSpace(ev.SQL) != ""
	switch kind {
	case "tracer-copy-sql-params", "tracer-sql-preview-toggle":
		return sql && (sess.engine == tracer.EngineOracle || sess.engine == tracer.EngineMSSQL || ev.Engine == tracer.EngineMSSQL) && len(ev.Params) > 0
	case "tracer-explain":
		if sess.engine == tracer.EngineOracle {
			_, live := sess.impl.(*tracer.OracleEngine)
			return live && ev.SQLID != "" && ev.InstanceID > 0 && ev.ChildNumber >= 0 && !isTracerNetMode(sess.mode) && sess.mode != tracer.ModeLocalOCI
		}
	}
	return sql
}

func (d *nativeWindow) paintTracerDetailHeader(dc uintptr, head wapi.RECT) {
	d.paintTracerDetailHeaderFor(dc, head, d.tracerVisibleEvents())
}

func (d *nativeWindow) paintTracerDetailHeaderFor(dc uintptr, head wapi.RECT, events []tracer.TraceEvent) {
	p, pal, px := d.painter, d.ws(), d.px
	s := &d.app.tracer
	headH := head.Bottom - head.Top

	full := []string{"SQL 详情", "绑定参数 / 上下文", "Top SQL 聚合", "阻塞 / 属性"}
	short := []string{"SQL", "参数", "Top SQL", "阻塞"}
	compact := []string{"SQL", "参数", "Top", "阻塞"}
	type tabVariant struct {
		labels   []string
		pad, gap int32
	}
	variants := []tabVariant{
		{full, px(20), px(4)},
		{full, px(14), px(2)},
		{short, px(20), px(4)},
		{short, px(12), px(2)},
		{compact, px(10), px(2)},
	}

	actionsW := int32(0)
	for _, a := range tracerDetailActionDefs {
		actionsW += d.tracerDetailActionWidth(dc, a) + px(4)
	}
	moreW := d.tracerDetailMoreWidth(dc)
	avail := head.Right - head.Left - px(20)

	labels, pad, gap := full, px(20), px(4)
	showAll, showMore := false, false
	if w, _ := tracerTabRowWidth(dc, p.body, full, pad, gap); w+px(8)+actionsW <= avail {
		showAll = true
	} else {
		for _, v := range variants {
			w, _ := tracerTabRowWidth(dc, p.body, v.labels, v.pad, v.gap)
			if w+px(8)+moreW <= avail {
				labels, pad, gap, showMore = v.labels, v.pad, v.gap, true
				break
			}
		}
		if !showMore {
			last := variants[len(variants)-1]
			labels, pad, gap, showMore = last.labels, last.pad, last.gap, true
		}
	}

	right := head.Right - px(10)
	if showAll {
		ev, selected := d.tracerSelectedEvent(events)
		sess := s.activeSession()
		bx := right
		for i := len(tracerDetailActionDefs) - 1; i >= 0; i-- {
			a := tracerDetailActionDefs[i]
			w := d.tracerDetailActionWidth(dc, a)
			btn := box(bx-w, head.Top+px(5), w, headH-px(10))
			ink := pal.Disabled
			enabled := tracerActionEnabled(a.kind, sess, ev, selected)
			label := a.glyph + " " + a.label
			if enabled {
				ink = pal.Text2
				if d.hoverIn(btn) {
					aaFillRoundRect(dc, p, btn, px(RadiusControl), p.col().Hover)
				}
				d.hits.addFocus(btn, act(a.kind, "", 0), a.label)
			}
			if enabled && a.kind == "tracer-sql-preview-toggle" && s.sqlPreview {
				aaFillRoundRect(dc, p, btn, px(RadiusControl), pal.AccentSoft)
				ink = pal.AccentText
				label = a.glyph + " 带参预览"
			}
			p.textLeft(dc, box(btn.Left+px(7), btn.Top, w-px(12), btn.Bottom-btn.Top), p.status, ink, label)
			bx = btn.Left - px(4)
		}
	} else {
		moreR := box(right-moreW, head.Top+px(5), moreW, headH-px(10))
		if d.hoverIn(moreR) {
			aaFillRoundRect(dc, p, moreR, px(RadiusControl), d.painter.col().Hover)
		}
		cy := (moreR.Top + moreR.Bottom) / 2
		for i := int32(-1); i <= 1; i++ {
			p.dot(dc, moreR.Left+px(9)+i*px(4), cy, px(1), pal.Text2)
		}
		p.textLeft(dc, box(moreR.Left+px(18), moreR.Top, moreR.Right-moreR.Left-px(20),
			moreR.Bottom-moreR.Top), p.status, pal.Text2, "更多")
		d.hits.addFocus(moreR, act("tracer-detail-more", "", 0), "更多详情操作")
	}

	x := head.Left + px(10)
	_, widths := tracerTabRowWidth(dc, p.body, labels, pad, gap)
	for i, label := range labels {
		w := widths[i]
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
		x = tab.Right + gap
	}
}

// tracerTabRowWidth 返回页签总宽和每个页签宽度；宽度包含文字与内边距。
func tracerTabRowWidth(dc uintptr, font uintptr, labels []string, pad, gap int32) (int32, []int32) {
	widths := make([]int32, len(labels))
	total := int32(0)
	for i, label := range labels {
		widths[i] = textWidth(dc, font, label) + pad
		total += widths[i]
		if i > 0 {
			total += gap
		}
	}
	return total, widths
}

// tracerDetailActionWidth 测量详情动作按钮，包含图标、空格与文字。
func (d *nativeWindow) tracerDetailActionWidth(dc uintptr, a tracerDetailActionDef) int32 {
	return d.px(18) + textWidth(dc, d.painter.status, a.glyph+" "+a.label)
}

// tracerDetailMoreWidth 返回详情标题栏更多按钮宽度。
func (d *nativeWindow) tracerDetailMoreWidth(dc uintptr) int32 {
	return d.px(18) + textWidth(dc, d.painter.status, "更多") + d.px(8)
}

// tracerToolbarAction 处理工具栏/详情标题栏新增的「更多」动作。
// 集成方只需在 tracerDispatch 开头调用：if d.tracerToolbarAction(a) { return true }。
func (d *nativeWindow) tracerToolbarAction(a action) bool {
	switch a.kind {
	case "tracer-toolbar-more":
		d.openTracerToolbarMoreMenu()
		return true
	case "tracer-detail-more":
		d.openTracerDetailMoreMenu()
		return true
	}
	return false
}

// openTracerToolbarMoreMenu 打开共用更多菜单，回调统一走 d.dispatch。
func (d *nativeWindow) openTracerToolbarMoreMenu() {
	if d == nil {
		return
	}
	s := &d.app.tracer
	sess := s.activeSession()
	modeLabel, modeDisabled := "不可用", true
	if sess != nil {
		modeLabel = tracer.ModeLabel(sess.engine, sess.mode)
		modeDisabled = sess.machine != nil || sess.mode == tracer.ModeLocalOracle || sess.mode == tracer.ModeLocalOCI || isTracerNetMode(sess.mode) || sess.status == tracerRecording || sess.status == tracerStarting || sess.status == tracerReplay
	}
	hasData := sess != nil && sess.eventCount() > 0
	items := []explorerMenuEntry{
		sshMenuSection("采集"),
		{label: "采集模式 · " + modeLabel, kind: "tracer-mode", disabled: modeDisabled},
		{label: "清屏", kind: "tracer-clear"},
		{label: "滚底", kind: "tracer-follow", checked: s.follow},
		{label: "保存快照", kind: "tracer-snapshot", disabled: !hasData},
		{label: "导出 CSV", kind: "tracer-export", disabled: !hasData},
		{label: "保存脱敏快照", kind: "tracer-snapshot-redacted", disabled: !hasData},
		{label: "导出脱敏 CSV", kind: "tracer-export-redacted", disabled: !hasData},
		{sep: true},
		sshMenuSection("筛选"),
		{label: "耗时筛选 · " + tracerThresholdText(s.filter.MinDurationMS), kind: "tracer-threshold2"},
		{label: "仅慢/错 · " + d.tracerSlowLabel(), kind: "tracer-slow-toggle"},
		{label: d.tracerAdvancedLabel(), kind: "tracer-advanced"},
	}
	x, y := d.tracerToolbarAnchor("tracer-toolbar-more")
	d.openTitledContextMenu("更多操作", items, x, y, func(kind string) {
		d.dispatch(act(kind, "", 0))
	})
}

// openTracerDetailMoreMenu 打开 SQL 详情标题栏的更多动作菜单。
func (d *nativeWindow) openTracerDetailMoreMenu() {
	if d == nil {
		return
	}
	icons := map[string]int{
		"tracer-copy-sql":           menuIconCopy,
		"tracer-copy-sql-params":    menuIconCopy,
		"tracer-sql-preview-toggle": menuIconFormat,
		"tracer-format":             menuIconFormat,
		"tracer-open-sql":           menuIconCode,
		"tracer-explain":            menuIconTable,
	}
	sess := d.app.tracer.activeSession()
	ev, selected := d.tracerSelectedEvent(d.tracerVisibleEvents())
	items := make([]explorerMenuEntry, 0, len(tracerDetailActionDefs))
	for _, a := range tracerDetailActionDefs {
		items = append(items, explorerMenuEntry{label: a.label, kind: a.kind, icon: icons[a.kind], disabled: !tracerActionEnabled(a.kind, sess, ev, selected)})
	}
	x, y := d.tracerToolbarAnchor("tracer-detail-more")
	d.openTitledContextMenu("SQL 详情操作", items, x, y, func(kind string) {
		d.dispatch(act(kind, "", 0))
	})
}

func (d *nativeWindow) tracerSlowControlText() string {
	text := "慢/错筛选"
	if d.app.tracer.filter.SlowOnly || d.app.tracer.filter.ErrorOnly {
		text = d.tracerSlowLabel()
	}
	if d.app.tracer.filter.HideNoise {
		text += " · 已隐藏噪音"
	}
	return text
}
