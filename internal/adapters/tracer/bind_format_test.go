package tracer

import "testing"

func TestFormatSQLWithParamsLiterals(t *testing.T) {
	sql := "SELECT * FROM emp WHERE ename = :name AND empno = :empno AND mgr = :mgr AND hired = :hired AND comm = :comm AND cur = :cur AND x = :num AND y = :flt"
	params := []Param{
		{Name: ":name", Type: "VARCHAR2", Value: "O'Brien"},
		{Name: "empno", Type: "NUMBER", Value: "7369"},
		{Name: ":mgr", Type: "INT", Value: "7902"},
		{Name: ":hired", Type: "DATE", Value: "2024-01-02 03:04:05"},
		{Name: ":comm", Type: "NUMBER", Value: "<NULL>"},
		{Name: ":cur", Type: "CURSOR", Value: "<CURSOR>"},
		{Name: ":num", Type: "FLOAT", Value: "123.45"},
		{Name: ":flt", Type: "BDOUBLE", Value: "-1.5e2"},
	}
	want := "SELECT * FROM emp WHERE ename = 'O''Brien' AND empno = 7369 AND mgr = 7902 AND hired = TO_DATE('2024-01-02 03:04:05', 'YYYY-MM-DD HH24:MI:SS') AND comm = NULL AND cur = :cur /* OUT CURSOR */ AND x = 123.45 AND y = -1.5e2"
	if got := FormatSQLWithParams(sql, params); got != want {
		t.Fatalf("literal expansion mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestFormatSQLWithParamsRespectsLexicalBoundaries(t *testing.T) {
	sql := "SELECT ':p_dept_id' AS lit, :p_dept_id AS real, :p_id_ext AS ext, :p_id AS id /* :p_id */ -- :p_dept_id\nFROM t WHERE x = 'it''s :p_id' AND y = \"a:p_id\""
	params := []Param{
		{Name: "P_DEPT_ID", Type: "STRING", Value: "D'S"},
		{Name: ":p_id", Type: "NUMBER", Value: "7"},
		{Name: "p_id_ext", Type: "INT", Value: "8"},
	}
	want := "SELECT ':p_dept_id' AS lit, 'D''S' AS real, 8 AS ext, 7 AS id /* :p_id */ -- :p_dept_id\nFROM t WHERE x = 'it''s :p_id' AND y = \"a:p_id\""
	if got := FormatSQLWithParams(sql, params); got != want {
		t.Fatalf("lexical replacement mismatch:\n got: %s\nwant: %s", got, want)
	}
	// A shorter parameter name must never consume only a prefix of a longer placeholder.
	got := FormatSQLWithParams("SELECT :p_id, :p_id_ext FROM dual", []Param{{Name: "p_id", Type: "INT", Value: "7"}})
	if got != "SELECT 7, :p_id_ext FROM dual" {
		t.Fatalf("prefix placeholder was partially replaced: %q", got)
	}
}

func TestFormatSQLWithParamsPlaceholders(t *testing.T) {
	params := []Param{
		{Name: ":lob", Type: "CLOB", Value: "<LOB>"},
		{Name: ":unk", Type: "DTY_999", Value: "<dty=999, len=8>"},
		{Name: ":bad", Type: "CHAR", Value: "<无法读取>"},
		{Name: ":ts", Type: "TIMESTAMP", Value: "2024-01-02 03:04:05"},
	}
	sql := "SELECT :lob, :unk, :bad, :ts, :1, :p_id, :p_id FROM dual"
	params = append(params, Param{Name: "1", Type: "INT", Value: "42"}, Param{Name: "p_id", Type: "NUMBER", Value: "9"})
	want := "SELECT :lob /* LOB */, :unk /* dty=999, len=8 */, :bad /* 无法读取 */, TO_TIMESTAMP('2024-01-02 03:04:05', 'YYYY-MM-DD HH24:MI:SS'), 42, 9, 9 FROM dual"
	if got := FormatSQLWithParams(sql, params); got != want {
		t.Fatalf("placeholder expansion mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestFormatSQLWithParamsNoParamsOrNoMatch(t *testing.T) {
	original := "select :missing, ':p' /* :p */ from dual"
	if got := FormatSQLWithParams(original, nil); got != original {
		t.Fatalf("empty params must return original: %q", got)
	}
	if got := FormatSQLWithParams(original, []Param{}); got != original {
		t.Fatalf("zero params must return original: %q", got)
	}
	if got := FormatSQLWithParams(original, []Param{{Name: ":p", Type: "STRING", Value: "x"}}); got != original {
		t.Fatalf("unmatched/lexical placeholder changed: %q", got)
	}
}

func TestFormatSQLWithParamsQQuoteAndComments(t *testing.T) {
	sql := "SELECT q'[it's :p_id]' FROM dual -- :p_id\n/* :p_id */ WHERE id = :p_id"
	got := FormatSQLWithParams(sql, []Param{{Name: "p_id", Type: "NUMBER", Value: "7"}})
	want := "SELECT q'[it's :p_id]' FROM dual -- :p_id\n/* :p_id */ WHERE id = 7"
	if got != want {
		t.Fatalf("q-quote/comment protection mismatch: %q", got)
	}
}
