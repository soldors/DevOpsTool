package main

// resultRowCopyText 返回当前会话在当前排序/筛选选中行的原值文本（纯函数，便于单测）。
// 仅在 SQL 模块、结果成功、结果标签激活（resultTab==0）、有有效选中行时返回 ok。
func (d *nativeWindow) resultRowCopyText() (text string, ok bool) {
	s := d.app.currentSession()
	if d.app.module != moduleSQL || s == nil || s.result == nil || s.view.resultTab != 0 || s.view.selected < 0 {
		return "", false
	}
	if s.result.status != statusDone {
		return "", false
	}
	order := visibleRowOrder(s.result, s.view)
	if s.view.selected >= len(order) {
		return "", false
	}
	return rowOriginal(s.result, order[s.view.selected], s.result.columns), true
}

// clipboardWriter 为可注入的剪贴板写入（默认 setClipboardText），供失败路径单测替换。
var clipboardWriter = func(owner uintptr, text string) bool { return setClipboardText(owner, text) }

func (d *nativeWindow) copyResultRowShortcut() bool {
	s := d.app.currentSession()
	if d.app.module != moduleSQL || s == nil || s.view.resultTab != 0 || s.view.selected < 0 ||
		d.connPicker.open || d.queryClosePrompt || d.popup != 0 || d.inputTarget().field.kind != "" {
		return false
	}
	if focus, ok := d.hits.focusRect(d.focusIndex); ok && focus.action.kind != "result-copy-row" &&
		!inside(d.layout.results, focus.rect.Left, focus.rect.Top) {
		return false
	}
	d.copyResultRowAction()
	return true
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
