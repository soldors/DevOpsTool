// SQL 编辑器 · 方言感知格式化入口（工具带按钮 + Ctrl+Shift+F）。
//
// 选区存在时只格式化选区，否则格式化全文；一次操作合并为单步撤销；
// 不支持的结构（未闭合字符串/注释/dollar quote/括号）保留原文并提示。

package main

import (
	"strings"
	"unicode/utf8"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

func (d *nativeWindow) formatCurrentSQL() {
	s := d.app.currentSession()
	if d.app.module != moduleSQL || s == nil || d.connPicker.open || d.queryClosePrompt {
		return
	}
	pane, ok := d.panes[s.id]
	if !ok || pane == nil {
		d.setToast("编辑器尚未就绪")
		return
	}
	text := pane.GetText()
	if strings.TrimSpace(text) == "" {
		d.setToast("没有可格式化的 SQL")
		return
	}
	anchor, caret := pane.SelectionEndpoints()
	start, end := anchor, caret
	if start > end {
		start, end = end, start
	}
	useSelection := end > start
	if !useSelection {
		start, end = 0, len(text)
	}
	dialect := sqltext.FormatPostgres
	switch d.explorerDriver(s.assetID) {
	case core.DriverMSSQL:
		dialect = sqltext.FormatSQLServer
	case core.DriverMySQL:
		dialect = sqltext.FormatMySQL
	case core.DriverOracle:
		dialect = sqltext.FormatOracle
	}
	formatted, err := sqltext.FormatSQLRange(text, start, end, dialect)
	if err != nil {
		d.setToast("无法格式化：遇到不支持的语法，已保留原文")
		return
	}
	if formatted == text[start:end] {
		d.setToast("已是格式化状态")
		return
	}
	top := pane.FirstVisibleLine()
	d.dismissSQLCompletion()
	pane.UndoGroup(func() {
		pane.ReplaceRange(start, end, formatted)
		if useSelection {
			newEnd := start + len(formatted)
			if anchor > caret {
				pane.SetSelection(newEnd, start)
			} else {
				pane.SetSelection(start, newEnd)
			}
		} else {
			pos := min(caret, len(formatted))
			for pos > 0 && pos < len(formatted) && !utf8.RuneStart(formatted[pos]) {
				pos--
			}
			pane.SetCaret(pos)
		}
	})
	pane.SetFirstVisibleLine(top)
	// 格式化的结果必须同步回会话模型；保存片段/另存/脏状态都以此为准。
	s.text = pane.GetText()
	_, s.cursor = pane.SelectionEndpoints()
	s.dirty = sessionTextHash(s.text) != s.savedHash
	d.setToast("已格式化 SQL")
	d.invalidate()
}
