package sqltext

import (
	"strings"
	"testing"
)

func assertRange(t *testing.T, script string, st Statement, wantText string) {
	t.Helper()
	if st.Text != wantText {
		t.Fatalf("语句文本不符:\n got=%q\nwant=%q", st.Text, wantText)
	}
	if script[st.Start:st.End] != wantText {
		t.Fatalf("偏移不自洽: start=%d end=%d", st.Start, st.End)
	}
	if strings.ContainsAny(st.Text, ";") && wantText == st.Text && strings.HasSuffix(wantText, ";") {
		t.Fatal("语句不应包含结尾分号")
	}
}

func TestSimpleMultiStatement(t *testing.T) {
	script := "SELECT 1;\nSELECT 2;\n"
	stmts := SplitAll(script)
	if len(stmts) != 2 {
		t.Fatalf("应 2 条语句: %+v", stmts)
	}
	assertRange(t, script, stmts[0], "SELECT 1")
	assertRange(t, script, stmts[1], "SELECT 2")
	// 光标定位。
	if st, ok := Locate(script, -1, 0); !ok || st.Text != "SELECT 1" {
		t.Fatalf("光标在开头应取第一条: %+v", st)
	}
	if st, ok := Locate(script, 10, 0); !ok || st.Text != "SELECT 2" {
		t.Fatalf("第二条光标: %+v", st)
	}
	// 光标在末尾空白 → 最后一条。
	if st, ok := Locate(script, len(script), 0); !ok || st.Text != "SELECT 2" {
		t.Fatalf("末尾应取最后一条: %+v", st)
	}
}

func TestSemicolonInsideString(t *testing.T) {
	script := `SELECT ';' AS x; SELECT 2;`
	stmts := SplitAll(script)
	if len(stmts) != 2 || stmts[0].Text != `SELECT ';' AS x` {
		t.Fatalf("字符串内分号不应拆分: %+v", stmts)
	}
}

func TestEscapedQuoteAndEString(t *testing.T) {
	// E'' 中两个反斜杠转义反斜杠本身，随后的引号正常闭合。
	script := "SELECT 'it''s; fine'; SELECT E'a\\\\'; SELECT 2;"
	stmts := SplitAll(script)
	if len(stmts) != 3 {
		t.Fatalf("E'' 转义应保护分号: %+v", stmts)
	}
	if stmts[0].Text != "SELECT 'it''s; fine'" {
		t.Fatalf("'' 转义错误: %+v", stmts[0])
	}
	if stmts[1].Text != "SELECT E'a\\\\'" {
		t.Fatalf("E'' 反斜杠转义错误: %q", stmts[1].Text)
	}
	// E'' 中单个反斜杠转义引号：字符串延续到结尾，分号不拆分。
	script2 := "SELECT E'a\\'; SELECT 2;"
	stmts2 := SplitAll(script2)
	if len(stmts2) != 1 {
		t.Fatalf("转义引号应延续字符串: %+v", stmts2)
	}
}

func TestDoubleQuotedIdentifier(t *testing.T) {
	script := `SELECT "col;name" FROM "表;名"; SELECT 2;`
	stmts := SplitAll(script)
	if len(stmts) != 2 || stmts[0].Text != `SELECT "col;name" FROM "表;名"` {
		t.Fatalf("标识符内分号不应拆分: %+v", stmts)
	}
}

func TestDollarQuotes(t *testing.T) {
	script := `SELECT $$a;b$$ AS x; SELECT $fn$; SELECT 42;$fn$; SELECT 3;`
	stmts := SplitAll(script)
	if len(stmts) != 3 {
		t.Fatalf("dollar quote 应保护分号: %+v", stmts)
	}
	if stmts[0].Text != `SELECT $$a;b$$ AS x` {
		t.Fatalf("$$ 定界错误: %+v", stmts[0])
	}
	if stmts[1].Text != `SELECT $fn$; SELECT 42;$fn$` {
		t.Fatalf("$tag$ 定界错误: %+v", stmts[1])
	}
}

func TestParameterPlaceholderIsNotDollarQuote(t *testing.T) {
	script := "SELECT $1::int, $2::text; SELECT 2;"
	stmts := SplitAll(script)
	if len(stmts) != 2 {
		t.Fatalf("$1 不是 dollar quote: %+v", stmts)
	}
}

func TestComments(t *testing.T) {
	script := "-- 注释; 不拆分\nSELECT 1; /* 块;注释 */ SELECT 2;"
	stmts := SplitAll(script)
	if len(stmts) != 2 {
		t.Fatalf("注释内分号不应拆分: %+v", stmts)
	}
	assertRange(t, script, stmts[0], "SELECT 1")
	assertRange(t, script, stmts[1], "SELECT 2")
	// 光标落在行注释内 → 下一条语句。
	offset := strings.Index(script, "不拆分")
	if st, ok := Locate(script, offset, 0); !ok || st.Text != "SELECT 1" {
		t.Fatalf("注释内光标应取下一条: %+v", st)
	}
}

func TestNestedBlockComment(t *testing.T) {
	script := "SELECT /* 外 /* 内 ; */ 层 */ 1; SELECT 2;"
	stmts := SplitAll(script)
	if len(stmts) != 2 || stmts[0].Text != "SELECT /* 外 /* 内 ; */ 层 */ 1" {
		t.Fatalf("嵌套注释应整体跳过: %+v", stmts)
	}
}

func TestUTF8Offsets(t *testing.T) {
	script := "-- 中文注释\nSELECT '值;分号' AS 中文列;\nSELECT 2;"
	stmts := SplitAll(script)
	if len(stmts) != 2 {
		t.Fatalf("UTF-8 脚本条数错误: %+v", stmts)
	}
	assertRange(t, script, stmts[0], "SELECT '值;分号' AS 中文列")
	assertRange(t, script, stmts[1], "SELECT 2")
	// 光标落在中文列名内。
	offset := strings.Index(script, "中文列")
	if st, ok := Locate(script, offset, 0); !ok || st.Text != "SELECT '值;分号' AS 中文列" {
		t.Fatalf("中文字节内光标定位错误: %+v", st)
	}
	// End 偏移必须是合法 UTF-8 边界。
	for _, st := range stmts {
		if !utf8Boundary(script, st.Start) || !utf8Boundary(script, st.End) {
			t.Fatalf("偏移切开多字节字符: %+v", st)
		}
	}
}

func utf8Boundary(s string, i int) bool {
	if i == 0 || i >= len(s) {
		return true
	}
	return s[i]&0xC0 != 0x80
}

func TestSelectionPriority(t *testing.T) {
	script := "SELECT 1; SELECT 2; SELECT 3;"
	// 选区覆盖第二条。
	start := strings.Index(script, "SELECT 2")
	end := start + len("SELECT 2")
	if st, ok := Locate(script, start, end); !ok || st.Text != "SELECT 2" {
		t.Fatalf("选区应取区内第一条: %+v", st)
	}
	// 选区覆盖一、二条 → 第一条。
	if st, ok := Locate(script, strings.Index(script, "SELECT 1"), end); !ok || st.Text != "SELECT 1" {
		t.Fatalf("跨语句选区应取第一条: %+v", st)
	}
	// 选区只有空白 → 退回光标语义。
	wsStart, _ := 10, 12 // "SELECT 1; 之后"
	if st, ok := Locate(script, wsStart, wsStart+1); !ok || st.Text == "" {
		t.Fatalf("空白选区应退回光标语义: %+v", st)
	}
	// 选区含未完成语句：按片段返回（尾部分号被去除）。
	if st, ok := Locate(script, 22, len(script)); !ok || st.Text != "LECT 3" {
		t.Fatalf("未完成片段应原样返回: %+v", st)
	}
}

func TestCursorBetweenStatements(t *testing.T) {
	script := "SELECT 1;    \n\n  SELECT 2;"
	gap := strings.Index(script, "   ")
	if st, ok := Locate(script, gap, 0); !ok || st.Text != "SELECT 2" {
		t.Fatalf("语句间空白应取下一条: %+v", st)
	}
}

func TestEdgePositions(t *testing.T) {
	// 空脚本。
	if _, ok := Locate("", 0, 0); ok {
		t.Fatal("空脚本应无语句")
	}
	// 纯注释脚本。
	if _, ok := Locate("-- 只有注释\n/* 也是 */", 0, 0); ok {
		t.Fatal("纯注释应无语句")
	}
	// 无分号结尾。
	script := "SELECT 42"
	stmts := SplitAll(script)
	if len(stmts) != 1 || stmts[0].Text != "SELECT 42" {
		t.Fatalf("无分号结尾应成一条: %+v", stmts)
	}
	// 未闭合字符串消费到结尾。
	broken := "SELECT '未闭合; SELECT 2;"
	stmts = SplitAll(broken)
	if len(stmts) != 1 {
		t.Fatalf("未闭合字符串应消费全部: %+v", stmts)
	}
	// 偏移越界收敛到最后一条。
	if st, ok := Locate("SELECT 1;\nSELECT 2;", 10_000, 0); !ok || st.Text != "SELECT 2" {
		t.Fatalf("越界光标应取最后一条: %+v", st)
	}
	if st, ok := Locate("SELECT 1;", -5, 0); !ok || st.Text != "SELECT 1" {
		t.Fatalf("负偏移应取第一条: %+v", st)
	}
}

func TestTrailingWhitespaceAndSemicolonTrimmed(t *testing.T) {
	script := "SELECT 1 ;   \nSELECT 2;"
	stmts := SplitAll(script)
	assertRange(t, script, stmts[0], "SELECT 1")
	if strings.Contains(stmts[0].Text, ";") {
		t.Fatal("结尾分号应被去掉")
	}
}

func TestDiagnoseByteRangesAndStatementCompatibility(t *testing.T) {
	for _, sample := range []struct {
		broken string
		kind   DiagnosticKind
	}{
		{"'中文", UnclosedString},
		{`E'中文\`, UnclosedString},
		{`"中文`, UnclosedIdentifier},
		{"$标签$正文", UnclosedDollarQuote},
		{"/* 注释 /* 内层 */", UnclosedBlockComment},
	} {
		t.Run(sample.broken, func(t *testing.T) {
			prefix := "SELECT '中文';\n"
			script := prefix + sample.broken
			diagnostics := Diagnose(script)
			if len(diagnostics) != 1 || diagnostics[0].Kind != sample.kind ||
				diagnostics[0].Start != len(prefix) || diagnostics[0].End != len(script) {
				t.Fatalf("expected diagnostic for suffix at byte %d, got %+v", len(prefix), diagnostics)
			}
			st, ok := Locate(script, 0, 0)
			if !ok || st.Text != "SELECT '中文'" {
				t.Fatalf("preceding statement changed: %+v (%v)", st, ok)
			}
		})
	}
	if got := Diagnose("SELECT $标签$内容$标签$ /* 已闭合 */"); len(got) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", got)
	}
}
