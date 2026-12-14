package main

// ct_m2_paint_windows.go · M2 三个页签的表格绘制（索引 / 外键 / 触发器）。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// ctSimpleRow 描述一行（表格渲染与命中共用）。
type ctSimpleRow struct {
	rect   wapi.RECT
	cells  []wapi.RECT
	values []string
}

// ctSimpleTable 按列宽比例把区域切成表头 + 行，供三个 M2 页签复用。
func ctSimpleTable(L ctPageLayout, d *nativeWindow, titles []string, weights []int32, rowCount int) ([]wapi.RECT, []ctSimpleRow, int32) {
	px := d.px
	total := int32(0)
	for _, w := range weights {
		total += w
	}
	header := box(L.grid.Left, L.grid.Top, L.grid.Right-L.grid.Left, px(ctHeaderRowH))
	colRects := make([]wapi.RECT, 0, len(weights))
	x := L.grid.Left
	for i, w := range weights {
		width := int32(float64(L.grid.Right-L.grid.Left) * float64(w) / float64(max32(1, total)))
		if i == len(weights)-1 {
			width = L.grid.Right - x
		}
		colRects = append(colRects, box(x, header.Top, width, L.grid.Bottom-header.Top))
		x += width
	}
	rowH := px(ctRowH)
	rows := make([]ctSimpleRow, 0, rowCount)
	for i := 0; i < rowCount; i++ {
		top := header.Bottom + int32(i)*rowH
		if top+rowH > L.grid.Bottom {
			break
		}
		row := ctSimpleRow{rect: box(L.grid.Left, top, L.grid.Right-L.grid.Left, rowH)}
		row.cells = make([]wapi.RECT, len(colRects))
		for ci, cr := range colRects {
			row.cells[ci] = box(cr.Left, top, cr.Right-cr.Left, rowH)
		}
		rows = append(rows, row)
	}
	_ = titles
	return colRects, rows, rowH
}

// ctPaintTableHead 绘制表头。
func (d *nativeWindow) ctPaintTableHead(dc uintptr, L ctPageLayout, colRects []wapi.RECT, titles []string, pal wsPalette) {
	p, px := d.painter, d.px
	header := box(L.grid.Left, L.grid.Top, L.grid.Right-L.grid.Left, px(ctHeaderRowH))
	p.fillRect(dc, header, pal.Surface2)
	for i, title := range titles {
		if i >= len(colRects) {
			break
		}
		r := colRects[i]
		p.textLeft(dc, box(r.Left+px(6), header.Top, r.Right-r.Left-px(10), header.Bottom-header.Top),
			p.tableHead, pal.Text3, title)
	}
	drawCrispHLine(p, dc, L.grid.Left, header.Bottom-1, L.grid.Right, pal.Border)
}

// ctPaintRowOps 绘制行内删除按钮（返回其矩形）。
func (d *nativeWindow) ctPaintRowOps(dc uintptr, row wapi.RECT, cell wapi.RECT, delKind, idx string, s *session, pal wsPalette) {
	p, px := d.painter, d.px
	bw := px(22)
	r := box(cell.Left+px(4), row.Top+(row.Bottom-row.Top-bw)/2, bw, bw)
	if d.hoverIn(r) {
		aaFillRoundRect(dc, p, r, px(4), pal.Surface4)
	}
	p.textCenter(dc, r, p.status, pal.RedHard, "✕")
	d.hits.addFocus(r, act(delKind, idx, s.id), "删除")
	_ = s
}

// ctPaintIndexGrid 绘制索引页签。
func (d *nativeWindow) ctPaintIndexGrid(dc uintptr, s *session, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p, px := d.painter, d.px
	titles := []string{"#", "索引名", "唯一", "列（按顺序）", "操作"}
	colRects, rows, _ := ctSimpleTable(L, d, titles, []int32{5, 28, 10, 47, 10}, len(draft.Indexes))
	d.ctPaintTableHead(dc, L, colRects, titles, pal)
	if len(draft.Indexes) == 0 {
		p.textCenter(dc, L.emptyHint, p.body, pal.Text3, "还没有索引：点右上角「新增索引」")
		return
	}
	for i, idx := range draft.Indexes {
		if i >= len(rows) {
			break
		}
		row := rows[i].rect
		if i%2 == 1 {
			p.fillRect(dc, row, pal.Surface2)
		}
		p.textCenter(dc, rows[i].cells[0], p.status, pal.Text3, fmt.Sprintf("%d", i+1))
		p.textLeft(dc, box(rows[i].cells[1].Left+px(6), row.Top, rows[i].cells[1].Right-rows[i].cells[1].Left-px(10), row.Bottom-row.Top),
			p.table, pal.Text, idx.Name)
		d.hits.addFocus(rows[i].cells[1], act("ct-edit-index-name", fmt.Sprintf("%d", i), s.id), "索引名")
		// 唯一开关
		ub := box(rows[i].cells[2].Left+px(6), row.Top+(row.Bottom-row.Top-px(16))/2, px(16), px(16))
		if idx.Unique {
			aaFillRoundRect(dc, p, ub, px(4), pal.Accent)
			p.textCenter(dc, ub, p.status, pal.AccentOnFill, "✓")
		} else {
			aaStrokeRoundRect(dc, p, ub, px(4), pal.BorderStrong, 1)
		}
		d.hits.addFocus(rows[i].cells[2], act("ct-idx-unique", fmt.Sprintf("%d", i), s.id), "唯一索引")
		cols := strings.Join(idx.Columns, ", ")
		if cols == "" {
			cols = "点击选择列…"
		}
		p.textLeft(dc, box(rows[i].cells[3].Left+px(6), row.Top, rows[i].cells[3].Right-rows[i].cells[3].Left-px(10), row.Bottom-row.Top),
			p.table, pal.Text2, cols)
		d.hits.addFocus(rows[i].cells[3], act("ct-idx-cols", fmt.Sprintf("%d", i), s.id), "索引列")
		d.ctPaintRowOps(dc, row, rows[i].cells[4], "ct-del-index", fmt.Sprintf("%d", i), s, pal)
	}
}

// ctPaintFKGrid 绘制外键页签。
func (d *nativeWindow) ctPaintFKGrid(dc uintptr, s *session, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p, px := d.painter, d.px
	titles := []string{"#", "外键名", "本地列", "引用表", "引用列", "删除时", "更新时", "操作"}
	colRects, rows, _ := ctSimpleTable(L, d, titles, []int32{4, 20, 16, 16, 14, 12, 12, 6}, len(draft.FKs))
	d.ctPaintTableHead(dc, L, colRects, titles, pal)
	if len(draft.FKs) == 0 {
		p.textCenter(dc, L.emptyHint, p.body, pal.Text3, "还没有外键：点右上角「新增外键」")
		return
	}
	for i, fk := range draft.FKs {
		if i >= len(rows) {
			break
		}
		row := rows[i].rect
		if i%2 == 1 {
			p.fillRect(dc, row, pal.Surface2)
		}
		cell := func(ci int) wapi.RECT { return rows[i].cells[ci] }
		p.textCenter(dc, cell(0), p.status, pal.Text3, fmt.Sprintf("%d", i+1))
		p.textLeft(dc, box(cell(1).Left+px(6), row.Top, cell(1).Right-cell(1).Left-px(10), row.Bottom-row.Top),
			p.table, pal.Text, fk.Name)
		d.hits.addFocus(cell(1), act("ct-edit-fk-name", fmt.Sprintf("%d", i), s.id), "外键名")
		local := strings.Join(fk.Columns, ", ")
		if local == "" {
			local = "点击选择列…"
		}
		p.textLeft(dc, box(cell(2).Left+px(6), row.Top, cell(2).Right-cell(2).Left-px(10), row.Bottom-row.Top),
			p.table, pal.Text2, local)
		d.hits.addFocus(cell(2), act("ct-fk-local", fmt.Sprintf("%d", i), s.id), "本地列")
		refTable := fk.RefTable
		if refTable == "" {
			refTable = "点击选择表…"
		} else if fk.RefSchema != "" {
			refTable = fk.RefSchema + "." + fk.RefTable
		}
		p.textLeft(dc, box(cell(3).Left+px(6), row.Top, cell(3).Right-cell(3).Left-px(10), row.Bottom-row.Top),
			p.table, pal.Text2, refTable)
		d.hits.addFocus(cell(3), act("ct-fk-table", fmt.Sprintf("%d", i), s.id), "引用表")
		ref := strings.Join(fk.RefColumns, ", ")
		if ref == "" {
			ref = "点击选择列…"
		}
		p.textLeft(dc, box(cell(4).Left+px(6), row.Top, cell(4).Right-cell(4).Left-px(10), row.Bottom-row.Top),
			p.table, pal.Text2, ref)
		d.hits.addFocus(cell(4), act("ct-fk-ref", fmt.Sprintf("%d", i), s.id), "引用列")
		p.textCenter(dc, cell(5), p.status, pal.Text2, firstNonEmptyStr(fk.OnDelete, "NO ACTION"))
		d.hits.addFocus(cell(5), act("ct-fk-ondelete", fmt.Sprintf("%d", i), s.id), "删除动作")
		p.textCenter(dc, cell(6), p.status, pal.Text2, firstNonEmptyStr(fk.OnUpdate, "NO ACTION"))
		d.hits.addFocus(cell(6), act("ct-fk-onupdate", fmt.Sprintf("%d", i), s.id), "更新动作")
		d.ctPaintRowOps(dc, row, cell(7), "ct-del-fk", fmt.Sprintf("%d", i), s, pal)
	}
}

// ctPaintTriggerGrid 绘制触发器页签。
func (d *nativeWindow) ctPaintTriggerGrid(dc uintptr, s *session, draft *ctDraft, L ctPageLayout, pal wsPalette) {
	p, px := d.painter, d.px
	titles := []string{"#", "触发器名", "时机", "事件", "体（摘要）", "操作"}
	colRects, rows, _ := ctSimpleTable(L, d, titles, []int32{5, 24, 12, 18, 35, 8}, len(draft.Triggers))
	d.ctPaintTableHead(dc, L, colRects, titles, pal)
	if len(draft.Triggers) == 0 {
		p.textCenter(dc, L.emptyHint, p.body, pal.Text3, "还没有触发器：点右上角「新增触发器」")
		return
	}
	for i, tr := range draft.Triggers {
		if i >= len(rows) {
			break
		}
		row := rows[i].rect
		if i%2 == 1 {
			p.fillRect(dc, row, pal.Surface2)
		}
		cell := func(ci int) wapi.RECT { return rows[i].cells[ci] }
		p.textCenter(dc, cell(0), p.status, pal.Text3, fmt.Sprintf("%d", i+1))
		p.textLeft(dc, box(cell(1).Left+px(6), row.Top, cell(1).Right-cell(1).Left-px(10), row.Bottom-row.Top),
			p.table, pal.Text, tr.Name)
		d.hits.addFocus(cell(1), act("ct-edit-trigger-name", fmt.Sprintf("%d", i), s.id), "触发器名")
		p.textCenter(dc, cell(2), p.status, pal.Text2, firstNonEmptyStr(tr.Timing, "AFTER"))
		d.hits.addFocus(cell(2), act("ct-trigger-timing", fmt.Sprintf("%d", i), s.id), "触发器时机")
		events := strings.Join(tr.Events, ", ")
		if events == "" {
			events = "点击选择事件…"
		}
		p.textCenter(dc, cell(3), p.status, pal.Text2, events)
		d.hits.addFocus(cell(3), act("ct-trigger-events", fmt.Sprintf("%d", i), s.id), "触发器事件")
		body := strings.ReplaceAll(strings.TrimSpace(tr.Body), "\n", " ")
		if body == "" {
			body = "点击编辑触发器体…"
		}
		p.textLeft(dc, box(cell(4).Left+px(6), row.Top, cell(4).Right-cell(4).Left-px(10), row.Bottom-row.Top),
			p.code, pal.Text2, body)
		d.hits.addFocus(cell(4), act("ct-edit-trigger-body", fmt.Sprintf("%d", i), s.id), "触发器体")
		d.ctPaintRowOps(dc, row, cell(5), "ct-del-trigger", fmt.Sprintf("%d", i), s, pal)
	}
}
