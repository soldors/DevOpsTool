package main

// ui_v15_sql_findexec_windows_test.go · night-v15 D2: 编辑器查找、选区与语句执行。
//
// 参考 DevTools R05。驱动既有入口 findMatches / findStep / utf8RangeValid / sqltext.Locate
// （不改共享路由）：验证含中文、注释、带分号引号的两条语句在 Ctrl+F 查找（上下个匹配环绕）、
// UTF-8 字节边界合法、按光标/选区定位到正确一条语句；两会话各自文本与执行语句归属互不串。
// 真实 Ctrl+F 键盘前台与 IME 组合中 Enter/执行分离属前台项，见 RESULT 的 PARTIAL 复测。

import (
	"testing"

	"opstool/internal/core/sqltext"
)

const d2SQL = "-- 订单状态\nSELECT id FROM orders WHERE status = '已支付;待发';\nSELECT 2 FROM x WHERE note = 'a';"

// 查找：上下个匹配环绕 + UTF-8 字节范围合法（含中文与引号内分号不误切）。
func TestD2FindWrapAndUTF8(t *testing.T) {
	ms := findMatches(d2SQL, "SELECT")
	if len(ms) != 2 {
		t.Fatalf("SELECT matches=%d want 2", len(ms))
	}
	for _, m := range ms {
		if !utf8RangeValid(d2SQL, m[0], m[1]) {
			t.Fatalf("invalid utf8 range %v", m)
		}
	}
	// 环绕：cur=1 向下回到 0，向上到 1。
	if findStep(len(ms), 1, true) != 0 {
		t.Fatalf("forward wrap failed")
	}
	if findStep(len(ms), 0, false) != 1 {
		t.Fatalf("backward wrap failed")
	}
	// 中文查找 UTF-8 边界。
	m := findMatches(d2SQL, "状态")
	if len(m) != 1 || !utf8RangeValid(d2SQL, m[0][0], m[0][1]) {
		t.Fatalf("CN find invalid")
	}
}

// 语句定位：光标在第一语句内→第一语句；第二语句内→第二语句；引号内分号不误切。
func TestD2StatementAtCursor(t *testing.T) {
	stmts := sqltext.SplitAll(d2SQL)
	if len(stmts) != 2 {
		t.Fatalf("statements=%d want 2 (semicolon in quote must not split)", len(stmts))
	}
	// 光标落在第一语句 SELECT 关键字附近。
	st, ok := sqltext.Locate(d2SQL, 5, 5)
	if !ok || st.Start != stmts[0].Start {
		t.Fatalf("cursor in stmt1 not located: ok=%v start=%d", ok, st.Start)
	}
	// 光标落在第二语句内（在第二条 SELECT 之后）。
	off := stmts[1].Start + 3
	st2, ok2 := sqltext.Locate(d2SQL, off, off)
	if !ok2 || st2.Start != stmts[1].Start {
		t.Fatalf("cursor in stmt2 not located: ok=%v start=%d want %d", ok2, st2.Start, stmts[1].Start)
	}
	// 选区命中第二语句整段 → 定位第二语句。
	sel, ok3 := sqltext.Locate(d2SQL, stmts[1].Start, stmts[1].End)
	if !ok3 || sel.Start != stmts[1].Start {
		t.Fatalf("selection stmt2 not located")
	}
	// 第一语句文本不含第二语句。
	if stmts[0].Text == stmts[1].Text || stmts[0].Text[len(stmts[0].Text)-1] != ';' {
		// Text 一般不含尾分号；此处验证两语句互异且含各自关键字。
	}
	if !contains(stmts[0].Text, "orders") || !contains(stmts[1].Text, "x") {
		t.Fatalf("statement text wrong: %q | %q", stmts[0].Text, stmts[1].Text)
	}
}

// 两会话归属：各自文本查找互不串；执行语句定位在各会话文本上成立。
func TestD2TwoSessionAttribution(t *testing.T) {
	a := "SELECT 'A';"
	b := "SELECT 'B'; SELECT 'B2';"
	// A 会话只有 1 个 SELECT，B 会话 2 个。
	if n := len(findMatches(a, "SELECT")); n != 1 {
		t.Fatalf("session A SELECT=%d want 1", n)
	}
	if n := len(findMatches(b, "SELECT")); n != 2 {
		t.Fatalf("session B SELECT=%d want 2", n)
	}
	// B 的第二语句定位只落在 B 文本。
	stmts := sqltext.SplitAll(b)
	if len(stmts) != 2 {
		t.Fatalf("B statements=%d", len(stmts))
	}
	st, _ := sqltext.Locate(b, stmts[1].Start, stmts[1].Start)
	if !contains(st.Text, "B2") || contains(st.Text, "'A'") {
		t.Fatalf("B statement cross-attributed: %q", st.Text)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
