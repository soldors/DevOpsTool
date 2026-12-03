package sqltext

import "testing"

func TestLocateSQLStatementDialects(t *testing.T) {
	script := "BEGIN\n  NULL;\nEND;\n/\nSELECT 1 FROM DUAL;\nSELECT 2 FROM DUAL;"
	st, ok := LocateSQLStatement(script, 8, "oracle")
	if !ok || st.Text != "BEGIN\n  NULL;\nEND;" {
		t.Fatalf("oracle plsql locate=%+v ok=%v", st, ok)
	}
	st, ok = LocateSQLStatement(script, len(script), "oracle")
	if !ok || st.Text != "SELECT 2 FROM DUAL" {
		t.Fatalf("oracle last locate=%+v ok=%v", st, ok)
	}
	stmts := SplitSQLStatements("SELECT 1 FROM DUAL; SELECT 2 FROM DUAL;", "oracle")
	if len(stmts) != 2 || len(StatementTexts(stmts)) != 2 {
		t.Fatalf("oracle split=%+v", stmts)
	}
}
