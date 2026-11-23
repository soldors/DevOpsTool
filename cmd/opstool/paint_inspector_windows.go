package main

// D08/D13 · 右侧详情抽屉（SQL）：对象详情 / 执行详情。桌面宽 320 逻辑像素，
// 默认收起；打开时覆盖在结果区右侧，目标条与工具栏仍在左侧可见可用。

import (
	"fmt"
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
	p.stroke(dc, closeR.Left+px(7), closeR.Top+px(7), closeR.Right-px(7), closeR.Bottom-px(7), c.Muted)
	p.stroke(dc, closeR.Left+px(7), closeR.Bottom-px(7), closeR.Right-px(7), closeR.Top+px(7), c.Muted)
	d.hits.addFocus(closeR, act("inspector", "", 0), "隐藏详情")
	p.hLine(dc, r.Left, r.Top+titleH, r.Right-r.Left, c.Border)

	y := r.Top + titleH + px(12)
	x := r.Left + px(16)
	innerW := r.Right - r.Left - px(32)

	s := d.app.currentSession()
	sectionTitle := func(t string) {
		p.textLeft(dc, box(x, y, innerW, px(20)), p.tableHead, c.Muted, t)
		y += px(24)
	}
	prop := func(label, value string) {
		p.textLeft(dc, box(x, y, px(110), px(22)), p.table, c.Muted, label)
		p.textLeft(dc, box(x+px(110), y, innerW-px(110), px(22)), p.table, c.Text, value)
		y += px(24)
	}

	if s != nil && s.object != "" && s.objectAsset != "" {
		// 对象详情
		a := d.app.assetFor(s.objectAsset)
		sectionTitle("对象属性")
		prop("名称", s.object)
		if d.live != nil {
			if a != nil {
				prop("浏览来源", a.name)
			}
			prop("数据库", s.catalog.req.Database)
			prop("Schema", s.catalog.req.Schema)
			sectionTitle("字段")
			if s.catalog.columnMessage != "" {
				p.textLeft(dc, box(x, y, innerW, px(22)), p.table, c.Muted, s.catalog.columnMessage)
			}
			for _, col := range s.catalog.columns {
				if y+px(24) > r.Bottom {
					break
				}
				prop(col.Name, col.TypeName)
			}
			return
		}
		prop("类别", "表")
		if a != nil {
			prop("浏览来源", a.name)
			prop("数据库", a.db)
		}
		if cols := objectColumns(s.object); len(cols) > 0 {
			y += px(8)
			sectionTitle("列")
			for _, col := range cols {
				prop(col.key, col.label)
			}
		}
		return
	}

	if s == nil {
		drawEmptyState(dc, p, c, wapi.RECT{Left: r.Left, Top: y, Right: r.Right, Bottom: r.Bottom}, "暂无打开的脚本", "打开脚本后查看连接和执行详情。")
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
		rowsVal = fmt.Sprintf("%d", s.result.eivedRows)
		elapsedVal = fmt.Sprintf("%d", s.result.elapsed.Milliseconds())
	}
	p.textLeft(dc, box(card.Left+px(12), card.Top+px(38), px(90), px(16)), p.status, c.Muted, "返回行数")
	p.textLeft(dc, box(card.Left+px(12), card.Top+px(54), px(90), px(24)), p.metric, c.Text, rowsVal)
	p.textLeft(dc, box(card.Left+px(120), card.Top+px(38), px(90), px(16)), p.status, c.Muted, "总耗时 (ms)")
	p.textLeft(dc, box(card.Left+px(120), card.Top+px(54), px(90), px(24)), p.metric, c.Text, elapsedVal)
	y += cardH + px(14)

	// 选中记录详情（仅结果集标签且结果成功时有有效选中行）
	if s.result != nil && s.view.selected >= 0 && s.view.resultTab == 0 && s.result.status == statusDone {
		order := visibleRowOrder(s.result, s.view)
		if s.view.selected < len(order) {
			abs := order[s.view.selected]
			sectionTitle("记录详情")
			for _, col := range s.result.columns {
				// D56：NULL 显式显示为 "NULL"，与空串（空白）区分。
				val, isNull := cellOriginal(s.result, abs, col.key)
				if isNull {
					prop(col.label, nullMarker)
				} else {
					prop(col.label, val)
				}
			}
			// 「复制本行原值」按钮：与 Ctrl+C 共用 copySelectedRowOriginal()。
			// 动作 ID result-copy-row 由 Codex 在 interaction_windows.go 接线；
			// 未接线前点击命中此区但 dispatch 无对应 case（见 INTEGRATION 接线建议）。
			y += px(6)
			btn := box(x, y, px(150), px(28))
			p.roundRect(dc, btn, px(radiusControl), c.Raised)
			p.roundFrame(dc, btn, px(radiusControl), c.Border, 1)
			p.textCenter(dc, btn, p.body, c.Text, "复制本行原值")
			d.hits.addFocus(btn, act("result-copy-row", "", 0), "复制本行原值")
			y += px(34)
		}
	}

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
		prop("查询超时", "30 s")
		prop("结果预览上限", "10,000 行")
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
	s := d.app.currentSession()
	if s != nil && s.object != "" && s.objectAsset != "" {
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

var _ = strings.TrimSpace
