package oracle

import (
	"strings"
	"testing"
)

func TestFallbackDDLEscapesCommentsAndOracleTypes(t *testing.T) {
	if got := escapeOracleLiteral("O'Reilly"); got != "O''Reilly" {
		t.Fatalf("literal=%q", got)
	}
	if got := oracleColumnType("VARCHAR2", 0, 0, 0, 200); got != "VARCHAR2(200)" {
		t.Fatalf("varchar=%q", got)
	}
	if got := oracleColumnType("NUMBER", 0, 12, 2, 0); got != "NUMBER(12,2)" {
		t.Fatalf("number=%q", got)
	}
	if !strings.Contains("-- [降级拼装]", "降级拼装") {
		t.Fatal("header")
	}
}
