// SQL 编辑器 · 方言感知格式化入口（工具带按钮 + Ctrl+Shift+F）。
//
// 选区存在时只格式化选区，否则格式化全文；一次操作合并为单步撤销；
// 不支持的结构（未闭合字符串/注释/dollar quote/括号）保留原文并提示。

package main

import (
	"opstool/internal/core/sqltext"
)

func (d *nativeWindow) formatCurrentSQL() {
	if d.app.module != moduleSQL {
		return
	}
	pane, ok := d.panes[d.sessionID()]
	if !ok || pane == nil {
		d.setToast("编辑器尚未就绪")
		return
	}
	text := pane.GetText()
	if text == "" {
		d.setToast("没有可格式化的 SQL")
		return
	}
	anchor, caret := pane.SelectionEndpoints()
	start, end := anchor, caret
	if start > end {
		start, end = end, start
	}
	target := text
	useSelection := end > start
	if useSelection {
		target = text[start:end]
	}
	formatted, err := sqltext.FormatSQL(target)
	if err != nil {
		d.setToast("无法格式化：遇到不支持的语法，已保留原文")
		return
	}
	if formatted == target {
		d.setToast("已是格式化状态")
		return
	}
	pane.UndoGroup(func() {
		pane.ReplaceRange(start, end, formatted)
	})
	d.setToast("已格式化")
	d.invalidate()
}
