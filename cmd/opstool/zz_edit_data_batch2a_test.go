package main

// zz_edit_data_batch2a_test.go · 第 2A 批：脏数据状态机、NULL 语义、未提交拦截守卫。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func editTestSession(baseRows int) (*nativeWindow, *session) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := &session{id: 1, name: "[编辑] t", view: defaultView()}
	s.editTable = &editTableState{binding: editTableBinding{Table: "t", Schema: "public",
		Dialect: sqlident.Postgres, PKColumns: []string{"id"}}, started: true, loaded: true,
		selectedRow: -1, staged: newEditStagedState(baseRows)}
	raw := &core.ResultSnapshot{Columns: []core.Column{{Name: "id"}, {Name: "name"}}}
	for i := 0; i < baseRows; i++ {
		raw.Rows = append(raw.Rows, []core.Cell{{Text: "1", Value: int64(1)}, {Text: "a", Value: "a"}})
	}
	s.result = &resultSnapshot{raw: raw, status: statusDone,
		columns: []column{{key: "id", label: "id"}, {key: "name", label: "name"}}}
	d.app.sessions = []*session{s}
	d.app.active = 0
	return d, s
}

func TestEditStagedStateMachine(t *testing.T) {
	st := newEditStagedState(2)
	orig := editCellValue{Text: "a"}
	// 改值 → 脏 1 行
	st.setCell(0, 1, editCellValue{Text: "b"}, orig)
	if st.dirtyCount() != 1 {
		t.Fatalf("dirty=%d want 1", st.dirtyCount())
	}
	// 改回原值 → 自动清脏
	st.setCell(0, 1, orig, orig)
	if st.dirtyCount() != 0 || st.rowModified(0) {
		t.Fatalf("revert must clear dirty: %d", st.dirtyCount())
	}
	// NULL 与 "" 严格区分
	st.setCell(0, 1, editCellValue{IsNull: true}, orig)
	if st.dirtyCount() != 1 {
		t.Fatalf("null dirty=%d", st.dirtyCount())
	}
	st.setCell(0, 1, editCellValue{Text: ""}, orig)
	if v := st.updates[editCellKey{0, 1}]; v.IsNull || v.Text != "" {
		t.Fatalf("empty string must be distinct from NULL: %+v", v)
	}
	if got := st.cellValue(0, 1, orig); got.IsNull || got.Text != "" {
		t.Fatalf("cellValue=%+v want empty text", got)
	}
	// 撤销单格
	st.clearCell(0, 1)
	if st.dirtyCount() != 0 {
		t.Fatalf("clearCell should clear dirty")
	}
	// 新增行（默认 NULL）+ 新增行编辑 + 删除未提交新增行
	row := st.addRow()
	if row != 2 {
		t.Fatalf("insert row=%d want 2", row)
	}
	if v := st.cellValue(row, 0, editCellValue{}); !v.IsNull {
		t.Fatalf("new row must default to NULL: %+v", v)
	}
	st.setCell(row, 1, editCellValue{Text: "n"}, editCellValue{IsNull: true})
	if st.dirtyCount() != 1 {
		t.Fatalf("dirty after insert edit=%d want 1", st.dirtyCount())
	}
	st.toggleDeleteRow(row)
	if len(st.inserts) != 0 || st.dirtyCount() != 0 {
		t.Fatalf("deleting inserted row must remove it: %d", st.dirtyCount())
	}
	// 原行删标记不重复计入修改行
	st.setCell(0, 1, editCellValue{Text: "b"}, orig)
	st.toggleDeleteRow(0)
	if st.dirtyCount() != 1 {
		t.Fatalf("deleted row must count once, got %d", st.dirtyCount())
	}
	// 回滚
	st.rollback()
	if st.dirtyCount() != 0 || len(st.updates) != 0 || len(st.inserts) != 0 || len(st.deletes) != 0 {
		t.Fatal("rollback must clear all staging")
	}
}

func TestEditCellProtection(t *testing.T) {
	d, s := editTestSession(1)
	// 正常列可编辑
	if !d.editTableCellEditable(s, "name") {
		t.Fatal("plain column should be editable")
	}
	// Oracle 定位列禁止
	if d.editTableCellEditable(s, "__OPSTOOL_ROWID__") {
		t.Fatal("rowid column must be read-only")
	}
	// 只读/加载中禁止
	s.editTable.readOnly = true
	if d.editTableCellEditable(s, "name") {
		t.Fatal("read-only must disable editing")
	}
	s.editTable.readOnly = false
	s.editTable.loading = true
	if d.editTableCellEditable(s, "name") {
		t.Fatal("loading metadata must disable editing")
	}
	s.editTable.loading = false
	s.editTable.loaded = false
	if d.editTableCellEditable(s, "name") {
		t.Fatal("unloaded metadata must disable editing")
	}
}

func TestEditInputNullSemantics(t *testing.T) {
	d, s := editTestSession(1)
	st := &s.editTable.staged
	// 原值 NULL，未输入直接确认 → 保持 NULL（无暂存）
	input := &gridCellInput{session: s, staged: st, cell: gridEditCell{row: 0, column: 1},
		startedNull: true, startedText: ""}
	d.stageEditTableCell(input, "")
	if st.dirtyCount() != 0 {
		t.Fatalf("NULL untouched must stay clean, dirty=%d", st.dirtyCount())
	}
	// 输入文本 → 落盘
	d.stageEditTableCell(input, "x")
	if got := st.updates[editCellKey{0, 1}]; got.IsNull || got.Text != "x" {
		t.Fatalf("staged=%+v", got)
	}
	// 非 NULL 改为空串 → 明确写成 ""
	s2 := *s
	s2.editTable = &editTableState{staged: newEditStagedState(1), loaded: true, started: true}
	s2.editTable.staged.setCell(0, 1, editCellValue{Text: ""}, editCellValue{Text: "a"})
	if v := s2.editTable.staged.updates[editCellKey{0, 1}]; v.IsNull || v.Text != "" {
		t.Fatalf("empty string staging=%+v", v)
	}
}

func TestEditTableDirtyGuards(t *testing.T) {
	prev := editTableDiscardConfirm
	t.Cleanup(func() { editTableDiscardConfirm = prev })
	d, s := editTestSession(2)
	askCount := 0
	allow := false
	editTableDiscardConfirm = func(owner uintptr, msg string) bool {
		askCount++
		return allow
	}
	// 无脏数据：不询问，直接放行
	if !d.editTableConfirmDiscard(s, "重新执行查询") || askCount != 0 {
		t.Fatal("clean tab must not prompt")
	}
	// 有脏数据 + 取消：拦截且保留脏数据
	s.editTable.staged.setCell(0, 1, editCellValue{Text: "b"}, editCellValue{Text: "a"})
	if d.editTableConfirmDiscard(s, "重新执行查询") {
		t.Fatal("cancel must block the action")
	}
	if askCount != 1 || editTableDirty(s) != 1 {
		t.Fatalf("cancel must keep dirty state: asks=%d dirty=%d", askCount, editTableDirty(s))
	}
	// 确认放弃：放行
	allow = true
	if !d.editTableConfirmDiscard(s, "关闭该标签页") {
		t.Fatal("confirm must allow the action")
	}
	if askCount != 2 {
		t.Fatalf("asks=%d", askCount)
	}
}

func TestEditTableRowActionsRequireEditable(t *testing.T) {
	d, s := editTestSession(1)
	// 只读态新增不生效
	s.editTable.readOnly = true
	before := len(s.editTable.staged.inserts)
	d.editTableAddRow(s)
	if len(s.editTable.staged.inserts) != before {
		t.Fatal("read-only must reject add row")
	}
	// 可编辑态新增 + 删除选中行
	s.editTable.readOnly = false
	d.editTableAddRow(s)
	if len(s.editTable.staged.inserts) != 1 || s.editTable.selectedRow != 1 {
		t.Fatalf("add row failed: %+v", s.editTable.staged.inserts)
	}
	d.editTableDeleteSelected(s)
	if len(s.editTable.staged.inserts) != 0 {
		t.Fatal("delete selected inserted row must remove it")
	}
	// 回滚立即清空
	s.editTable.staged.setCell(0, 1, editCellValue{Text: "b"}, editCellValue{Text: "a"})
	d.editTableRollbackNow(s)
	if editTableDirty(s) != 0 {
		t.Fatal("rollback must clear dirty")
	}
	_ = d
	_ = browse.ExplorerTable
}
