package main

// result_selection_windows.go · 结果表格选区与智能复制。

import (
	"fmt"
	"strings"
)

const (
	selNone  uint8 = 0
	selCell  uint8 = 1
	selRow   uint8 = 2
	selRange uint8 = 3
)

// clearResultSelection 丢弃当前结果选区；不触碰结果快照本身。
func (d *nativeWindow) clearResultSelection(s *session) {
	if s == nil {
		return
	}
	s.view.selected = -1
	s.view.selMode = selNone
	s.view.selRow, s.view.selCol = -1, -1
	s.view.selAnchorRow, s.view.selAnchorCol = -1, -1
	s.view.selSnapshot = nil
}

// selectResultSet 切换当前结果集，并重置依赖列集合/行序的临时视图状态。
func (d *nativeWindow) selectResultSet(s *session, idx int) bool {
	if s == nil || s.result == nil || len(s.result.sets) <= 1 || idx < 0 || idx >= len(s.result.sets) {
		return false
	}
	if s.result.activeSet == idx {
		return true
	}
	s.result.activeSet = idx
	d.clearResultSelection(s)
	s.view.sortKey, s.view.sortAsc = "", false
	s.view.page = 1
	s.view.gridScrollX, s.view.gridScrollY = 0, 0
	s.view.gridScrollLimit, s.view.gridScrollYLimit = 0, 0
	if s.view.gridVBar != nil {
		s.view.gridVBar.Pos = 0
	}
	if s.view.gridHBar != nil {
		s.view.gridHBar.Pos = 0
	}
	d.invalidate()
	return true
}

// reconcileResultSelection 保证选区始终绑定当前结果快照。结果被替换或清空后，
// 旧下标不再指向同一行，必须在绘制与命中校验前失效，避免改选/复制到新结果。
func (d *nativeWindow) reconcileResultSelection(s *session) {
	if s == nil {
		return
	}
	if s.result == nil || s.result.status != statusDone {
		if s.view.selSnapshot != nil || s.view.selected >= 0 || s.view.selMode != selNone {
			d.clearResultSelection(s)
		}
		return
	}
	if s.view.selSnapshot != nil && s.view.selSnapshot != s.result.active() {
		d.clearResultSelection(s)
	}
}

// resultRowIdentity 构造结果行命中的快照/会话身份。
func resultRowIdentity(res *resultSnapshot, sessionID, sourceIndex int) resultRowHit {
	return resultRowHit{snapshot: res, sessionID: sessionID, sourceIndex: sourceIndex}
}

// resultRowActionCurrent 校验结果行命中仍属于当前结果快照与可见顺序。
func (d *nativeWindow) resultRowActionCurrent(s *session, a action) bool {
	if s == nil || s.result == nil || a.resultRow.snapshot == nil {
		return false
	}
	if a.resultRow.snapshot != s.result.active() || a.resultRow.sessionID != s.id || a.n < 0 {
		return false
	}
	order := visibleRowOrder(s.result.active(), s.view)
	return a.n < len(order) && order[a.n] == a.resultRow.sourceIndex
}

// currentResultRowHit 在存在有效结果视图时返回当前会话，并校验命中归属。
func (d *nativeWindow) currentResultRowHit(a action) (*session, bool) {
	if d.app.module != moduleSQL || d.connPicker.open || d.queryClosePrompt || d.popup != 0 {
		return nil, false
	}
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.result.status != statusDone || s.view.resultTab != 0 || !s.resultPaneExpanded() {
		return nil, false
	}
	return s, d.resultRowActionCurrent(s, a)
}

func (d *nativeWindow) resultCellText(res *resultSnapshot, row int, colKey string) string {
	if res == nil || row < 0 || row >= res.rowCount() {
		return ""
	}
	return res.displayText(row, colKey)
}

// selectedBounds 返回当前选区（行区间与列区间，均为闭区间）。
func (d *nativeWindow) selectedBounds(s *session) (r0, r1, c0, c1 int, ok bool) {
	if s == nil || s.result == nil {
		return 0, 0, 0, 0, false
	}
	return selectionBounds(s, len(visibleRowOrder(s.result.active(), s.view)))
}

func selectionBounds(s *session, rows int) (r0, r1, c0, c1 int, ok bool) {
	if rows == 0 {
		return 0, 0, 0, 0, false
	}
	v := &s.view
	switch v.selMode {
	case selCell, selRange, selRow:
	default:
		return 0, 0, 0, 0, false
	}
	r0, r1 = v.selRow, v.selRow
	if v.selMode == selRange {
		r0, r1 = min(v.selRow, v.selAnchorRow), max(v.selRow, v.selAnchorRow)
	}
	c0, c1 = v.selCol, v.selCol
	if v.selMode == selRange {
		c0, c1 = min(v.selCol, v.selAnchorCol), max(v.selCol, v.selAnchorCol)
	}
	res := s.result.active()
	if v.selMode == selRow {
		c0, c1 = 0, len(res.columns)-1
	}
	r0 = max(0, min(r0, rows-1))
	r1 = max(0, min(r1, rows-1))
	c0 = max(0, min(c0, len(res.columns)-1))
	c1 = max(0, min(c1, len(res.columns)-1))
	return r0, r1, c0, c1, true
}

// copySelection 按当前选区执行「所选即所拷」，返回提示文案。
func (d *nativeWindow) copySelection(s *session) {
	if s == nil || s.result == nil || s.status != statusDone {
		d.setToast("暂无可复制的结果")
		return
	}
	res := s.result.active()
	order := visibleRowOrder(res, s.view)
	r0, r1, c0, c1, ok := d.selectedBounds(s)
	headerCopy := false
	if !ok {
		// 未选中：复制当前结果（带表头 TSV）。
		if len(order) == 0 {
			d.setToast("暂无可复制的结果")
			return
		}
		r0, r1, c0, c1 = 0, len(order)-1, 0, len(res.columns)-1
		headerCopy = true
	}
	if s.view.selMode == selCell || (r0 == r1 && c0 == c1) {
		row := order[r0]
		col := res.columns[c0]
		text := d.resultCellText(res, row, col.key)
		if res.isNull(row, col.key) {
			text = ""
		}
		if clipboardWriter(d.hwnd, text) {
			d.setToast("已复制单元格值")
		} else {
			d.setToast("复制失败：剪贴板被占用")
		}
		return
	}
	var b strings.Builder
	if headerCopy {
		headers := make([]string, 0, c1-c0+1)
		for c := c0; c <= c1; c++ {
			headers = append(headers, res.columns[c].label)
		}
		b.WriteString(strings.Join(headers, "\t"))
		b.WriteString("\r\n")
	}
	for i := r0; i <= r1; i++ {
		row := order[i]
		fields := make([]string, 0, c1-c0+1)
		for c := c0; c <= c1; c++ {
			col := res.columns[c]
			val := d.resultCellText(res, row, col.key)
			if res.isNull(row, col.key) {
				val = ""
			}
			fields = append(fields, strings.ReplaceAll(strings.ReplaceAll(val, "\t", " "), "\r\n", " "))
		}
		b.WriteString(strings.Join(fields, "\t"))
		b.WriteString("\r\n")
	}
	if clipboardWriter(d.hwnd, b.String()) {
		switch {
		case headerCopy:
			d.setToast(fmt.Sprintf("已复制 %d 行 × %d 列（含表头）", r1-r0+1, c1-c0+1))
		case s.view.selMode == selRange && (r1 > r0 || c1 > c0):
			d.setToast(fmt.Sprintf("已复制 %d 行 × %d 列", r1-r0+1, c1-c0+1))
		default:
			d.setToast(fmt.Sprintf("已复制 %d 行", r1-r0+1))
		}
	} else {
		d.setToast("复制失败：剪贴板被占用")
	}
}

// copyRowWithHeader 复制当前行（含表头）。
func (d *nativeWindow) copyRowWithHeader(s *session) {
	if s == nil || s.result == nil {
		return
	}
	res := s.result.active()
	order := visibleRowOrder(res, s.view)
	r0, r1, _, _, ok := d.selectedBounds(s)
	if !ok || len(order) == 0 {
		r0, r1 = 0, 0
	}
	var b strings.Builder
	headers := make([]string, len(res.columns))
	for i, col := range res.columns {
		headers[i] = col.label
	}
	b.WriteString(strings.Join(headers, "\t") + "\r\n")
	for i := r0; i <= r1 && i < len(order); i++ {
		row := order[i]
		fields := make([]string, len(res.columns))
		for j, col := range res.columns {
			fields[j] = d.resultCellText(res, row, col.key)
		}
		b.WriteString(strings.Join(fields, "\t") + "\r\n")
	}
	if clipboardWriter(d.hwnd, b.String()) {
		d.setToast("已复制（含表头）")
	}
}

// copyAsSQLIn 把选中列的值拼成 SQL IN 列表。
func (d *nativeWindow) copyAsSQLIn(s *session) {
	if s == nil || s.result == nil {
		return
	}
	res := s.result.active()
	order := visibleRowOrder(res, s.view)
	r0, r1, _, c1, ok := d.selectedBounds(s)
	if !ok || len(order) == 0 {
		d.setToast("请先选择一列单元格")
		return
	}
	col := res.columns[c1]
	seen := map[string]bool{}
	var vals []string
	for i := r0; i <= r1; i++ {
		row := order[i]
		v := strings.TrimSpace(d.resultCellText(res, row, col.key))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		if isNumericLiteral(v) {
			vals = append(vals, v)
		} else {
			vals = append(vals, "'"+strings.ReplaceAll(v, "'", "''")+"'")
		}
	}
	text := "(" + strings.Join(vals, ", ") + ")"
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制 SQL IN 列表")
	}
}
