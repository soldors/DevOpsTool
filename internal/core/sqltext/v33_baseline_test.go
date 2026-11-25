package sqltext

import (
	"strings"
	"testing"
)

func v33MeasureLocate(t *testing.T, script string, start, end int, want string) float64 {
	t.Helper()
	statement, ok := Locate(script, start, end)
	if !ok || statement.Text != want {
		t.Fatalf("baseline locate = %+v, %v, want %q", statement, ok, want)
	}
	return testing.AllocsPerRun(100, func() {
		got, found := Locate(script, start, end)
		if !found || got != statement {
			t.Fatalf("unstable locate output: %+v, %v", got, found)
		}
	})
}

func TestV33C3441Baseline(t *testing.T) {
	t.Run("C3441", func(t *testing.T) {
		script := "SELECT 1;"
		allocs := v33MeasureLocate(t, script, 0, 0, "SELECT 1")
		t.Logf("short bytes=%d allocations_per_run=%.2f", len(script), allocs)
	})
	t.Run("C3442", func(t *testing.T) {
		script := "SELECT id,\n       label\nFROM servers\nWHERE id > 10;"
		allocs := v33MeasureLocate(t, script, strings.Index(script, "label"), strings.Index(script, "label"), script[:strings.Index(script, ";")])
		t.Logf("multiline bytes=%d allocations_per_run=%.2f", len(script), allocs)
	})
	t.Run("C3443", func(t *testing.T) {
		script := "/* " + strings.Repeat("注释;", 1024) + " */ SELECT 1;"
		allocs := v33MeasureLocate(t, script, 0, 0, "SELECT 1")
		t.Logf("long_comment bytes=%d allocations_per_run=%.2f", len(script), allocs)
	})
	t.Run("C3444", func(t *testing.T) {
		script := "SELECT '中文'; SELECT '😀'; SELECT $标签$甲;乙$标签$;"
		start := strings.Index(script, "SELECT '😀'")
		allocs := v33MeasureLocate(t, script, start, start, "SELECT '😀'")
		if statements := SplitAll(script); len(statements) != 3 {
			t.Fatalf("CJK statement count = %d", len(statements))
		}
		t.Logf("cjk_statements=3 bytes=%d allocations_per_run=%.2f", len(script), allocs)
	})
	t.Run("C3445", func(t *testing.T) {
		script := "SELECT '中';"
		allocs := v33MeasureLocate(t, script, 4096, 8192, "SELECT '中'")
		t.Logf("stale_selection bytes=%d allocations_per_run=%.2f", len(script), allocs)
	})
}
