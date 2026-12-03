package sqlident

import (
	"strings"
	"testing"
)

func TestValidateSafeWhereClause(t *testing.T) {
	blocked := []string{
		"",
		"   ",
		"-- just a comment",
		"/* only comment */",
		"1=1",
		"1 = 1",
		"0=0",
		"true",
		"TRUE",
		"'a'='a'",
		"id=1 OR 1=1",
		"x = 1 or true",
		"a=1 OR 0=0",
		"id=1; DROP TABLE users",
		"id=1; DELETE FROM t",
		"name='x' TRUNCATE foo",
		"1=1 EXEC proc",
		"a\nGO\nb",
	}
	for _, w := range blocked {
		if err := ValidateSafeWhereClause(w); err == nil {
			t.Fatalf("should block WHERE %q", w)
		}
	}
	allowed := []string{
		"id = 1",
		"id = 1 AND name = 'x'",
		"note = '1=1'",    // 字符串字面量内部合法
		"status = 'true'", // 字符串字面量
		"a = 'a'",         // 单列等于字符串
		"created_at > '2024-01-01'",
		"id IN (1,2,3)",
		"user_id = 42 AND region = 'CN' AND deleted = 0",
	}
	for _, w := range allowed {
		if err := ValidateSafeWhereClause(w); err != nil {
			t.Fatalf("should allow WHERE %q: %v", w, err)
		}
	}
}

func TestBuildSafeUpdateSQL(t *testing.T) {
	sql, err := BuildSafeUpdateSQL(SafeUpdateSpec{
		Dialect: "postgres", Schema: "public", Table: "users",
		Sets:  []SafeUpdateSet{{Column: "name", Value: "O'Brien"}, {Column: "note", Null: true}, {Column: "age", Value: "30"}},
		Where: "id = 7",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"BEGIN TRANSACTION;", `UPDATE "public"."users"`, `"name" = 'O''Brien'`, `"note" = NULL`, `"age" = 30`, "WHERE id = 7"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("missing %q in:\n%s", want, sql)
		}
	}
}

func TestBuildSafeUpdateSQL_Oracle(t *testing.T) {
	sql, err := BuildSafeUpdateSQL(SafeUpdateSpec{
		Dialect: "oracle", Schema: "HR", Table: "EMP",
		Sets: []SafeUpdateSet{{Column: "SAL", Value: "1000"}}, Where: "EMPNO = 7369",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"BEGIN", `UPDATE "HR"."EMP"`, `"SAL" = 1000`, "COMMIT;", "END;"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("missing %q in:\n%s", want, sql)
		}
	}
}

func TestBuildSafeUpdateSQL_RejectsUnsafe(t *testing.T) {
	if _, err := BuildSafeUpdateSQL(SafeUpdateSpec{Dialect: "postgres", Table: "t", Sets: []SafeUpdateSet{{Column: "a", Value: "1"}}, Where: "1=1"}); err == nil {
		t.Fatal("should reject 1=1")
	}
	if _, err := BuildSafeUpdateSQL(SafeUpdateSpec{Dialect: "postgres", Table: "t", Where: "id=1"}); err == nil {
		t.Fatal("should reject empty SET")
	}
}

func TestCountAndUpdateQuery(t *testing.T) {
	if q := CountQuery("mssql", "dbo", "T", "id = 1"); !strings.Contains(q, "SELECT COUNT(1) FROM [dbo].[T] WHERE id = 1") {
		t.Fatalf("count query wrong: %s", q)
	}
	u, err := UpdateQuery("mysql", "shop", "orders", "id = 5", []SafeUpdateSet{{Column: "amt", Value: "9.5"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u, "UPDATE `shop`.`orders` SET `amt` = 9.5 WHERE id = 5") {
		t.Fatalf("update query wrong: %s", u)
	}
}

func TestDecideSafeUpdateCommit(t *testing.T) {
	if ok, err := DecideSafeUpdateCommit(3, 3); !ok || err != nil {
		t.Fatal("equal counts should commit")
	}
	if ok, err := DecideSafeUpdateCommit(3, 4); ok || err == nil {
		t.Fatal("mismatch must not commit and must error (rollback)")
	}
	if ok, err := DecideSafeUpdateCommit(5, 0); ok || err == nil {
		t.Fatal("zero-affected mismatch should rollback")
	}
}
