package main

// D03–D11 · SQL 工作台绘制：对象浏览器、会话标签栏、执行目标条、操作工具栏、
// 编辑器外框（Scintilla 子窗口承载正文）、分栏拖动条、结果区（结果集/消息/历史）、
// 结果详情抽屉。所有交互区域在绘制过程中登记到命中表。

import (
	"fmt"

	"strings"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) paintSQL(dc uintptr, l layout) {
	d.paintSidebar(dc, l)
	d.paintSessionBar(dc, l)
	d.paintTargetBar(dc, l)
	d.paintToolbar(dc, l)
	d.paintEditorFrame(dc, l)
	d.paintSplitter(dc, l)
	d.paintResults(dc, l)
}

// ---------- 对象浏览器（D04） ----------

func (d *nativeWindow) paintSidebar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.sidebar
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Right-1, r.Top, r.Bottom-r.Top, c.Border)

	headerH := px(46)
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(10), r.Right-r.Left-px(28), px(26)), p.panelTitle, c.Text, "资源管理器")
	// 新建连接 + 搜索框
	addR := box(r.Right-px(34), r.Top+px(11), px(22), px(22))
	if d.hoverIn(addR) {
		p.roundRect(dc, addR, px(radiusControl), c.Hover)
	}
	drawPlusGlyph(dc, p, addR, c.Muted)
	d.hits.add(addR, act("asset-new", "", 0), "新建连接")

	searchR := box(r.Left+px(12), r.Top+headerH, r.Right-r.Left-px(24), px(28))
	p.roundRect(dc, searchR, px(radiusControl), c.Panel)
	p.roundFrame(dc, searchR, px(radiusControl), c.Border, 1)
	drawSearchGlyph(dc, p, box(searchR.Left+px(6), searchR.Top+px(6), px(16), px(16)), c.Muted)
	s := d.app.currentSession()
	filter := ""
	if s != nil {
		filter = d.app.sidebarFilter
	}
	p.textLeft(dc, box(searchR.Left+px(28), searchR.Top, searchR.Right-searchR.Left-px(34), searchR.Bottom-searchR.Top), p.table, c.Muted, orDefault(filter, "搜索连接或对象"))

	content := r
	content.Top = searchR.Bottom + px(8)
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(content.Left), uintptr(content.Top), uintptr(content.Right), uintptr(content.Bottom))
		defer gdiRestoreDC.Call(dc, saved)
	}
	y := content.Top - d.app.sidebarScroll
	// 生产 / 测试 分组
	active := d.app.currentSession()
	for _, env := range []environment{envProd, envTest} {
		var items []asset
		for _, a := range d.app.assets {
			if a.env == env && (filter == "" || assetMatches(a, filter)) {
				items = append(items, a)
			}
		}
		if len(items) == 0 {
			continue
		}
		groupH := px(26)
		p.textLeft(dc, box(r.Left+px(16), y, r.Right-r.Left-px(28), groupH), p.tableHead, c.Muted, env.label())
		y += groupH
		for _, a := range items {
			rowH := px(44)
			row := box(r.Left+px(8), y, r.Right-r.Left-px(16), rowH)
			selected := active != nil && active.browse == a.id
			target := active != nil && active.assetID == a.id
			if selected {
				p.roundRect(dc, row, px(radiusControl), c.Selected)
				// 活动行左侧 accent 竖条（参考图 active tree-item）
				p.roundRect(dc, box(row.Left, row.Top+px(8), px(3), rowH-px(16)), px(2), c.Accent)
			} else if d.hoverIn(row) {
				p.roundRect(dc, row, px(radiusControl), c.Hover)
			}
			iconR := box(row.Left+px(10), row.Top+px(13), px(16), px(16))
			drawKindGlyph(dc, p, iconR, a.kind, c.Muted)
			p.textLeft(dc, box(iconR.Right+px(8), row.Top+px(5), row.Right-iconR.Right-px(30), px(18)), p.body, c.Text, a.name)
			sub := a.driver
			if a.kind == moduleSQL {
				sub += "  /  " + a.db
			}
			p.textLeft(dc, box(iconR.Right+px(8), row.Top+px(23), row.Right-iconR.Right-px(30), px(16)), p.status, c.Muted, sub)
			// 已绑定 / 只读标记
			if target {
				bt := box(row.Right-px(56), row.Top+px(13), px(46), px(18))
				p.roundRect(dc, bt, px(9), c.Selected)
				p.textCenter(dc, bt, p.status, c.Accent, "已绑定")
			} else if a.readOnly && a.env == envProd {
				bt := box(row.Right-px(46), row.Top+px(13), px(36), px(18))
				p.roundRect(dc, bt, px(9), c.WarningBg)
				p.textCenter(dc, bt, p.status, c.Warning, "只读")
			}
			if row.Top >= content.Top && row.Bottom <= content.Bottom {
				d.hits.addFocus(row, act2("browse", a.id, ""), a.name)
			}
			y += rowH + px(2)
			// 展开对象（按需分页显示目录项，D04/D13）
			if selected {
				if d.live != nil {
					y = d.paintLiveCatalog(dc, content, y, active)
					continue
				}
				for _, obj := range catalogFor(a.id) {
					if filter != "" && !strings.Contains(strings.ToLower(obj), strings.ToLower(filter)) {
						continue
					}
					orow := box(r.Left+px(28), y, r.Right-r.Left-px(36), px(30))
					objSelected := active.object == obj && active.objectAsset == a.id
					if objSelected {
						p.roundRect(dc, orow, px(radiusControl), c.Selected)
					} else if d.hoverIn(orow) {
						p.roundRect(dc, orow, px(radiusControl), c.Hover)
					}
					drawTableGlyph(dc, p, box(orow.Left+px(8), orow.Top+px(8), px(14), px(14)), c.Muted)
					p.textLeft(dc, box(orow.Left+px(28), orow.Top, orow.Right-orow.Left-px(34), orow.Bottom-orow.Top), p.table, c.Text, obj)
					if orow.Top >= content.Top && orow.Bottom <= content.Bottom {
						d.hits.add(orow, act2("object", a.id, obj), obj)
					}
					y += px(30)
				}
			}
		}
		y += px(8)
	}
	d.app.sidebarBottomY = y
	if maxScroll := max(0, y-content.Bottom+d.app.sidebarScroll); d.app.sidebarScroll > maxScroll {
		d.app.sidebarScroll = maxScroll
		d.invalidate()
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func assetMatches(a asset, filter string) bool {
	f := strings.ToLower(filter)
	if strings.Contains(strings.ToLower(a.name), f) ||
		strings.Contains(strings.ToLower(a.host), f) ||
		strings.Contains(strings.ToLower(a.driver), f) ||
		strings.Contains(strings.ToLower(a.db), f) {
		return true
	}
	for _, o := range catalogFor(a.id) {
		if strings.Contains(strings.ToLower(o), f) {
			return true
		}
	}
	return false
}

func catalogFor(id string) []string {
	switch id {
	case "orders-prod":
		return []string{"sales.orders", "sales.customers", "sales.order_items"}
	case "analytics-prod":
		return []string{"dbo.daily_summary", "dbo.orders_report"}
	case "inventory-staging":
		return []string{"inventory.stock", "inventory.locations"}
	}
	return nil
}

func drawKindGlyph(dc uintptr, p nativePainter, r wapi.RECT, m module, color uint32) {
	switch m {
	case moduleSQL:
		drawDBGlyph(dc, p, r, color)
	case moduleSSH:
		p.roundFrame(dc, box(r.Left+2, r.Top+3, r.Right-r.Left-4, r.Bottom-r.Top-6), 2, color, 1)
		p.hLine(dc, r.Left+5, r.Top+7, 4, color)
	case moduleAPI:
		p.roundFrame(dc, box(r.Left+1, r.Top+3, r.Right-r.Left-2, r.Bottom-r.Top-6), 6, color, 1)
	}
}

func drawTableGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconTable(dc, p, r, color)
}

func drawPlusGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	p.stroke(dc, cx-5, cy, cx+5, cy, color)
	p.stroke(dc, cx, cy-5, cx, cy+5, color)
}

func drawChevron(dc uintptr, p nativePainter, cx, cy int32, size int32, down bool, color uint32) {
	if down {
		p.stroke(dc, cx-size, cy-size/2, cx, cy+size/2, color)
		p.stroke(dc, cx, cy+size/2, cx+size, cy-size/2, color)
	} else {
		p.stroke(dc, cx-size/2, cy-size, cx+size/2, cy, color)
		p.stroke(dc, cx+size/2, cy, cx-size/2, cy+size, color)
	}
}

// ---------- 会话标签栏（D05） ----------

func (d *nativeWindow) paintSessionBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.sessionBar
	p.fillRect(dc, r, c.Rail)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)
	x := r.Left + px(10)
	tabH := r.Bottom - r.Top - px(8)
	for i, s := range d.app.sessions {
		nameW, _ := textSize(dc, p.body, s.name)
		w := nameW + px(52)
		if w < px(120) {
			w = px(120)
		}
		tab := box(x, r.Top+px(6), w, tabH)
		active := i == d.app.active
		if active {
			p.roundRect(dc, tab, px(radiusControl), c.Canvas)
			p.hLine(dc, tab.Left+px(8), r.Bottom-px(1), tab.Right-tab.Left-px(16), c.Accent)
		} else if d.hoverIn(tab) {
			p.roundRect(dc, tab, px(radiusControl), c.Hover)
		}
		tc := c.Muted
		if active {
			tc = c.Text
		}
		drawFileGlyph(dc, p, box(tab.Left+px(10), tab.Top+(tabH-px(14))/2, px(14), px(14)), tc)
		p.textLeft(dc, box(tab.Left+px(30), tab.Top, w-px(52), tabH), p.body, tc, s.name)
		// 关闭按钮
		closeR := box(tab.Right-px(26), tab.Top+(tabH-px(18))/2, px(18), px(18))
		if d.hoverIn(closeR) {
			p.roundRect(dc, closeR, px(4), c.Pressed)
		}
		p.stroke(dc, closeR.Left+px(6), closeR.Top+px(6), closeR.Right-px(6), closeR.Bottom-px(6), c.Muted)
		p.stroke(dc, closeR.Left+px(6), closeR.Bottom-px(6), closeR.Right-px(6), closeR.Top+px(6), c.Muted)
		d.hits.add(tab, act("tab", "", i), s.name)
		d.hits.add(closeR, act("tab-close", "", i), "关闭 "+s.name)
		x = tab.Right + px(4)
	}
	// 新建标签 +
	newR := box(x, r.Top+px(6), px(30), tabH)
	if d.hoverIn(newR) {
		p.roundRect(dc, newR, px(radiusControl), c.Hover)
	}
	drawPlusGlyph(dc, p, newR, c.Muted)
	d.hits.addFocus(newR, act("tab-new", "", 0), "新建查询脚本")
}

func drawFileGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconFile(dc, p, r, color)
}

// ---------- 执行目标条（D07） ----------

func (d *nativeWindow) paintTargetBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.targetBar
	s := d.app.currentSession()
	prod := false
	var a *asset
	if s != nil {
		a = d.app.assetFor(s.assetID)
		prod = a != nil && a.env == envProd
	}
	p.fillRect(dc, r, c.Panel)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)
	if prod {
		// 生产侧线：琥珀色竖线
		p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Warning)
	}

	// 双行布局（96DPI 逻辑）：标题 20/26 从 top+8；间距 4；第二行 12/18 从 top+38；上下各 8，高 64。
	titleL := r.Left + px(16)
	titleY := r.Top + px(8)
	row2Y := r.Top + px(38)

	// 先在最右侧分配环境/权限徽标（title 行），再给标题剩余宽度。
	bx := r.Right - px(16)
	drawBadge := func(label string, fg, bg uint32) {
		w, _ := textSize(dc, p.table, label)
		bw := w + px(18)
		br := box(bx-bw, r.Top+px(9), bw, px(22))
		p.roundRect(dc, br, px(11), bg)
		p.textCenter(dc, br, p.table, fg, label)
		bx = br.Left - px(8)
	}
	if a != nil {
		if a.readOnly {
			drawBadge("只读连接", c.Success, c.SuccessBg)
		}
		if a.env == envProd {
			drawBadge("生产环境", c.Warning, c.WarningBg)
		} else {
			drawBadge("测试环境", c.Accent, c.Selected)
		}
	}
	// 标题：占满剩余宽度（到徽标左侧 px(12)），超长省略。
	title := "无活动脚本"
	if s != nil {
		title = strings.TrimSuffix(s.name, ".sql")
	}
	titleW := bx - px(12) - titleL
	if titleW < px(80) {
		titleW = px(80)
	}
	p.textLeft(dc, box(titleL, titleY, titleW, px(26)), p.pageTitle, c.Text, title)

	// 第二行：执行目标（实例 / 库 · 驱动），12/18。
	if a != nil {
		drawDBGlyph(dc, p, box(titleL+px(2), row2Y+px(2), px(12), px(12)), c.Muted)
		tx := titleL + px(22)
		p.textLeft(dc, box(tx, row2Y, px(56), px(18)), p.tableHead, c.Muted, "执行目标")
		tx += px(62)
		p.textLeft(dc, box(tx, row2Y, px(140), px(18)), p.code, c.Text, a.name)
		tx += px(8) + textWidth(dc, p.code, a.name)
		p.textLeft(dc, box(tx, row2Y, r.Right-tx-px(16), px(18)), p.table, c.Muted, " / "+a.db+"  ·  "+a.driver)
	}
}

func textWidth(dc uintptr, font uintptr, s string) int32 {
	w, _ := textSize(dc, font, s)
	return w
}

// ---------- 操作工具栏（D07） ----------

func (d *nativeWindow) paintToolbar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.toolbar
	p.fillRect(dc, r, c.Panel)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)
	s := d.app.currentSession()
	var st status = statusIdle
	if s != nil {
		st = s.status
	}
	running := st == statusRunning || st == statusConnecting || st == statusCanceling

	x := r.Left + px(16)
	btnY := r.Top + (r.Bottom-r.Top-px(buttonHeight))/2

	// 运行按钮（主）
	runLabel := "运行查询"
	if st == statusRunning || st == statusConnecting {
		runLabel = "运行中…"
	}
	runR := box(x, btnY, px(112), px(buttonHeight))
	runDisabled := s == nil || d.app.runningSession != -1
	runBg := c.Primary
	if runDisabled {
		runBg = c.DisabledBg
	}
	p.roundRect(dc, runR, px(radiusControl), runBg)
	drawPlayGlyph(dc, p, box(runR.Left+px(12), runR.Top+px(9), px(14), px(14)), cond(runDisabled, c.DisabledText, c.PrimaryText))
	tc := c.PrimaryText
	if runDisabled {
		tc = c.DisabledText
	}
	p.textLeft(dc, box(runR.Left+px(32), runR.Top, runR.Right-runR.Left-px(40), runR.Bottom-runR.Top), p.bodyStrong, tc, runLabel)
	if !runDisabled {
		d.hits.addFocus(runR, act("run", "", 0), "运行查询")
	}
	x = runR.Right + px(8)

	// 停止按钮
	stopLabel := "停止"
	stopEnabled := st == statusRunning || st == statusConnecting
	if st == statusCanceling {
		stopLabel = "正在取消…"
		stopEnabled = false
	}
	stopR := box(x, btnY, px(76), px(buttonHeight))
	drawSecondaryButton(dc, p, c, stopR, stopLabel, stopEnabled, d.hoverIn(stopR))
	drawStopGlyph(dc, p, box(stopR.Left+px(10), stopR.Top+px(9), px(13), px(13)), cond(!stopEnabled, c.DisabledText, c.Danger))
	if stopEnabled {
		d.hits.addFocus(stopR, act("stop", "", 0), "停止")
	}
	x = stopR.Right + px(12)

	// 分隔
	p.vLine(dc, x, r.Top+px(12), (r.Bottom-r.Top)-px(24), c.Border)
	x += px(12)

	// 格式化（紧凑时收纳到更多）
	if !l.compact {
		fmtR := box(x, btnY, px(84), px(buttonHeight))
		drawSecondaryButton(dc, p, c, fmtR, "格式化", true, d.hoverIn(fmtR))
		d.hits.addFocus(fmtR, act("format", "", 0), "格式化")
		x = fmtR.Right + px(8)
	} else {
		moreR := box(x, btnY, px(72), px(buttonHeight))
		drawSecondaryButton(dc, p, c, moreR, "更多", true, d.hoverIn(moreR))
		drawChevron(dc, p, moreR.Right-px(16), (moreR.Top+moreR.Bottom)/2, px(4), true, c.Muted)
		d.hits.addFocus(moreR, act("format", "", 0), "更多")
		x = moreR.Right + px(8)
	}

	// 右侧：连接选择器
	selW := px(210)
	selR := box(r.Right-px(16)-selW, btnY, selW, px(buttonHeight))
	p.textRight(dc, box(selR.Left-px(40), r.Top, px(36), r.Bottom-r.Top), p.table, c.Muted, "连接")
	drawSelect(dc, p, c, selR, connectionLabel(d.app), running, d.hoverIn(selR))
	d.hits.addFocus(selR, act("conn", "", 0), "查询连接")
}

func connectionLabel(a *appState) string {
	if s := a.currentSession(); s != nil {
		if ast := a.assetFor(s.assetID); ast != nil {
			return ast.name
		}
	}
	return "选择连接"
}

func drawSecondaryButton(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, label string, enabled, hover bool) {
	bg := c.Raised
	if !enabled {
		bg = c.DisabledBg
	} else if hover {
		bg = c.Hover
	}
	p.roundRect(dc, r, px8(p), bg)
	p.roundFrame(dc, r, px8(p), c.Border, 1)
	tc := c.Text
	if !enabled {
		tc = c.DisabledText
	}
	p.textCenter(dc, r, p.body, tc, label)
}

func px8(p nativePainter) int32 { return radiusControl }

func drawSelect(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, label string, disabled, hover bool) {
	bg := c.Raised
	if disabled {
		bg = c.DisabledBg
	} else if hover {
		bg = c.Hover
	}
	p.roundRect(dc, r, px8(p), bg)
	p.roundFrame(dc, r, px8(p), c.Border, 1)
	tc := c.Text
	if disabled {
		tc = c.DisabledText
	}
	p.textLeft(dc, box(r.Left+12, r.Top, r.Right-r.Left-30, r.Bottom-r.Top), p.body, tc, label)
	drawChevron(dc, p, r.Right-14, (r.Top+r.Bottom)/2, 4, true, c.Muted)
}

func cond(b bool, x, y uint32) uint32 {
	if b {
		return x
	}
	return y
}

func drawPlayGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconPlay(dc, p, r, color)
}

func drawStopGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconStop(dc, p, r, color)
}

// ---------- 编辑器外框（Scintilla 覆盖正文） ----------

func (d *nativeWindow) paintEditorFrame(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.editor
	// 编辑区标签栏
	p.fillRect(dc, r, c.Canvas)
	labelH := px(30)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, labelH), c.Raised)
	p.hLine(dc, r.Left, r.Top+labelH-1, r.Right-r.Left, c.Border)
	drawFileGlyph(dc, p, box(r.Left+px(12), r.Top+px(8), px(14), px(14)), c.Muted)
	p.textLeft(dc, box(r.Left+px(32), r.Top, px(120), labelH), p.tableHead, c.Muted, "SQL 编辑器")
	ln, col := 1, 1
	if pane, ok := d.panes[d.sessionID()]; ok {
		ln, col = pane.CaretLineCol()
	}
	p.textRight(dc, box(r.Left, r.Top, r.Right-r.Left-px(14), labelH), p.status, c.Muted, fmt.Sprintf("UTF-8  ·  Ln %d, Col %d", ln, col))
	// 外框
	p.frame(dc, wapi.RECT{Left: r.Left, Top: r.Top, Right: r.Right - 1, Bottom: r.Bottom - 1}, c.Border)
}

func (d *nativeWindow) paintSplitter(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.splitter
	p.fillRect(dc, r, c.Rail)
	// 中部拖动指示条
	cx := (r.Left + r.Right) / 2
	w := px(36)
	p.roundRect(dc, box(cx-w/2, (r.Top+r.Bottom)/2-px(1), w, px(3)), px(2), c.Border)
	d.hits.addFocus(r, act("splitter", "", 0), "调整结果区高度")
}

// ---------- 结果区（D09/D10） ----------

func (d *nativeWindow) paintResults(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.results
	p.fillRect(dc, r, c.Canvas)
	p.frame(dc, wapi.RECT{Left: r.Left, Top: r.Top, Right: r.Right - 1, Bottom: r.Bottom - 1}, c.Border)
	s := d.app.currentSession()
	tabH := px(36)
	// 子标签：结果集 / 执行消息 / 执行历史
	tabs := []string{"结果集", "执行消息", "执行历史"}
	x := r.Left + px(8)
	activeTab := 0
	if s != nil {
		activeTab = s.view.resultTab
	}
	for i, name := range tabs {
		w := px(int32(70 + 8*len([]rune(name))))
		tr := box(x, r.Top+px(2), w, tabH)
		tc := c.Muted
		if i == activeTab {
			tc = c.Text
			p.hLine(dc, tr.Left+px(6), tr.Bottom-1, tr.Right-tr.Left-px(12), c.Accent)
		} else if d.hoverIn(tr) {
			p.roundRect(dc, tr, px(4), c.Hover)
		}
		p.textCenter(dc, tr, p.body, tc, name)
		d.hits.add(tr, act("restab", "", i), name)
		x = tr.Right + px(4)
	}
	// 导出按钮（结果集有数据时可用）
	exportR := box(r.Right-px(112), r.Top+px(4), px(100), px(28))
	canExport := s != nil && s.result != nil && s.result.status == statusDone && activeTab == 0
	exportLabel := "导出 CSV"
	if d.liveExport != "" {
		exportLabel = "取消导出"
		canExport = true
	}
	drawSecondaryButton(dc, p, c, exportR, exportLabel, canExport, d.hoverIn(exportR))
	// 导出图标（同源）叠加在按钮左侧；文案保持右侧。
	ecol := c.Text
	if !canExport {
		ecol = c.DisabledText
	}
	iconExport(dc, p, box(exportR.Left+px(10), exportR.Top+(exportR.Bottom-exportR.Top-px(14))/2, px(14), px(14)), ecol)
	if canExport {
		d.hits.addFocus(exportR, act("export", "", 0), exportLabel)
	}
	p.hLine(dc, r.Left, r.Top+tabH, r.Right-r.Left, c.Border)

	body := wapi.RECT{Left: r.Left, Top: r.Top + tabH + 1, Right: r.Right - 1, Bottom: r.Bottom - 1}
	switch activeTab {
	case 1:
		d.paintMessages(dc, body, s)
	case 2:
		d.paintResultHistory(dc, body)
	default:
		d.paintGrid(dc, body, s)
	}
}

func (d *nativeWindow) paintMessages(dc uintptr, r wapi.RECT, s *session) {
	p, c := d.painter, d.painter.col()
	if s == nil || s.result == nil && s.status == statusIdle {
		drawEmptyState(dc, p, c, r, "暂无执行消息", "运行查询后显示本次执行的反馈。")
		return
	}
	pad := d.px(16)
	y := r.Top + pad
	line := func(text string, font uintptr, color uint32) {
		p.textLeft(dc, box(r.Left+pad, y, r.Right-r.Left-pad*2, d.px(22)), font, color, text)
		y += d.px(24)
	}
	st := s.status
	if s.result != nil {
		line("连接  "+connectionLabel(d.app), p.code, c.Muted)
	}
	switch st {
	case statusDone:
		if s.result != nil {
			if s.result.eivedRows == 0 {
				line(fmt.Sprintf("查询已完成，返回 0 行，耗时 %d ms", s.result.elapsed.Milliseconds()), p.code, c.Success)
			} else {
				line(fmt.Sprintf("读取 %d 行，耗时 %d ms", s.result.eivedRows, s.result.elapsed.Milliseconds()), p.code, c.Success)
			}
			if s.result.truncated {
				line(fmt.Sprintf("已达预览上限 10,000 行，仅显示前 %d 行", s.result.eivedRows), p.code, c.Warning)
			}
		}
	case statusFailed:
		line("查询失败："+resultMessage(s), p.code, c.Danger)
	case statusTimeout:
		line("查询超时："+resultMessage(s), p.code, c.Danger)
	case statusCanceled:
		line("本次查询已取消，可以调整 SQL 后重新运行。", p.code, c.Warning)
	case statusCanceling:
		line("正在取消查询，等待本次查询结束。", p.code, c.Muted)
	case statusRunning:
		line("正在执行查询，可通过「停止」取消。", p.code, c.Muted)
	}
}

func resultMessage(s *session) string {
	if s.result != nil && s.result.message != "" {
		return s.result.message
	}
	return "参见执行日志"
}

func (d *nativeWindow) paintResultHistory(dc uintptr, r wapi.RECT) {
	d.paintHistoryTable(dc, r, d.app.history)
}

func drawEmptyState(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, title, detail string) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	p.roundFrame(dc, box(cx-16, cy-38, 32, 32), 6, c.Border, 1)
	p.textCenter(dc, box(r.Left, cy, r.Right-r.Left, 22), p.bodyStrong, c.Text, title)
	p.textCenter(dc, box(r.Left, cy+22, r.Right-r.Left, 20), p.table, c.Muted, detail)
}
