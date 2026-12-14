package main

// ct_paint_windows.go · 新建表设计器：页面几何与绘制（GDI 自绘，随主题/DPI）。
//
// 页面结构（与参考设计一致）：
//   目标条 → 表名/注释 → 页签 + 工具栏 → 字段表格 → 可折叠 SQL 预览 + 应用按钮
// 所有可点击区域在绘制时通过 d.hits 登记，输入事件统一按 hit 动作分派。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// ctColumn 是字段表格的一列。
type ctColumn struct {
	Key   string
	Title string
	Width int32 // 逻辑宽度（绘制时按 px 缩放）
}

// ctFieldColumns 返回字段表格的列定义（顺序与绘制、命中一致）。
func ctFieldColumns(draft *ctDraft) []ctColumn {
	cols := []ctColumn{
		{Key: "idx", Title: "#", Width: 34},
		{Key: "ops", Title: "操作", Width: 96},
		{Key: "name", Title: "字段名", Width: 168},
		{Key: "type", Title: "类型", Width: 148},
	}
	if ctTypeUsesLengthDraft(draft) {
		cols = append(cols, ctColumn{Key: "length", Title: "长度", Width: 72})
	}
	cols = append(cols,
		ctColumn{Key: "scale", Title: "小数位", Width: 62},
		ctColumn{Key: "nullable", Title: "可空", Width: 52},
		ctColumn{Key: "pk", Title: "主键", Width: 52},
		ctColumn{Key: "default", Title: "默认值", Width: 132},
		ctColumn{Key: "comment", Title: "注释", Width: 180},
		ctColumn{Key: "identity", Title: "标识", Width: 52},
	)
	return cols
}

// ctTypeUsesLengthDraft 判断草稿中是否有需要长度参数的类型（决定是否显示"长度"列）。
func ctTypeUsesLengthDraft(draft *ctDraft) bool {
	if draft == nil {
		return false
	}
	for _, f := range draft.Fields {
		if ctTypeUsesLength(draft.Target.Dialect, f.Type) {
			return true
		}
	}
	return true
}

// ctPageLayout 是设计页一帧的几何。
type ctPageLayout struct {
	content      wapi.RECT
	targetBar    wapi.RECT
	nameLabel    wapi.RECT
	nameBox      wapi.RECT
	commentLabel wapi.RECT
	commentBox   wapi.RECT
	tabs         []wapi.RECT
	search       wapi.RECT
	btnAdd       wapi.RECT
	btnCopy      wapi.RECT
	btnPreset    wapi.RECT
	toolbar      wapi.RECT
	grid         wapi.RECT
	gridHeader   wapi.RECT
	columns      []ctColumn
	colRects     []wapi.RECT
	rows         []wapi.RECT
	visible      []int // rows[i] 对应的草稿字段下标
	scrollY      int32
	maxScroll    int32
	previewHead  wapi.RECT
	previewBody  wapi.RECT
	applyRect    wapi.RECT
	statusLine   wapi.RECT
	emptyHint    wapi.RECT
	// activeTab 记录本帧绘制的页签（0=字段 1=索引 2=外键 3=触发器）。
	activeTab int
}

const (
	ctRowH        = 30
	ctHeaderRowH  = 28
	ctTabsH       = 34
	ctPreviewHead = 34
	ctPreviewBody = 150
)

// ctComputePageLayout 计算一帧几何（纯函数，测试可直接断言）。
func ctComputePageLayout(d *nativeWindow, draft *ctDraft, area wapi.RECT) ctPageLayout {
	px := d.px
	var L ctPageLayout
	L.content = box(area.Left+px(14), area.Top+px(10), area.Right-area.Left-px(28), area.Bottom-area.Top-px(16))
	if draft != nil {
		L.activeTab = draft.ActiveTab
	}
	if L.content.Bottom <= L.content.Top {
		return L
	}
	y := L.content.Top
	// 目标条
	L.targetBar = box(L.content.Left, y, L.content.Right-L.content.Left, px(30))
	y = L.targetBar.Bottom + px(8)
	// 表名 / 注释
	labelW := px(44)
	L.nameLabel = box(L.content.Left, y, labelW, px(28))
	nameBoxW := min32(px(320), L.content.Right-L.content.Left-labelW-px(260))
	L.nameBox = box(L.content.Left+labelW, y, nameBoxW, px(28))
	L.commentLabel = box(L.nameBox.Right+px(12), y, px(40), px(28))
	L.commentBox = box(L.commentLabel.Right, y, L.content.Right-L.commentLabel.Right, px(28))
	y += px(28) + px(10)
	// 页签 + 工具栏
	tabW := px(76)
	for i := 0; i < 4; i++ {
		L.tabs = append(L.tabs, box(L.content.Left+int32(i)*tabW, y, tabW, px(ctTabsH)))
	}
	// Narrow workspaces need a separate row for the field actions.
	if L.content.Right-L.content.Left < 4*tabW+px(480) {
		y += px(ctTabsH + 4)
	}
	L.toolbar = box(L.content.Left, y, L.content.Right-L.content.Left, px(ctTabsH))
	// 右对齐精确布局：按钮宽度按文案预留，全部落在内容区内（窄窗口也不越界）。
	btnH := px(ctTabsH) - px(6)
	gap := px(6)
	x := L.content.Right
	L.btnPreset = box(x-px(112), y+px(3), px(112), btnH)
	x = L.btnPreset.Left - gap
	L.btnCopy = box(x-px(122), y+px(3), px(122), btnH)
	x = L.btnCopy.Left - gap
	L.btnAdd = box(x-px(98), y+px(3), px(98), btnH)
	x = L.btnAdd.Left - gap
	left := L.content.Left
	if L.tabs[3].Top == y {
		left = L.tabs[3].Right
	}
	searchW := min32(px(220), max32(0, x-left-px(4)))
	L.search = box(x-searchW, y+px(3), searchW, btnH)
	y += px(ctTabsH) + px(8)

	// 预览区（底部固定），网格占剩余空间。
	previewH := px(ctPreviewHead)
	if draft != nil && draft.PreviewOpen {
		previewH = px(ctPreviewHead + ctPreviewBody)
	}
	L.previewHead = box(L.content.Left, L.content.Bottom-previewH, L.content.Right-L.content.Left, px(ctPreviewHead))
	L.previewBody = box(L.content.Left, L.previewHead.Bottom, L.content.Right-L.content.Left,
		L.content.Bottom-L.previewHead.Bottom)
	L.applyRect = box(L.content.Right-px(120), L.previewHead.Top+(px(ctPreviewHead)-px(28))/2, px(120), px(28))
	gridBottom := L.content.Bottom - previewH - px(6)
	if gridBottom < y+px(ctHeaderRowH) {
		gridBottom = y + px(ctHeaderRowH)
	}
	L.grid = box(L.content.Left, y, L.content.Right-L.content.Left, gridBottom-y)
	L.gridHeader = box(L.grid.Left, L.grid.Top, L.grid.Right-L.grid.Left, px(ctHeaderRowH))
	L.columns = ctFieldColumns(draft)
	L.colRects = ctColumnRects(L.columns, L.grid, px)
	L.rows, L.visible, L.scrollY, L.maxScroll = ctVisibleRows(d, draft, L)
	L.emptyHint = box(L.grid.Left, L.gridHeader.Bottom, L.grid.Right-L.grid.Left,
		max32(0, L.grid.Bottom-L.gridHeader.Bottom))
	L.statusLine = box(L.content.Left, L.gridHeader.Top-px(1), L.content.Right-L.content.Left, px(0))
	return L
}

// ctColumnRects 把列宽换算成实际矩形（按 px 缩放并自适应最后一列）。
func ctColumnRects(cols []ctColumn, grid wapi.RECT, px func(int32) int32) []wapi.RECT {
	out := make([]wapi.RECT, 0, len(cols))
	x := grid.Left
	total := int32(0)
	for _, c := range cols {
		total += px(c.Width)
	}
	avail := grid.Right - grid.Left
	scale := float64(1)
	if total > 0 && avail < total {
		scale = float64(avail) / float64(total)
	}
	for i, c := range cols {
		w := int32(float64(px(c.Width)) * scale)
		if i == len(cols)-1 {
			w = grid.Right - x
		}
		if w < px(28) {
			w = px(28)
		}
		out = append(out, box(x, grid.Top, w, grid.Bottom-grid.Top))
		x += w
	}
	return out
}

// ctVisibleRows 计算可见行矩形与滚动范围。
func ctVisibleRows(d *nativeWindow, draft *ctDraft, L ctPageLayout) ([]wapi.RECT, []int, int32, int32) {
	px := d.px
	if draft == nil {
		return nil, nil, 0, 0
	}
	visible := draft.ctVisibleFields()
	rowH := px(ctRowH)
	bodyTop := L.gridHeader.Bottom
	bodyH := L.grid.Bottom - bodyTop
	if bodyH < 0 {
		bodyH = 0
	}
	contentH := int32(len(visible)) * rowH
	maxScroll := max32(0, contentH-bodyH)
	scroll := max32(0, min32(draft.ScrollY, maxScroll))
	var rows []wapi.RECT
	for i := range visible {
		top := bodyTop + int32(i)*rowH - scroll
		if top+rowH <= bodyTop || top >= bodyTop+bodyH {
			continue
		}
		rows = append(rows, box(L.grid.Left, top, L.grid.Right-L.grid.Left, rowH))
	}
	return rows, visible, scroll, maxScroll
}

// ctPaintPage 绘制整个设计页，并登记全部命中区域。
func (d *nativeWindow) ctPaintPage(dc uintptr, s *session, area wapi.RECT) {
	draft := s.ct
	if draft == nil {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	L := ctComputePageLayout(d, draft, area)
	d.ctPage = L
	if L.content.Bottom <= L.content.Top {
		return
	}
	p.fillRect(dc, area, pal.Surface)
	// ---- 目标条 ----
	d.ctPaintTargetBar(dc, draft, L, pal)
	// ---- 表名 / 注释 ----
	p.textLeft(dc, L.nameLabel, p.tableHead, pal.Text3, "表名")
	d.ctPaintInputBox(dc, L.nameBox, draft.TableName, "新表名", pal, d.ctActiveCell == "name")
	p.textLeft(dc, L.commentLabel, p.tableHead, pal.Text3, "注释")
	d.ctPaintInputBox(dc, L.commentBox, draft.Comment, "输入表注释…", pal, d.ctActiveCell == "comment")
	d.hits.addFocus(L.nameBox, act("ct-focus", "name", s.id), "表名")
	d.hits.addFocus(L.commentBox, act("ct-focus", "comment", s.id), "表注释")
	// ---- 页签 ----
	labels := []string{"字段", "索引", "外键", "触发器"}
	for i, r := range L.tabs {
		active := draft.ActiveTab == i
		fill, ink := pal.Surface, pal.Text2
		if active {
			fill, ink = pal.AccentSoft, pal.AccentText
		}
		aaFillRoundRect(dc, p, r, px(6), fill)
		p.textCenter(dc, r, p.bodyStrong, ink, labels[i])
		d.hits.addFocus(r, act("ct-tab", fmt.Sprintf("%d", i), s.id), labels[i]+"页签")
	}
	// ---- 工具栏 ----
	d.ctPaintToolbar(dc, draft, L, pal)
	// ---- 表格 ----
	switch draft.ActiveTab {
	case ctTabFields:
		d.ctPaintFieldGrid(dc, s, draft, L, pal)
	case ctTabIndexes:
		d.ctPaintIndexGrid(dc, s, draft, L, pal)
	case ctTabFKs:
		d.ctPaintFKGrid(dc, s, draft, L, pal)
	case ctTabTriggers:
		d.ctPaintTriggerGrid(dc, s, draft, L, pal)
	}
	// ---- 选择面板（覆盖在表格之上） ----
	d.ctPaintPicker(dc, s, pal)
	// ---- 预览 ----
	d.ctPaintPreview(dc, draft, L, pal)
	// 滚动条（字段表格）
	if L.maxScroll > 0 {
		track := box(L.grid.Right-px(8), L.gridHeader.Bottom+px(2), px(6),
			max32(px(10), L.grid.Bottom-L.gridHeader.Bottom-px(4)))
		aaFillRoundRect(dc, p, track, px(3), pal.Surface3)
		bodyH := max32(1, L.grid.Bottom-L.gridHeader.Bottom)
		thumbH := max32(px(24), bodyH*bodyH/max32(1, bodyH+L.maxScroll))
		off := int32(0)
		if L.maxScroll > 0 {
			off = (bodyH - thumbH) * L.scrollY / L.maxScroll
		}
		thumb := box(track.Left+px(1), track.Top+off, px(4), thumbH)
		aaFillRoundRect(dc, p, thumb, px(2), pal.BorderStrong)
		d.hits.addFocus(track, act("ct-scroll", "", s.id), "滚动字段列表")
	}
}

// ctPaintTargetBar 绘制冻结的目标条：连接 / 库 / Schema + 方言 + 只读徽标。
func (d *nativeWindow) ctPaintTargetBar(dc uintptr, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, L.targetBar, px(7), pal.Surface2)
	aaStrokeRoundRect(dc, p, L.targetBar, px(7), pal.Border, 1)
	x := L.targetBar.Left + px(12)
	// 目标标题
	title := draft.Target.AssetName
	parts := make([]string, 0, 4)
	if strings.TrimSpace(draft.Target.AssetName) != "" {
		parts = append(parts, draft.Target.AssetName)
	}
	if draft.Target.Database != "" {
		parts = append(parts, draft.Target.Database)
	}
	if draft.Target.Schema != "" {
		parts = append(parts, draft.Target.Schema)
	}
	if len(parts) > 0 {
		title = strings.Join(parts, " / ")
	}
	ink := pal.Text
	p.textLeft(dc, box(x, L.targetBar.Top, L.targetBar.Right-x-px(220), L.targetBar.Bottom-L.targetBar.Top),
		p.bodyStrong, ink, title)
	// 右侧：只读徽标 + 方言
	right := L.targetBar.Right - px(12)
	driverLabel := ctCapsFor(draft.Target.Dialect).Display
	dw := textWidth(dc, p.status, driverLabel) + px(18)
	driverR := box(right-dw, L.targetBar.Top+px(6), dw, L.targetBar.Bottom-L.targetBar.Top-px(12))
	aaFillRoundRect(dc, p, driverR, px(5), pal.Surface3)
	p.textCenter(dc, driverR, p.status, pal.Text2, driverLabel)
	if draft.Target.ReadOnly {
		label := "只读"
		rw := textWidth(dc, p.status, label) + px(16)
		rr := box(driverR.Left-px(8)-rw, L.targetBar.Top+px(6), rw, L.targetBar.Bottom-L.targetBar.Top-px(12))
		aaFillRoundRect(dc, p, rr, px(5), blendColor(pal.Surface, pal.Cyan, 0.16))
		p.textCenter(dc, rr, p.status, pal.Cyan, label)
	}
}

// ctPaintInputBox 绘制输入框外壳与文本（真实编辑由原生 EDIT 覆盖）。
func (d *nativeWindow) ctPaintInputBox(dc uintptr, r wapi.RECT, value, placeholder string, pal wsPalette, focused bool) {
	p, px := d.painter, d.px
	fill, border := pal.Surface2, pal.Border
	if focused {
		border = pal.Accent
	}
	aaFillRoundRect(dc, p, r, px(6), fill)
	aaStrokeRoundRect(dc, p, r, px(6), border, 1)
	ink, text := pal.Text, value
	if text == "" {
		ink, text = pal.Text3, placeholder
	}
	p.textLeft(dc, box(r.Left+px(9), r.Top, r.Right-r.Left-px(18), r.Bottom-r.Top), p.body, ink, text)
}

// ctPaintToolbar 绘制搜索框与三个入口按钮。
func (d *nativeWindow) ctPaintToolbar(dc uintptr, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p, px := d.painter, d.px
	// 搜索框（仅字段页）
	if draft.ActiveTab == ctTabFields {
		focused := d.ctActiveCell == "search"
		d.ctPaintInputBox(dc, L.search, draft.Filter, "搜索字段/注释", pal, focused)
		d.hits.addFocus(L.search, act("ct-focus", "search", 0), "搜索字段/注释")
	}
	// 按钮
	ctButton := func(r wapi.RECT, label, kind, hint string) {
		primary := kind == "ct-add-field"
		fill, border, ink := pal.Surface2, pal.Border, pal.Text
		if primary {
			fill, border, ink = pal.Accent, pal.Accent, pal.AccentOnFill
		} else if d.hoverIn(r) {
			fill, border = pal.Surface3, pal.BorderStrong
		}
		aaFillRoundRect(dc, p, r, px(6), fill)
		aaStrokeRoundRect(dc, p, r, px(6), border, 1)
		p.textCenter(dc, r, p.bodyStrong, ink, label)
		d.hits.addFocus(r, act(kind, "", 0), hint)
	}
	switch draft.ActiveTab {
	case ctTabFields:
		ctButton(L.btnAdd, "＋ 新增字段", "ct-add-field", "新增字段")
		ctButton(L.btnCopy, "复制其他表字段", "ct-copy-fields", "从其他表复制字段定义")
		ctButton(L.btnPreset, "插入预设字段", "ct-preset-fields", "插入预设字段")
	case ctTabIndexes:
		ctButton(L.btnAdd, "＋ 新增索引", "ct-add-index", "新增索引")
	case ctTabFKs:
		ctButton(L.btnAdd, "＋ 新增外键", "ct-add-fk", "新增外键")
	case ctTabTriggers:
		ctButton(L.btnAdd, "＋ 新增触发器", "ct-add-trigger", "新增触发器")
	}
}

// ctPaintFieldGrid 绘制字段表格（表头 + 行 + 空态提示）。
func (d *nativeWindow) ctPaintFieldGrid(dc uintptr, s *session, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p, px := d.painter, d.px
	// 表头
	p.fillRect(dc, L.gridHeader, pal.Surface2)
	for i, col := range L.columns {
		r := L.colRects[i]
		cell := box(r.Left+px(6), L.gridHeader.Top, r.Right-r.Left-px(10), L.gridHeader.Bottom-L.gridHeader.Top)
		p.textLeft(dc, cell, p.tableHead, pal.Text3, col.Title)
	}
	drawCrispHLine(p, dc, L.grid.Left, L.gridHeader.Bottom-1, L.grid.Right, pal.Border)
	if len(draft.Fields) == 0 {
		p.textCenter(dc, L.emptyHint, p.body, pal.Text3, "还没有字段，点右上角「新增字段」开始设计")
		return
	}
	if len(L.rows) == 0 {
		p.textCenter(dc, L.emptyHint, p.body, pal.Text3, "没有匹配的字段")
		return
	}
	for i, row := range L.rows {
		draftIdx := L.visible[i]
		f := &draft.Fields[draftIdx]
		selected := draft.Selected == draftIdx
		fill := pal.Surface
		if i%2 == 1 {
			fill = pal.Surface2
		}
		if selected {
			fill = pal.AccentSoft
		} else if d.hoverIn(row) {
			fill = pal.Surface3
		}
		p.fillRect(dc, row, fill)
		cellIn := func(colIdx int) wapi.RECT {
			r := L.colRects[colIdx]
			return box(r.Left, row.Top, r.Right-r.Left, row.Bottom-row.Top)
		}
		// # 序号
		p.textCenter(dc, cellIn(0), p.status, pal.Text3, fmt.Sprintf("%d", draftIdx+1))
		// 操作按钮：上移/下移/复制/删除
		ops := L.colRects[1]
		btns := []struct {
			kind, glyph, hint string
		}{{"ct-move-up", "↑", "上移"}, {"ct-move-down", "↓", "下移"},
			{"ct-duplicate-field", "⧉", "复制"}, {"ct-delete-field", "✕", "删除"}}
		bw := px(22)
		bx := ops.Left + px(4)
		for _, b := range btns {
			r := box(bx, row.Top+(row.Bottom-row.Top-bw)/2, bw, bw)
			ink := pal.Text2
			if b.kind == "ct-delete-field" && d.hoverIn(r) {
				ink = pal.RedHard
			}
			if d.hoverIn(r) {
				aaFillRoundRect(dc, p, r, px(4), pal.Surface4)
			}
			p.textCenter(dc, r, p.status, ink, b.glyph)
			d.hits.addFocus(r, act(b.kind, fmt.Sprintf("%d", draftIdx), s.id), b.hint)
			bx += bw + px(1)
		}
		// 文本列
		ctCell := func(colIdx int, text string, muted bool) {
			r := L.colRects[colIdx]
			ink := pal.Text
			if muted {
				ink = pal.Text3
			}
			if draft.Selected == draftIdx && draft.ActiveCellColumn == L.columns[colIdx].Key {
				ink = pal.AccentText
			}
			cell := box(r.Left+px(6), row.Top, r.Right-r.Left-px(10), row.Bottom-row.Top)
			if text == "" {
				text = "—"
				ink = pal.Text3
			}
			p.textLeft(dc, cell, p.table, ink, text)
		}
		colIdx := func(key string) int {
			for i, c := range L.columns {
				if c.Key == key {
					return i
				}
			}
			return -1
		}
		ctCell(colIdx("name"), f.Name, false)
		ctCell(colIdx("type"), ctColumnType(draft.Target.Dialect, ctField{Type: f.Type, Length: f.Length, Scale: f.Scale}), false)
		if i := colIdx("length"); i >= 0 {
			ctCell(i, f.Length, f.Length == "")
		}
		ctCell(colIdx("scale"), f.Scale, f.Scale == "")
		// 布尔列：可空 / 主键 / 标识
		ctBool := func(key string, on bool) {
			r := cellIn(colIdx(key))
			box2 := box(r.Left+px(6), row.Top+(row.Bottom-row.Top-px(18))/2, px(18), px(18))
			if on {
				aaFillRoundRect(dc, p, box2, px(4), pal.Accent)
				p.textCenter(dc, box2, p.status, pal.AccentOnFill, "✓")
			} else {
				aaStrokeRoundRect(dc, p, box2, px(4), pal.BorderStrong, 1)
			}
		}
		ctBool("nullable", f.Nullable && f.PKOrder == 0)
		if f.PKOrder > 0 {
			r := cellIn(colIdx("pk"))
			p.textCenter(dc, r, p.table, pal.AccentText, fmt.Sprintf("PK%d", f.PKOrder))
		} else {
			ctBool("pk", false)
		}
		ctCell(colIdx("default"), f.Default, f.Default == "")
		ctCell(colIdx("comment"), f.Comment, f.Comment == "")
		ctBool("identity", f.Identity)
		// 整行可点（选中）
		d.hits.add(row, act("ct-select-row", fmt.Sprintf("%d", draftIdx), s.id), "选中字段")
		// 每个可编辑单元格
		for ci, col := range L.columns {
			switch col.Key {
			case "idx", "ops":
				continue
			}
			r := L.colRects[ci]
			cellR := box(r.Left, row.Top, r.Right-r.Left, row.Bottom-row.Top)
			d.hits.addFocus(cellR, act("ct-edit-cell", fmt.Sprintf("%d:%s", draftIdx, col.Key), s.id), col.Title)
		}
	}
}

// ctPaintEmptyTab 绘制尚未实现的页签占位（M2 填充索引/外键/触发器）。
func (d *nativeWindow) ctPaintEmptyTab(dc uintptr, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p := d.painter
	hint := ""
	switch draft.ActiveTab {
	case ctTabIndexes:
		hint = "索引设计在此页签（普通/唯一/复合）"
	case ctTabFKs:
		hint = "外键设计在此页签（列映射与更新/删除动作）"
	case ctTabTriggers:
		hint = "触发器草稿在此页签（按方言生成可审阅 SQL）"
	}
	p.textCenter(dc, L.emptyHint, p.body, pal.Text3, hint)
}

// ctPaintPreview 绘制底部可折叠 SQL 预览与应用按钮。
func (d *nativeWindow) ctPaintPreview(dc uintptr, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p, px := d.painter, d.px
	head := L.previewHead
	p.fillRect(dc, head, pal.Surface2)
	drawCrispHLine(p, dc, head.Left, head.Top, head.Right-head.Left, pal.Border)
	chev := box(head.Left+px(8), head.Top+(px(ctPreviewHead)-px(18))/2, px(18), px(18))
	drawChevron(dc, p, (chev.Left+chev.Right)/2, (chev.Top+chev.Bottom)/2, px(4), !draft.PreviewOpen, pal.Text3)
	d.hits.addFocus(box(head.Left, head.Top, px(120), px(ctPreviewHead)), act("ct-toggle-preview", "", 0), "展开/折叠 SQL 预览")
	p.textLeft(dc, box(chev.Right+px(4), head.Top, px(200), head.Bottom-head.Top), p.bodyStrong, pal.Text2, "SQL 预览")
	plan := ctBuildPlan(draft)
	count := len(plan.Statements)
	if !draft.PreviewOpen {
		countText := fmt.Sprintf("%d 条", count)
		p.textLeft(dc, box(chev.Right+px(4)+px(70), head.Top, px(120), head.Bottom-head.Top), p.status, pal.Text3, countText)
	}
	// 复制 SQL
	copyR := box(L.applyRect.Left-px(110), L.applyRect.Top, px(96), px(28))
	if d.hoverIn(copyR) {
		aaFillRoundRect(dc, p, copyR, px(6), pal.Surface3)
	}
	p.textCenter(dc, copyR, p.status, pal.Text2, "复制 SQL")
	d.hits.addFocus(copyR, act("ct-copy-sql", "", 0), "复制 SQL")
	// 打开到 SQL 标签
	openR := box(copyR.Left-px(120), L.applyRect.Top, px(110), px(28))
	if d.hoverIn(openR) {
		aaFillRoundRect(dc, p, openR, px(6), pal.Surface3)
	}
	p.textCenter(dc, openR, p.status, pal.Text2, "打开到 SQL 标签")
	d.hits.addFocus(openR, act("ct-open-sql", "", 0), "打开到 SQL 标签")
	// 应用变更
	canApply := len(plan.Issues) == 0 && plan.ApplyBlocked == ""
	fill := pal.Accent
	if !canApply {
		fill = pal.Surface3
	}
	aaFillRoundRect(dc, p, L.applyRect, px(6), fill)
	ink := pal.AccentOnFill
	if !canApply {
		ink = pal.Text3
	}
	p.textCenter(dc, L.applyRect, p.bodyStrong, ink, "应用变更")
	d.hits.addFocus(L.applyRect, act("ct-apply", "", 0), "应用变更")
	if !draft.PreviewOpen {
		return
	}
	body := L.previewBody
	p.fillRect(dc, body, pal.Surface)
	saved := clipToRect(dc, body)
	defer restoreClip(dc, saved)
	text := plan.ctPlanSQL()
	if len(plan.Issues) > 0 {
		lines := make([]string, 0, len(plan.Issues))
		for _, is := range plan.Issues {
			lines = append(lines, "· "+is.String())
		}
		p.textLeft(dc, box(body.Left+px(12), body.Top+px(8), body.Right-body.Left-px(24), px(18)),
			p.bodyStrong, pal.RedHard, "请先修正以下问题")
		y := body.Top + px(30)
		for _, line := range lines {
			if y+px(18) > body.Bottom-px(4) {
				break
			}
			p.textLeft(dc, box(body.Left+px(12), y, body.Right-body.Left-px(24), px(18)), p.status, pal.Text2, line)
			y += px(18)
		}
		return
	}
	if text == "" {
		p.textCenter(dc, body, p.body, pal.Text3, "暂无变更")
		return
	}
	y := body.Top + px(8)
	for _, line := range strings.Split(text, "\n") {
		if y+px(16) > body.Bottom-px(4) {
			p.textLeft(dc, box(body.Left+px(12), y, body.Right-body.Left-px(24), px(16)), p.status, pal.Text3, "…")
			break
		}
		p.textLeft(dc, box(body.Left+px(12), y, body.Right-body.Left-px(24), px(16)), p.code, pal.Text, line)
		y += px(16)
	}
}
