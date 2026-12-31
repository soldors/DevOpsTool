package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// Freeze the row identity when the menu opens. A selection is a display
// coordinate and cannot be resolved again after filtering or replacing data.
type viewerCell struct {
	row      resultRowHit
	revision uint64
	display  int
	column   int
	key      string
}

func (d *nativeWindow) viewerCellAt(s *session, a action) (viewerCell, bool) {
	if s == nil || s.result == nil || s.view.resultTab != resultTabResults || s.result.status != statusDone {
		return viewerCell{}, false
	}
	res := s.result.active()
	if res == nil || len(res.columns) == 0 {
		return viewerCell{}, false
	}
	order := visibleRowOrder(res, s.view)
	row, col := s.view.selRow, s.view.selCol
	if a.kind == "cell" {
		if !d.resultRowActionCurrent(s, a) {
			return viewerCell{}, false
		}
		row, col = a.n, d.columnIndexByKey(res, a.a)
	} else {
		if s.view.selMode != selCell && s.view.selMode != selRange || s.view.selSnapshot != nil && s.view.selSnapshot != res {
			return viewerCell{}, false
		}
	}
	if row < 0 || row >= len(order) || col < 0 || col >= len(res.columns) {
		return viewerCell{}, false
	}
	return viewerCell{resultRowIdentity(res, s.id, order[row]), res.revision, row, col, res.columns[col].key}, true
}

func (d *nativeWindow) viewResultCell(s *session, target viewerCell) {
	a := act("cell", target.key, target.display)
	a.resultRow = target.row
	if current, ok := d.viewerCellAt(s, a); d.app.module != moduleSQL || d.app.currentSession() != s || !ok || current != target {
		d.setToast("结果已变化，请重新选择单元格")
		return
	}
	res, i := target.row.snapshot, target.row.sourceIndex
	if i < 0 || i >= res.rowCount() {
		return
	}
	if res.raw != nil && res.rows == nil {
		col, err := strconv.Atoi(target.key)
		if err != nil || col < 0 || col >= len(res.raw.Rows[i]) {
			d.setToast("此行缺少该字段")
			return
		}
		if _, binary := res.raw.Rows[i][col].Value.([]byte); binary {
			d.setToast("二进制字段不支持文本查看")
			return
		}
	}
	value, null := cellOriginal(res, i, target.key)
	scope := "单元格原值"
	if null {
		scope = "数据库 NULL（显示标记）"
	} else if value == "" {
		scope = "空字符串"
	}
	d.openLargeText("查看单元格文本", scope, []string{value})
}

func (d *nativeWindow) messageViewerButton(dc uintptr, s *session, r wapi.RECT) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	a := act("sql-view-messages", "", s.id)
	a.resultRow.snapshot = s.result
	if s.result != nil {
		a.a = s.result.runID
	}
	d.painter.textCenter(dc, r, d.painter.table, d.painter.col().Accent, "查看全文")
	d.hits.addFocus(r, a, "查看执行消息全文")
}

func (d *nativeWindow) viewSQLMessages(a action) {
	s := d.app.currentSession()
	if d.app.module != moduleSQL || s == nil || s.id != a.n || s.result != a.resultRow.snapshot || s.view.resultTab != resultTabMessages || s.result != nil && s.result.runID != a.a {
		return
	}
	// Freeze only public strings already used by the message pane. Never
	// reconstruct errors from raw driver data or inspect the submitted SQL.
	var lines []string
	if s.result != nil {
		lines = append(lines, "连接  "+d.connectionLabel(s))
	}
	if diag := s.diagnostic; diag != nil {
		if diag.Stage != "" {
			lines = append(lines, "阶段  "+string(diag.Stage))
		}
		if diag.ErrorKind != "" {
			lines = append(lines, "错误分类  "+string(diag.ErrorKind))
		}
	}
	switch s.status {
	case statusFailed:
		lines = append(lines, "查询失败："+resultMessage(s))
	case statusTimeout:
		lines = append(lines, "查询超时："+resultMessage(s))
	case statusRunning:
		lines = append(lines, "正在执行查询，可通过「停止」取消。")
	case statusCanceled:
		lines = append(lines, "本次查询已取消，可以调整 SQL 后重新运行。")
	case statusCanceling:
		lines = append(lines, "正在取消查询，等待本次查询结束。")
	case statusDone:
		if res := s.result.active(); res != nil {
			if res.eivedRows == 0 {
				lines = append(lines, fmt.Sprintf("查询已完成，返回 0 行，耗时 %d ms", res.elapsed.Milliseconds()))
			} else {
				lines = append(lines, fmt.Sprintf("读取 %d 行，耗时 %d ms", res.eivedRows, res.elapsed.Milliseconds()))
			}
			if res.truncated && s.result.message == "" {
				lines = append(lines, fmt.Sprintf("结果已截断，保留 %d 行", res.eivedRows))
			}
		}
	}
	if s.result != nil && s.result.message != "" && s.status != statusFailed && s.status != statusTimeout {
		lines = append(lines, s.result.message)
	}
	lines = append(lines, s.batchLog...)
	if s.result != nil {
		lines = append(lines, s.result.serverMessages...)
	}
	d.openLargeText("执行消息", "当前执行记录", lines)
}

func canViewResponse(a *apiState) bool {
	r := a.response
	if r == nil || a.pending || !a.sent || r.isBinary || r.body == "" {
		return false
	}
	ct := strings.ToLower(strings.TrimSpace(apiResponseContentType(r)))
	if ct == "" {
		ct = strings.ToLower(strings.TrimSpace(r.contentType))
	}
	for _, kind := range []string{"image/", "audio/", "video/", "application/octet-stream", "application/zip", "application/pdf"} {
		if strings.HasPrefix(ct, kind) {
			return false
		}
	}
	return true
}

func (d *nativeWindow) viewAPIResponse() {
	a := &d.app.api
	if d.app.module != moduleAPI || !canViewResponse(a) {
		d.setToast("当前没有可查看的文本响应")
		return
	}
	scope := "响应正文"
	if a.respMode != "" {
		scope += " · " + a.respMode
	}
	if a.response.truncate {
		scope = "仅限截断预览 · 复制和导出均为预览内容"
	}
	d.openLargeText("查看响应文本", scope, []string{a.response.body})
}
