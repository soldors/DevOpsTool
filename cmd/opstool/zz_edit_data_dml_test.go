package main

// zz_edit_data_dml_test.go · 四方言 DML 生成器矩阵（纯函数）。

import (
	"strings"
	"testing"

	"opstool/internal/core/sqlident"
)

func dmlInput(dialect string, withRowID bool) editTableDMLInput {
	in := editTableDMLInput{
		Dialect: dialect, Schema: "public", Table: "order line",
		Columns: []string{"id", "name", "note"},
		Keys:    []string{"id"},
		Rows: [][]string{
			{"1", "a", ""},
			{"2", "b", "n"},
		},
		RowNulls: []map[int]bool{{2: true}, nil},
		Staged:   func() *editStagedState { st := newEditStagedState(2); st.ensure(); return &st }(),
	}
	if withRowID {
		in.Columns = append(in.Columns, "__OPSTOOL_ROWID__")
		in.Keys = nil
		in.RowIDColumn = "__OPSTOOL_ROWID__"
		in.Rows[0] = append(in.Rows[0], "AAA")
		in.Rows[1] = append(in.Rows[1], "BBB")
		in.RowNulls[0][3] = false
	}
	return in
}

// ① 顺序、定位键与方言占位符矩阵。
func TestEditDataDMLOrderAndDialects(t *testing.T) {
	cases := []struct {
		dialect string
		ph1     string
		ph2     string
		withRow bool
	}{
		{sqlident.Postgres, "$1", "$2", false},
		{sqlident.MSSQL, "@p1", "@p2", false},
		{sqlident.MySQL, "?", "?", false},
		{sqlident.Oracle, ":1", ":2", true},
	}
	for _, tc := range cases {
		in := dmlInput(tc.dialect, tc.withRow)
		in.Staged.deletes[1] = true
		in.Staged.setCell(0, 1, editCellValue{Text: "a2"}, editCellValue{Text: "a"})
		in.Staged.addRow()
		in.Staged.setCell(2, 1, editCellValue{Text: "new"}, editCellValue{IsNull: true})
		stmts, err := BuildEditTableStatements(in)
		if err != nil {
			t.Fatalf("%s: %v", tc.dialect, err)
		}
		if len(stmts) != 3 {
			t.Fatalf("%s: want 3 statements, got %d", tc.dialect, len(stmts))
		}
		if stmts[0].Op != "DELETE" || stmts[1].Op != "UPDATE" || stmts[2].Op != "INSERT" {
			t.Fatalf("%s: order=%v", tc.dialect, []string{stmts[0].Op, stmts[1].Op, stmts[2].Op})
		}
		if strings.HasSuffix(strings.TrimSpace(stmts[0].SQL), ";") {
			t.Fatalf("%s: SQL must not end with semicolon", tc.dialect)
		}
		if !strings.Contains(stmts[0].SQL, tc.ph1) {
			t.Fatalf("%s: delete missing placeholder %q: %s", tc.dialect, tc.ph1, stmts[0].SQL)
		}
		whereKey := "id"
		if tc.withRow {
			whereKey = "ROWID"
		}
		if !strings.Contains(stmts[1].SQL, whereKey) || !strings.Contains(stmts[1].SQL, "WHERE") {
			t.Fatalf("%s: update malformed: %s", tc.dialect, stmts[1].SQL)
		}
		// 已删除行不得再生成 UPDATE
		for _, s := range stmts {
			if s.Op == "UPDATE" && s.RowIndex == 1 {
				t.Fatalf("%s: deleted row must not be updated", tc.dialect)
			}
		}
	}
}

// ② NULL 与空串严格区分 + IS NULL 守卫。
func TestEditDataDMLNullVsEmpty(t *testing.T) {
	in := dmlInput(sqlident.Postgres, false)
	// 第 0 行 note 原值为 NULL → 设为 NULL 不应生成（值相同）；name 改为空串
	in.Staged.setCell(0, 1, editCellValue{Text: ""}, editCellValue{Text: "a"})
	in.Staged.setCell(0, 2, editCellValue{Text: "x"}, editCellValue{IsNull: true})
	stmts, err := BuildEditTableStatements(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) != 1 || stmts[0].Op != "UPDATE" {
		t.Fatalf("stmts=%+v", stmts)
	}
	if !strings.Contains(stmts[0].SQL, "IS NULL") {
		t.Fatalf("NULL original must use IS NULL: %s", stmts[0].SQL)
	}
	if !strings.Contains(stmts[0].DisplaySQL, "''") {
		t.Fatalf("empty string must render as '': %s", stmts[0].DisplaySQL)
	}
}

// ③ Oracle：ROWID 定位、不许进入 SET/INSERT、无尾分号。
func TestEditDataDMLOracleRowID(t *testing.T) {
	in := dmlInput(sqlident.Oracle, true)
	in.Staged.setCell(0, 1, editCellValue{Text: "z"}, editCellValue{Text: "a"})
	in.Staged.addRow()
	in.Staged.setCell(2, 2, editCellValue{Text: "n2"}, editCellValue{IsNull: true})
	stmts, err := BuildEditTableStatements(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) != 2 {
		t.Fatalf("stmts=%d", len(stmts))
	}
	for _, s := range stmts {
		if strings.Contains(s.SQL, "SET") && strings.Contains(s.SQL, "ROWID =") && strings.Contains(s.SQL, "SET ROWID") {
			t.Fatalf("ROWID must not be in SET: %s", s.SQL)
		}
		if s.Op == "INSERT" && strings.Contains(s.SQL, "__OPSTOOL_ROWID__") {
			t.Fatalf("ROWID column must not be inserted: %s", s.SQL)
		}
		if strings.HasSuffix(strings.TrimSpace(s.SQL), ";") {
			t.Fatalf("oracle SQL must not end with semicolon: %s", s.SQL)
		}
	}
	if !strings.Contains(stmts[0].SQL, "ROWID = :1") {
		t.Fatalf("oracle update must locate by ROWID: %s", stmts[0].SQL)
	}
}

// ④ 特殊标识符引号 + 无主键非 ROWID 拒绝 + 全空新增行拦截 + 预览文本。
func TestEditDataDMLIdentifiersAndErrors(t *testing.T) {
	in := dmlInput(sqlident.MSSQL, false)
	in.Schema, in.Table = "dbo", "订单 明细"
	in.Columns = []string{"id", "数量"}
	in.Rows = [][]string{{"1", "2"}}
	in.RowNulls = []map[int]bool{nil}
	in.Staged = func() *editStagedState { st := newEditStagedState(1); st.ensure(); return &st }()
	in.Staged.setCell(0, 1, editCellValue{Text: "3"}, editCellValue{Text: "2"})
	preview, err := BuildEditTablePreviewSQL(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview, "BEGIN;") || !strings.Contains(preview, "COMMIT;") ||
		!strings.Contains(preview, "共 1 条") || !strings.Contains(preview, "[订单 明细]") {
		t.Fatalf("preview malformed:\n%s", preview)
	}
	// 无主键且无 ROWID
	bad := dmlInput(sqlident.MySQL, false)
	bad.Keys = nil
	bad.RowIDColumn = ""
	if _, err := BuildEditTableStatements(bad); err == nil || !strings.Contains(err.Error(), "主键") {
		t.Fatalf("missing key must be rejected: %v", err)
	}
	// 全空新增行
	empty := dmlInput(sqlident.Postgres, false)
	empty.Staged.addRow()
	if _, err := BuildEditTableStatements(empty); err == nil || !strings.Contains(err.Error(), "尚未填写") {
		t.Fatalf("empty insert must be rejected: %v", err)
	}
}
