package sqlident

import (
	"strings"
	"testing"
)

func TestSplitGOBatches(t *testing.T) {
	script := "CREATE TABLE t(a int);\nGO\nINSERT INTO t VALUES (1);\nGO\n-- GO in comment\nSELECT 'GO' AS s;\n/* GO */\nGO\nSELECT 2;"
	batches := SplitBatches(MSSQL, script)
	if len(batches) != 4 {
		t.Fatalf("批次数=%d: %#v", len(batches), batches)
	}
	if !strings.Contains(batches[2], "'GO'") || !strings.Contains(batches[2], "comment") {
		t.Fatalf("字符串/注释内 GO 被错误切分: %q", batches[2])
	}
	pg := SplitBatches(Postgres, "SELECT 1; SELECT ';' AS s; -- ;\nSELECT 2;")
	if len(pg) != 3 {
		t.Fatalf("PG 分号切分=%d %#v", len(pg), pg)
	}
}

func TestNormalizeCreateAlter(t *testing.T) {
	pg := NormalizeCreateAlter(Postgres, "-- head\nCREATE FUNCTION f() RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql;")
	if !strings.Contains(pg, "CREATE OR REPLACE FUNCTION") {
		t.Fatalf("pg=%q", pg)
	}
	ms := NormalizeCreateAlter(MSSQL, "  /* c */ create procedure dbo.p as select 1")
	if !strings.Contains(strings.ToUpper(ms), "CREATE OR ALTER PROCEDURE") {
		t.Fatalf("mssql=%q", ms)
	}
}

func TestCallTemplate(t *testing.T) {
	sql := CallTemplate(MSSQL, "dbo", "p", []Param{{Name: "@start_date", Type: "varchar(20)"}, {Name: "@id", Type: "int", Output: true}}, true)
	if !strings.Contains(sql, "DECLARE @p_start_date varchar(20)") || !strings.Contains(sql, "EXEC [dbo].[p]") || !strings.Contains(sql, "@id = @p_id") {
		t.Fatalf("call=%q", sql)
	}
	pg := CallTemplate(Postgres, "public", "f", []Param{{Name: "a", Type: "int"}}, false)
	if !strings.Contains(pg, `SELECT "public"."f"(/* a int */ NULL);`) {
		t.Fatalf("pg call=%q", pg)
	}
}

func TestDecodeScriptEncodings(t *testing.T) {
	utf8Text := "SELECT '中文';"
	if got, enc := DecodeScript([]byte(utf8Text)); got != utf8Text || enc != "UTF-8" {
		t.Fatalf("utf8=%q %s", got, enc)
	}
	gbk, err := simplifiedchineseBytes("SELECT '中文';")
	if err != nil {
		t.Skip(err)
	}
	got, enc := DecodeScript(gbk)
	if got != utf8Text || enc != "GB18030" {
		t.Fatalf("gbk=%q %s", got, enc)
	}
	bom := append([]byte{0xEF, 0xBB, 0xBF}, []byte(utf8Text)...)
	if got, enc := DecodeScript(bom); got != utf8Text || enc != "UTF-8 BOM" {
		t.Fatalf("bom=%q %s", got, enc)
	}
}

func TestSearchAndMonitorSQL(t *testing.T) {
	for _, d := range []string{MSSQL, Postgres, MySQL, Oracle} {
		if sql := SearchSQL(d, "visit_no", true, true, true, false); sql == "" {
			t.Fatalf("%s search empty", d)
		}
		if sql := ServerStatusSQL(d); sql == "" {
			t.Fatalf("%s status empty", d)
		}
		if sql := SessionListSQL(d); sql == "" {
			t.Fatalf("%s sessions empty", d)
		}
		if sql := TableSpaceSQL(d); sql == "" {
			t.Fatalf("%s tablespace empty", d)
		}
		if sql := DependencySQL(d, "dbo", "t", true); sql == "" {
			t.Fatalf("%s deps empty", d)
		}
	}
}

func TestDictionaryFormatting(t *testing.T) {
	rows := []DictionaryColumn{{Table: "t", Column: "中文", Type: "varchar(20)", Nullable: "NOT NULL", Default: "''", Comment: "说明,含逗号"}}
	csv := FormatDictionaryCSV(rows)
	if !strings.HasPrefix(csv, "\ufeff") || !strings.Contains(csv, `"说明,含逗号"`) {
		t.Fatalf("csv=%q", csv)
	}
	md := FormatDictionaryMarkdown(rows)
	if !strings.Contains(md, "| t | 中文 | varchar(20) |") {
		t.Fatalf("md=%q", md)
	}
}

func TestSearchSQLMSSQLQualifiedNameHasNoSpace(t *testing.T) {
	sql := SearchSQL(MSSQL, "orders", true, false, false, false)
	if strings.Contains(sql, "' .'") || !strings.Contains(sql, "s.name+'.'+o.name AS qualified") {
		t.Fatalf("mssql qualified name malformed: %s", sql)
	}
}

func TestTableSpaceSQLSplitsDataIndexUnused(t *testing.T) {
	mssql := TableSpaceSQL(MSSQL)
	for _, col := range []string{"data_mb", "index_mb", "unused_mb"} {
		if !strings.Contains(mssql, col) {
			t.Fatalf("mssql tablespace missing %s: %s", col, mssql)
		}
	}
	pg := TableSpaceSQL(Postgres)
	for _, col := range []string{"data_mb", "index_mb"} {
		if !strings.Contains(pg, col) {
			t.Fatalf("postgres tablespace missing %s: %s", col, pg)
		}
	}
}

func TestSearchSQLCarriesStableIdentity(t *testing.T) {
	mssql := SearchSQL(MSSQL, "orders", true, true, true, false)
	for _, want := range []string{"database_name", "schema_name", "object_name", "parent_name", "object_id"} {
		if !strings.Contains(mssql, want) {
			t.Fatalf("mssql search missing %s: %s", want, mssql)
		}
	}
	pg := SearchSQL(Postgres, "orders", true, true, true, false)
	for _, want := range []string{"current_database()", "table_schema", "table_name", "p.oid"} {
		if !strings.Contains(pg, want) {
			t.Fatalf("postgres search missing %s: %s", want, pg)
		}
	}
}
