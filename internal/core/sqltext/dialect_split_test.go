package sqltext

import (
	"strings"
	"testing"
)

func TestOracleSplitTrimsTailSemicolonAndKeepsPLSQL(t *testing.T) {
	stmts := SplitSQLStatements("SELECT 1 FROM DUAL; SELECT 2 FROM DUAL;", "oracle")
	if len(stmts) != 2 || stmts[0].Text != "SELECT 1 FROM DUAL" || stmts[1].Text != "SELECT 2 FROM DUAL" {
		t.Fatalf("oracle ordinary split=%+v", stmts)
	}
	script := "BEGIN\n  NULL;\nEND;\n/\nSELECT 3 FROM DUAL;"
	stmts = SplitSQLStatements(script, "oracle")
	if len(stmts) != 2 || !strings.Contains(stmts[0].Text, "END;") || strings.Contains(stmts[0].Text, "\n/") ||
		stmts[1].Text != "SELECT 3 FROM DUAL" {
		t.Fatalf("oracle plsql split=%+v", stmts)
	}
	div := "BEGIN\n  x := 10 / 2;\nEND;\n/"
	if stmts = SplitSQLStatements(div, "oracle"); len(stmts) != 1 || !strings.Contains(stmts[0].Text, "10 / 2;") {
		t.Fatalf("oracle division split=%+v", stmts)
	}
}

func TestMySQLSplitCommentsBackticksAndEscapes(t *testing.T) {
	script := "# comment; ignored\nSELECT `a;b` FROM t; SELECT 'a\\'b';"
	stmts := SplitSQLStatements(script, "mysql")
	if len(stmts) != 2 || !strings.Contains(stmts[0].Text, "`a;b`") || !strings.Contains(stmts[1].Text, `a\'b`) {
		t.Fatalf("mysql split=%+v", stmts)
	}
}

func TestReadOnlyDialectClassification(t *testing.T) {
	for _, sql := range []string{"SELECT 1", "SHOW TABLES", "EXPLAIN SELECT 1", "DESCRIBE t"} {
		if err := ValidateReadOnlyDialect(sql, "mysql"); err != nil {
			t.Fatalf("mysql read-only false positive %q: %v", sql, err)
		}
	}
	for _, sql := range []string{"REPLACE INTO t VALUES (1)", "LOAD DATA INFILE 'x' INTO TABLE t", "LOCK TABLES t WRITE", "CALL p()", "HANDLER t OPEN"} {
		if err := ValidateReadOnlyDialect(sql, "mysql"); err == nil {
			t.Fatalf("mysql write not rejected: %q", sql)
		}
	}
	for _, sql := range []string{"SELECT 1 FROM DUAL", "SHOW USER"} {
		if err := ValidateReadOnlyDialect(sql, "oracle"); err != nil {
			t.Fatalf("oracle read-only false positive %q: %v", sql, err)
		}
	}
	for _, sql := range []string{"MERGE INTO t USING s ON (1=1)", "BEGIN NULL; END;", "TRUNCATE TABLE t", "ALTER SESSION SET CURRENT_SCHEMA=x", "FLASHBACK TABLE t TO BEFORE DROP"} {
		if err := ValidateReadOnlyDialect(sql, "oracle"); err == nil {
			t.Fatalf("oracle write not rejected: %q", sql)
		}
	}
}
