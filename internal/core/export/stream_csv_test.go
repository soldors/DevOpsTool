package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 写语句/多语句/PL/SQL/过程 硬拦截。
func TestValidateStreamExportSQL_Blocks(t *testing.T) {
	cases := []struct{ sql, dialect string }{
		{"DELETE FROM t", "postgres"},
		{"UPDATE t SET a=1", "mysql"},
		{"SELECT 1; DELETE FROM t", "postgres"},
		{"CREATE TABLE x(a int)", "mssql"},
		{"BEGIN proc_x(); END;", "oracle"},
		{"INSERT INTO t VALUES(1)", "postgres"},
		{"DROP TABLE t", "postgres"},
		{"", "postgres"},
	}
	for _, tc := range cases {
		if err := ValidateStreamExportSQL(tc.sql, tc.dialect); err == nil {
			t.Fatalf("expected block for %q (%s)", tc.sql, tc.dialect)
		} else if _, ok := err.(*StreamExportError); !ok {
			t.Fatalf("expected StreamExportError, got %T", err)
		}
	}
}

func TestValidateStreamExportSQL_AllowsSelect(t *testing.T) {
	cases := []struct{ sql, dialect string }{
		{"SELECT * FROM t", "postgres"},
		{"select a,b from t where x=1", "mysql"},
		{"SELECT COUNT(1) FROM s.t", "mssql"},
		{"SELECT 1 FROM DUAL", "oracle"},
	}
	for _, tc := range cases {
		if err := ValidateStreamExportSQL(tc.sql, tc.dialect); err != nil {
			t.Fatalf("should allow %q (%s): %v", tc.sql, tc.dialect, err)
		}
	}
}

// Mock 50,000 行宽表流式导出：验 UTF-8 BOM、行数、RFC4180 转义、零 .part 残留。
func TestStreamExportCSV_LargeWithEscaping(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "out.csv")
	const total = 50000
	source := func(onRow func(cols []string, row []string) error) (int, error) {
		cols := []string{"id", "name", "note", "amount"}
		count := 0
		for i := 0; i < total; i++ {
			row := []string{
				pad(i),
				"name with, comma " + pad(i),
				`note with "quote" and , comma`,
				"12345.67",
			}
			if err := onRow(cols, row); err != nil {
				return count, err
			}
			count++
		}
		return count, nil
	}
	res, err := StreamExportCSV(context.Background(), target, source, StreamExportOptions{IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != total {
		t.Fatalf("rows=%d want %d", res.Rows, total)
	}
	// 无 .part 残留。
	if _, err := os.Stat(target + ".part"); !os.IsNotExist(err) {
		t.Fatalf(".part should be removed: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	// UTF-8 BOM。
	if len(data) < 3 || data[0] != 0xEF || data[1] != 0xBB || data[2] != 0xBF {
		t.Fatalf("missing UTF-8 BOM")
	}
	// 行数 = 表头 1 + 数据 total。
	lines := strings.Count(string(data), "\n")
	if lines < total+1 {
		t.Fatalf("csv lines=%d want >= %d", lines, total+1)
	}
	// RFC 4180 转义：含双引号字段被双写并加引号。
	if !strings.Contains(string(data), `"note with ""quote"" and , comma"`) {
		t.Fatalf("RFC4180 escaping not applied")
	}
}

func pad(i int) string { return strings.Repeat("x", 4) + itoa(i) }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// 中途 cancel 立即中止并清理 .part。
func TestStreamExportCSV_CancelCleansPartial(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "cancel.csv")
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	source := func(onRow func(cols []string, row []string) error) (int, error) {
		cols := []string{"a", "b"}
		for {
			n++
			if n > 100 {
				cancel()
			}
			if err := onRow(cols, []string{"1", "2"}); err != nil {
				return n, err
			}
			if n > 100000 {
				break
			}
		}
		return n, nil
	}
	_, err := StreamExportCSV(ctx, target, source, StreamExportOptions{IncludeHeader: true})
	if err == nil {
		t.Fatal("expected cancel error")
	}
	if _, statErr := os.Stat(target + ".part"); !os.IsNotExist(statErr) {
		t.Fatalf(".part must be cleaned on cancel")
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Fatalf("final target must not exist on cancel")
	}
}

// 数据源返回错误：清理 .part。
func TestStreamExportCSV_SourceErrorCleans(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "err.csv")
	source := func(onRow func(cols []string, row []string) error) (int, error) {
		if err := onRow([]string{"a"}, []string{"1"}); err != nil {
			return 0, err
		}
		return 0, errors.New("boom")
	}
	if _, err := StreamExportCSV(context.Background(), target, source, StreamExportOptions{}); err == nil {
		t.Fatal("expected source error")
	}
	if _, e := os.Stat(target + ".part"); !os.IsNotExist(e) {
		t.Fatal(".part must be removed on source error")
	}
}
