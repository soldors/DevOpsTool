package main

// 宽表记录竖排详情弹窗（modalRowDetail）：结果表右键「查看本行详情」进入。
// host.View 所属窗口中的单行原生 EDIT 实时筛选列，170px 标签列 + 完整值，
// 支持单列、TSV、JSON 复制。

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type rowDetailModalState struct {
	d           *nativeWindow
	snapshot    *resultSnapshot
	sourceIndex int
	filter      host.Edit
	filterShell gfx.Rect
	scroll      int32
	remainder   int
	query       string
	revision    uint64
	fields      []rowDetailField
	maxScroll   int32
	dpi         int32
	step        int32
	copyTSVR    gfx.Rect
	copyJSONR   gfx.Rect
	closeR      gfx.Rect
	fieldRects  []gfx.Rect
	fieldKeys   []string
	scrollBar   widget.ScrollBar
}

type rowDetailField struct {
	index       int
	top, bottom int32
}

type rowDetailModalLayout struct {
	filterShell gfx.Rect
	countR      gfx.Rect
	body        gfx.Rect
	footerTop   int32
	copyTSVR    gfx.Rect
	copyJSONR   gfx.Rect
	closeR      gfx.Rect
}

const (
	rowDetailCopyTSV host.CommandID = iota + 1
	rowDetailCopyJSON
	rowDetailClose
)

const (
	rowDetailFieldBase     host.CommandID = 100
	rowDetailScrollCommand host.CommandID = dialogScrollCommand
	rowDetailFilterKey     uint64         = 1000
)

func (st *rowDetailModalState) layout(f *host.Frame) rowDetailModalLayout {
	b, px := f.Bounds, f.Px
	w := b.Right - b.Left
	l := rowDetailModalLayout{}
	l.filterShell = dialogBox(b.Left+px(24), b.Top+px(22), w-px(48)-px(108), px(32))
	l.countR = dialogBox(l.filterShell.Right+px(8), l.filterShell.Top, px(100), px(32))
	l.footerTop = b.Bottom - px(60)
	bodyTop := b.Top + px(66)
	l.body = dialogBox(b.Left+px(24), bodyTop, w-px(48), max(0, l.footerTop-px(8)-bodyTop))
	l.copyTSVR = dialogBox(b.Left+px(24), l.footerTop+px(15), px(180), px(30))
	l.copyJSONR = dialogBox(l.copyTSVR.Right+px(8), l.footerTop+px(15), px(132), px(30))
	l.closeR = dialogBox(b.Right-px(24)-px(72), l.footerTop+px(15), px(72), px(30))
	return l
}

func (st *rowDetailModalState) visibleColumns() []int {
	if st == nil || st.snapshot == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(st.filter.Value))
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

func (d *nativeWindow) rowDetailVisibleColumnIndexes() []int {
	if d == nil || d.modal.rowDetail == nil {
		return nil
	}
	return d.modal.rowDetail.visibleColumns()
}

func (d *nativeWindow) openRowDetailModal(snapshot *resultSnapshot, sourceIndex int) bool {
	if snapshot == nil || sourceIndex < 0 || sourceIndex >= snapshot.rowCount() {
		return false
	}
	st := &rowDetailModalState{d: d, snapshot: snapshot, sourceIndex: sourceIndex}
	st.filter.Placeholder = "筛选列名或字段值…"
	st.filter.RequestFocus()
	title := fmt.Sprintf("记录详情 · 第 %d 行", sourceIndex+1)
	if !d.openWinUIModal(modalRowDetail, title, 640, 540, st, nil) {
		return false
	}
	d.modal.rowDetail = st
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

func (st *rowDetailModalState) Wheel(_ gfx.Point, delta int) {
	if st == nil {
		return
	}
	st.remainder += delta
	ticks := st.remainder / 120
	st.remainder %= 120
	st.scroll = int32(min(int64(st.maxScroll), max(0, int64(st.scroll)-int64(ticks)*int64(st.step))))
}

func (st *rowDetailModalState) Drag(_ host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if cmd != rowDetailScrollCommand {
		return false
	}
	if y := st.scrollBar.Drag(int32(p.Y), start); y >= 0 {
		st.scroll = min(st.maxScroll, max(0, int32(y)))
	}
	return true
}

func (st *rowDetailModalState) tsv() string {
	if st == nil || st.snapshot == nil {
		return ""
	}
	return rowOriginal(st.snapshot, st.sourceIndex, st.snapshot.columns)
}

func (st *rowDetailModalState) jsonText() string {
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

func (st *rowDetailModalState) copyCell(key string) {
	if st == nil || st.snapshot == nil {
		return
	}
	v, isNull := cellOriginal(st.snapshot, st.sourceIndex, key)
	if isNull {
		v = nullMarker
	}
	st.d.copyWithToast(v, "已复制字段原值")
}

func (d *nativeWindow) rowDetailTSV() string {
	if d == nil || d.modal.rowDetail == nil {
		return ""
	}
	return d.modal.rowDetail.tsv()
}

func (d *nativeWindow) rowDetailJSON() string {
	if d == nil || d.modal.rowDetail == nil {
		return "{}"
	}
	return d.modal.rowDetail.jsonText()
}

func (d *nativeWindow) rowDetailCopyCell(key string) {
	if d == nil || d.modal.rowDetail == nil {
		return
	}
	d.modal.rowDetail.copyCell(key)
}

// Bound preview work even for very large LOBs. Copy and search use the original.
func rowDetailPreview(value string) string {
	n := 0
	for i := range value {
		if n == 1200 {
			return value[:i] + "…"
		}
		n++
	}
	return value
}

// The row and result are fixed when the dialog opens. Cache geometry only,
// never copies of field values. Keep the height and rendering limits identical.
func (st *rowDetailModalState) layoutFields(f *host.Frame) int32 {
	if st.query != st.filter.Value {
		st.scroll, st.remainder = 0, 0
	} else if st.fields != nil && st.dpi == f.DPI && st.revision == st.snapshot.revision {
		if n := len(st.fields); n > 0 {
			return st.fields[n-1].bottom
		}
		return 0
	}
	st.query, st.dpi, st.revision = st.filter.Value, f.DPI, st.snapshot.revision
	visible := st.visibleColumns()
	st.fields = make([]rowDetailField, 0, len(visible))
	var y int32
	for _, idx := range visible {
		value, _ := cellOriginal(st.snapshot, st.sourceIndex, st.snapshot.columns[idx].key)
		n := min(9, 1+strings.Count(rowDetailPreview(value), "\n"))
		h := max(f.Px(46), f.Px(18)+int32(n)*f.Px(18)+f.Px(8))
		st.fields = append(st.fields, rowDetailField{idx, y, y + h})
		y += h
	}
	return y
}

func (st *rowDetailModalState) Draw(f *host.Frame) {
	if st == nil || st.snapshot == nil || st.d == nil {
		return
	}
	b, px, c := f.Bounds, f.Px, f.Theme
	st.step = px(58)
	l := st.layout(f)
	st.filterShell = l.filterShell
	st.copyTSVR, st.copyJSONR, st.closeR = l.copyTSVR, l.copyJSONR, l.closeR
	if _, err := widget.TextField(f, f.ID(rowDetailFilterKey), &st.filter, l.filterShell); err != nil {
		f.Text(l.filterShell, gfx.FontBody, c.Danger, "筛选框不可用", gfx.AlignLeft)
	}
	layoutY := st.layoutFields(f)
	f.Text(l.countR, gfx.FontSub, c.Muted, fmt.Sprintf("%d / %d", len(st.fields), len(st.snapshot.columns)), gfx.AlignRight)
	f.Fill(gfx.Rect{Left: b.Left + px(24), Top: b.Top + px(14), Right: b.Right - px(24), Bottom: b.Top + px(14) + 1}, c.SoftBorder)

	view := l.body
	st.maxScroll = max(0, layoutY-(view.Bottom-view.Top))
	st.scroll = min(st.scroll, st.maxScroll)
	track := dialogBox(b.Right-px(16), view.Top, px(10), view.Bottom-view.Top)
	st.scrollBar.Draw(f, f.ID(uint64(rowDetailScrollCommand)), rowDetailScrollCommand, track, int(layoutY), int(view.Bottom-view.Top), int(st.scroll))

	st.fieldRects, st.fieldKeys = st.fieldRects[:0], st.fieldKeys[:0]
	f.WithClip(view, func() {
		f.PushID(uint64(rowDetailFieldBase))
		defer f.PopID()
		first := sort.Search(len(st.fields), func(i int) bool { return st.fields[i].bottom > st.scroll })
		for _, fv := range st.fields[first:] {
			idx := fv.index
			col := st.snapshot.columns[idx]
			y := view.Top + fv.top - st.scroll
			if y >= view.Bottom {
				break
			}
			r := dialogBox(view.Left, y, view.Right-view.Left-px(14), fv.bottom-fv.top)
			// Keep both the ID and command tied to the source column across
			// scrolls, so a release over a different field cannot copy it.
			cmd := rowDetailFieldBase + host.CommandID(idx)
			hit := f.Hit(f.ID(uint64(idx+1)), cmd, r)
			if hit.Hovered || hit.Focused {
				f.Fill(r, c.Hover)
			}
			if hit.Pressed {
				f.Fill(r, c.Pressed)
			}
			labelR := dialogBox(r.Left+px(4), r.Top+px(4), px(162), px(20))
			v, isNull := cellOriginal(st.snapshot, st.sourceIndex, col.key)
			if isNull || v == "" {
				if isNull {
					badge := dialogBox(r.Left+px(170), r.Top+px(7), px(38), px(18))
					f.Fill(badge, c.NeutralBadge)
					f.Text(badge, gfx.FontSub, c.Muted, nullMarker, gfx.AlignCenter)
				} else {
					f.Text(dialogBox(r.Left+px(170), r.Top+px(4), r.Right-r.Left-px(176), px(20)), gfx.FontBody, c.Muted, "（空字符串）", gfx.AlignLeft)
				}
			} else {
				lines := strings.SplitN(strings.ReplaceAll(rowDetailPreview(v), "\r\n", "\n"), "\n", 9)
				if len(lines) > 8 {
					lines = append(lines[:8], "…")
				}
				for i, line := range lines {
					f.Text(dialogBox(r.Left+px(170), r.Top+px(4)+int32(i)*px(18), r.Right-r.Left-px(176), px(18)), gfx.FontBody, c.Text, line, gfx.AlignLeft)
				}
			}
			f.Text(labelR, gfx.FontBody, c.Text, fmt.Sprintf("%d. %s", idx+1, col.label), gfx.AlignLeft)
			f.Text(dialogBox(labelR.Left, labelR.Top+px(20), labelR.Right-labelR.Left, px(16)), gfx.FontSub, c.Muted, columnTypeLabel(col.typ), gfx.AlignLeft)
			st.fieldRects = append(st.fieldRects, r)
			st.fieldKeys = append(st.fieldKeys, col.key)
		}
	})

	f.Fill(gfx.Rect{Left: b.Left + px(24), Top: l.footerTop, Right: b.Right - px(24), Bottom: l.footerTop + 1}, c.SoftBorder)
	dialogButton(f, rowDetailCopyTSV, l.copyTSVR, "复制本行原值（TSV）", 0)
	dialogButton(f, rowDetailCopyJSON, l.copyJSONR, "复制为 JSON", 0)
	dialogButton(f, rowDetailClose, l.closeR, "关闭", widget.Primary)
}

func (st *rowDetailModalState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d == nil || d.modal.rowDetail != st {
		return
	}
	switch {
	case cmd == rowDetailCopyTSV:
		d.copyWithToast(st.tsv(), "已复制本行原值（TSV）")
	case cmd == rowDetailCopyJSON:
		d.copyWithToast(st.jsonText(), "已复制本行为 JSON")
	case cmd == rowDetailClose:
		w.Close()
	case cmd >= rowDetailFieldBase:
		if i := int(cmd - rowDetailFieldBase); i >= 0 && i < len(st.snapshot.columns) && st.query == st.filter.Value {
			st.copyCell(st.snapshot.columns[i].key)
		}
	}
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
