package main

// ui-followup-20261123 · SQL 选中行「复制本行原值」可测试处理入口。
//
// 统一入口：paint_inspector 的「复制本行原值」按钮与 Ctrl+C 走同一函数
// copySelectedRowOriginal()。为可测失败路径，剪贴板写入经包级可注入变量
// clipboardWriter（默认 setClipboardText，见 result_cell_windows.go）。
// 复制文本取自当前会话、当前排序/筛选后的选中行，原列顺序、\t 连接，NULL 记 "NULL"、
// 空串保留为空，未截断（rowOriginal）。剪贴板写入失败时给出失败反馈。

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

// copySelectedRowOriginal 是按钮与 Ctrl+C 共用的可测试处理入口。
// 返回是否复制成功（有有效选中行且剪贴板写入成功）。
func (d *nativeWindow) copySelectedRowOriginal() bool {
	text, ok := d.resultRowCopyText()
	if !ok {
		return false
	}
	return clipboardWriter(d.hwnd, text)
}

// copyResultRowAction 供「复制本行原值」动作（result-copy-row）调用：复制并给出反馈。
// Codex 在 interaction_windows.go 的 dispatch 中接线：
//
//	case "result-copy-row":
//	    d.copyResultRowAction()
//
// Ctrl+C 亦可改调 d.copyResultRowAction() 以复用同一反馈。
func (d *nativeWindow) copyResultRowAction() bool {
	if _, ok := d.resultRowCopyText(); !ok {
		d.setToast("请先在结果中选中一行")
		d.invalidate()
		return false
	}
	if d.copySelectedRowOriginal() {
		d.setToast("已复制本行原值（NULL 记为 NULL，空串保留为空）")
		d.invalidate()
		return true
	}
	d.setToast("复制失败：无法写入系统剪贴板")
	d.invalidate()
	return false
}

