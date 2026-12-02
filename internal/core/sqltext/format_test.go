package sqltext

// 格式化器验收：字面量/注释/dollar quote/方括号标识符必须原样保留；
// 不闭合结构返回错误（调用方保留原文）。

import (
	"strings"
	"testing"
)

func TestFormatUppercasesKeywordsAndBreaksClauses(t *testing.T) {
	got, err := FormatSQL("select id, name from users where id = 1")
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	want := "SELECT id, name\nFROM users\nWHERE id = 1"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestFormatPreservesStringSemicolonsAndComments(t *testing.T) {
	in := "select 'a;b--c' as v -- 行注释 ; 保留\nfrom t /* 块注释 ; select */ where x = 'it''s'"
	got, err := FormatSQL(in)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	for _, want := range []string{"'a;b--c'", "-- 行注释 ; 保留", "/* 块注释 ; select */", "'it''s'"} {
		if !strings.Contains(got, want) {
			t.Fatalf("literal %q lost in:\n%s", want, got)
		}
	}
	if strings.Count(got, "SELECT") != 1 || !strings.Contains(got, "FROM t") {
		t.Fatalf("unexpected formatting:\n%s", got)
	}
}

func TestFormatPreservesDollarQuote(t *testing.T) {
	in := "select $tag$ select ; from $tag$ as body from t"
	got, err := FormatSQL(in)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !strings.Contains(got, "$tag$ select ; from $tag$") {
		t.Fatalf("dollar quote changed:\n%s", got)
	}
}

func TestFormatPreservesBracketIdentifiers(t *testing.T) {
	in := "select [订单] from [dbo].[Order.Detail]]] where [col] = 1"
	got, err := FormatSQLRange(in, 0, len(in), FormatSQLServer)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	for _, want := range []string{"[订单]", "[dbo]", "[Order.Detail]]]", "[col]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("bracket ident %q lost:\n%s", want, got)
		}
	}
}

func TestFormatKeepsChineseIdentifiers(t *testing.T) {
	got, err := FormatSQL("select 金额, 数量 from 订单 where 状态 = '已支付'")
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	for _, want := range []string{"金额", "数量", "订单", "'已支付'"} {
		if !strings.Contains(got, want) {
			t.Fatalf("identifier %q lost:\n%s", want, got)
		}
	}
}

func TestFormatSplitsStatements(t *testing.T) {
	got, err := FormatSQL("select 1; select 2;")
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !strings.Contains(got, ";\n\nSELECT 2") {
		t.Fatalf("statements not separated:\n%q", got)
	}
}

func TestFormatRejectsUnterminated(t *testing.T) {
	for _, in := range []string{
		"select 'unterminated",
		"select /* open",
		"select $$ open",
		"select [open",
		"select (1",
		"select )",
	} {
		if _, err := FormatSQL(in); err == nil {
			t.Fatalf("expected error for %q", in)
		}
	}
}

func TestFormatIndentsParenthesizedLines(t *testing.T) {
	got, err := FormatSQL("select * from t where id in (select id from u)")
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !strings.Contains(got, "(SELECT") {
		t.Fatalf("nested select malformed:\n%s", got)
	}
}

func TestFormatRetainsParametersEscapesAndCRLF(t *testing.T) {
	in := `select $1, E'it\'s', ARRAY[1,2], 1e-3 /* outer /* inner */ from */` + "\r\n" + "from t where id = $2"
	got, err := FormatSQL(in)
	want := `SELECT $1, E'it\'s', ARRAY[1,2], 1e-3 /* outer /* inner */ from */` + "\r\nFROM t\r\nWHERE id = $2"
	if err != nil || got != want {
		t.Fatalf("wanted %q, got %q, %v", want, got, err)
	}
}

func TestFormatRejectsPartialTokenSelections(t *testing.T) {
	in := "select 'select 字符', \"from\""
	for _, fragment := range []string{"select 字符", "from", "elect"} {
		start := strings.Index(in, fragment)
		if _, err := FormatSQLRange(in, start, start+len(fragment), FormatPostgres); err == nil {
			t.Fatalf("partial token %q was accepted", fragment)
		}
	}
}

func TestFormatPreservesSQLServerIdentifierCaseAndBatchSeparators(t *testing.T) {
	in := "select @Offset, [From], dbo.Top from [T]\r\nGO\r\nselect N'汉字'"
	got, err := FormatSQLRange(in, 0, len(in), FormatSQLServer)
	if err != nil || got != "SELECT @Offset, [From], dbo.Top\r\nFROM [T]\r\nGO\r\nSELECT N'汉字'" {
		t.Fatalf("got %q, %v", got, err)
	}
}
