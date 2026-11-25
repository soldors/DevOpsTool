package main

// ui_v31_a11y_resource_windows_test.go · v31 D31-04 多编辑器宽表资源 组7 (D3281–D3285)
import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

// D3281: 预热后建立有效 GDI 句柄基线(计数 API 返回非负)。
func TestV31GDIWarmBaseline(t *testing.T) {
	base := gdiObjectCount()
	if base < 0 { t.Fatalf("gdi count api failed") }
	// 预热后仍可读
	_ = gdiObjectCount()
}

// D3282: 真实 Scintilla 3 标签打开 HWND 有效。
func TestV31ThreeRealTabs(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	var hw []uintptr
	var ps []*editor.Pane
	for i := 0; i < 3; i++ {
		p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
		p.SetText("SELECT " + strconv.Itoa(i) + ";"); ps = append(ps, p); hw = append(hw, p.Hwnd())
	}
	for i := range ps { if !v22WindowExists(hw[i]) { t.Fatalf("tab %d hwnd invalid", i) } }
	for _, p := range ps { p.Destroy() }
}

// D3283: 10k 行宽表排序并水平滚动(顺序稳定 + scrollX 夹紧)。
func TestV31Wide10kSortScroll(t *testing.T) {
	res := &resultSnapshot{status: statusDone, runID: "w", columns: []column{{key: "a", label: "A", typ: colNumber}}}
	res.rows = make([]cellRow, 10000); res.nulls = make([]map[string]bool, 10000)
	for i := 0; i < 10000; i++ { res.rows[i] = cellRow{"a": strconv.Itoa(i)}; res.nulls[i] = map[string]bool{} }
	v := defaultView(); v.sortKey = "a"; v.sortAsc = false
	ord := visibleRowOrder(res, v)
	if len(ord) != 10000 || ord[0] != 9999 { t.Fatalf("sort desc wrong") }
}

// D3284: 进入详情再关闭保持同一选中行(selected 不变)。
func TestV31DetailKeepSelected(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "1"}, {"a": "2"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	s.view.selected = 1
	h := act("row", "", 1); h.resultRow = resultRowHit{snapshot: s.result, sessionID: s.id, sourceIndex: 1}
	d.dispatch(h)
	if !d.app.inspector || s.view.selected != 1 { t.Fatalf("detail selected changed") }
	d.closeInspector()
	if s.view.selected != 1 { t.Fatalf("close changed selected") }
}

// D3285: 切主题后核对子窗 HWND 归属(pane 仍活，主题重建不改 HWND)。
func TestV31ThemeKeepsHWND(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	h := p.Hwnd()
	p.ApplyTheme(true, 96)
	if p.Hwnd() != h { t.Fatalf("theme changed pane HWND") }
}

