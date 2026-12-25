package main

// ui_v7_sql_selection_windows.go · V703 结果导航稳定身份与导出快照契约。
//
// 参考 DevTools R03：internal/ui/components/datagrid_filter.go 的 VisibleDataIndices
// （原始行与可见行分离）、result_nav.go 的 shiftResultSet（列表边界）、exportio.go 的
// WriteAtomic（取消保留目标文件）。适配到 OpsTool：
//   - 视图重排（排序/筛选/页容量）时，用“绝对原始行号”作为稳定身份，重建可见位置；
//   - 导出使用已冻结的结果快照 + 冻结的顺序（不重跑查询、不重算行），由 Codex 的
//     exportCSV 调用（它是共享文件）。本文件提供可测的纯函数与冻结快照辅助。

// viewState 的 selected 是“可见顺序下标”。稳定身份用绝对原始行号(0-based)。
// absRowAt 把可见下标映射为绝对原始行号；越界返回 -1。
func absRowAt(order []int, visibleIdx int) int {
	if visibleIdx < 0 || visibleIdx >= len(order) {
		return -1
	}
	return order[visibleIdx]
}

// visibleIndexOfAbs 把绝对原始行号映射回当前可见下标；不存在（被过滤）返回 -1。
func visibleIndexOfAbs(order []int, abs int) int {
	if abs < 0 {
		return -1
	}
	for i, a := range order {
		if a == abs {
			return i
		}
	}
	return -1
}

// updateResultOrder preserves a visible selected record across sort and filter changes.
func (d *nativeWindow) updateResultOrder(s *session, next viewState) {
	// 排序/筛选改变了结果视图：进行中的框选手势必须先结束，不能把旧可见下标
	// 应用到重排后的新顺序。
	d.endGridSelection(true)
	previous := s.view
	next.page, next.selected = 1, -1
	if previous.selected >= 0 {
		abs := absRowAt(visibleRowOrder(s.result.active(), previous), previous.selected)
		next.selected = visibleIndexOfAbs(visibleRowOrder(s.result.active(), next), abs)
		if next.selected >= 0 {
			next.page = next.selected/d.currentResultPageSize() + 1
		}
	}
	s.view = next
}

// exportSnapshot 冻结导出所需：列与原值行（按当前可见顺序），并携带 runID 作为快照标识。
// 纯函数，不触发查询；exportCSV（共享）可据此写文件，保证导出走既有结果、不重跑。
type exportSnapshot struct {
	Columns []column
	Rows    []cellRow // 按 order 排列的显示顺序原值行
	Order   []int     // 绝对原始行号顺序
	RunID   string
	Total   int64
}

// buildExportSnapshot 用现有结果快照 + 当前视图顺序构造冻结导出快照。
func buildExportSnapshot(res *resultSnapshot, v viewState) exportSnapshot {
	if res == nil {
		return exportSnapshot{}
	}
	order := visibleRowOrder(res, v)
	if res.raw != nil && res.rows == nil {
		return exportSnapshot{Columns: res.columns, Order: order, RunID: res.runID, Total: int64(res.rowCount())}
	}
	rows := make([]cellRow, len(order))
	for i, idx := range order {
		rows[i] = res.rows[idx]
	}
	return exportSnapshot{Columns: res.columns, Rows: rows, Order: order, RunID: res.runID, Total: int64(len(res.rows))}
}
