package main

// edit_table_state_windows.go · 编辑数据页的本地脏数据状态机（无窗口依赖）+ 展示快照。
//
// 口径（与第 3 批提交行数一致）：
//   dirtyCount = 去重后的修改行数（不含已标记删除的原行）+ 新增行数 + 标记删除的原行数。

import (
	"sort"

	"opstool/internal/core"
)

// editCellValue 是单元格值：严格区分 NULL 与空字符串 ""。
type editCellValue struct {
	IsNull bool
	Text   string
}

// editCellKey 以"原始行索引 + 列索引"标识已修改单元格。
type editCellKey struct {
	row, col int
}

// editStagedState 是编辑页的本地暂存（不触碰数据库）。
type editStagedState struct {
	updates   map[editCellKey]editCellValue
	originals map[editCellKey]editCellValue
	inserts   []map[int]editCellValue // 列索引 -> 值；缺省表示 NULL
	deletes   map[int]bool            // 原始行索引
	conflicts map[int]string          // 预留：第 3 批提交冲突标红
	baseRows  int
}

func newEditStagedState(baseRows int) editStagedState {
	return editStagedState{
		updates:   make(map[editCellKey]editCellValue),
		originals: make(map[editCellKey]editCellValue),
		deletes:   make(map[int]bool),
		conflicts: make(map[int]string),
		baseRows:  baseRows,
	}
}

// reset 绑定新的基准快照（查询/提交成功后调用）。
func (st *editStagedState) reset(baseRows int) {
	*st = newEditStagedState(baseRows)
}

// setCell 修改已有行或新增行；若改回原值（含 NULL 语义）自动清脏。
func (st *editStagedState) setCell(row, col int, value, original editCellValue) bool {
	if st == nil {
		return false
	}
	if row >= st.baseRows {
		idx := row - st.baseRows
		if idx < 0 || idx >= len(st.inserts) {
			return false
		}
		if st.inserts[idx] == nil {
			st.inserts[idx] = make(map[int]editCellValue)
		}
		st.inserts[idx][col] = value
		return true
	}
	if row < 0 {
		return false
	}
	key := editCellKey{row: row, col: col}
	if value == original {
		delete(st.updates, key)
		delete(st.originals, key)
		return true
	}
	if _, seen := st.originals[key]; !seen {
		st.originals[key] = original
	}
	st.updates[key] = value
	return true
}

// setNull 显式把单元格设为 NULL。
func (st *editStagedState) setNull(row, col int, original editCellValue) {
	st.setCell(row, col, editCellValue{IsNull: true}, original)
}

// clearCell 撤销单格修改（恢复原值）。
func (st *editStagedState) clearCell(row, col int) {
	if st == nil {
		return
	}
	key := editCellKey{row: row, col: col}
	delete(st.updates, key)
	delete(st.originals, key)
}

// addRow 追加一行默认全 NULL 的新增行，返回其行索引（相对展示行）。
func (st *editStagedState) addRow() int {
	st.inserts = append(st.inserts, make(map[int]editCellValue))
	return st.baseRows + len(st.inserts) - 1
}

// toggleDeleteRow 切换原行的删除标记；对未提交新增行则直接移除。
func (st *editStagedState) toggleDeleteRow(row int) bool {
	if st == nil || row < 0 {
		return false
	}
	if row >= st.baseRows {
		idx := row - st.baseRows
		if idx < 0 || idx >= len(st.inserts) {
			return false
		}
		st.inserts = append(st.inserts[:idx], st.inserts[idx+1:]...)
		return true
	}
	if st.deletes[row] {
		delete(st.deletes, row)
	} else {
		st.deletes[row] = true
	}
	return true
}

// rollback 清空全部暂存。
func (st *editStagedState) rollback() {
	if st == nil {
		return
	}
	st.updates = make(map[editCellKey]editCellValue)
	st.originals = make(map[editCellKey]editCellValue)
	st.inserts = nil
	st.deletes = make(map[int]bool)
	st.conflicts = make(map[int]string)
}

// dirtyCount 统计去重后的待提交行数（删除行不重复计入修改行）。
func (st *editStagedState) dirtyCount() int {
	if st == nil {
		return 0
	}
	rows := make(map[int]bool, len(st.updates))
	for key := range st.updates {
		if st.deletes[key.row] || key.row >= st.baseRows {
			continue
		}
		rows[key.row] = true
	}
	return len(rows) + len(st.inserts) + len(st.deletes)
}

// modifiedRowChanged 返回某原始行是否有未提交修改（用于展示与提交）。
func (st *editStagedState) rowModified(row int) bool {
	for key := range st.updates {
		if key.row == row {
			return true
		}
	}
	return false
}

// cellValue 返回某单元格当前应展示的值（优先暂存值）。
func (st *editStagedState) cellValue(row, col int, original editCellValue) editCellValue {
	if st != nil {
		if row >= st.baseRows {
			idx := row - st.baseRows
			if idx >= 0 && idx < len(st.inserts) {
				if v, ok := st.inserts[idx][col]; ok {
					return v
				}
				return editCellValue{IsNull: true}
			}
		}
		if v, ok := st.updates[editCellKey{row: row, col: col}]; ok {
			return v
		}
	}
	return original
}

// insertRows 按插入顺序返回新增行（供展示快照与第 3 批提交）。
func (st *editStagedState) insertRows() []map[int]editCellValue {
	if st == nil {
		return nil
	}
	return st.inserts
}

// sortedModifiedRows 返回有修改的原始行（升序），供第 3 批确定性提交顺序。
func (st *editStagedState) sortedModifiedRows() []int {
	if st == nil {
		return nil
	}
	rows := make([]int, 0, len(st.updates))
	for key := range st.updates {
		if st.deletes[key.row] {
			continue
		}
		rows = append(rows, key.row)
	}
	sort.Ints(rows)
	out := rows[:0]
	last := -1
	for _, r := range rows {
		if r != last {
			out = append(out, r)
			last = r
		}
	}
	return out
}

// ensure 懒初始化（旧状态或构造字面量时使用）。
func (st *editStagedState) ensure() {
	if st == nil {
		return
	}
	if st.updates == nil {
		st.updates = make(map[editCellKey]editCellValue)
	}
	if st.originals == nil {
		st.originals = make(map[editCellKey]editCellValue)
	}
	if st.deletes == nil {
		st.deletes = make(map[int]bool)
	}
	if st.conflicts == nil {
		st.conflicts = make(map[int]string)
	}
}

// ---- 展示快照：把暂存值/新增行/删除标记合成到网格读取层 ----

// editDisplaySnapshot 依据基准快照与暂存状态生成展示用快照（不修改基准）。
func editDisplaySnapshot(s *session) *resultSnapshot {
	if s == nil || s.editTable == nil || s.result == nil || s.result.raw == nil {
		return nil
	}
	base := s.result
	st := &s.editTable.staged
	changed := len(st.updates) > 0 || len(st.inserts) > 0 || len(st.deletes) > 0
	if !changed {
		return nil
	}
	raw := &core.ResultSnapshot{
		Columns: base.raw.Columns,
		Rows:    make([][]core.Cell, 0, len(base.raw.Rows)+len(st.inserts)),
	}
	origRows := make([]int, 0, len(base.raw.Rows)+len(st.inserts))
	for rowIdx, row := range base.raw.Rows {
		dup := make([]core.Cell, len(row))
		copy(dup, row)
		for col := range dup {
			if v, ok := st.updates[editCellKey{row: rowIdx, col: col}]; ok {
				dup[col] = editCellFor(v)
			}
		}
		raw.Rows = append(raw.Rows, dup)
		origRows = append(origRows, rowIdx)
	}
	for _, insert := range st.inserts {
		row := make([]core.Cell, len(base.raw.Columns))
		for col := range row {
			if v, ok := insert[col]; ok {
				row[col] = editCellFor(v)
				continue
			}
			row[col] = editCellFor(editCellValue{IsNull: true})
		}
		raw.Rows = append(raw.Rows, row)
		origRows = append(origRows, -1)
	}
	s.editTable.displayOrigRow = origRows
	snapshot := &resultSnapshot{
		raw:         raw,
		runID:       base.runID,
		source:      base.source,
		assetID:     base.assetID,
		columns:     base.columns,
		elapsed:     base.elapsed,
		eivedRows:   len(raw.Rows),
		status:      base.status,
		completedAt: base.completedAt,
		message:     base.message,
		table:       base.table,
		tableSchema: base.tableSchema,
		tableDB:     base.tableDB,
	}
	return snapshot
}

// editCellFor 把暂存值转成展示单元格（NULL 用 nil 值表示，文本与值一致）。
func editCellFor(v editCellValue) core.Cell {
	if v.IsNull {
		return core.Cell{Value: nil, Text: "NULL"}
	}
	return core.Cell{Value: v.Text, Text: v.Text}
}

// gridResultFor 返回网格应读取的快照：编辑页有暂存时返回展示快照。
func (d *nativeWindow) gridResultFor(s *session) *resultSnapshot {
	if s == nil {
		return nil
	}
	if snap := editDisplaySnapshot(s); snap != nil {
		return snap
	}
	return s.result
}
