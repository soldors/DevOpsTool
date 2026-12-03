package sqlident

import (
	"strings"
	"testing"
)

func TestMySQLAndOracleQuotingAndPreview(t *testing.T) {
	if got := QuoteIdent("mysql", "a`b"); got != "`a``b`" {
		t.Fatalf("mysql quote=%q", got)
	}
	if got := QuoteIdent("oracle", `a"b`); got != `"a""b"` {
		t.Fatalf("oracle quote=%q", got)
	}
	if sql := PreviewSQL("oracle", "SCOTT", "EMP", 100); !strings.Contains(sql, `"SCOTT"."EMP"`) ||
		!strings.Contains(sql, "ROWNUM <= 100") {
		t.Fatalf("oracle preview=%q", sql)
	}
	if sql := PreviewSQL("mysql", "db", "t", 100); sql != "SELECT * FROM `db`.`t` LIMIT 100;" {
		t.Fatalf("mysql preview=%q", sql)
	}
	if sql := CreateTableTemplateSQL("oracle", "SCOTT", "EMP"); !strings.Contains(sql, "VARCHAR2") ||
		!strings.Contains(sql, "SYSTIMESTAMP") {
		t.Fatalf("oracle table template=%q", sql)
	}
	if ProbeSQL("oracle") != "SELECT 1 FROM DUAL" {
		t.Fatalf("probe=%q", ProbeSQL("oracle"))
	}
}
