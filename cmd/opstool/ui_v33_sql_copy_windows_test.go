package main

// ui_v33_sql_copy_windows_test.go · v33 D33-03 复制入口（D3706–D3710）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v33copyWin(t *testing.T) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "nul", label: "空值"}, {key: "txt", label: "文本"}, {key: "dec", label: "Decimal"}},
		rows: []cellRow{
			{"nul": "", "txt": "甲𝕏😀", "dec": "12345678901234567890.123456789"},
			{"nul": "x", "txt": "乙", "dec": "-0.000001"},
		}}
	s.result.nulls = []map[string]bool{{"nul": true}, {}}
	s.view.selected = 0
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

// D3706: NULL 与空串的显示与原值独立区分。
func TestV33CopyNullVsEmpty(t *testing.T) {
	_, s, dc := v33copyWin(t)
	defer freeDC(0, dc)
	// NULL
	if v, isNull := cellOriginal(s.result, 0, "nul"); !isNull || v != "NULL" {
		t.Fatalf("null original=%q flag=%v", v, isNull)
	}
	// 空串：无 null 标记
	s.result.nulls[0] = map[string]bool{}
	v, isNull := cellOriginal(s.result, 0, "nul")
	if isNull || v != "" {
		t.Fatalf("empty original=%q flag=%v", v, isNull)
	}
	// 整行以 \t 连接且 NULL 与空串位置可辨
	s.result.nulls[0] = map[string]bool{"nul": true}
	row := rowOriginal(s.result, 0, s.result.columns)
	parts := strings.Split(row, "\t")
	if len(parts) != 3 || parts[0] != "NULL" || parts[1] != "甲𝕏😀" {
		t.Fatalf("row=%q", row)
	}
}

// D3707: 中文复合字符（代理对）原值完整。
func TestV33CopyCJKSurrogate(t *testing.T) {
	d, s, dc := v33copyWin(t)
	defer freeDC(0, dc)
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	var got string
	clipboardWriter = func(owner uintptr, text string) bool { got = text; return true }
	if !d.copyResultRowAction() {
		t.Fatalf("copy failed")
	}
	if !strings.Contains(got, "甲𝕏😀") {
		t.Fatalf("surrogate lost: %q", got)
	}
	_ = s
}

// D3708: Decimal 高精度原值不被浮点化。
func TestV33CopyDecimal(t *testing.T) {
	_, s, dc := v33copyWin(t)
	defer freeDC(0, dc)
	v, isNull := cellOriginal(s.result, 0, "dec")
	if isNull || v != "12345678901234567890.123456789" {
		t.Fatalf("decimal=%q", v)
	}
	v2, _ := cellOriginal(s.result, 1, "dec")
	if v2 != "-0.000001" {
		t.Fatalf("small decimal=%q", v2)
	}
}

// D3709: 行切换后复制取当前选中行。
func TestV33CopyAfterRowSwitch(t *testing.T) {
	d, s, dc := v33copyWin(t)
	defer freeDC(0, dc)
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	var got []string
	clipboardWriter = func(owner uintptr, text string) bool { got = append(got, text); return true }
	if !d.copyResultRowAction() {
		t.Fatalf("first copy failed")
	}
	s.view.selected = 1
	if !d.copyResultRowAction() {
		t.Fatalf("second copy failed")
	}
	if len(got) != 2 {
		t.Fatalf("writes=%d", len(got))
	}
	if !strings.Contains(got[0], "甲") || !strings.Contains(got[1], "乙") {
		t.Fatalf("copies=%q", got)
	}
}

// D3710: 剪贴板失败后可立即重试成功。
func TestV33CopyRetryAfterFail(t *testing.T) {
	d, _, dc := v33copyWin(t)
	defer freeDC(0, dc)
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	clipboardWriter = func(owner uintptr, text string) bool { return false }
	if d.copyResultRowAction() {
		t.Fatalf("expected failure")
	}
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	if !d.copyResultRowAction() || writes != 1 {
		t.Fatalf("retry writes=%d", writes)
	}
}

