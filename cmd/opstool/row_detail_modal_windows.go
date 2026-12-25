package main

// 宽表记录竖排详情弹窗（modalRowDetail）：结果表右键「查看本行详情」进入。
// 单行原生 EDIT 实时筛选列，170px 标签列 + 完整值，支持单列、TSV、JSON 复制。

import (
	"encoding/json"
	"fmt"
	"strings"
	"syscall"

	"github.com/twgh/xcgui/wapi"
)

type rowDetailModalState struct {
	snapshot    *resultSnapshot
	sourceIndex int
	filterEdit  uintptr
	filterShell wapi.RECT
	filterInner wapi.RECT
	scroll      int32
	maxScroll   int32
	copyTSVR    wapi.RECT
	copyJSONR   wapi.RECT
	closeR      wapi.RECT
	fieldRects  []wapi.RECT
	fieldKeys   []string
	scrollBar   SlimScrollBarCore
}

type rowDetailModalLayout struct {
	width, height int32
	filterShell   wapi.RECT
	filterInner   wapi.RECT
	countR        wapi.RECT
	body          wapi.RECT
	footerTop     int32
	copyTSVR      wapi.RECT
	copyJSONR     wapi.RECT
	closeR        wapi.RECT
}

func (d *nativeWindow) rowDetailModalLayout() rowDetailModalLayout {
	w, h := d.modal.width, d.modal.height
	if w == 0 || h == 0 {
		w, h = d.px(640), d.px(540)
	}
	px := d.px
	l := rowDetailModalLayout{width: w, height: h}
	l.filterShell = box(px(24), px(60), w-px(48)-px(108), px(32))
	l.filterInner = d.flatSingleLineRect(l.filterShell, flatEditUI, 0)
	l.countR = box(l.filterShell.Right+px(8), px(60), px(100), px(32))
	l.footerTop = h - px(60)
	l.body = box(px(24), px(104), w-px(48), l.footerTop-px(8)-px(104))
	l.copyTSVR = box(px(24), l.footerTop+px(15), px(180), px(30))
	l.copyJSONR = box(l.copyTSVR.Right+px(8), l.footerTop+px(15), px(132), px(30))
	l.closeR = box(w-px(24)-px(72), l.footerTop+px(15), px(72), px(30))
	return l
}

func (d *nativeWindow) rowDetailBuildEdit() {
	st := d.modal.rowDetail
	if st == nil || d.modal.hwnd == 0 || st.filterEdit != 0 {
		return
	}
	l := d.rowDetailModalLayout()
	st.filterShell, st.filterInner = l.filterShell, l.filterInner
	edit := d.createFlatEdit(d.modal.hwnd, editAutoHScroll, flatEditUI)
	if edit == 0 {
		return
	}
	st.filterEdit = edit
	setEditCue(edit, "筛选列名或字段值…")
	editSubclass.Call(edit, syscall.NewCallback(modalEditProc), 1, d.modal.hwnd)
	st.filterInner = d.layoutFlatSingleLineEdit(edit, st.filterShell, flatEditUI, 0)
}

func (d *nativeWindow) rowDetailDestroyEdit() {
	if d.modal.rowDetail != nil && d.modal.rowDetail.filterEdit != 0 {
		procDestroyWindow.Call(d.modal.rowDetail.filterEdit)
		d.modal.rowDetail.filterEdit = 0
	}
}

func (d *nativeWindow) rowDetailFilterText() string {
	if d.modal.rowDetail == nil || d.modal.rowDetail.filterEdit == 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(nativeEditText(d.modal.rowDetail.filterEdit)))
}

func (d *nativeWindow) rowDetailVisibleColumnIndexes() []int {
	st := d.modal.rowDetail
	if st == nil || st.snapshot == nil {
		return nil
	}
	q := d.rowDetailFilterText()
	out := make([]int, 0, len(st.snapshot.columns))
	for i, col := range st.snapshot.columns {
		if q == "" {
			out = append(out, i)
			continue
		}
		value, _ := cellOriginal(st.snapshot, st.sourceIndex, col.key)
		if strings.Contains(strings.ToLower(col.label), q) || strings.Contains(strings.ToLower(value), q) {
			out = append(out, i)
		}
	}
	return out
}

func (d *nativeWindow) openRowDetailModal(snapshot *resultSnapshot, sourceIndex int) bool {
	if snapshot == nil || sourceIndex < 0 || sourceIndex >= snapshot.rowCount() {
		return false
	}
	st := &rowDetailModalState{snapshot: snapshot, sourceIndex: sourceIndex,
		scrollBar: SlimScrollBarCore{Vertical: true, DPI: d.dpi}}
	title := fmt.Sprintf("记录详情 · 第 %d 行", sourceIndex+1)
	if !d.openModalFrame(modalRowDetail, title, d.px(640), d.px(540), func() {
		d.modal.rowDetail = st
		d.rowDetailBuildEdit()
	}) {
		return false
	}
	if st.filterEdit != 0 {
		wapi.SetFocus(st.filterEdit)
	}
	return true
}

func (d *nativeWindow) openRowDetailFromAction(a action) bool {
	if _, ok := d.currentResultRowHit(a); ok {
		return d.openRowDetailModal(a.resultRow.snapshot, a.resultRow.sourceIndex)
	}
	// 非单元格落点（行尾空白、行号、键盘菜单键）回退到当前选中行。
	return d.openSelectedRowDetail()
}

func (d *nativeWindow) openSelectedRowDetail() bool {
	if d.app.module != moduleSQL || d.connPicker.open || d.queryClosePrompt || d.popup != 0 {
		return false
	}
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.result.status != statusDone || s.view.resultTab != 0 || !s.resultPaneExpanded() {
		return false
	}
	order := visibleRowOrder(s.result.active(), s.view)
	if len(order) == 0 {
		return false
	}
	r0, _, _, _, ok := d.selectedBounds(s)
	if !ok {
		if s.view.selected < 0 || s.view.selected >= len(order) {
			return false
		}
		r0 = s.view.selected
	}
	if r0 < 0 || r0 >= len(order) {
		return false
	}
	return d.openRowDetailModal(s.result.active(), order[r0])
}

func (d *nativeWindow) rowDetailWheel(delta int32) {
	st := d.modal.rowDetail
	if st == nil {
		return
	}
	step := int32(d.px(58))
	if delta > 0 {
		step = -step
	}
	next := min(st.maxScroll, max(0, st.scroll+step))
	if next != st.scroll {
		st.scroll = next
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) rowDetailTSV() string {
	st := d.modal.rowDetail
	if st == nil || st.snapshot == nil {
		return ""
	}
	return rowOriginal(st.snapshot, st.sourceIndex, st.snapshot.columns)
}

func (d *nativeWindow) rowDetailJSON() string {
	st := d.modal.rowDetail
	if st == nil || st.snapshot == nil {
		return "{}"
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, col := range st.snapshot.columns {
		if i > 0 {
			b.WriteByte(',')
		}
		name, _ := json.Marshal(col.label)
		b.Write(name)
		b.WriteByte(':')
		if v, isNull := cellOriginal(st.snapshot, st.sourceIndex, col.key); isNull {
			b.WriteString("null")
		} else {
			x, _ := json.Marshal(v)
			b.Write(x)
		}
	}
	b.WriteByte('}')
	return b.String()
}

func (d *nativeWindow) rowDetailCopyCell(key string) {
	st := d.modal.rowDetail
	if st == nil || st.snapshot == nil {
		return
	}
	v, isNull := cellOriginal(st.snapshot, st.sourceIndex, key)
	if isNull {
		v = nullMarker
	}
	d.copyWithToast(v, "已复制字段原值")
}

func (d *nativeWindow) rowDetailModalClick(x, y int32) bool {
	st := d.modal.rowDetail
	if st == nil {
		return false
	}
	l := d.rowDetailModalLayout()
	if inside(l.copyTSVR, x, y) {
		d.copyWithToast(d.rowDetailTSV(), "已复制本行原值（TSV）")
		return true
	}
	if inside(l.copyJSONR, x, y) {
		d.copyWithToast(d.rowDetailJSON(), "已复制本行为 JSON")
		return true
	}
	if inside(l.closeR, x, y) {
		d.closeModal()
		return true
	}
	for i, r := range st.fieldRects {
		if inside(r, x, y) && i < len(st.fieldKeys) {
			d.rowDetailCopyCell(st.fieldKeys[i])
			return true
		}
	}
	return false
}

func (d *nativeWindow) paintRowDetailModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	st := d.modal.rowDetail
	if st == nil {
		return
	}
	st.scrollBar.SetDPI(d.dpi)
	l := d.rowDetailModalLayout()
	p.textLeft(dc, box(px(24), px(14), r.Right-px(60), px(30)), p.panelTitle, pal.Text,
		fmt.Sprintf("记录详情 · 第 %d 行", st.sourceIndex+1))
	d.paintModalFieldShell(dc, l.filterShell, false, px)
	visible := d.rowDetailVisibleColumnIndexes()
	p.textRight(dc, l.countR, p.status, pal.Text3, fmt.Sprintf("%d / %d", len(visible), len(st.snapshot.columns)))
	p.hLine(dc, px(24), px(52), r.Right-px(48), c.SoftBorder)

	view := l.body
	layoutY := int32(0)
	type fieldView struct {
		index int
		h     int32
	}
	views := make([]fieldView, 0, len(visible))
	const maxDetailRunes = 1200
	for _, idx := range visible {
		col := st.snapshot.columns[idx]
		v, isNull := cellOriginal(st.snapshot, st.sourceIndex, col.key)
		lines := []string{"（空字符串）"}
		if isNull {
			lines = []string{nullMarker}
		} else if v != "" {
			v = truncateStr(v, maxDetailRunes)
			lines = strings.Split(strings.ReplaceAll(v, "\r\n", "\n"), "\n")
			if len(lines) > 8 {
				lines = append(lines[:8], "…")
			}
		}
		h := px(18) + int32(len(lines))*px(18) + px(8)
		if h < px(46) {
			h = px(46)
		}
		views = append(views, fieldView{idx, h})
		layoutY += h
	}
	st.maxScroll = max(0, layoutY-(view.Bottom-view.Top))
	st.scroll = min(st.scroll, st.maxScroll)
	st.scrollBar.SetMetrics(int64(view.Bottom-view.Top), int64(layoutY), int64(st.scroll))
	st.scrollBar.SetTrack(box(r.Right-px(16), view.Top, px(10), view.Bottom-view.Top))
	st.scrollBar.Draw(p, dc, c.CardSurface, d.app.theme.dark)
	st.fieldRects, st.fieldKeys = nil, nil

	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(view.Left), uintptr(view.Top), uintptr(view.Right-px(14)), uintptr(view.Bottom))
	}
	y := view.Top - st.scroll
	for _, fv := range views {
		idx := fv.index
		col := st.snapshot.columns[idx]
		r := box(view.Left, y, view.Right-view.Left-px(14), fv.h)
		if r.Bottom > view.Top && r.Top < view.Bottom {
			if d.hoverIn(r) {
				aaFillRoundRect(dc, p, r, px(5), c.Hover)
			}
			labelR := box(r.Left+px(4), r.Top+px(4), px(166), fv.h-px(4))
			v, isNull := cellOriginal(st.snapshot, st.sourceIndex, col.key)
			if isNull || v == "" {
				if isNull {
					aaFillRoundRect(dc, p, box(r.Left+px(170), r.Top+px(7), px(38), px(18)), px(4), pal.Surface2)
					p.textCenter(dc, box(r.Left+px(170), r.Top+px(7), px(38), px(18)), p.status, pal.Text3, nullMarker)
				} else {
					p.textLeft(dc, box(r.Left+px(170), r.Top+px(4), r.Right-r.Left-px(176), px(20)), p.body, pal.Text3, "（空字符串）")
				}
			} else {
				lines := strings.Split(strings.ReplaceAll(truncateStr(v, maxDetailRunes), "\r\n", "\n"), "\n")
				if len(lines) > 8 {
					lines = append(lines[:8], "…")
				}
				for i, line := range lines {
					p.textLeft(dc, box(r.Left+px(170), r.Top+px(4)+int32(i)*px(18), r.Right-r.Left-px(176), px(18)), p.body, pal.Text, line)
				}
			}
			p.textLeft(dc, labelR, p.body, pal.Text, fmt.Sprintf("%d. %s", idx+1, col.label))
			p.textLeft(dc, box(labelR.Left, labelR.Top+px(20), labelR.Right-labelR.Left, px(16)), p.status, pal.Text3, columnTypeLabel(col.typ))
			st.fieldRects = append(st.fieldRects, r)
			st.fieldKeys = append(st.fieldKeys, col.key)
		}
		y += fv.h
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	p.hLine(dc, px(24), l.footerTop, r.Right-px(48), c.SoftBorder)
	aaFillRoundRect(dc, p, l.copyTSVR, px(5), pal.Surface2)
	aaStrokeRoundRect(dc, p, l.copyTSVR, px(5), pal.Border, 1)
	p.textCenter(dc, l.copyTSVR, p.status, pal.Text2, "复制本行原值（TSV）")
	aaFillRoundRect(dc, p, l.copyJSONR, px(5), pal.Surface2)
	aaStrokeRoundRect(dc, p, l.copyJSONR, px(5), pal.Border, 1)
	p.textCenter(dc, l.copyJSONR, p.status, pal.Text2, "复制为 JSON")
	aaFillRoundRect(dc, p, l.closeR, px(5), c.Primary)
	p.textCenter(dc, l.closeR, p.bodyStrong, c.PrimaryText, "关闭")
}

func columnTypeLabel(t columnType) string {
	switch t {
	case colNumber:
		return "数字"
	case colBadge:
		return "徽标"
	}
	return "文本"
}
