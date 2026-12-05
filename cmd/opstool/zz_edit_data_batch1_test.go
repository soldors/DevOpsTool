package main

// zz_edit_data_batch1_test.go · 「编辑数据」第 1 批回归：
// 菜单入口、单表判定器矩阵、四方言初始 SQL、SQL 窗格折叠布局。

import (
	"strings"
	"testing"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// ① 表右键：同时具备「编辑数据」与「按条件批量更新…」，且编辑数据在前。
func TestTableMenuHasEditDataAndBatchUpdate(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	node := &explorerNode{id: "t1", asset: "pg1", label: "biz_visit",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders",
			Schema: "public", Name: "biz_visit"}}
	items := d.explorerMenuItems(s, node)
	editIdx, batchIdx := -1, -1
	for i, it := range items {
		switch it.kind {
		case "edit-data-node":
			editIdx = i
			if it.label != "编辑数据" {
				t.Fatalf("edit entry label=%q", it.label)
			}
		case "safe-update-node":
			batchIdx = i
			if it.label != "按条件批量更新…" {
				t.Fatalf("batch entry label=%q", it.label)
			}
		}
	}
	if editIdx < 0 || batchIdx < 0 {
		t.Fatalf("missing menu entries: edit=%d batch=%d", editIdx, batchIdx)
	}
	if editIdx > batchIdx {
		t.Fatalf("编辑数据 must appear above 按条件批量更新… (edit=%d batch=%d)", editIdx, batchIdx)
	}
}

// ② 判定器矩阵：放行场景与全部降级场景（含注释/字符串中的 JOIN 不误判）。
func TestEditTableValidatorMatrix(t *testing.T) {
	const schema, table = "public", "biz_visit"
	keys := []string{"id"}
	cols := []string{"id", "name", "amount"}
	cases := []struct {
		name    string
		sql     string
		dialect string
		keys    []string
		rowID   bool
		locked  bool
		cols    []string
		ok      bool
		reason  string // 期望原因包含的子串
	}{
		{name: "plain", sql: `SELECT * FROM "public"."biz_visit"`, dialect: sqlident.Postgres, keys: keys, cols: cols, ok: true},
		{name: "where-order", sql: `SELECT * FROM public.biz_visit WHERE name = 'x' ORDER BY id`, dialect: sqlident.Postgres, keys: keys, cols: cols, ok: true},
		{name: "trailing-semicolon", sql: `SELECT * FROM biz_visit;`, dialect: sqlident.Postgres, keys: keys, cols: cols, ok: true},
		{name: "mssql-brackets", sql: `SELECT * FROM [public].[biz_visit] WHERE [name] = 'a'`, dialect: sqlident.MSSQL, keys: keys, cols: cols, ok: true},
		{name: "mysql-backticks", sql: "SELECT * FROM `public`.`biz_visit`", dialect: sqlident.MySQL, keys: keys, cols: cols, ok: true},
		{name: "oracle-rowid", sql: `SELECT t.ROWID AS "__OPSTOOL_ROWID__", t.* FROM "public"."biz_visit" t`, dialect: sqlident.Oracle, rowID: true, cols: append([]string{"__OPSTOOL_ROWID__"}, cols...), ok: true},
		{name: "comment-join", sql: "SELECT * FROM biz_visit -- JOIN x\nWHERE id = 1", dialect: sqlident.Postgres, keys: keys, cols: cols, ok: true},
		{name: "string-join", sql: `SELECT * FROM biz_visit WHERE name = 'a JOIN b'`, dialect: sqlident.Postgres, keys: keys, cols: cols, ok: true},
		{name: "block-comment", sql: "/* JOIN union */ SELECT * FROM biz_visit", dialect: sqlident.Postgres, keys: keys, cols: cols, ok: true},
		{name: "join", sql: `SELECT * FROM biz_visit b JOIN other o ON o.id = b.id`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "JOIN"},
		{name: "union", sql: `SELECT * FROM biz_visit UNION SELECT * FROM other`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "UNION"},
		{name: "group-by", sql: `SELECT id, COUNT(*) FROM biz_visit GROUP BY id`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "GROUP"},
		{name: "distinct", sql: `SELECT DISTINCT id FROM biz_visit`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "DISTINCT"},
		{name: "having", sql: `SELECT id FROM biz_visit GROUP BY id HAVING COUNT(*) > 1`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "GROUP"},
		{name: "subquery", sql: `SELECT * FROM (SELECT * FROM biz_visit) x`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "子查询"},
		{name: "other-table", sql: `SELECT * FROM other_table`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "不一致"},
		{name: "other-schema", sql: `SELECT * FROM "other"."biz_visit"`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "Schema"},
		{name: "missing-key", sql: `SELECT name FROM biz_visit`, dialect: sqlident.Postgres, keys: keys, cols: []string{"name"}, reason: "缺少主键列 `id`"},
		{name: "no-key-table", sql: `SELECT * FROM biz_visit`, dialect: sqlident.Postgres, reason: "无主键"},
		{name: "forced-locked", sql: `SELECT * FROM biz_visit`, dialect: sqlident.Postgres, keys: keys, cols: cols, locked: true, reason: "强制锁定只读"},
		{name: "not-select", sql: `UPDATE biz_visit SET name='x'`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "SELECT"},
		{name: "multi-statement", sql: `SELECT * FROM biz_visit; DROP TABLE biz_visit`, dialect: sqlident.Postgres, keys: keys, cols: cols, reason: "SELECT"},
	}
	for _, tc := range cases {
		got := editTableValidateSelect(tc.sql, tc.dialect, schema, table, tc.keys, tc.rowID, tc.locked, tc.cols)
		if got.OK != tc.ok {
			t.Fatalf("%s: ok=%v want %v (reason=%q)", tc.name, got.OK, tc.ok, got.Reason)
		}
		if !tc.ok && tc.reason != "" && !strings.Contains(got.Reason, tc.reason) {
			t.Fatalf("%s: reason=%q want contains %q", tc.name, got.Reason, tc.reason)
		}
	}
}

// ③ 四方言初始 SQL：无 TOP/LIMIT/FETCH、无尾分号；Oracle 无主键带 ROWID。
func TestEditTableInitialSQLPerDialect(t *testing.T) {
	cases := []struct{ dialect, schema, table string }{
		{sqlident.Postgres, "public", "biz_visit"},
		{sqlident.MSSQL, "dbo", "biz_visit"},
		{sqlident.MySQL, "shop", "biz_visit"},
		{sqlident.Oracle, "SC", "BIZ_VISIT"},
	}
	for _, tc := range cases {
		sql := editTableInitialSQL(tc.dialect, tc.schema, tc.table, false)
		upper := strings.ToUpper(sql)
		for _, bad := range []string{"TOP ", "LIMIT ", "FETCH FIRST", "ROWNUM"} {
			if strings.Contains(upper, bad) {
				t.Fatalf("%s initial SQL must not hardcode %q: %q", tc.dialect, bad, sql)
			}
		}
		if strings.HasSuffix(strings.TrimSpace(sql), ";") {
			t.Fatalf("%s initial SQL must not end with semicolon: %q", tc.dialect, sql)
		}
		if !strings.Contains(upper, "SELECT") || !strings.Contains(upper, "FROM") {
			t.Fatalf("%s initial SQL malformed: %q", tc.dialect, sql)
		}
	}
	// Oracle 无主键：附带 ROWID 定位列。
	oracleRowID := editTableInitialSQL(sqlident.Oracle, "SC", "BIZ_VISIT", true)
	if !strings.Contains(strings.ToUpper(oracleRowID), "ROWID") ||
		!strings.Contains(oracleRowID, `"__OPSTOOL_ROWID__"`) {
		t.Fatalf("oracle rowid SQL=%q", oracleRowID)
	}
	if strings.HasSuffix(strings.TrimSpace(oracleRowID), ";") {
		t.Fatalf("oracle rowid SQL must not end with semicolon: %q", oracleRowID)
	}
	// 判定器应放行该 ROWID 查询。
	verdict := editTableValidateSelect(strings.ReplaceAll(strings.ReplaceAll(oracleRowID, `"SC"`, `"public"`), `"BIZ_VISIT"`, `"biz_visit"`),
		sqlident.Oracle, "public", "biz_visit", nil, true, false, []string{"__OPSTOOL_ROWID__", "id"})
	if !verdict.OK {
		t.Fatalf("rowid select should be editable: %q", verdict.Reason)
	}
}

// ④ 布局：编辑标签默认紧凑 SQL 窗格；折叠后编辑器高度归零、结果区上扩；96/144 DPI 不重叠。
func TestEditTableSQLPaneCollapseLayout(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		d.app.module = moduleSQL
		s := &session{id: 1, name: "[编辑] t", view: defaultView()}
		s.editTable = &editTableState{binding: editTableBinding{Table: "t", Schema: "public",
			Dialect: sqlident.Postgres, PKColumns: []string{"id"}}, started: true}
		d.app.sessions = []*session{s}
		d.app.active = 0

		l := d.computeLayout(box(0, 0, d.px(1280), d.px(860)))
		compact := d.px(editTableSQLCompactHeight)
		editorH := l.editor.Bottom - l.editor.Top
		if editorH <= 0 || editorH > compact+d.px(2) {
			t.Fatalf("dpi=%d compact editor height=%d want <= %d", dpi, editorH, compact)
		}
		resultsBefore := l.results.Top

		// 折叠：编辑器归零，结果区上移。
		d.toggleEditTableSQL(s)
		l2 := d.computeLayout(box(0, 0, d.px(1280), d.px(860)))
		if h := l2.editor.Bottom - l2.editor.Top; h != 0 {
			t.Fatalf("dpi=%d collapsed editor height=%d want 0", dpi, h)
		}
		if l2.results.Top >= resultsBefore {
			t.Fatalf("dpi=%d results must grow upward after collapse: before=%d after=%d",
				dpi, resultsBefore, l2.results.Top)
		}
		if l2.results.Top < l2.editor.Bottom {
			t.Fatalf("dpi=%d results overlaps editor: %+v vs %+v", dpi, l2.results, l2.editor)
		}

		// 展开：恢复紧凑高度。
		d.toggleEditTableSQL(s)
		l3 := d.computeLayout(box(0, 0, d.px(1280), d.px(860)))
		if h := l3.editor.Bottom - l3.editor.Top; h <= 0 || h > compact+d.px(2) {
			t.Fatalf("dpi=%d expanded editor height=%d", dpi, h)
		}
		if l3.results.Top < l3.editor.Bottom {
			t.Fatalf("dpi=%d results overlaps editor after expand", dpi)
		}
		d.painter.release()
	}
}

// ⑤ 操作条几何：单行内各控件互不重叠，且动作组在右侧。
func TestEditTableBarGeometryNoOverlap(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		bar := box(0, 0, d.px(980), d.px(36))
		geo := editTableBarGeometry(d.px, bar)
		rects := []struct {
			name string
			r    wapiRect
		}{
			{"badge", wapiRect(geo.badge)}, {"locator", wapiRect(geo.locator)},
			{"rows", wapiRect(geo.rows)}, {"run", wapiRect(geo.run)}, {"toggle", wapiRect(geo.toggle)},
		}
		for _, action := range geo.actions {
			rects = append(rects, struct {
				name string
				r    wapiRect
			}{"action", wapiRect(action)})
		}
		for i := 0; i < len(rects); i++ {
			for j := i + 1; j < len(rects); j++ {
				if overlap := rectIntersectArea(rects[i].r, rects[j].r); overlap > 0 {
					t.Fatalf("dpi=%d bar widgets overlap: %s vs %s", dpi, rects[i].name, rects[j].name)
				}
			}
			if rects[i].r.Left < bar.Left || rects[i].r.Right > bar.Right {
				t.Fatalf("dpi=%d %s escapes bar: %+v", dpi, rects[i].name, rects[i].r)
			}
		}
	}
}

// wapiRect 是本文件内部使用的别名，避免与测试文件的导入冲突。
type wapiRect = struct {
	Left, Top, Right, Bottom int32
}

func rectIntersectArea(a, b wapiRect) int64 {
	l := max32(a.Left, b.Left)
	t := max32(a.Top, b.Top)
	r := min32(a.Right, b.Right)
	bo := min32(a.Bottom, b.Bottom)
	if r <= l || bo <= t {
		return 0
	}
	return int64(r-l) * int64(bo-t)
}
