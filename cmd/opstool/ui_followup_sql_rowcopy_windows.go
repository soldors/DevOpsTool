package main

// resultRowCopyText 返回当前会话在当前排序/筛选选中行的原值文本（纯函数，便于单测）。
// 仅在 SQL 模块、结果成功、结果标签激活（resultTab==0）、有有效选中行时返回 ok。
func (d *nativeWindow) resultRowCopyText() (text string, ok bool) {
	if d.app.module != moduleSQL {
		return "", false
	}
	row := selectedResultRow(d.app.currentSession())
	if row.snapshot == nil {
		return "", false
	}
	return rowOriginal(row.snapshot, row.sourceIndex, row.snapshot.columns), true
}

func selectedResultRow(s *session) resultRowHit {
	if s == nil || s.result == nil || s.result.status != statusDone || s.view.resultTab != 0 || s.view.selected < 0 {
		return resultRowHit{}
	}
	res := s.result.active()
	// 结果替换后旧选区不再有效，不能把旧下标复制成新行。
	if s.view.selSnapshot != nil && s.view.selSnapshot != res {
		return resultRowHit{}
	}
	order := visibleRowOrder(s.result.active(), s.view)
	if s.view.selected >= len(order) {
		return resultRowHit{}
	}
	return resultRowHit{snapshot: res, sessionID: s.id, sourceIndex: order[s.view.selected]}
}

// clipboardWriter 为可注入的剪贴板写入（默认 setClipboardText），供失败路径单测替换。
var clipboardWriter = func(owner uintptr, text string) bool { return setClipboardText(owner, text) }

func (d *nativeWindow) copyResultRowShortcut() bool {
	s := d.app.currentSession()
	if d.app.module != moduleSQL || s == nil || s.view.resultTab != 0 || s.view.selected < 0 ||
		d.connPicker.open || d.queryClosePrompt || d.popup != 0 || d.inputTarget().field.kind != "" {
		return false
	}
	if focus, ok := d.hits.focusRect(d.focusIndex); ok && !d.resultRowCopyFocusAllowed(focus.action.kind) {
		return false
	}
	d.copyResultRowAction()
	return true
}

// resultRowCopyFocusAllowed 报告当前键盘焦点是否属于结果表格/行复制控件。
// 其它控件（搜索、查找、连接、结果页签、导出等）拥有焦点时不路由 Ctrl+C。
func (d *nativeWindow) resultRowCopyFocusAllowed(kind string) bool {
	switch kind {
	case "result-grid", "grid-row", "cell", "row", "result-copy-row":
		return true
	}
	return false
}

// copyResultRowAction shares feedback between the detail button and Ctrl+C.
func (d *nativeWindow) copyResultRowAction() bool {
	text, ok := d.resultRowCopyText()
	if !ok {
		d.setToast("请先在结果中选中一行")
		d.invalidate()
		return false
	}
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制本行原值（NULL 记为 NULL，空串保留为空）")
		d.invalidate()
		return true
	}
	d.setToast("复制失败：无法写入系统剪贴板")
	d.invalidate()
	return false
}
