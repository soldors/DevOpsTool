package sqlident

import (
	"strings"
	"testing"
)

// safe_update_peerreview_test.go · 联审 S3 回归：WHERE 永真式绕过与前导零字面量。

func TestWhereRejectsAllTopLevelOrTrueBranches(t *testing.T) {
	rejected := []string{
		"1=1 OR id=2",
		"TRUE OR id=1",
		"id=1/**/OR/**/1=1",
		"id=1 OR(1=1)",
		"id=1 OR 2=2",
		"id=1--x\nOR 1=1",
		"id = 1 OR NOT FALSE",
		"TRUE",
		"(TRUE)",
		"1 = 1",
	}
	for _, where := range rejected {
		if err := ValidateSafeWhereClause(where); err == nil {
			t.Fatalf("must reject always-true WHERE: %q", where)
		}
	}
	// 正常条件必须放行（含字符串里的 1=1 / TRUE）。
	allowed := []string{
		"id = 1",
		"id = 1 AND note = '1=1'",
		"status = 'TRUE'",
		"id = 1 AND (tenant = 2 OR tenant = 3)",
		"created_at >= '2026-01-01'",
		"code = '00123'",
	}
	for _, where := range allowed {
		if err := ValidateSafeWhereClause(where); err != nil {
			t.Fatalf("must allow normal WHERE %q: %v", where, err)
		}
	}
}

func TestWhereLiteralKeepsLeadingZeros(t *testing.T) {
	quoted := []string{"00123", "-00123", "00", "0123.5"}
	for _, v := range quoted {
		lit, err := safeUpdateLiteral(v)
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		if !strings.HasPrefix(lit, "'") || !strings.HasSuffix(lit, "'") {
			t.Fatalf("%q must be quoted to keep leading zeros, got %q", v, lit)
		}
	}
	numeric := []string{"0", "-42", "0.25", "-0.5", "3.14"}
	for _, v := range numeric {
		lit, err := safeUpdateLiteral(v)
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		if lit != v {
			t.Fatalf("%q must stay numeric, got %q", v, lit)
		}
	}
	// UpdateQuery / BuildSafeUpdateSQL 生成语句同样保留前导零。
	sql, err := UpdateQuery("postgres", "public", "users", "id = 1",
		[]SafeUpdateSet{{Column: "phone", Value: "00123"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "'00123'") || strings.Contains(sql, "= 00123") {
		t.Fatalf("UpdateQuery lost leading zeros: %s", sql)
	}
	built, err := BuildSafeUpdateSQL(SafeUpdateSpec{Dialect: "postgres", Schema: "public", Table: "users",
		Where: "id = 1", Sets: []SafeUpdateSet{{Column: "n", Value: "007"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(built, "'007'") {
		t.Fatalf("BuildSafeUpdateSQL lost leading zeros: %s", built)
	}
}
