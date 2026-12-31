package main

// D03–D11 · SQL 工作台绘制：对象浏览器、会话标签栏、执行目标条、操作工具栏、
// 编辑器外框（Scintilla 子窗口承载正文）、分栏拖动条、结果区（结果集/消息/历史）、
// 结果详情抽屉。所有交互区域在绘制过程中登记到命中表。

import (
	"fmt"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) paintSQL(dc uintptr, l layout) {
	pal := d.ws()
	canvas := wapi.RECT{Left: l.sidebar.Right, Top: l.topBar.Bottom, Right: l.client.Right, Bottom: l.statusBar.Top}
	d.idePaneFill(dc, canvas, pal, false)
	if !l.sqlEmpty {
		d.sqlEmptyActive = false
	} else if !d.sqlEmptyActive {
		d.sqlEmptyActive = true
		for _, pane := range d.panes {
			if pane != nil {
				pane.Hide()
			}
		}
		d.dismissSQLCompletion()
		d.connPickerClose()
	}
	d.paintSidebar(dc, l)
	if l.sqlEmpty {
		// 无标签页：整块主工作区作为空态欢迎页，隐藏标签栏/工具栏/结果区与 Scintilla。
		card := l.emptyCard
		d.paintSQLEmpty(dc, card)
		d.paintSQLExplorerSplitter(dc, l)
		return
	}
	editorCard := wapi.RECT{Left: l.sessionBar.Left, Top: l.sessionBar.Top, Right: l.sessionBar.Right, Bottom: l.editor.Bottom}
	d.idePaneFill(dc, editorCard, pal, false)
	d.paintSessionBar(dc, l)
	if s := d.app.currentSession(); s != nil && s.ct != nil {
		d.ctPaintPage(dc, s, wapi.RECT{Left: l.sessionBar.Left, Top: l.sessionBar.Bottom, Right: l.sessionBar.Right, Bottom: l.statusBar.Top})
		d.paintSQLExplorerSplitter(dc, l)
		return
	}
	if s := d.app.currentSession(); s != nil && s.editTable != nil {
		// 「编辑数据」标签：顶部用紧凑操作条替代常规 SQL 工具栏/目标条。
		d.paintEditTableBar(dc, l, s)
	} else {
		d.paintTargetBar(dc, l)
		d.paintToolbar(dc, l)
	}
	d.paintConnPicker(dc)
	// 查找条可见绘制由独立子窗负责（覆盖 Scintilla），但这里仍调用一次
	// paintFindBar 以登记命中/焦点区域（键盘焦点链与 UIA 依赖它）；
	// 主窗 DC 上这层像素会被 Scintilla 子窗裁掉，不产生可见重影。
	if d.find.open {
		d.paintFindBar(dc, l.findBar)
	}
	d.paintEditorFrame(dc, l)

	if l.results != (wapi.RECT{}) {
		d.idePaneFill(dc, l.results, pal, false)
		d.paintResults(dc, l)
		hit := d.ideDividerHitRect(l.splitter.Top, l.splitter.Left, l.splitter.Right, false)
		d.paintIDEDivider(dc, l.splitter.Top, l.splitter.Left, l.splitter.Right, false, d.dragSplit || d.hoverIn(hit))
		d.hits.addFocus(hit, act("splitter", "", 0), "拖动调整上下高度")
	} else if l.resultReveal != (wapi.RECT{}) {
		px := d.px
		r := l.resultReveal
		d.idePaneFill(dc, r, pal, false)
		width := d.resultPaneToggleWidth(dc, false, r.Right-r.Left)
		button := box(r.Left+px(12), r.Top+px(7), width, px(28))
		d.paintResultPaneToggle(dc, button, d.app.currentSession(), false)
	}

	d.paintSQLExplorerSplitter(dc, l)
	// 执行主按钮已移至工具栏，标签栏右侧仅保留连接芯片与「新建查询」。

}

func (d *nativeWindow) paintSQLExplorerSplitter(dc uintptr, l layout) {
	side := l.sidebar
	if side.Right <= side.Left || l.client.Right <= side.Right {
		return
	}
	hit := d.ideDividerHitRect(side.Right, side.Top, side.Bottom, true)
	d.paintIDEDivider(dc, side.Right, side.Top, side.Bottom, true, d.explorerDragging || d.hoverIn(hit))
	resize := act("explorer-resize", "", -1)
	if s := d.visibleExplorerSession(); s != nil {
		resize = d.explorerHit(s, "explorer-resize", "")
	}
	d.hits.addFocus(hit, resize, "调整对象浏览器宽度")
}

// ---------- 对象浏览器（D04） ----------

func (d *nativeWindow) paintSidebar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.sidebar
	if r.Right <= r.Left {
		return
	}
	active := d.app.currentSession()
	activeConnID := ""
	if active != nil {
		activeConnID = d.tabContextOf(active).ConnID
	}
	explorer := active != nil && d.hasSQLExplorer()
	d.idePaneFill(dc, r, d.ws(), true)
	if explorer && d.explorerCollapsed {
		d.paintExplorerButton(dc, box(r.Left+px(5), r.Top+px(11), px(24), px(24)),
			d.explorerHit(active, "explorer-toggle-pane", ""), "›", "展开对象浏览器")
		return
	}
	// 没有打开标签页时仍展示完整的对象浏览器（连接列表），避免退回旧版资源管理器。
	if d.app.module == moduleSQL && d.explorerV4 && active == nil {
		if d.emptyExplorer == nil {
			d.emptyExplorer = &session{id: -1, explorer: explorerSession{}, view: defaultView()}
		}
		d.paintExplorerV4(dc, r, d.emptyExplorer)
		return
	}
	if explorer && d.explorerV4 {
		// v4：按 HTML 原型重构的对象浏览器（三视图 + 双行连接节点 + 底部切换栏）。
		d.paintExplorerV4(dc, r, active)
		return
	}

	headerH := px(46)
	titleWidth := r.Right - r.Left - px(28)
	if explorer {
		titleWidth -= px(98)
	}
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(10), titleWidth, px(26)), p.panelTitle, c.Text, "资源管理器")
	// 新建连接 + 搜索框
	addR := box(r.Right-px(34), r.Top+px(11), px(22), px(22))
	if d.hoverIn(addR) {
		p.roundRect(dc, addR, px(radiusControl), c.Hover)
	}
	drawPlusGlyph(dc, p, centeredSquare(addR, px(16)), c.Muted)
	d.hits.addFocus(addR, act("sql-new-connection", "", 0), "新建数据库连接")
	if explorer {
		refreshR := box(addR.Left-px(28), addR.Top, px(22), px(22))
		optionsR := box(refreshR.Left-px(24), addR.Top, px(22), px(22))
		closeR := box(optionsR.Left-px(24), addR.Top, px(22), px(22))
		d.paintExplorerButton(dc, refreshR, d.explorerHit(active, "explorer-refresh", ""), "↻", "刷新对象树")
		d.paintExplorerButton(dc, optionsR, d.explorerHit(active, "explorer-options", ""), "⋯", "对象树选项")
		d.paintExplorerButton(dc, closeR, d.explorerHit(active, "explorer-toggle-pane", ""), "‹", "收起对象浏览器")
	}

	searchR := box(r.Left+px(12), r.Top+headerH, r.Right-r.Left-px(24), px(28))
	d.paintObjectSearch(dc, searchR, p.table, "搜索连接或对象", c.Panel, c.Border, c.Text, c.Muted)
	filter := d.app.sidebarFilter

	content := r
	content.Top = searchR.Bottom + px(8)
	if explorer && strings.TrimSpace(filter) != "" {
		scope := box(r.Left+px(12), content.Top, r.Right-r.Left-px(105), px(25))
		lookup := box(scope.Right+px(6), content.Top, px(75), px(25))
		label := [...]string{"已打开的连接", "当前数据库", "当前 Schema"}[active.explorer.scope]
		d.toolbarAction(dc, scope, label+" ▾", true, d.hoverIn(scope))
		d.toolbarAction(dc, lookup, "查找对象", true, d.hoverIn(lookup))
		d.hits.addFocus(scope, d.explorerHit(active, "explorer-scope", ""), label)
		d.hits.addFocus(lookup, d.explorerHit(active, "explorer-search", ""), "查找服务端对象")
		content.Top = lookup.Bottom + px(6)
	}
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(content.Left), uintptr(content.Top), uintptr(content.Right), uintptr(content.Bottom))
	}
	y := content.Top - d.app.sidebarScroll
	// 生产 / 测试 分组
	renderedAny := false
	if explorer {
		if search := d.activeExplorerSearch(active); search != nil {
			y = d.paintExplorerNode(dc, content, y, active, search, 1)
			renderedAny = true
		}
	}
	for _, env := range []environment{envProd, envTest} {
		items := d.sqlObjVisibleAssets(env)
		if len(items) == 0 {
			continue
		}
		renderedAny = true
		groupH := px(26)
		p.textLeft(dc, box(r.Left+px(16), y, r.Right-r.Left-px(28), groupH), p.tableHead, c.Muted, env.label())
		y += groupH
		for _, a := range items {
			rowH := px(44)
			row := box(r.Left+px(8), y, r.Right-r.Left-px(16), rowH)
			selected := active != nil && active.browse == a.id
			target := activeConnID != "" && activeConnID == a.id
			if selected {
				p.roundRect(dc, row, px(radiusControl), c.Selected)
				// 活动行左侧 accent 竖条（参考图 active tree-item）
				p.roundRect(dc, box(row.Left, row.Top+px(8), px(3), rowH-px(16)), px(2), c.Accent)
			} else if d.hoverIn(row) {
				p.roundRect(dc, row, px(radiusControl), c.Hover)
			}
			var badgeWidth int32
			var badgeText string
			var badgeBackground, badgeForeground uint32
			if target {
				badgeWidth, badgeText = 46, "已绑定"
				badgeBackground, badgeForeground = c.Selected, c.Accent
			} else if a.readOnly && a.env == envProd {
				badgeWidth, badgeText = 36, "只读"
				badgeBackground, badgeForeground = c.WarningBg, c.Warning
			}
			icon, title, detail, badge := d.sidebarAssetRowGeometry(row, badgeWidth)
			if explorer {
				root := active.explorer.nodes[explorerRootID(a.id)]
				p.textCenter(dc, icon, p.body, c.Muted, condStr(root != nil && root.open, "▾", "▸"))
			} else {
				drawModuleGlyph(dc, p, icon, a.kind, c.Muted)
			}
			p.textLeft(dc, title, p.body, c.Text, a.name)
			sub := a.driver
			if a.kind == moduleSQL {
				sub += "  /  " + a.db
			}
			p.textLeft(dc, detail, p.status, c.Muted, sub)
			if badgeText != "" {
				p.roundRect(dc, badge, px(9), badgeBackground)
				p.textCenter(dc, badge, p.status, badgeForeground, badgeText)
			}
			if row.Top >= content.Top && row.Bottom <= content.Bottom {
				d.hits.addFocus(row, act2("browse", a.id, ""), a.name)
			}
			y += rowH + px(2)
			if explorer {
				if root := active.explorer.nodes[explorerRootID(a.id)]; root != nil && root.open {
					y = d.paintExplorerNode(dc, content, y, active, root, 0)
				}
				continue
			}
			// 展开对象（按需分页显示目录项，D04/D13）
			if selected {
				if d.live != nil {
					y = d.paintLiveCatalog(dc, content, y, active)
					continue
				}
				for _, obj := range catalogFor(a.id) {
					if !sqlObjObjectMatches(obj, filter) {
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
						d.hits.addFocus(orow, act2("object", a.id, obj), obj)
					}
					y += px(30)
				}
			}
		}
		y += px(8)
	}
	// 无匹配空态：搜索文本非空且没有任何可见资产时给出明确提示。
	if !renderedAny && explorer && len(d.app.assets) == 0 {
		p.textLeft(dc, box(content.Left+px(16), content.Top+px(12), content.Right-content.Left-px(32), px(22)),
			p.table, c.Muted, "暂无数据库连接")
		p.textLeft(dc, box(content.Left+px(16), content.Top+px(36), content.Right-content.Left-px(32), px(20)),
			p.status, c.Muted, "点击上方 + 添加连接")
	} else if !renderedAny && filter != "" {
		ex := box(content.Left+px(16), content.Top+px(12), content.Right-content.Left-px(32), px(22))
		p.textLeft(dc, ex, p.table, c.Muted, "没有匹配的连接或对象")
		if note := sqlObjSearchScopeNote(filter); !explorer && note != "" {
			p.textLeft(dc, box(content.Left+px(16), content.Top+px(36), content.Right-content.Left-px(32), px(18)), p.status, c.DisabledText, note)
		}
	}
	d.app.sidebarBottomY = y
	if maxScroll := max(0, y-content.Bottom+d.app.sidebarScroll); d.app.sidebarScroll > maxScroll {
		d.app.sidebarScroll = maxScroll
		d.invalidate()
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
}

func (d *nativeWindow) sidebarAssetRowGeometry(row wapi.RECT, badgeWidth int32) (icon, title, detail, badge wapi.RECT) {
	px := d.px
	icon = box(row.Left+px(10), row.Top+px(13), px(16), px(16))
	right := row.Right - px(8)
	if badgeWidth > 0 {
		badge = box(right-px(badgeWidth), row.Top+px(13), px(badgeWidth), px(18))
		right = badge.Left - px(6)
	}
	left := icon.Right + px(8)
	width := max(0, right-left)
	title = box(left, row.Top+px(5), width, px(18))
	detail = box(left, row.Top+px(23), width, px(16))
	return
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

func drawTableGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconTable(dc, p, r, color)
}

func drawPlusGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapePlus, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		p.lineGlyph(dc, r, gfx.GlyphPlus, ink)
	})
}

func drawChevron(dc uintptr, p nativePainter, cx, cy, size int32, down bool, color uint32) {
	edge := size*2 + 4
	drawChevronIcon(dc, p, box(cx-edge/2, cy-edge/2, edge, edge), down, color)
}

func drawChevronIcon(dc uintptr, p nativePainter, r wapi.RECT, down bool, color uint32) {
	shape := shapeChevronRight
	if down {
		shape = shapeChevronDown
	}
	p.paintIcon(dc, r, shape, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		if down {
			i.path(dc, p, ink, iconPoint{4, 8}, iconPoint{12, 16}, iconPoint{20, 8})
		} else {
			i.path(dc, p, ink, iconPoint{8, 4}, iconPoint{16, 12}, iconPoint{8, 20})
		}
	})
}

// ---------- 会话标签栏（合并执行目标 / db-chip / 执行） ----------

func (d *nativeWindow) paintSessionBar(dc uintptr, l layout) {
	p, px := d.painter, d.px
	pal := d.ws()
	r := l.sessionBar
	p.fillRect(dc, r, d.painter.col().TabStripBg)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, pal.Border)

	// 右上角连接胶囊与左下角状态栏、工具栏下拉同源：
	// 均从 resolveStatusBarConnState() 读取当前标签的执行上下文与实时连接状态。
	st := d.statusBarConnState()
	// 右侧固定区：新建查询按钮（常驻，永不参与标签裁剪）。
	newLabel := "新建查询"
	newW := px(11) + px(12) + px(6) + textWidth(dc, p.bodyStrong, newLabel) + px(11)
	newH := px(28)
	newR := box(r.Right-px(10)-newW, r.Top+(r.Bottom-r.Top-newH)/2, newW, newH)
	chipRight := newR.Left - px(8)
	target := "未绑定"
	if st.Bound {
		target = st.ConnName
		if st.Database != "" {
			target += " / " + st.Database
		}
	}
	chipH := px(24)
	chipTextW := textWidth(dc, p.table, target)
	chipW := min(px(230), max(px(96), chipTextW+px(34)))
	// 紧凑窗口先收纳低频的连接状态：标签区不足时隐藏芯片，把宽度留给标签与翻页。
	if chipRight-chipW-r.Left-px(20) < px(180) {
		chipW = 0
	}
	chip := box(chipRight-chipW, r.Top+(r.Bottom-r.Top-chipH)/2, chipW, chipH)
	tabs := box(r.Left+px(PaneContentPad), r.Top, chip.Left-r.Left-px(2*PaneContentPad), r.Bottom-r.Top)
	d.paintSQLSessionTabs(dc, tabs)

	// 连接状态芯片（只读展示；紧凑布局下收起）。
	if chipW > 0 {
		aaFillRoundRect(dc, p, chip, px(6), pal.Surface3)
		aaStrokeRoundRect(dc, p, chip, px(6), pal.Border, 1)
		dotColor := pal.Text3
		if st.Online {
			dotColor = pal.Green
		}
		aaCircleFill(dc, chip.Left+px(12), (chip.Top+chip.Bottom)/2, px(3), dotColor)
		ink := pal.Text2
		if st.Bound {
			ink = pal.Text
		}
		p.textLeft(dc, box(chip.Left+px(21), chip.Top, chipW-px(28), chipH), p.table, ink, target)
	}

	// + 新建查询：surface 底 + border-strong 边，Hover 切 accent-soft/accent。
	hover := d.hoverIn(newR)
	bg := pal.Surface
	border := pal.BorderStrong
	fg := pal.Text2
	if hover {
		bg, border, fg = pal.AccentSoft, pal.Accent, pal.Accent
	}
	aaFillRoundRect(dc, p, newR, px(7), bg)
	aaStrokeRoundRect(dc, p, newR, px(7), border, 1)
	plus := px(12)
	cx := newR.Left + px(11) + plus/2
	cy := (newR.Top + newR.Bottom) / 2
	aaLine(dc, cx-plus/2, cy, cx+plus/2, cy, fg, 1.5)
	aaLine(dc, cx, cy-plus/2, cx, cy+plus/2, fg, 1.5)
	p.textLeft(dc, box(newR.Left+px(11)+plus+px(6), newR.Top, newR.Right-newR.Left-px(28), newH), p.bodyStrong, fg, newLabel)
	d.hits.addFocus(newR, act("tab-new", "", 0), "新建查询")
}
func sqlTargetCaption(a *asset) (string, bool) {
	if a == nil {
		return "未绑定", false
	}
	return a.env.label() + " · " + orDefault(a.db, a.name), a.readOnly
}

// tabRightSlot 保证右侧槽位在任意状态下最多呈现一种语义。
func tabRightSlot(active, dirty, hover bool) (showDirty, showClose bool) {
	if dirty && !hover {
		return true, false
	}
	if hover || active {
		return false, true
	}
	return false, false
}

func (d *nativeWindow) paintSQLSessionTabs(dc uintptr, r wapi.RECT) {
	p, px := d.painter, d.px
	pal := d.ws()
	sessions := d.app.sessions
	if len(sessions) == 0 || r.Right <= r.Left {
		return
	}
	tabH := px(WorkspaceTabHeight)
	gap := px(2)
	widths := make([]int32, len(sessions))
	var total int32
	for i, sess := range sessions {
		// 统一按 SemiBold 测量，避免激活态字重变化造成宽度跳动或标题截断。
		widths[i] = min(px(220), max(px(120), textWidth(dc, p.bodyStrong, sess.name)+px(52)))
		total += widths[i] + gap
	}
	total -= gap
	view := r
	overflow := total > r.Right-r.Left
	if overflow {
		// 右侧预留：1px 分割线 + 3 个 22×26 按钮 + 间距。
		controls := px(1) + px(6) + 3*px(22) + 2*px(2) + px(4)
		view.Right -= controls
	}
	avail := view.Right - view.Left
	if avail < 0 {
		avail = 0
	}
	// 单个标签不得宽于可视区：否则窄窗下当前标签的关闭按钮会落在视口外，
	// 命中区被裁掉，用户无法关闭。
	for i := range widths {
		widths[i] = min(widths[i], avail)
	}
	total = 0
	for i := range widths {
		total += widths[i] + gap
	}
	total -= gap
	maxScroll := max(0, total-avail)
	activeValid := d.app.active >= 0 && d.app.active < len(widths)
	var activeStart, activeEnd int32
	if activeValid {
		for i := 0; i < d.app.active; i++ {
			activeStart += widths[i] + gap
		}
		activeEnd = activeStart + widths[d.app.active]
	}
	// 仅做边界钳位：允许激活标签在用户手动翻页时暂时滚出视口。
	if d.tabScroll > maxScroll {
		d.tabScroll = maxScroll
	}
	if d.tabScroll < 0 {
		d.tabScroll = 0
	}
	// ① 激活标签变化时自动完整滚入视口；手动滚轮滚动不被每次重绘拉回。
	//    先揭示再吸附，且揭示后当前帧不能再被左边界吸附回退。
	if d.tabScrollActive != d.app.active && d.tabScrollActive != -2 {
		d.tabScrollActive = d.app.active
	}
	revealed := false
	if d.tabScrollActive == d.app.active && activeValid && d.tabRevealPending {
		if activeStart < d.tabScroll {
			d.tabScroll = activeStart
		} else if activeEnd > d.tabScroll+avail {
			d.tabScroll = activeEnd - avail
		}
		if d.tabScroll > maxScroll {
			d.tabScroll = maxScroll
		}
		if d.tabScroll < 0 {
			d.tabScroll = 0
		}
		d.tabRevealPending = false
		revealed = true
	}
	// ② 滚动偏移吸附到标签左边界：绝不把某个标签从左侧硬切半截。
	//    已经贴齐最右端（tabScroll >= maxScroll）时禁止左边界回退，否则会把
	//    刚揭示的最右侧激活标签连同关闭按钮推出视口（激活标签消失的根因）。
	if !revealed && d.tabScroll > 0 && d.tabScroll < maxScroll {
		var start int32
		for i := range widths {
			if start+widths[i] > d.tabScroll {
				if start < d.tabScroll {
					// 当前激活标签在吸附前是否完整可见；若左吸到 start 会切掉它的
					// 右缘，则只能向前找不超过 activeStart 的下一个完整标签边界。
					activeVisible := activeValid && activeStart >= d.tabScroll && activeEnd <= d.tabScroll+avail
					if activeVisible && activeEnd > start+avail {
						nextStart := start + widths[i] + gap
						if nextStart > d.tabScroll && nextStart <= activeStart {
							d.tabScroll = nextStart
						}
					} else {
						d.tabScroll = start
					}
				}
				break
			}
			start += widths[i] + gap
		}
		d.tabScroll = min(d.tabScroll, maxScroll)
	}
	d.tabViewportW, d.tabMaxScroll = avail, maxScroll
	d.tabWidths = append(d.tabWidths[:0], widths...)

	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(view.Left), uintptr(view.Top), uintptr(view.Right), uintptr(view.Bottom))
	}
	x := view.Left - d.tabScroll
	for i, sess := range sessions {
		if avail <= 0 {
			break
		}
		tab := d.workspaceTabRect(view, x, widths[i])
		if tab.Right > view.Left && tab.Left < view.Right {
			active := i == d.app.active
			drawLeft := max(tab.Left, view.Left)
			drawTab := box(drawLeft, tab.Top, max(0, min(tab.Right, view.Right)-drawLeft), tabH)
			font, tc := d.paintWorkspaceTab(dc, drawTab, active)
			dot := box(tab.Left+px(11), tab.Top+(tabH-px(6))/2, px(6), px(6))
			dotColor := pal.BorderStrong
			dotR := px(2)
			if active {
				dotColor, dotR = pal.Accent, px(3)
			}
			// 左侧只保留一枚连接/激活指示点，不再叠加外圈形成“双圆点”。
			if dot.Left >= view.Left && dot.Right <= view.Right {
				aaCircleFill(dc, dot.Left+px(3), dot.Top+px(3), dotR, dotColor)
			}
			nameX := dot.Right + px(7)
			closeR := box(tab.Right-px(20), tab.Top+(tabH-px(18))/2, px(18), px(18))
			d.v4TextLeft(dc, box(nameX, tab.Top, max(0, closeR.Left-nameX-px(4)), tabH), font, tc, sess.name)
			closeHover := d.hoverIn(closeR)
			dirty := d.sessionDirty(sess)
			sess.dirty = dirty
			showDirty, showClose := tabRightSlot(active, dirty, closeHover)
			if showDirty && closeR.Left >= view.Left && closeR.Right <= view.Right {
				// 脏态右侧仅一枚琥珀圆点；悬停同一槽位立即切换为 ×。
				amber := themeWarningMark
				if d.app.theme.dark {
					amber = themeAmberMarkDark
				}
				aaCircleFill(dc, (closeR.Left+closeR.Right)/2, (closeR.Top+closeR.Bottom)/2, px(3), amber)
			} else if showClose && closeR.Left >= view.Left && closeR.Right <= view.Right {
				if closeHover && closeR.Right-closeR.Left > 0 && closeR.Bottom-closeR.Top > 0 {
					aaFillRoundRect(dc, p, closeR, px(4), pal.Surface3)
				}
				closeInk := pal.Text3
				if closeHover {
					closeInk = pal.RedHard
				}
				aaLine(dc, closeR.Left+px(5), closeR.Top+px(5), closeR.Right-px(5), closeR.Bottom-px(5), closeInk, 1.2)
				aaLine(dc, closeR.Left+px(5), closeR.Bottom-px(5), closeR.Right-px(5), closeR.Top+px(5), closeInk, 1.2)
			}
			// 命中矩形必须裁剪到标签视口，避免溢出到翻页控件区域造成误点。
			hit := tab
			hit.Left = max(hit.Left, view.Left)
			hit.Right = min(hit.Right, view.Right)
			if hit.Right > hit.Left {
				d.hits.addFocus(hit, act("tab", "", i), sess.name)
				closeHit := closeR
				closeHit.Left = max(closeHit.Left, view.Left)
				closeHit.Right = min(closeHit.Right, view.Right)
				if closeHit.Right > closeHit.Left {
					d.hits.add(closeHit, act("tab-close", "", i), "关闭 "+sess.name)
				}
			}
		}
		x = tab.Right + gap
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	if !overflow {
		return
	}
	// 溢出控制区先用 TabStripBg 实心铺底，保证控制区与标签区之间绝对干净。
	controlEnd := view.Right + px(1) + px(6) + 3*px(22) + 2*px(2) + px(4)
	ctrlBg := box(view.Right, r.Top, max(0, min(controlEnd, r.Right)-view.Right), max(0, r.Bottom-r.Top))
	if ctrlBg.Right > ctrlBg.Left && ctrlBg.Bottom > ctrlBg.Top {
		p.fillRect(dc, ctrlBg, d.painter.col().TabStripBg)
	}
	// 溢出导航：分割线 + < > ▾（22×26，圆角 5，幽灵态）。
	cx := view.Right + px(6)
	p.vLine(dc, view.Right+px(2), view.Top+px(8), px(16), pal.BorderStrong)
	btnY := view.Bottom - tabH + (tabH-px(26))/2
	navigate := func(glyph string, enabled bool, a action, tip string) {
		rr := box(cx, btnY, px(22), px(26))
		if d.hoverIn(rr) && enabled && rr.Right-rr.Left > 0 && rr.Bottom-rr.Top > 0 {
			aaFillRoundRect(dc, p, rr, px(5), pal.Surface3)
		}
		ink := pal.Text2
		if !enabled {
			ink = pal.Text3
		}
		p.textCenter(dc, rr, p.body, ink, glyph)
		if enabled {
			d.hits.addFocus(rr, a, tip)
		}
		cx = rr.Right + px(2)
	}
	navigate("‹", d.app.active > 0, act("tab-step", "", -1), "上一个查询标签")
	navigate("›", d.app.active < len(sessions)-1, act("tab-step", "", 1), "下一个查询标签")
	listR := box(cx, btnY, px(22), px(26))
	if d.hoverIn(listR) {
		aaFillRoundRect(dc, p, listR, px(5), pal.Surface3)
	}
	// 底部小三角，示意下拉列表。
	mid := (listR.Left + listR.Right) / 2
	aaFillPolygon(dc, []wapi.POINT{{X: mid - px(4), Y: listR.Top + px(11)}, {X: mid + px(4), Y: listR.Top + px(11)}, {X: mid, Y: listR.Top + px(15)}}, pal.Text2)
	d.hits.addFocus(listR, act("tab-list", "", 0), "全部标签")
}
func drawFileGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	iconFile(dc, p, r, color)
}

// ---------- 执行目标条（v5 合并入会话条，保留空实现以兼容调用） ----------

func (d *nativeWindow) paintTargetBar(dc uintptr, l layout) {}

func textWidth(dc uintptr, font uintptr, s string) int32 {
	w, _ := textSize(dc, font, s)
	return w
}

// ---------- 矮工具带（停止 / 连接 / 光标） ----------

func (d *nativeWindow) paintToolbar(dc uintptr, l layout) {
	p, pal, px := d.painter, d.ws(), d.px
	r := l.toolbar
	firstToolbarHit := len(d.hits.regions)
	p.fillRect(dc, r, pal.Surface)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, pal.Border)
	s := d.app.currentSession()
	ctx := d.tabContextOf(s)
	st := statusIdle
	if s != nil {
		st = s.status
	}
	running := st == statusRunning || st == statusConnecting || st == statusCanceling
	btnH := px(26)
	btnY := r.Top + (r.Bottom-r.Top-btnH)/2
	x := r.Left + px(PaneContentPad)

	// 1. 核心执行组：▶ 执行 + ■ 停止（最左侧）。
	runLabel := "执行"
	if running {
		runLabel = "执行中…"
	}
	runEnabled := s != nil && !s.running
	// 轻量幽灵样式：无底色，仅绿色 ▶ 图标 + 加粗主文字；Hover 才出现浅绿底与细边。
	runW := px(9) + px(11) + px(5) + textWidth(dc, p.bodyStrong, runLabel) + px(9)
	runR := box(x, btnY, runW, btnH)
	runHover := d.hoverIn(runR) && runEnabled
	if runHover {
		// 与页签/芯片同一套主题紫，避免绿色与整体配色冲突。
		aaFillRoundRect(dc, p, runR, px(6), pal.AccentSoft)
		aaStrokeRoundRect(dc, p, runR, px(6), blendColor(pal.Surface, pal.Accent, 0.28), 1)
	}
	iconInk := pal.Accent
	runInk := pal.Text
	if !runEnabled {
		iconInk, runInk = pal.Disabled, pal.Disabled
	} else if runHover {
		iconInk, runInk = pal.Accent, pal.Accent
	}
	tri := box(runR.Left+px(9), (runR.Top+runR.Bottom)/2-px(5), px(11), px(11))
	aaFillPolygon(dc, []wapi.POINT{{X: tri.Left, Y: tri.Top}, {X: tri.Left, Y: tri.Bottom}, {X: tri.Right, Y: (tri.Top + tri.Bottom) / 2}}, iconInk)
	d.v4TextLeft(dc, box(tri.Right+px(5), runR.Top, runR.Right-tri.Right-px(9), btnH), p.bodyStrong, runInk, runLabel)
	if runEnabled {
		d.hits.addFocus(runR, act("run", "", 0), "执行查询")
	}
	d.uiaSQL.run = runR
	x = runR.Right + px(6)

	ghost := func(label string, enabled, danger bool, icon func(uintptr, wapi.RECT, uint32)) wapi.RECT {
		w := px(6) + px(IconGridSize) + px(5) + textWidth(dc, p.table, label) + px(7)
		rr := box(x, btnY, w, btnH)
		fg := pal.Text2
		if !enabled {
			fg = pal.Disabled
		}
		if d.hoverIn(rr) && enabled {
			bg := pal.Surface3
			if danger {
				bg = d.activeTheme().DangerBg
				fg = pal.RedHard
			} else {
				fg = pal.Accent
			}
			aaFillRoundRect(dc, p, rr, px(6), bg)
			aaStrokeRoundRect(dc, p, rr, px(6), pal.Border, 1)
		}
		iconR := box(rr.Left+px(6), rr.Top+(btnH-px(IconGridSize))/2, px(IconGridSize), px(IconGridSize))
		icon(dc, iconR, fg)
		d.v4TextLeft(dc, box(iconR.Right+px(5), rr.Top, rr.Right-iconR.Right-px(6), btnH), p.table, fg, label)
		x = rr.Right + px(4)
		return rr
	}
	iconBtn := func(tip, actionKind, label string, draw func(uintptr, wapi.RECT, uint32)) wapi.RECT {
		size := px(26)
		if label != "" {
			size = max(size, textWidth(dc, p.status, label)+px(8))
		}
		rr := box(x, btnY+px(1), size, btnH-px(2))
		fg := pal.Text2
		if d.hoverIn(rr) {
			fg = pal.Accent
			aaFillRoundRect(dc, p, rr, px(6), pal.Surface3)
			aaStrokeRoundRect(dc, p, rr, px(6), pal.Border, 1)
		}
		iconR := centeredSquare(rr, px(IconGridSize))
		if draw != nil {
			draw(dc, iconR, fg)
		} else {
			p.textCenter(dc, rr, p.status, fg, label)
		}
		d.hits.addFocus(rr, act(actionKind, "", 0), tip)
		x = rr.Right + px(4)
		return rr
	}
	stopEnabled := st == statusRunning || st == statusConnecting
	stopLabel := "停止"
	if st == statusCanceling {
		stopLabel = "正在取消…"
		stopEnabled = false
	}
	stopR := ghost(stopLabel, stopEnabled, stopEnabled, func(dc uintptr, rr wapi.RECT, fg uint32) {
		aaFillRoundRect(dc, p, box(rr.Left+px(2), rr.Top+px(2), px(9), px(9)), px(2), fg)
	})
	d.uiaSQL.stop = stopR
	if stopEnabled {
		d.hits.addFocus(stopR, act("stop", "", 0), "停止")
	}
	sep := func() {
		x += px(6)
		p.vLine(dc, x, r.Top+px(11), px(16), pal.BorderStrong)
		x += px(1) + px(10)
	}
	// 高频编辑工具：注释与大小写循环紧邻执行/停止组。
	iconBtn("切换行注释 (Ctrl+/)", "toggle-comment", "", func(dc uintptr, rr wapi.RECT, fg uint32) {
		aaLine(dc, rr.Left, rr.Top+px(4), rr.Right, rr.Top+px(4), fg, 1.2)
		aaLine(dc, rr.Left, rr.Top+px(8), rr.Right-px(4), rr.Top+px(8), fg, 1.2)
		aaLine(dc, rr.Left+px(4), rr.Bottom-px(3), rr.Left+px(9), rr.Bottom-px(3), fg, 1.2)
	})
	iconBtn("切换大小写 (Ctrl+Shift+U)", "cycle-case", "Aa", nil)
	sep()
	// 2. 编辑与分析。
	formatR := ghost("格式化", true, false, func(dc uintptr, rr wapi.RECT, fg uint32) {
		for i := int32(0); i < 3; i++ {
			w := rr.Right - px(2)
			if i == 2 {
				w = rr.Left + px(8)
			}
			aaLine(dc, rr.Left+px(2), rr.Top+px(3)+i*px(4), w, rr.Top+px(3)+i*px(4), fg, 1.2)
		}
	})
	d.hits.addFocus(formatR, act("format", "", 0), "格式化 SQL (Ctrl+Shift+F)")
	findR := ghost("查找", true, false, func(dc uintptr, rr wapi.RECT, fg uint32) { v4SearchIcon(dc, rr, fg) })
	d.hits.addFocus(findR, act("find-open", "", 0), "查找 (Ctrl+F)")
	explainR := ghost("解释计划", true, false, func(dc uintptr, rr wapi.RECT, fg uint32) { drawSQLExplainPlanGlyph(dc, d.painter, rr, fg) })
	d.hits.addFocus(explainR, act("explain-plan", "", 0), "解释计划")
	toolsIconSz := px(14)
	toolsR := box(x, btnY, px(6)+toolsIconSz+px(5)+textWidth(dc, p.table, "工具")+px(26), btnH)
	d.sqlToolsAnchor = toolsR
	toolsInk := pal.Text2
	if d.hoverIn(toolsR) || (d.toolPopup.open && d.toolPopup.kind == "sql-tools") {
		aaFillRoundRect(dc, p, toolsR, px(6), pal.Surface3)
		aaStrokeRoundRect(dc, p, toolsR, px(6), pal.Border, 1)
		toolsInk = pal.Accent
	}
	// 2×2 圆角网格图标，间距与左侧 ghost 按钮一致，前景色随悬停/展开切换。
	toolsIconR := box(toolsR.Left+px(6), btnY+(btnH-toolsIconSz)/2, toolsIconSz, toolsIconSz)
	gap := px(2)
	cell := (toolsIconSz - gap) / 2
	for row := int32(0); row < 2; row++ {
		for col := int32(0); col < 2; col++ {
			cx := toolsIconR.Left + col*(cell+gap)
			cy := toolsIconR.Top + row*(cell+gap)
			aaFillRoundRect(dc, p, box(cx, cy, cell, cell), px(1), toolsInk)
		}
	}
	d.v4TextLeft(dc, box(toolsIconR.Right+px(5), btnY, toolsR.Right-toolsIconR.Right-px(25), btnH), p.table, toolsInk, "工具")
	drawChevron(dc, p, toolsR.Right-px(10), btnY+btnH/2, px(4), true, toolsInk)
	d.hits.addFocus(toolsR, act("sql-tools-open", "", 0), "更多工具（执行过程 / 结构比对 / 片段 / 快捷输入）")
	x = toolsR.Right + px(4)

	// 3. 事务组：仅可写连接显示；只读/未绑定整组隐藏。
	var a *asset
	if ctx.ConnID != "" {
		a = d.app.assetFor(ctx.ConnID)
	}
	if a != nil && !a.readOnly {
		sep()
		for _, txn := range []struct {
			label string
			kind  string
		}{{"提交", "txn-commit"}, {"回滚", "txn-rollback"}} {
			w := px(8) + textWidth(dc, p.table, txn.label) + px(8)
			rr := box(x, btnY, w, btnH)
			fg := pal.Text2
			if d.hoverIn(rr) {
				aaFillRoundRect(dc, p, rr, px(6), pal.Surface3)
				fg = pal.Accent
			}
			d.v4TextLeft(dc, box(rr.Left+px(8), rr.Top, w-px(16), btnH), p.table, fg, txn.label)
			d.hits.addFocus(rr, act(txn.kind, "", 0), txn.label)
			x = rr.Right + px(4)
		}
		toggle := box(x+px(4), btnY+px(5), px(28), px(16))
		track := pal.BorderStrong
		knobX := toggle.Left + px(2)
		if s.autoCommit {
			track = pal.Accent
			knobX = toggle.Right - px(14)
		}
		aaFillRoundRect(dc, p, toggle, px(9), track)
		aaCircleFill(dc, knobX+px(6), toggle.Top+px(8), px(6), themeWhite)
		d.hits.addFocus(box(toggle.Left, btnY, px(32), btnH), act("txn-toggle", "", 0), "切换自动提交")
		x = toggle.Right + px(6)
	}

	// 4. 下拉选择组：无外部前缀文字，直接展示当前值。
	sep()
	selectBox := func(width int32, text string, open bool, disabled bool) wapi.RECT {
		rr := box(x, btnY, width, btnH)
		bg := pal.Surface2
		if disabled {
			bg = pal.Surface3
		}
		aaFillRoundRect(dc, p, rr, px(6), bg)
		border := pal.BorderStrong
		if open {
			border = pal.Accent
		}
		aaStrokeRoundRect(dc, p, rr, px(6), border, 1)
		fg := pal.Text
		arrowInk := pal.Text3
		if disabled {
			fg, arrowInk = pal.Disabled, pal.Disabled
		}
		d.v4TextLeft(dc, box(rr.Left+px(8), rr.Top, rr.Right-rr.Left-px(24), btnH), p.table, fg, text)
		aaLine(dc, rr.Right-px(12), rr.Top+px(11), rr.Right-px(8), rr.Top+px(15), arrowInk, 1.2)
		aaLine(dc, rr.Right-px(8), rr.Top+px(15), rr.Right-px(4), rr.Top+px(11), arrowInk, 1.2)
		x = rr.Right + px(6)
		return rr
	}
	connText := "选择连接"
	if a != nil {
		connText = a.name
	}
	connR := selectBox(min(px(160), max(px(84), textWidth(dc, p.table, connText)+px(34))), connText, d.toolPopup.open && d.toolPopup.kind == "conn", running)
	if !running {
		d.hits.addFocus(connR, act("conn-open", "", 0), "选择执行连接")
	}
	dbText := "选择数据库"
	if ctx.Database != "" {
		dbText = ctx.Database
	}
	dbHint := "切换数据库"
	if d.oracleTab(s) {
		dbHint = "切换 Schema"
		if ctx.Schema != "" {
			dbText = ctx.Schema
		}
	}
	dbR := selectBox(min(px(160), max(px(84), textWidth(dc, p.table, dbText)+px(34))), dbText, d.toolPopup.open && d.toolPopup.kind == "db", s == nil)
	if s != nil {
		d.hits.addFocus(dbR, act("db-open", "", 0), dbHint)
	}
	// 超时文案：<0 显示「不限」，否则显示秒数（未设置回落 30s 默认）。
	timeoutLabel := timeoutLabelForSec(d.appSettingsTimeoutSec())
	timeoutW := px(8) + px(13) + px(4) + textWidth(dc, p.table, timeoutLabel) + px(24)
	timeoutR := box(x, btnY, timeoutW, btnH)
	aaFillRoundRect(dc, p, timeoutR, px(6), pal.Surface2)
	aaStrokeRoundRect(dc, p, timeoutR, px(6), pal.BorderStrong, 1)
	clock := box(timeoutR.Left+px(8), timeoutR.Top+(btnH-px(13))/2, px(13), px(13))
	aaCircleStroke(dc, clock.Left+px(6), clock.Top+px(6), px(5), pal.Text3, 1.2)
	aaLine(dc, clock.Left+px(6), clock.Top+px(6), clock.Left+px(6), clock.Top+px(3), pal.Text3, 1.2)
	aaLine(dc, clock.Left+px(6), clock.Top+px(6), clock.Left+px(9), clock.Top+px(6), pal.Text3, 1.2)
	d.v4TextLeft(dc, box(clock.Right+px(4), timeoutR.Top, timeoutR.Right-clock.Right-px(22), btnH), p.table, pal.Text, timeoutLabel)
	aaLine(dc, timeoutR.Right-px(12), timeoutR.Top+px(11), timeoutR.Right-px(8), timeoutR.Top+px(15), pal.Text3, 1.2)
	aaLine(dc, timeoutR.Right-px(8), timeoutR.Top+px(15), timeoutR.Right-px(4), timeoutR.Top+px(11), pal.Text3, 1.2)
	d.hits.addFocus(timeoutR, act("timeout-open", "", 0), "执行超时")
	// 5. 悬停提示：离屏无真实主窗时直接画在 DC（像素测试）；有真实主窗时由非激活浮窗承接，
	// 覆盖在 WS_CHILD Scintilla 之上而不被主窗 WS_CLIPCHILDREN 裁掉。
	if d.hwnd == 0 {
		d.paintToolbarTooltip(dc, r, firstToolbarHit, pal, px)
	} else {
		tipRect, label := d.toolbarTooltipGeometry(dc, r, firstToolbarHit, px)
		if label != "" {
			d.syncTooltipPopup(tipRect, label)
		} else {
			d.hideTooltipPopup()
		}
	}
	d.toolbarRects[0], d.toolbarRects[1], d.toolbarRects[2] = connR, dbR, timeoutR
}
func (d *nativeWindow) connectionLabel(s *session) string {
	ctx := d.tabContextOf(s)
	if ast := d.app.assetFor(ctx.ConnID); ast != nil {
		return ast.name
	}
	return "选择连接"
}

// drawSQLExplainPlanGlyph 执行计划专属节点树图标：根节点连接左右/上下两个子节点（纯 SDF）。
func drawSQLExplainPlanGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	sz := max(int32(3), i.size*5/24)
	stroke := float32(i.strokeWidth())
	rootX, rootY := i.x(5), i.y(12)
	c1X, c1Y := i.x(19), i.y(6)
	c2X, c2Y := i.x(19), i.y(18)
	aaLine(dc, rootX+sz/3, rootY, c1X-sz/3, c1Y, color, stroke)
	aaLine(dc, rootX+sz/3, rootY, c2X-sz/3, c2Y, color, stroke)
	for _, c := range [][2]int32{{rootX, rootY}, {c1X, c1Y}, {c2X, c2Y}} {
		aaFillRoundRect(dc, p, box(c[0]-sz/2, c[1]-sz/2, sz, sz), max(int32(1), sz/3), color)
	}
}

func (d *nativeWindow) toolbarAction(dc uintptr, r wapi.RECT, label string, enabled, hover bool) {
	p, c := d.painter, d.activeTheme()
	ink := c.Text
	if !enabled {
		ink = c.DisabledText
	} else if hover {
		aaFillRoundRect(dc, p, r, d.px(RadiusControl), c.Hover)
		ink = c.AccentText
	}
	if label != "" {
		p.textCenter(dc, r, p.body, ink, label)
	}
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

// ---------- 编辑器外框（Scintilla 覆盖正文；v5 取消重复标题行） ----------

func (d *nativeWindow) paintEditorFrame(dc uintptr, l layout) {
	p, c := d.painter, d.painter.col()
	r := l.editor
	p.fillRect(dc, r, c.WorkspaceSurface)
	r.Right = d.editorPaneInner(l).Left
	if r.Right > r.Left {
		p.fillRect(dc, r, c.EditorGutter)
	}
}

// paintFindBar 在编辑器右上角绘制浮动查找条：输入、命中计数、Aa、上下、关闭。
func (d *nativeWindow) paintFindBar(dc uintptr, bar wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	barH := bar.Bottom - bar.Top
	p.fillRect(dc, bar, c.Canvas)
	for i := int32(3); i >= 1; i-- {
		aaFillRoundRect(dc, p, box(bar.Left-i, bar.Top+i, bar.Right-bar.Left+2*i, barH+2*i), px(8),
			blendColor(c.Canvas, themeShadow, 0.035*float64(4-i)))
	}
	p.roundRect(dc, bar, px(8), c.Panel)
	border := c.Border
	if d.find.query != "" && len(d.find.matches) == 0 {
		border = c.Danger
	}
	p.roundFrame(dc, bar, px(8), border, 1)
	// 输入区
	inR := box(bar.Left+px(8), bar.Top+px(5), max(px(32), bar.Right-bar.Left-px(204)), barH-px(10))
	findText := d.find.query + d.compositionText("sql-find-input")
	if findText == "" {
		p.textLeft(dc, box(inR.Left+px(6), inR.Top, inR.Right-inR.Left-px(12), inR.Bottom-inR.Top), p.body, c.Muted, "查找")
	} else {
		p.textLeft(dc, box(inR.Left+px(6), inR.Top, inR.Right-inR.Left-px(12), inR.Bottom-inR.Top), p.body, c.Text, findText)
	}
	// 聚焦态视觉提示与自绘竖线光标（严禁原生 CreateCaret；与外层无匹配红框并存）。
	if d.isSQLFindInputFocused() {
		aaStrokeRoundRect(dc, p, inR, px(4), c.Accent, 1)
		cx := inR.Left + px(6) + textWidth(dc, p.body, findText) + px(1)
		maxCX := max(inR.Left+px(2), inR.Right-px(4))
		if cx > maxCX {
			cx = maxCX
		}
		aaLine(dc, cx, inR.Top+px(4), cx, max(inR.Top+px(5), inR.Bottom-px(4)), c.Accent, 1.5)
	}
	d.hits.addFocus(inR, act("sql-find-input", "", 0), "查找文本")
	// 命中计数徽章：0/0 时柔和红字。
	count := d.sqlFindCount()
	countInk := c.Muted
	if d.find.query != "" {
		if len(d.find.matches) == 0 {
			countInk = c.Danger
		} else {
			countInk = c.Accent
		}
	}
	x := inR.Right + px(4)
	countR := box(x, bar.Top+px(7), px(46), barH-px(14))
	aaFillRoundRect(dc, p, countR, px(6), c.Raised)
	p.textCenter(dc, countR, p.status, countInk, count)
	x = countR.Right + px(3)

	// Aa 区分大小写
	aa := box(x, bar.Top+px(6), px(24), barH-px(12))
	if d.find.caseSensitive {
		aaFillRoundRect(dc, p, aa, px(4), c.Selected)
	}
	if d.hoverIn(aa) {
		aaFillRoundRect(dc, p, aa, px(4), c.Hover)
	}
	p.textCenter(dc, aa, p.status, condStr2(d.find.caseSensitive, c.Accent, c.Muted), "Aa")
	d.hits.addFocus(aa, act("sql-find-case", "", 0), "区分大小写")
	x = aa.Right + px(2)

	for _, b := range []struct {
		kind, label string
		down        bool
	}{{"sql-find-prev", "上一个", false}, {"sql-find-next", "下一个", true}} {
		btn := box(x, bar.Top+px(6), px(24), barH-px(12))
		if d.hoverIn(btn) {
			p.roundRect(dc, btn, px(4), c.Hover)
		}
		drawChevron(dc, p, (btn.Left+btn.Right)/2, (btn.Top+btn.Bottom)/2, px(4), b.down, c.Muted)
		d.hits.addFocus(btn, act(b.kind, "", 0), b.label)
		x += px(26)
	}
	// 关闭 ×
	clr := box(bar.Right-px(26), bar.Top+px(7), px(20), px(20))
	if d.hoverIn(clr) {
		p.roundRect(dc, clr, px(4), c.Hover)
	}
	aaLine(dc, clr.Left+px(6), clr.Top+px(6), clr.Right-px(6), clr.Bottom-px(6), c.Muted, IconStrokeWidth)
	aaLine(dc, clr.Left+px(6), clr.Bottom-px(6), clr.Right-px(6), clr.Top+px(6), c.Muted, IconStrokeWidth)
	d.hits.addFocus(clr, act("sql-find-close", "", 0), "关闭查找")
}

func condStr2(cond bool, a, b uint32) uint32 {
	if cond {
		return a
	}
	return b
}

// ---------- 结果区（D09/D10） ----------

func (d *nativeWindow) paintResults(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.results
	p.fillRect(dc, r, c.Canvas)
	s := d.app.currentSession()
	// 结果替换后旧选区立即失效（下标不再指向同一行）。
	d.reconcileResultSelection(s)
	// D34-02：运行/失败时在结果区顶部内嵌执行状态条（内部下移，不改全局布局）。
	if s != nil && v34TimelineVisible(s) {
		stripH := px(v34StatusStripHeight)
		d.v34TimelineStrip(dc, box(r.Left, r.Top, r.Right-r.Left, stripH))
		p.hLine(dc, r.Left, r.Top+stripH-1, r.Right-r.Left, c.Border)
		r.Top += stripH
	}
	tabH := px(resultTabHeight)
	buttonRight := r.Right - px(12)
	firstControl := len(d.hits.regions)
	var collapse wapi.RECT
	if s != nil && s.editTable == nil {
		width := d.resultPaneToggleWidth(dc, true, r.Right-r.Left)
		collapse = box(buttonRight-width, r.Top+px(7), width, px(28))
		d.paintResultPaneToggle(dc, collapse, s, true)
		buttonRight = collapse.Left - px(8)
	}
	tabs := []string{"结果", "消息", "执行计划", "耗时趋势", "执行历史"}
	activeTab := 0
	if s != nil {
		activeTab = s.view.resultTab
	}
	resultCount, msgCount := 0, 0
	truncated := false
	if s != nil && s.result != nil {
		if s.result.status == statusDone {
			activeRes := s.result.active()
			resultCount = activeRes.eivedRows
			truncated = activeRes.truncated
		}
		msgCount = 1 + len(s.result.serverMessages)
	}
	// 流式动态测宽：页签宽 = 左右内边距 + 文字 +（可选胶囊），间距 4px。
	const padX, gapX = 11, 4
	tabH26 := px(26)
	tabTop := r.Top + (tabH-tabH26)/2
	x := r.Left + px(PaneContentPad)
	tabsRight := x
	for i, name := range tabs {
		textW := textWidth(dc, p.bodyStrong, name)
		count := 0
		switch i {
		case 0:
			count = resultCount
		case 1:
			count = msgCount
		}
		badge := ""
		badgeW := int32(0)
		if count > 0 {
			badge = formatCompactCount(count, truncated && i == 0)
			badgeTextW := textWidth(dc, p.countNum, badge)
			badgeW = max(px(16), px(5)+badgeTextW+px(5))
		}
		tabW := px(padX) + textW + px(padX)
		if badgeW > 0 {
			tabW += px(6) + badgeW
		}
		// At narrow widths keep the result actions separate from the tab targets.
		remaining := int32(len(tabs) - i - 1)
		available := max(1, buttonRight-px(104)-x-remaining*px(34))
		if tabW > available {
			tabW = available
			badgeW = 0
		}
		tr := box(x, tabTop, tabW, tabH26)
		font, tc := p.body, c.Muted
		if i == activeTab {
			font, tc = p.bodyStrong, c.Accent
			p.roundRect(dc, tr, px(6), c.Selected)
		} else if d.hoverIn(tr) {
			p.roundRect(dc, tr, px(6), c.Hover)
		}
		if badgeW > 0 {
			d.v4TextLeft(dc, box(tr.Left+px(padX), tr.Top, textW+px(2), tr.Bottom-tr.Top), font, tc, name)
			pill := box(tr.Left+px(padX)+textW+px(6), tr.Top+(tabH26-px(16))/2, badgeW, px(16))
			pillBg, pillFg := c.Raised, c.Muted
			if i == activeTab {
				pillBg, pillFg = blendColor(c.Selected, c.Accent, 0.14), c.Accent
			}
			aaFillRoundRect(dc, p, pill, px(8), pillBg)
			p.textCenter(dc, pill, p.countNum, pillFg, badge)
		} else {
			p.textCenter(dc, tr, font, tc, name)
		}
		d.hits.addFocus(tr, act("restab", "", i), name)
		x = tr.Right + px(gapX)
		tabsRight = tr.Right
	}
	exportW, copyW := px(100), px(76)
	compactActions := buttonRight-tabsRight < px(196)
	if compactActions {
		exportW, copyW = px(48), px(40)
	}
	exportR := box(buttonRight-exportW, r.Top+px(7), exportW, px(28))
	copyR := box(exportR.Left-px(8)-copyW, r.Top+px(7), copyW, px(28))
	canExport := s != nil && s.result != nil && s.result.status == statusDone && activeTab == 0
	exportLabel := "导出 CSV"
	truncatedResult := false
	if s != nil && s.result != nil {
		activeRes := s.result.active()
		truncatedResult = activeRes.truncated || (activeRes.raw != nil && activeRes.raw.Truncated)
	}
	streaming := s != nil && s.streamExport != nil && s.streamExport.active
	switch {
	case streaming:
		exportLabel, canExport = "取消导出", true
	case d.exportUI.phase == exportChoosing:
		exportLabel, canExport = "选择文件…", false
	case d.exportUI.phase == exportRunning:
		exportLabel, canExport = "取消导出", true
	case d.exportUI.phase == exportCanceling:
		exportLabel, canExport = "正在取消…", false
	}
	exportCaption := exportLabel
	if compactActions && exportLabel == "导出 CSV" {
		exportCaption = "CSV"
	}
	showExportIcon := !compactActions && !d.exportUI.busy() && !streaming
	if showExportIcon {
		// 非紧凑态由图标 + 左对齐文字单独排版，避免 textCenter 压到左侧导出图标。
		d.toolbarAction(dc, exportR, "", canExport, d.hoverIn(exportR))
	} else {
		d.toolbarAction(dc, exportR, exportCaption, canExport, d.hoverIn(exportR))
	}
	d.toolbarAction(dc, copyR, "复制", canExport && !streaming, d.hoverIn(copyR))
	if canExport && !streaming {
		d.hits.addFocus(copyR, act("copy-result", "", 0), "复制结果")
	}
	if showExportIcon {
		ecol := c.Text
		if !canExport {
			ecol = c.DisabledText
		}
		iconExport(dc, p, box(exportR.Left+px(10), exportR.Top+(exportR.Bottom-exportR.Top-px(14))/2, px(14), px(14)), ecol)
		textLeft := exportR.Left + px(28)
		textRight := exportR.Right - px(8)
		// 截断时展示下拉箭头，提示可选「流式全量」。
		if truncatedResult {
			mx := exportR.Right - px(14)
			my := exportR.Top + (exportR.Bottom-exportR.Top)/2
			aaLine(dc, mx-px(3), my-px(1), mx, my+px(2), ecol, 1.2)
			aaLine(dc, mx, my+px(2), mx+px(3), my-px(1), ecol, 1.2)
			textRight = mx - px(6)
		}
		p.textLeft(dc, box(textLeft, exportR.Top, max(0, textRight-textLeft), exportR.Bottom-exportR.Top), p.body, ecol, exportCaption)
	}
	if canExport {
		d.hits.addFocus(exportR, act("export", "", 0), exportLabel)
	}
	d.paintStreamBadge(dc, r, s)
	p.hLine(dc, r.Left, r.Top+tabH, r.Right-r.Left, c.Border)

	body := resultBodyRect(r, px)
	if activeTab == resultTabResults && s != nil && s.result != nil && len(s.result.sets) > 1 {
		d.paintResultSetStrip(dc, box(body.Left, body.Top, body.Right-body.Left, px(28)), s.result)
		body.Top += px(28)
	}
	if activeTab == resultTabResults && s != nil && s.gridEdit != nil && s.gridEdit.result != nil && s.gridEdit.result == s.result.active() {
		edit := s.gridEdit
		bar := box(body.Left, body.Top, body.Right-body.Left, px(34))
		submit := box(bar.Right-px(108), bar.Top+px(2), px(100), px(28))
		discard := box(submit.Left-px(86), bar.Top+px(2), px(80), px(28))
		title := "双击可编辑字段，提交前可放弃修改"
		switch {
		case edit.loading:
			title = "正在读取源表和主键…"
		case edit.committing:
			title = "正在提交修改…"
		case edit.notice != "":
			title = edit.notice
		case len(edit.changes) > 0:
			title = fmt.Sprintf("%d 个单元格待提交", len(edit.changes))
		}
		p.textLeft(dc, box(bar.Left+px(10), bar.Top, max(0, discard.Left-bar.Left-px(18)), px(30)), p.body, c.Text, title)
		body.Top += px(34)
		drawCrispHLine(p, dc, bar.Left, body.Top-1, bar.Right-bar.Left, c.Border)
		if len(edit.changes) > 0 && !edit.committing {
			drawSecondaryButton(dc, p, c, discard, "放弃修改", true, d.hoverIn(discard))
			d.hits.addFocus(discard, act("grid-update-discard", "", 0), "放弃修改")
			if len(edit.allowed) > 0 {
				drawSecondaryButton(dc, p, c, submit, "提交修改", true, d.hoverIn(submit))
				d.hits.addFocus(submit, act("grid-update-submit", "", 0), "提交修改")
			}
		}
	}
	switch activeTab {
	case resultTabMessages:
		d.paintMessages(dc, body, s)
	case resultTabPlan:
		d.paintPlanView(dc, body, s)
	case resultTabDuration:
		d.paintDurationChart(dc, body, s)
	case resultTabHistory:
		d.paintResultHistory(dc, body)
	default:
		firstHit := len(d.hits.regions)
		firstHover := len(d.paintHover.regions)
		d.paintGrid(dc, body, s)
		if s != nil && s.result != nil && s.result.status == statusDone {
			d.gridPaint = resultGridPaint{
				body: body, session: s, snapshot: s.result.active(),
				firstHit: firstHit, endHit: len(d.hits.regions),
				firstHover: firstHover, endHover: len(d.paintHover.regions),
			}
		}
	}
	if hover := d.paintHover; hover != nil && hover.active && inside(collapse, hover.x, hover.y) &&
		collapse.Right-collapse.Left == px(28) {
		d.paintToolbarTooltip(dc, box(r.Left, r.Top, r.Right-r.Left, tabH), firstControl, d.ws(), px)
	}
}

// Both result tabs share wrapping and page position for long messages.
func (d *nativeWindow) paintLongSQLError(dc uintptr, r wapi.RECT, s *session, title string, messages bool) bool {
	p, px := d.painter, d.px
	c := p.col()
	w := r.Right - r.Left - 2*px(12)
	h := r.Bottom - r.Top
	msg := resultMessage(s)
	if s.result == nil || w <= 0 || h <= 0 {
		return false
	}
	if !strings.ContainsAny(msg, "\r\n") && textWidth(dc, p.table, title+"："+msg) <= w-px(120) && h >= px(200) {
		return false
	}
	if messages {
		msg += "\n连接  " + d.connectionLabel(s)
		if s.diagnostic != nil && s.diagnostic.Stage != "" {
			msg += "\n阶段  " + string(s.diagnostic.Stage)
		}
		if len(s.batchLog) > 0 {
			msg += "\n" + strings.Join(s.batchLog, "\n")
		}
	}
	lines := wrapTextByMeasure(strings.ReplaceAll(strings.ReplaceAll(msg, "\r\n", "\n"), "\r", "\n"), w, true, func(v string) int32 { return textWidth(dc, p.table, v) })
	lineH := max(1, px(22))
	header := min(px(28), max(0, h-lineH))
	n := max(1, int((h-header)/lineH))
	pages := (len(lines) + n - 1) / n
	page := min(max(0, s.result.errorPage), pages-1)
	x := r.Left + px(12)
	titleW := w
	var viewer wapi.RECT
	if messages && header > 0 {
		bw := min(px(82), w/2)
		titleW -= bw
		viewer = box(x+titleW, r.Top, bw, header)
	}
	if pages > 1 {
		buttonW := min(px(144), titleW)
		titleW -= buttonW
		b := box(x+titleW, r.Top, buttonW, header)
		label := fmt.Sprintf("%d/%d · 下一页", page+1, pages)
		if page+1 == pages {
			label = "返回首页"
		}
		p.textCenter(dc, b, p.table, c.Accent, label)
		d.hits.add(b, act("sql-error-page", s.result.runID, (page+1)%pages), label)
	}
	// Keep paging first in the existing keyboard and hit order.
	if viewer.Right > viewer.Left {
		d.messageViewerButton(dc, s, viewer)
	}
	if diag := s.diagnostic; diag != nil && diag.ErrorKind != "" {
		title += " · " + string(diag.ErrorKind)
	}
	if titleW > 0 {
		p.textLeft(dc, box(x, r.Top, titleW, header), p.bodyStrong, c.Danger, title)
	}
	for i, v := range lines[page*n : min(len(lines), (page+1)*n)] {
		p.textLeft(dc, box(x, r.Top+header+int32(i)*lineH, w, lineH), p.table, c.Text, v)
	}
	return true
}

func (d *nativeWindow) paintMessages(dc uintptr, r wapi.RECT, s *session) {
	p, c := d.painter, d.painter.col()
	if s == nil || s.result == nil && s.status == statusIdle && len(s.batchLog) == 0 {
		drawEmptyState(dc, p, c, r, "暂无执行消息", "运行查询后显示本次执行的反馈。")
		return
	}
	if s.status == statusFailed || s.status == statusTimeout {
		title := "查询失败"
		if s.status == statusTimeout {
			title = "查询超时"
		}
		if d.paintLongSQLError(dc, r, s, title, true) {
			return
		}
	}
	pad := d.px(12)
	y := r.Top + pad
	pal := d.ws()
	firstMessage := true
	line := func(text string, font uintptr, color uint32) {
		cardH := d.px(38)
		card := box(r.Left+pad, y, r.Right-r.Left-pad*2, cardH)
		aaFillRoundRect(dc, p, card, d.px(7), pal.Surface2)
		aaStrokeRoundRect(dc, p, card, d.px(7), pal.Border, 1)
		stamp := time.Now().Format("15:04:05")
		p.textLeft(dc, box(card.Left+d.px(10), card.Top, d.px(62), cardH), p.tableMono, pal.Text3, stamp)
		aaCircleFill(dc, card.Left+d.px(88), card.Top+cardH/2, d.px(7), color)
		end := card.Right
		if firstMessage {
			firstMessage = false
			bw := min(d.px(82), max(0, card.Right-card.Left-d.px(100)))
			end -= bw
			d.messageViewerButton(dc, s, box(end, card.Top, bw, cardH))
		}
		p.textLeft(dc, box(card.Left+d.px(102), card.Top, max(0, end-card.Left-d.px(112)), cardH), font, color, text)
		y += cardH + d.px(8)
	}
	st := s.status
	if s.result != nil {
		line("连接  "+d.connectionLabel(s), p.table, c.Muted)
	}
	if s.diagnostic != nil {
		stage := string(s.diagnostic.Stage)
		if stage != "" {
			line("阶段  "+stage, p.table, c.Muted)
		}
		if s.diagnostic.ErrorKind != "" {
			line("错误分类  "+string(s.diagnostic.ErrorKind), p.table, c.Danger)
		}
	}
	switch st {
	case statusDone:
		if s.result != nil {
			if s.result.active().eivedRows == 0 {
				line(fmt.Sprintf("查询已完成，返回 0 行，耗时 %d ms", s.result.active().elapsed.Milliseconds()), p.table, c.Success)
			} else {
				line(fmt.Sprintf("读取 %d 行，耗时 %d ms", s.result.active().eivedRows, s.result.active().elapsed.Milliseconds()), p.table, c.Success)
			}
			if s.result.active().truncated {
				notice := s.result.message
				if notice == "" {
					notice = fmt.Sprintf("结果已截断，保留 %d 行", s.result.active().eivedRows)
				}
				line(notice, p.table, c.Warning)
			}
		}
	case statusFailed:
		line("查询失败："+resultMessage(s), p.table, c.Danger)
	case statusTimeout:
		line("查询超时："+resultMessage(s), p.table, c.Danger)
	case statusCanceled:
		line("本次查询已取消，可以调整 SQL 后重新运行。", p.table, c.Warning)
	case statusCanceling:
		line("正在取消查询，等待本次查询结束。", p.table, c.Muted)
	case statusRunning:
		line("正在执行查询，可通过「停止」取消。", p.table, c.Muted)
	}
	for _, entry := range s.batchLog {
		color := c.Muted
		switch {
		case strings.Contains(entry, "失败"), strings.Contains(entry, "[中止]"):
			color = c.Danger
		case strings.Contains(entry, "成功"), strings.Contains(entry, "[完成]"):
			color = c.Success
		case strings.Contains(entry, "[批次]"):
			color = c.Text
		}
		line(entry, p.table, color)
	}
	if s.result != nil {
		for _, msg := range s.result.serverMessages {
			cardH := d.px(38)
			card := box(r.Left+pad, y, r.Right-r.Left-pad*2, cardH)
			aaFillRoundRect(dc, p, card, d.px(7), pal.Surface2)
			aaStrokeRoundRect(dc, p, card, d.px(7), pal.Border, 1)
			p.textLeft(dc, box(card.Left+d.px(10), card.Top, card.Right-card.Left-d.px(20), cardH), p.table, pal.Text2, msg)
			y += cardH + d.px(8)
		}
	}
}

func resultMessage(s *session) string {
	if s.result != nil && s.result.message != "" {
		return s.result.message
	}
	return "参见执行日志"
}

func (d *nativeWindow) paintResultHistory(dc uintptr, r wapi.RECT) {
	sh := &d.sqlHistory
	// 帧快照：登记当前可见历史行为 paintedRows，供命中与详情按帧身份定位（前插不漂移）。
	sh.paintedRows = append(sh.paintedRows[:0], d.app.history...)
	if sh.detailOpen {
		detail := r
		if r.Right-r.Left >= d.px(980) && r.Bottom-r.Top >= d.px(222) {
			detail.Left = r.Right - d.px(320)
			table := r
			table.Right = detail.Left
			d.paintHistoryTable(dc, table, sh.paintedRows)
		}
		d.paintSQLHistoryDetail(dc, detail, sh.detail)
		return
	}
	d.paintHistoryTable(dc, r, sh.paintedRows)
	d.restoreSQLHistoryFocus()
}

// drawRichEmptyState is the shared visual language for empty workspaces:
// soft circular icon plate + bold title + muted description + optional keycap.
func drawRichEmptyState(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, title, detail, keyHint string, px func(int32) int32, glyph func(uintptr, wapi.RECT, uint32)) {
	if px == nil {
		px = func(v int32) int32 { return v }
	}
	icon := px(42)
	gap1, titleH, gap2, detailH := px(12), px(24), px(6), px(20)
	keyH, gap3 := int32(0), int32(0)
	if keyHint != "" {
		keyH, gap3 = px(24), px(12)
	}
	total := icon + gap1 + titleH + gap2 + detailH
	if keyH > 0 {
		total += gap3 + keyH
	}
	cx := (r.Left + r.Right) / 2
	top := (r.Top+r.Bottom)/2 - total/2
	if top < r.Top+px(6) {
		top = r.Top + px(6)
	}
	plate := box(cx-icon/2, top, icon, icon)
	aaFillRoundRect(dc, p, plate, icon/2, blendColor(c.CardSurface, c.AccentSoft, 0.62))
	aaStrokeRoundRect(dc, p, plate, icon/2, blendColor(c.CardBorder, c.Accent, 0.16), 1)
	inner := box(plate.Left+px(12), plate.Top+px(12), icon-px(24), icon-px(24))
	if glyph != nil {
		glyph(dc, inner, c.Accent)
	} else {
		aaStrokeRoundRect(dc, p, inner, px(3), c.Muted, 1)
		p.hLine(dc, inner.Left+px(3), inner.Top+px(6), inner.Right-inner.Left-px(6), c.Muted)
		p.hLine(dc, inner.Left+px(3), inner.Top+px(10), inner.Right-inner.Left-px(10), c.Muted)
	}
	y := top + icon + gap1
	p.textCenter(dc, box(r.Left, y, r.Right-r.Left, titleH), p.bodyStrong, c.Text, title)
	y += titleH + gap2
	p.textCenter(dc, box(r.Left+px(16), y, r.Right-r.Left-px(32), detailH), p.table, c.Muted, detail)
	if keyHint != "" {
		y += detailH + gap3
		kw := min(r.Right-r.Left-px(16), textWidth(dc, p.keycap, keyHint)+px(20))
		if kw > 0 {
			cap := box(cx-kw/2, y, kw, keyH)
			aaFillRoundRect(dc, p, cap, px(5), c.Raised)
			aaStrokeRoundRect(dc, p, cap, px(5), c.BorderStrong, 1)
			p.textCenter(dc, cap, p.keycap, c.Muted, keyHint)
		}
	}
}

func drawEmptyState(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, title, detail string) {
	drawRichEmptyState(dc, p, c, r, title, detail, "", nil, nil)
}

// paintToolbarTooltip 为工具带按钮绘制可见悬停提示（不在按钮内的命中点不提示）。
// 使用命中区已登记的 label（与 UIA 同源）显示中文名称和快捷键。
func (d *nativeWindow) paintToolbarTooltip(dc uintptr, bar wapi.RECT, firstHit int, pal wsPalette, px func(int32) int32) {
	box, label := d.toolbarTooltipGeometry(dc, bar, firstHit, px)
	if label == "" {
		return
	}
	d.paintTooltipCard(dc, box, label, pal)
	d.recordTooltipRect(box)
	d.tooltipFrameShown = true
}

// toolbarTooltipGeometry 计算工具栏悬停提示的矩形与文案（绘制与 tipPopup 共用真源）。
func (d *nativeWindow) toolbarTooltipGeometry(dc uintptr, bar wapi.RECT, firstHit int, px func(int32) int32) (wapi.RECT, string) {
	hover := d.paintHover
	if hover == nil || !hover.active {
		return wapi.RECT{}, ""
	}
	label := ""
	for i := len(d.hits.regions) - 1; i >= firstHit; i-- {
		r := d.hits.regions[i]
		if r.label == "" {
			continue
		}
		if inside(r.rect, hover.x, hover.y) {
			label = r.label
			break
		}
	}
	if label == "" {
		return wapi.RECT{}, ""
	}
	w := textWidth(dc, d.painter.status, label) + px(16)
	h := px(22)
	x := hover.x + px(12)
	if x+w > bar.Right-px(6) {
		x = bar.Right - px(6) - w
	}
	if x < bar.Left+px(4) {
		x = bar.Left + px(4)
	}
	y := bar.Bottom + px(4)
	return wapi.RECT{Left: x, Top: y, Right: x + w, Bottom: y + h}, label
}
