package main

// 依赖关系 / 外键关系弹窗：原 SQL 右侧属性抽屉的依赖能力迁入统一
// ModalDialogFrame。d.deps 仍是异步读取状态的单一真源。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

type depsModalState struct {
	scroll     int32
	maxScroll  int32
	refreshR   wapi.RECT
	copyR      wapi.RECT
	closeR     wapi.RECT
	rowRects   []wapi.RECT
	rowSides   []string
	rowIndexes []int
	scrollBar  SlimScrollBarCore
}

func (d *nativeWindow) depsModalTitle() string {
	if d.deps.ForeignKeys {
		return "外键关系 · " + d.deps.Object
	}
	return "依赖关系 · " + d.deps.Object
}

func (d *nativeWindow) depsMarkdown() string {
	var b strings.Builder
	if d.deps.ForeignKeys {
		b.WriteString("## 外键关系 · " + d.deps.Object + "\n\n")
	} else {
		b.WriteString("## 依赖关系 · " + d.deps.Object + "\n\n")
	}
	b.WriteString("### 被谁引用（Referenced By）\n")
	for _, row := range d.deps.ReferencedBy {
		b.WriteString("- " + row.Name + " (" + row.Type + ")\n")
	}
	b.WriteString("\n### 依赖了谁（Depends On）\n")
	for _, row := range d.deps.DependsOn {
		b.WriteString("- " + row.Name + " (" + row.Type + ")\n")
	}
	return b.String()
}

func (d *nativeWindow) openDepsModal() bool {
	if d.hwnd == 0 {
		return false
	}
	st := &depsModalState{scrollBar: SlimScrollBarCore{Vertical: true, DPI: d.dpi}}
	ok := d.openModalFrame(modalDeps, d.depsModalTitle(), d.px(600), d.px(500), func() {
		d.modal.depsModal = st
	})
	if !ok {
		return false
	}
	return true
}

func (d *nativeWindow) invalidateDepsModal() {
	if d.modal.kind == modalDeps && d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
	d.invalidate()
}

func (d *nativeWindow) depsModalWheel(delta int32) {
	st := d.modal.depsModal
	if st == nil {
		return
	}
	step := int32(d.px(56))
	if delta > 0 {
		step = -step
	}
	next := min(st.maxScroll, max(0, st.scroll+step))
	if next != st.scroll {
		st.scroll = next
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) depsModalRefresh() {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	n := s.explorer.nodes[d.deps.NodeID]
	if n == nil {
		return
	}
	if d.deps.ForeignKeys {
		d.fetchForeignKeyRelations(s, n)
	} else {
		d.fetchDependencies(n)
	}
}

func (d *nativeWindow) depsModalClick(x, y int32) bool {
	st := d.modal.depsModal
	if st == nil {
		return false
	}
	if inside(st.refreshR, x, y) {
		d.depsModalRefresh()
		return true
	}
	if inside(st.copyR, x, y) {
		d.copyWithToast(d.depsMarkdown(), "已复制依赖清单 Markdown")
		return true
	}
	if inside(st.closeR, x, y) {
		d.closeModal()
		return true
	}
	for i, r := range st.rowRects {
		if !inside(r, x, y) || i >= len(st.rowIndexes) {
			continue
		}
		side, idx := "", st.rowIndexes[i]
		if i < len(st.rowSides) {
			side = st.rowSides[i]
		}
		var name string
		rows := d.deps.DependsOn
		if side == "in" {
			rows = d.deps.ReferencedBy
		}
		if idx >= 0 && idx < len(rows) {
			name = rows[idx].Name
		}
		fk := d.deps.ForeignKeys
		d.closeModal()
		if fk {
			d.openForeignKeyRelation(side, idx)
		} else if name != "" {
			d.openDependencyTarget(name)
		}
		return true
	}
	return false
}

func (d *nativeWindow) paintDepsModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	st := d.modal.depsModal
	if st == nil {
		st = &depsModalState{scrollBar: SlimScrollBarCore{Vertical: true, DPI: d.dpi}}
		d.modal.depsModal = st
	}
	st.scrollBar.SetDPI(d.dpi)
	p.textLeft(dc, box(px(22), px(14), r.Right-px(250), px(30)), p.panelTitle, pal.Text, d.depsModalTitle())
	// Header 右侧动作：复制 Markdown / 刷新（在最右关闭 × 左边）。
	st.copyR = box(r.Right-px(38)-px(8)-px(104), px(12), px(104), px(28))
	st.refreshR = box(st.copyR.Left-px(8)-px(54), px(12), px(54), px(28))
	for _, btn := range []struct {
		rect wapi.RECT
		text string
	}{{st.refreshR, "刷新"}, {st.copyR, "复制 Markdown"}} {
		if d.hoverIn(btn.rect) {
			aaFillRoundRect(dc, p, btn.rect, px(5), c.Hover)
		}
		p.textCenter(dc, btn.rect, p.status, pal.Text2, btn.text)
	}
	p.hLine(dc, px(22), px(52), r.Right-px(44), c.SoftBorder)

	footerTop := r.Bottom - px(50)
	body := box(px(22), px(64), r.Right-px(44), footerTop-px(12)-px(64))
	p.hLine(dc, px(22), footerTop, r.Right-px(44), c.SoftBorder)
	p.textLeft(dc, box(px(22), footerTop+px(12), px(300), px(22)), p.status, pal.Text3,
		fmt.Sprintf("被引用 %d · 依赖 %d", len(d.deps.ReferencedBy), len(d.deps.DependsOn)))
	st.closeR = box(r.Right-px(22)-px(74), footerTop+px(9), px(74), px(28))
	aaFillRoundRect(dc, p, st.closeR, px(5), c.Primary)
	p.textCenter(dc, st.closeR, p.bodyStrong, c.PrimaryText, "关闭")

	st.rowRects, st.rowSides, st.rowIndexes = nil, nil, nil
	if d.deps.Loading {
		p.textLeft(dc, body, p.body, pal.Text2, "正在读取…")
		st.maxScroll = 0
		st.scroll = 0
		st.scrollBar.SetMetrics(int64(body.Bottom-body.Top), int64(body.Bottom-body.Top), 0)
		st.scrollBar.SetTrack(wapi.RECT{})
		return
	}
	// 先测量总高度再按 scroll 偏移画。
	content := int32(0)
	if d.deps.Loading {
		content = px(24)
	}
	section := func(title string, side string, rows []dependencyRow, empty string) int32 {
		h := px(24)
		if len(rows) == 0 {
			h += px(22)
		} else {
			h += int32(len(rows)) * px(28)
		}
		return h
	}
	content = section("", "in", d.deps.ReferencedBy, "") + px(8) +
		section("", "out", d.deps.DependsOn, "")
	if d.deps.Message != "" {
		content += px(24)
	}
	content = max(content, px(24))
	viewH := body.Bottom - body.Top
	st.maxScroll = max(0, content-viewH)
	st.scroll = min(st.scroll, st.maxScroll)
	st.scrollBar.SetMetrics(int64(viewH), int64(content), int64(st.scroll))
	st.scrollBar.SetTrack(box(r.Right-px(16), body.Top, px(10), viewH))
	st.scrollBar.Draw(p, dc, c.CardSurface, d.app.theme.dark)

	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(body.Left), uintptr(body.Top), uintptr(body.Right-px(14)), uintptr(body.Bottom))
	}
	y := body.Top - st.scroll
	drawSection := func(title string, side string, rows []dependencyRow, empty string) {
		p.textLeft(dc, box(body.Left, y, body.Right-body.Left, px(22)), p.tableHead, c.Muted, title)
		y += px(24)
		if len(rows) == 0 {
			p.textLeft(dc, box(body.Left+px(4), y, body.Right-body.Left-px(4), px(22)), p.status, c.Muted, empty)
			y += px(22)
			return
		}
		for i, row := range rows {
			if y+px(28) < body.Top {
				y += px(28)
				continue
			}
			if y > body.Bottom {
				break
			}
			card := box(body.Left, y, body.Right-body.Left, px(26))
			if d.hoverIn(card) {
				aaFillRoundRect(dc, p, card, px(5), c.Hover)
			}
			p.textLeft(dc, box(card.Left+px(8), card.Top, card.Right-card.Left-px(90), px(26)), p.body, c.Text, row.Name)
			if row.Type != "" {
				p.textRight(dc, box(card.Left, card.Top, card.Right-card.Left-px(10), px(26)), p.status, c.Muted, row.Type)
			}
			st.rowRects = append(st.rowRects, card)
			st.rowSides = append(st.rowSides, side)
			st.rowIndexes = append(st.rowIndexes, i)
			y += px(28)
		}
	}
	drawSection("被谁引用（Referenced By）", "in", d.deps.ReferencedBy, "没有可见的引用对象")
	y += px(8)
	drawSection("依赖了谁（Depends On）", "out", d.deps.DependsOn, "没有可见的依赖对象")
	if d.deps.Message != "" {
		p.textLeft(dc, box(body.Left, y, body.Right-body.Left, px(22)), p.status, c.Muted, d.deps.Message)
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
}
