package main

// D08/D13 · 右侧详情抽屉（SQL）：对象详情 / 执行详情。桌面宽 320 逻辑像素，
// 默认收起；打开时覆盖在结果区右侧，目标条与工具栏仍在左侧可见可用。

import (
	"fmt"
	"opstool/internal/core"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) paintInspector(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	r := l.inspector
	p.fillRect(dc, r, c.Panel)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)

	// 标题 + 关闭
	titleH := px(44)
	p.textLeft(dc, box(r.Left+px(16), r.Top, r.Right-r.Left-px(56), titleH), p.panelTitle, c.Text, d.inspectorTitle())
	closeR := box(r.Right-px(38), r.Top+px(11), px(24), px(24))
	if d.hoverIn(closeR) {
		p.roundRect(dc, closeR, px(4), c.Hover)
	}
	aaLine(dc, closeR.Left+px(7), closeR.Top+px(7), closeR.Right-px(7), closeR.Bottom-px(7), c.Muted, IconStrokeWidth)
	aaLine(dc, closeR.Left+px(7), closeR.Bottom-px(7), closeR.Right-px(7), closeR.Top+px(7), c.Muted, IconStrokeWidth)
	d.hits.addFocus(closeR, act("inspector", "", 0), "隐藏详情")
	p.hLine(dc, r.Left, r.Top+titleH, r.Right-r.Left, c.Border)

	y := r.Top + titleH + px(12)
	x := r.Left + px(16)
	innerW := r.Right - r.Left - px(32)

	s := d.app.currentSession()
	d.inspectorSelection.scrollLimit = 0
	if d.paintSelectedInspector(dc, r, y) {
		return
	}

	sectionTitle := func(t string) {
		p.textLeft(dc, box(x, y, innerW, px(20)), p.tableHead, c.Muted, t)
		y += px(24)
	}
	prop := func(label, value string) {
		p.textLeft(dc, box(x, y, px(110), px(22)), p.table, c.Muted, label)
		p.textLeft(dc, box(x+px(110), y, innerW-px(110), px(22)), p.table, c.Text, value)
		y += px(24)
	}

	if !d.inspectorSelection.result && !d.deps.Active && len(d.inspectorExtra) == 0 &&
		s != nil && s.object != "" && s.objectAsset != "" {
		// 对象详情：限定名 + 列概览 + 只读预览（D34-01）。
		meta := v34ObjectMetaFor(d)
		sectionTitle("对象属性")
		prop("名称", meta.Object)
		if meta.ReadOnly {
			// 只读标记：对象详情的一部分，同时作为 UIA 只读节点的可见边界。
			badge := box(x+innerW-px(52), y-px(22), px(52), px(18))
			drawMiniBadge(dc, p, c, badge, "只读", c.Success)
			d.uiaSQL.readOnly = badge
		}
		if meta.AssetName != "" {
			prop("浏览来源", meta.AssetName)
		}
		d.uiaSQL.qualified = box(x, y, innerW, px(22))
		prop("限定名", meta.Qualified)
		if meta.Database != "" {
			prop("数据库", meta.Database)
		}
		if meta.Schema != "" {
			prop("Schema", meta.Schema)
		}
		y += px(4)
		sectionTitle("列概览")
		if len(meta.Columns) == 0 {
			p.textLeft(dc, box(x, y, innerW, px(22)), p.table, c.Muted, meta.Capability)
			y += px(24)
		} else {
			for _, col := range meta.Columns {
				if y+px(24) > r.Bottom-px(150) {
					break
				}
				label := fmt.Sprintf("%d. %s", col.Index, col.Name)
				value := col.Type
				if col.Nullable {
					value += " · 可空"
				}
				prop(label, value)
			}
		}
		y += px(4)
		y = d.v34PreviewPanel(dc, p, c, r, y, meta)
		if meta.Capability != "" && len(meta.Columns) > 0 && y+px(22) <= r.Bottom {
			p.textLeft(dc, box(x, y, innerW, px(22)), p.status, c.Muted, meta.Capability)
		}
		return
	}
	if s == nil {
		// 无活动标签时仍展示左侧浏览上下文，避免详情栏只剩空洞占位。
		ctx := d.explorerSelectedNode
		if ctx.ConnID == "" {
			drawEmptyState(dc, p, c, wapi.RECT{Left: r.Left, Top: y, Right: r.Right, Bottom: r.Bottom},
				"暂无详情", "点击左侧连接或对象，即可在此查看连接与对象详情。")
			return
		}
		sectionTitle("浏览目标")
		name := ctx.ConnID
		if a := d.app.assetFor(ctx.ConnID); a != nil {
			name = a.name
		}
		prop("连接", name)
		if ctx.Database != "" {
			prop("数据库", ctx.Database)
		}
		if ctx.Schema != "" {
			prop("Schema", ctx.Schema)
		}
		var node *explorerNode
		if d.emptyExplorer != nil {
			node = d.emptyExplorer.explorer.nodes[d.emptyExplorer.explorer.selected]
		}
		if node != nil {
			prop("对象", node.label)
			if node.entry.Kind != "" {
				prop("类型", explorerKindLabel(node.entry.Kind))
			}
		}
		y += px(8)
		p.textLeft(dc, box(x, y, innerW, px(22)), p.status, c.Muted, "仅为浏览上下文；创建查询后可在此查看执行详情。")
		return
	}
	if d.deps.Active {
		sectionTitle(condStr(d.deps.ForeignKeys, "外键关系 · ", "依赖关系 · ") + d.deps.Object)
		// 顶部动作：刷新 / 复制 Markdown
		btnW := px(58)
		copyR := box(r.Right-px(16)-btnW, r.Top+px(45), btnW, px(22))
		refreshR := box(copyR.Left-px(6)-px(52), copyR.Top, px(52), px(22))
		for _, btn := range []struct {
			rect wapi.RECT
			text string
		}{{refreshR, "刷新"}, {copyR, "复制"}} {
			if d.hoverIn(btn.rect) {
				aaFillRoundRect(dc, p, btn.rect, px(4), c.Hover)
			}
			p.textCenter(dc, btn.rect, p.status, c.Text, btn.text)
		}
		d.hits.addFocus(refreshR, act("deps-refresh", d.deps.NodeID, 0), "刷新依赖关系")
		d.hits.addFocus(copyR, act("deps-copy", d.deps.NodeID, 0), "复制依赖清单 Markdown")
		drawDep := func(title, side string, rows []dependencyRow, empty string) {
			p.textLeft(dc, box(x, y, innerW, px(20)), p.tableHead, c.Muted, title)
			y += px(24)
			if len(rows) == 0 {
				p.textLeft(dc, box(x+px(4), y, innerW-px(4), px(20)), p.status, c.Muted, empty)
				y += px(22)
				return
			}
			for i, row := range rows {
				if i >= 30 || y+px(26) > r.Bottom-px(20) {
					p.textLeft(dc, box(x+px(4), y, innerW-px(4), px(20)), p.status, c.Muted, fmt.Sprintf("… 其余 %d 项", len(rows)-i))
					y += px(22)
					break
				}
				card := box(x, y, innerW, px(24))
				if d.hoverIn(card) {
					aaFillRoundRect(dc, p, card, px(5), c.Hover)
				}
				p.textLeft(dc, box(card.Left+px(8), card.Top, innerW-px(16), px(24)), p.body, c.Text, row.Name)
				if d.deps.ForeignKeys {
					d.hits.addFocus(card, act("dep-open-fk", side, i), "定位 "+row.Name)
				} else {
					d.hits.addFocus(card, act("dep-open", row.Name, 0), "查看 "+row.Name)
				}
				if row.Type != "" {
					p.textRight(dc, box(card.Left, card.Top, innerW-px(8), px(24)), p.status, c.Muted, row.Type)
				}
				y += px(26)
			}
		}
		if d.deps.Loading {
			p.textLeft(dc, box(x, y, innerW, px(22)), p.status, c.Muted, "正在读取依赖关系…")
			y += px(24)
		}
		drawDep("被谁引用（Referenced By）", "in", d.deps.ReferencedBy, "没有可见的引用对象")
		y += px(8)
		drawDep("依赖了谁（Depends On）", "out", d.deps.DependsOn, "没有可见的依赖对象")
		if d.deps.Message != "" {
			p.textLeft(dc, box(x, y, innerW, px(20)), p.status, c.Muted, d.deps.Message)
		}
		return
	}
	if len(d.inspectorExtra) > 0 {
		sectionTitle("对象详情")
		for _, line := range d.inspectorExtra {
			p.textLeft(dc, box(x, y, innerW, px(22)), p.table, c.Text, line)
			y += px(24)
		}
		return
	}
	// 执行详情
	st := s.status
	statusLabel := st.label()
	if s.result != nil {
		st = s.result.status
		statusLabel = st.label()
	}
	// 摘要卡片
	cardH := px(78)
	card := box(x, y, innerW, cardH)
	p.roundRect(dc, card, px(radiusPanel), c.Raised)
	p.roundFrame(dc, card, px(radiusPanel), c.Border, 1)
	p.textLeft(dc, box(card.Left+px(12), card.Top+px(10), px(160), px(20)), p.bodyStrong, c.Text, "最近一次查询")
	drawMiniBadge(dc, p, c, box(card.Right-px(72), card.Top+px(10), px(60), px(20)), statusLabel, statusColor(c, st))
	rowsVal, elapsedVal := "—", "—"
	if s.result != nil && s.result.status == statusDone {
		rowsVal = fmt.Sprintf("%d", s.result.active().eivedRows)
		elapsedVal = fmt.Sprintf("%d", s.result.active().elapsed.Milliseconds())
	}
	p.textLeft(dc, box(card.Left+px(12), card.Top+px(38), px(90), px(16)), p.status, c.Muted, "返回行数")
	p.textLeft(dc, box(card.Left+px(12), card.Top+px(54), px(90), px(24)), p.metric, c.Text, rowsVal)
	p.textLeft(dc, box(card.Left+px(120), card.Top+px(38), px(90), px(16)), p.status, c.Muted, "总耗时 (ms)")
	p.textLeft(dc, box(card.Left+px(120), card.Top+px(54), px(90), px(24)), p.metric, c.Text, elapsedVal)
	y += cardH + px(14)

	// 连接属性
	if a := d.app.assetFor(s.assetID); a != nil {
		sectionTitle("连接属性")
		prop("连接名称", a.name)
		prop("驱动", a.driver)
		prop("数据库", a.db)
		if a.readOnly {
			prop("权限", "只读")
		} else {
			prop("权限", "读写")
		}
		prop("查询超时", d.inspectorQueryTimeoutLabel())
		// SSOT：结果预览上限必须与编辑器工具栏/设置页完全一致，禁止硬编码 10,000。
		prop("结果预览上限", fmt.Sprintf("%s 行", commaInt(int64(d.inspectorPreviewRowLimit()))))
		if a.env == envProd {
			y += px(6)
			note := box(x, y, innerW, px(54))
			p.roundRect(dc, note, px(radiusControl), c.WarningBg)
			p.textLeft(dc, box(note.Left+px(10), note.Top+px(6), note.Right-note.Left-px(20), px(42)), p.table, c.Warning, "此会话绑定生产连接。\n运行前请核对连接、数据库和权限。")
			y += px(60)
		}
	}
}

func (d *nativeWindow) inspectorTitle() string {
	if _, node := d.inspectedTreeNode(); node != nil {
		return inspectorNodeKind(node) + "详情"
	}
	if row := d.inspectorRecord(); row.snapshot != nil {
		return "记录详情"
	}
	if d.inspectorSelection.result {
		return "执行详情"
	}
	if d.deps.Active {
		return "关系详情"
	}
	if len(d.inspectorExtra) > 0 && strings.HasPrefix(d.inspectorExtra[0], "时间：") {
		return "执行历史详情"
	}
	s := d.app.currentSession()
	if !d.inspectorSelection.result && !d.deps.Active && len(d.inspectorExtra) == 0 &&
		s != nil && s.object != "" && s.objectAsset != "" {
		return "对象详情"
	}
	return "执行详情"
}

func objectColumns(name string) []column {
	switch name {
	case "sales.orders":
		return orderColumns()
	case "inventory.stock":
		return inventoryColumns()
	}
	return nil
}

func drawMiniBadge(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, label string, fg uint32) {
	bg := c.Raised
	switch fg {
	case c.Success:
		bg = c.SuccessBg
	case c.Danger:
		bg = c.DangerBg
	case c.Warning:
		bg = c.WarningBg
	case c.Accent:
		bg = c.Selected
	}
	p.roundRect(dc, r, px8(p), bg)
	p.textCenter(dc, r, p.status, fg, label)
}

// inspectorQueryTimeoutSeconds 与工具栏「执行超时」同源（SSOT）。
func (d *nativeWindow) inspectorQueryTimeoutSeconds() int { return d.settingsTimeoutSeconds() }

// inspectorQueryTimeoutLabel 展示"30 s / 不限"，与工具栏完全同源。
func (d *nativeWindow) inspectorQueryTimeoutLabel() string {
	sec := d.inspectorQueryTimeoutSeconds()
	if sec < 0 {
		return timeoutUnlimitedLabel
	}
	if sec <= 0 {
		sec = 30
	}
	return fmt.Sprintf("%d s", sec)
}

// inspectorPreviewRowLimit 与「最大行数」设置同源（SSOT），不再硬编码 10,000。
func (d *nativeWindow) inspectorPreviewRowLimit() int {
	if d.app != nil && d.app.settings.MaxRows > 0 {
		return d.app.settings.MaxRows
	}
	return corePreviewRowLimit()
}

// corePreviewRowLimit 读取核心默认预览上限（无设置时兜底）。
func corePreviewRowLimit() int {
	if core.PreviewRowLimit > 0 {
		return core.PreviewRowLimit
	}
	return 1000
}

// inspectorLoadedFieldCount 返回抽屉「已加载字段」应显示的条数。
// 必须严格等于下方真实渲染的字段列表条数（绝不读子分类目录数）。
func inspectorLoadedFieldCount(s *session) int {
	if s == nil {
		return 0
	}
	return len(s.catalog.columns)
}
