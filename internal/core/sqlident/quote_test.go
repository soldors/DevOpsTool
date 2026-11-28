package sqlident

import (
	"strings"
	"testing"
)

func TestQuoteIdentDialects(t *testing.T) {
	cases := []struct {
		dialect, name, want string
	}{
		{MSSQL, "1681874198_2_1_All_2026-10-14_2", "[1681874198_2_1_All_2026-10-14_2]"},
		{MSSQL, "a]b", "[a]]b]"},
		{Postgres, `a"b`, `"a""b"`},
		{MySQL, "a`b", "`a``b`"},
		{Oracle, "交易时间", `"交易时间"`},
		{MSSQL, "交易时间", "[交易时间]"},
	}
	for _, tc := range cases {
		if got := QuoteIdent(tc.dialect, tc.name); got != tc.want {
			t.Fatalf("%s %q => %q want %q", tc.dialect, tc.name, got, tc.want)
		}
	}
}

func TestQuoteQualified(t *testing.T) {
	if got := QuoteQualified(MSSQL, "dbo", "biz_visit_info"); got != "[dbo].[biz_visit_info]" {
		t.Fatalf("mssql qualified=%q", got)
	}
	if got := QuoteQualified(Postgres, "public", "t"); got != `"public"."t"` {
		t.Fatalf("pg qualified=%q", got)
	}
	if got := QuoteQualified(MySQL, "", "t"); got != "`t`" {
		t.Fatalf("mysql unqualified=%q", got)
	}
}

func TestTemplates(t *testing.T) {
	if got := PreviewSQL(MSSQL, "dbo", "1681874198_2_1_All_2026-10-14_2", 100); got != "SELECT TOP (100) * FROM [dbo].[1681874198_2_1_All_2026-10-14_2];" {
		t.Fatalf("mssql preview=%q", got)
	}
	if got := PreviewSQL(Postgres, "public", "t", 100); got != `SELECT * FROM "public"."t" LIMIT 100;` {
		t.Fatalf("pg preview=%q", got)
	}
	if got := GroupCountSQL(MSSQL, "dbo", "t", "交易时间", 1000); !strings.Contains(got, "[交易时间]") || !strings.Contains(got, "ORDER BY cnt DESC") {
		t.Fatalf("group=%q", got)
	}
	up := UpdateTemplateSQL(MSSQL, "dbo", "t", []string{"交易时间"})
	if !strings.Contains(up, "WHERE 1 = 0") || !strings.Contains(up, "TODO") {
		t.Fatalf("update template unsafe: %q", up)
	}
	del := DeleteTemplateSQL(Postgres, "public", "t")
	if !strings.Contains(del, "WHERE 1 = 0") {
		t.Fatalf("delete template unsafe: %q", del)
	}
	if got := PreviewSQL(MySQL, "db", "t", 100); got != "SELECT * FROM `db`.`t` LIMIT 100;" {
		t.Fatalf("mysql preview=%q", got)
	}
	if got := PreviewSQL(Oracle, "SCHEMA", "TABLE_NAME", 100); !strings.Contains(got, `FETCH FIRST 100 ROWS ONLY`) {
		t.Fatalf("oracle preview=%q", got)
	}
	sel := SelectAllColumnsSQL(MSSQL, "dbo", "t", []string{"交易时间", "ID"})
	if !strings.Contains(sel, "[交易时间], [ID]") {
		t.Fatalf("select all=%q", sel)
	}
	ins := InsertTemplateSQL(MSSQL, "dbo", "t", []string{"ID"})
	if !strings.Contains(ins, "INSERT INTO [dbo].[t]") || !strings.Contains(ins, "[ID]") {
		t.Fatalf("insert=%q", ins)
	}
}
