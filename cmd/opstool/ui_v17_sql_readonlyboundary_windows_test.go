package main

// ui_v17_sql_readonlyboundary_windows_test.go · night-v17 D8: SQL 只读下的复合语句边界。
//
// 参考 DevTools R05。驱动既有入口 sqltext.SplitAll/Locate + runCurrent 选择校验（不改共享）：
// 含注释、带引号分号、dollar-quote、多语句的脚本按边界正确切分/定位；编辑器选区命中“单条语句”
// 才允许执行（多语句/跨语句选区被拒「请选择一条 SQL 语句后再运行」）；区分编辑器选区定位与
// 数据库强制只读（后者由 LOOPBACK TestLiveLoopbackWriteDenied 证明）。

import (
	"testing"

	"opstool/internal/core/sqltext"
)

const d8Script = `-- 头注释; 不是分隔
SELECT 1; -- 行注释
SELECT 'a;b' AS s; /* 块;注释 */ SELECT $$x;y$$ AS d;`

// 边界切分：注释/引号内分号/dollar-quote 内分号不误切。
func TestD8StatementBoundaries(t *testing.T) {
	stmts := sqltext.SplitAll(d8Script)
	if len(stmts) != 3 {
		t.Fatalf("statements=%d want 3 (comment/quoted/dollar semicolons must not split)", len(stmts))
	}
	// 第 2 条含引号内分号 'a;b'。
	if !containsStr(stmts[1].Text, "'a;b'") {
		t.Fatalf("quoted semicolon stmt wrong: %q", stmts[1].Text)
	}
	// 第 3 条含 dollar-quote 内分号 $$x;y$$。
	if !containsStr(stmts[2].Text, "$$x;y$$") {
		t.Fatalf("dollar-quote stmt wrong: %q", stmts[2].Text)
	}
}

// 选择单条语句 → SplitAll(sel)==1（允许执行）；多语句选区 → ≠1（拒绝）。
func TestD8SelectionSingleVsMulti(t *testing.T) {
	stmts := sqltext.SplitAll(d8Script)
	// 选中第 2 条整段 → 单语句。
	sel := d8Script[stmts[1].Start:stmts[1].End]
	if n := len(sqltext.SplitAll(sel)); n != 1 {
		t.Fatalf("single-stmt selection split into %d", n)
	}
	// 选中第 1..3 条（跨多条）→ 多语句，应被 runCurrent 拒绝。
	span := d8Script[stmts[0].Start:stmts[2].End]
	if n := len(sqltext.SplitAll(span)); n < 2 {
		t.Fatalf("multi-stmt selection split into %d (<2)", n)
	}
}

// 光标定位：落在第 1/2/3 条内分别 Locate 到对应语句（编辑器选区定位口径）。
func TestD8LocateByCursor(t *testing.T) {
	stmts := sqltext.SplitAll(d8Script)
	for i, st := range stmts {
		off := st.Start + 1
		if off >= st.End {
			continue
		}
		got, ok := sqltext.Locate(d8Script, off, off)
		if !ok || got.Start != stmts[i].Start {
			t.Fatalf("cursor in stmt %d located wrong: ok=%v start=%d want %d", i, ok, got.Start, stmts[i].Start)
		}
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
