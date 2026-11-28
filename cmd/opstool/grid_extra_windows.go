package main

// grid_extra_windows.go · 列宽自适应、单元格完整内容气泡、结果表格右键菜单。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// autoFitColumn 按当前列头与可见行的内容自动适配列宽。
func (d *nativeWindow) autoFitColumn(key string) {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return
	}
	res := s.result
	var col column
	found := false
	for _, c := range res.columns {
		if c.key == key {
			col, found = c, true
			break
		}
	}
	if !found {
		return
	}
	dc, _, _ := getDCW.Call(d.hwnd)
	if dc == 0 {
		return
	}
	defer releaseDCW.Call(d.hwnd, dc)
	w := textWidth(dc, d.painter.tableHead, col.label) + d.px(44)
	font := d.painter.resultValueFont(col)
	order := visibleRowOrder(res, s.view)
	for _, row := range order[:min(len(order), 200)] {
		val, _, _ := strings.Cut(d.resultCellText(res, row, key), "\n")
		w = max(w, textWidth(dc, font, truncateStr(val, 80))+d.px(28))
	}
	w = max(d.px(60), min(d.px(600), w))
	if s.view.colWidths == nil {
		s.view.colWidths = map[string]int32{}
	}
	s.view.colWidths[key] = w
	d.invalidate()
}

// wrapCellText 按像素宽度把文本拆成多行。
func (d *nativeWindow) wrapCellText(dc uintptr, text string, maxW int32) []string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		line := ""
		for _, r := range para {
			next := line + string(r)
			if textWidth(dc, d.painter.tableMono, next) > maxW && line != "" {
				out = append(out, line)
				line = string(r)
				continue
			}
			line = next
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

// openCellValue 打开只读完整内容气泡（同时把全文放入剪贴板）。
func (d *nativeWindow) openCellValue(text string) {
	if strings.TrimSpace(text) == "" {
		d.setToast("单元格为空")
		return
	}
	dc, _, _ := getDCW.Call(d.hwnd)
	if dc == 0 {
		return
	}
	lines := d.wrapCellText(dc, text, d.px(420)-d.px(32))
	releaseDCW.Call(d.hwnd, dc)
	if len(lines) > 24 {
		lines = append(lines[:24], "…")
	}
	d.cellViewText = text
	d.cellViewLines = lines
	pt := wapi.POINT{X: d.windowHover.x, Y: d.windowHover.y}
	wapi.ClientToScreen(d.hwnd, &pt)
	d.openToolPopupAt("cell-view", wapi.RECT{Left: pt.X, Top: pt.Y, Right: pt.X + d.px(220), Bottom: pt.Y + d.px(26)})
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制完整内容")
	}
}

// openGridMenu 在结果表格右键位置打开复制/查看菜单。
func (d *nativeWindow) openGridMenu(x, y int32) {
	pt := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &pt)
	d.openToolPopupAt("gridmenu", wapi.RECT{Left: pt.X, Top: pt.Y, Right: pt.X + d.px(180), Bottom: pt.Y + d.px(26)})
}

// selectedCellText 返回当前选区左上单元格完整文本。
func (d *nativeWindow) selectedCellText() string {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return ""
	}
	order := visibleRowOrder(s.result, s.view)
	r0, _, c0, _, ok := d.selectedBounds(s)
	if !ok || len(order) == 0 {
		return ""
	}
	return d.resultCellText(s.result, order[r0], s.result.columns[c0].key)
}
