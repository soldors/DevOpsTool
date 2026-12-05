package main

// edit_table_dml_windows.go · 四方言参数化 DML 生成器（纯函数：无 UI、无连接）。
//
// 规则：
//   - 顺序固定 DELETE → UPDATE → INSERT；同类按行号升序；已删除行不再生成 UPDATE；
//   - 执行 SQL 不带尾分号（Oracle 11g 兼容）；预览用 DisplaySQL 字面量；
//   - 定位键优先主键，Oracle 无主键用 ROWID；ROWID 永不进入 SET / INSERT 列清单。

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"opstool/internal/core/sqlident"
)

// editTableStatement 是一条待执行的参数化变更。
type editTableStatement struct {
	Op         string // DELETE / UPDATE / INSERT
	RowIndex   int
	SQL        string
	Args       []any
	DisplaySQL string
}

// editTableDMLInput 是生成器输入（全部来自基准快照与本地暂存）。
type editTableDMLInput struct {
	Dialect     string
	Schema      string
	Table       string
	Columns     []string
	Keys        []string
	RowIDColumn string
	Rows        [][]string
	RowNulls    []map[int]bool
	Staged      *editStagedState
}

type editDMLBuilder struct {
	dialect string
	args    []any
}

func (b *editDMLBuilder) bind(value any) string {
	b.args = append(b.args, value)
	return editPlaceholder(b.dialect, len(b.args))
}

func (b *editDMLBuilder) result() []any {
	if !editArgsNamed(b.dialect) {
		return b.args
	}
	out := make([]any, 0, len(b.args))
	for i, v := range b.args {
		out = append(out, sqlNamed("p"+itoaSmall(i+1), v))
	}
	return out
}

func editDMLQuote(dialect, name string) string { return sqlident.QuoteIdent(dialect, name) }

func editDMLCol(in editTableDMLInput, i int) string { return editDMLQuote(in.Dialect, in.Columns[i]) }

// editDMLOriginal 取基准单元格的文本与 NULL 标记。
func editDMLOriginal(in editTableDMLInput, row, col int) (string, bool) {
	text := ""
	if row >= 0 && row < len(in.Rows) && col >= 0 && col < len(in.Rows[row]) {
		text = in.Rows[row][col]
	}
	isNull := false
	if row >= 0 && row < len(in.RowNulls) && in.RowNulls[row] != nil {
		isNull = in.RowNulls[row][col]
	}
	return text, isNull
}

// editDMLKeyGuard 生成定位键守卫。
func editDMLKeyGuard(b *editDMLBuilder, in editTableDMLInput, row int) ([]string, error) {
	guards := make([]string, 0, len(in.Keys)+1)
	if rowIDCol := indexOfFold(in.Columns, in.RowIDColumn); in.RowIDColumn != "" && rowIDCol >= 0 {
		text, isNull := editDMLOriginal(in, row, rowIDCol)
		if isNull || text == "" {
			return nil, fmt.Errorf("第 %d 行缺少 ROWID，无法安全定位", row+1)
		}
		guards = append(guards, "ROWID = "+b.bind(text))
	}
	for _, key := range in.Keys {
		col := indexOfFold(in.Columns, key)
		if col < 0 {
			return nil, fmt.Errorf("结果缺少主键列 %s，无法定位", key)
		}
		text, isNull := editDMLOriginal(in, row, col)
		name := editDMLCol(in, col)
		if isNull {
			guards = append(guards, name+" IS NULL")
			continue
		}
		guards = append(guards, name+" = "+b.bind(text))
	}
	if len(guards) == 0 {
		return nil, fmt.Errorf("缺少主键或 ROWID，无法生成安全变更")
	}
	return guards, nil
}

// editDMLValue 把暂存值转成绑定参数。
func editDMLValue(b *editDMLBuilder, v editCellValue) string {
	if v.IsNull {
		return "NULL"
	}
	return b.bind(v.Text)
}

// BuildEditTableStatements 生成有序变更清单。
func BuildEditTableStatements(in editTableDMLInput) ([]editTableStatement, error) {
	if in.Staged == nil {
		return nil, nil
	}
	st := in.Staged
	st.ensure()
	dialect := sqlident.Normalize(in.Dialect)
	in.Dialect = dialect
	table := sqlident.QuoteQualified(dialect, in.Schema, in.Table)
	rowIDCol := -1
	if in.RowIDColumn != "" {
		rowIDCol = indexOfFold(in.Columns, in.RowIDColumn)
	}
	if len(in.Keys) == 0 && rowIDCol < 0 {
		return nil, fmt.Errorf("无主键表不支持提交（缺少 ROWID 定位列）")
	}

	var out []editTableStatement
	// DELETE：已标记删除的原行，行号升序。
	deleted := make([]int, 0, len(st.deletes))
	for row := range st.deletes {
		if row >= 0 && row < st.baseRows {
			deleted = append(deleted, row)
		}
	}
	sort.Ints(deleted)
	for _, row := range deleted {
		b := &editDMLBuilder{dialect: dialect}
		guards, err := editDMLKeyGuard(b, in, row)
		if err != nil {
			return nil, err
		}
		// 补齐其余列的原值校验，避免误删已被他人改动的行。
		for col := range in.Columns {
			if col == rowIDCol || indexOfFold(in.Keys, in.Columns[col]) >= 0 {
				continue
			}
			text, isNull := editDMLOriginal(in, row, col)
			if isNull {
				guards = append(guards, editDMLCol(in, col)+" IS NULL")
				continue
			}
			guards = append(guards, editDMLCol(in, col)+" = "+b.bind(text))
		}
		sqlText := "DELETE FROM " + table + " WHERE " + strings.Join(guards, " AND ")
		out = append(out, editTableStatement{Op: "DELETE", RowIndex: row, SQL: sqlText,
			Args: b.result(), DisplaySQL: displayEditSQL(dialect, sqlText, b.args)})
	}

	// UPDATE：有修改且未被删除的原行，行号升序。
	rows := st.sortedModifiedRows()
	for _, row := range rows {
		if row < 0 || row >= st.baseRows {
			continue
		}
		cols := make([]int, 0, len(st.updates))
		for key := range st.updates {
			if key.row == row {
				cols = append(cols, key.col)
			}
		}
		sort.Ints(cols)
		if len(cols) == 0 {
			continue
		}
		b := &editDMLBuilder{dialect: dialect}
		guards, err := editDMLKeyGuard(b, in, row)
		if err != nil {
			return nil, err
		}
		sets := make([]string, 0, len(cols))
		for _, col := range cols {
			if col == rowIDCol {
				continue
			}
			sets = append(sets, editDMLCol(in, col)+" = "+editDMLValue(b, st.updates[editCellKey{row: row, col: col}]))
			text, isNull := editDMLOriginal(in, row, col)
			name := editDMLCol(in, col)
			if isNull {
				guards = append(guards, name+" IS NULL")
			} else {
				guards = append(guards, name+" = "+b.bind(text))
			}
		}
		if len(sets) == 0 {
			continue
		}
		sqlText := "UPDATE " + table + " SET " + strings.Join(sets, ", ") + " WHERE " + strings.Join(guards, " AND ")
		out = append(out, editTableStatement{Op: "UPDATE", RowIndex: row, SQL: sqlText,
			Args: b.result(), DisplaySQL: displayEditSQL(dialect, sqlText, b.args)})
	}

	// INSERT：未提交新增行，保持插入顺序。
	for idx, insert := range st.inserts {
		b := &editDMLBuilder{dialect: dialect}
		names := make([]string, 0, len(insert))
		values := make([]string, 0, len(insert))
		for col := 0; col < len(in.Columns); col++ {
			if col == rowIDCol {
				continue
			}
			value, ok := insert[col]
			if !ok || value.IsNull {
				continue
			}
			names = append(names, editDMLCol(in, col))
			values = append(values, b.bind(value.Text))
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("新增行（第 %d 行）尚未填写任何列，无法提交", st.baseRows+idx+1)
		}
		sqlText := "INSERT INTO " + table + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(values, ", ") + ")"
		out = append(out, editTableStatement{Op: "INSERT", RowIndex: st.baseRows + idx, SQL: sqlText,
			Args: b.result(), DisplaySQL: displayEditSQL(dialect, sqlText, b.args)})
	}
	return out, nil
}

// displayEditSQL 把占位符替换成字面量（仅预览）。
func displayEditSQL(dialect, sqlText string, args []any) string {
	out := sqlText
	for i, v := range args {
		out = strings.Replace(out, editPlaceholder(dialect, i+1), displayLiteral(v), 1)
	}
	return out
}

func displayLiteral(value any) string {
	if value == nil {
		return "NULL"
	}
	text, ok := value.(string)
	if !ok {
		return fmt.Sprintf("%v", value)
	}
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}

// BuildEditTablePreviewSQL 生成人类可读的事务脚本预览。
func BuildEditTablePreviewSQL(in editTableDMLInput) (string, error) {
	stmts, err := BuildEditTableStatements(in)
	if err != nil {
		return "", err
	}
	if len(stmts) == 0 {
		return "", nil
	}
	deletes, updates, inserts := 0, 0, 0
	for _, s := range stmts {
		switch s.Op {
		case "DELETE":
			deletes++
		case "UPDATE":
			updates++
		case "INSERT":
			inserts++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "-- 共 %d 条：删除 %d、更新 %d、新增 %d\n", len(stmts), deletes, updates, inserts)
	b.WriteString("BEGIN;\n")
	for _, s := range stmts {
		b.WriteString(s.DisplaySQL)
		b.WriteString(";\n")
	}
	b.WriteString("COMMIT;\n")
	return b.String(), nil
}

// editPlaceholder 返回方言参数占位符。
func editPlaceholder(dialect string, n int) string {
	switch sqlident.Normalize(dialect) {
	case sqlident.MSSQL:
		return "@p" + itoaSmall(n)
	case sqlident.Oracle:
		return ":" + itoaSmall(n)
	case sqlident.MySQL:
		return "?"
	default:
		return "$" + itoaSmall(n)
	}
}

// editArgsNamed 判断是否需要 sql.Named（MSSQL 的 @pN）。
func editArgsNamed(dialect string) bool { return sqlident.Normalize(dialect) == sqlident.MSSQL }

func sqlNamed(name string, value any) any { return sql.Named(name, value) }

// indexOfFold 按大小写不敏感查列下标。
func indexOfFold(items []string, want string) int {
	for i, item := range items {
		if strings.EqualFold(item, want) {
			return i
		}
	}
	return -1
}
