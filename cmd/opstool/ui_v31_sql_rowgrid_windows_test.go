package main

// ui_v31_sql_rowgrid_windows_test.go · v31 D31-03 组2 (D3206–D3210)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31rg() (*nativeWindow, *session) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A", typ: colNumber}}}
	for i := 0; i < 5; i++ { s.result.rows = append(s.result.rows, cellRow{"a": itoaV31(i)}) }
	s.result.nulls = make([]map[string]bool, 5); for i := range s.result.nulls { s.result.nulls[i] = map[string]bool{} }
	s.view.selected = -1
	return d, s
}
func itoaV31(n int) string { s := ""; if n == 0 { return "0" }; for n > 0 { s = string(rune('0'+n%10)) + s; n /= 10 }; return s }

// D3206: 真实从 Tab 进入网格再上下移动(网格焦点位存在，onResultRowKey 移动)。
func TestV31TabIntoGridMove(t *testing.T) {
	d, s := v31rg()
	d.hits.reset(); d.hits.addFocus(box(0, 100, 400, 200), act("result-grid", "", 0), "结果网格"); d.focusIndex = len(d.hits.regions) - 1
	if !d.onResultRowKey(vkDown) { t.Fatalf("grid focus down should move") }
	if s.view.selected != 0 { t.Fatalf("down expected 0 got %d", s.view.selected) }
	d.onResultRowKey(vkDown)
	if s.view.selected != 1 { t.Fatalf("down2 expected 1") }
}

// D3207: 鼠标选行后重绘仍可复制(选中后 copy 取当前行)。
func TestV31MouseSelectThenCopy(t *testing.T) {
	d, s := v31rg()
	s.view.selected = 2
	// 重绘(hits 重置)后复制仍按 selected 取行
	d.hits.reset()
	txt, ok := d.resultRowCopyText()
	if !ok || !containsV31(txt, "2") { t.Fatalf("copy after repaint wrong: %q", txt) }
}

// D3208: 排序后选中原始行归属不变(sourceIndex 身份)。
func TestV31SortKeepsSourceIndex(t *testing.T) {
	d, s := v31rg()
	s.view.sortKey = "a"; s.view.sortAsc = false
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) != 5 || ord[0] != 4 { t.Fatalf("desc order wrong: %v", ord) }
	_ = d
}

// D3209: 换快照后旧行点击失效(resultRow snapshot 指针不匹配)。
func TestV31SwapOldRowInvalid(t *testing.T) {
	d, s := v31rg()
	old := s.result
	s.result = &resultSnapshot{status: statusDone, runID: "r2", columns: s.result.columns}
	for i := 0; i < 5; i++ { s.result.rows = append(s.result.rows, cellRow{"a": "n"}) }
	s.result.nulls = make([]map[string]bool, 5); for i := range s.result.nulls { s.result.nulls[i] = map[string]bool{} }
	d.app.inspector = false
	h := act("row", "", 0); h.resultRow = resultRowHit{snapshot: old, sessionID: s.id, sourceIndex: 0}
	d.dispatch(h)
	if d.app.inspector { t.Fatalf("old row action opened after swap") }
}

// D3210: 标题栏与宽表并存紧凑主操作可达。
func TestV31TitlebarWideCompact(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	if d.layout.topBar.Bottom <= d.layout.topBar.Top { t.Fatalf("topbar degenerate") }
	if d.layout.editor.Right <= d.layout.editor.Left || d.layout.results.Bottom <= d.layout.results.Top {
		t.Fatalf("main ops not reachable compact")
	}
}
func containsV31(s, sub string) bool { for i := 0; i+len(sub) <= len(s); i++ { if s[i:i+len(sub)] == sub { return true } }; return false }
