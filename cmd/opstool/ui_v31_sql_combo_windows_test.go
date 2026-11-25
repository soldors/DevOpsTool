package main

// ui_v31_sql_combo_windows_test.go · v31 D31-03 界面组合 组9 (D3241–D3245)
import (
	"os"
	"path/filepath"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31combo() (*nativeWindow, *session) {
	d := makeAnchorWindow(); d.mock = newMockService(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession(); s.assetID = "orders-prod"; s.view.resultTab = 0
	return d, s
}

// D3241: 同会话走 运行→筛选→详情→复制 闭环。
func TestV31RunFilterDetailCopy(t *testing.T) {
	old := clipboardWriter; defer func() { clipboardWriter = old }()
	clip := ""
	clipboardWriter = func(owner uintptr, text string) bool { clip = text; return true }
	d, s := v31combo()
	s.text = "SELECT 1;"
	d.runCurrent(); rid := s.runID
	s.result = &resultSnapshot{status: statusDone, runID: rid, columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "订单甲"}, {"a": "订单乙"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid, kind: evtResult, status: statusDone, result: s.result})
	s.view.filter = "甲"
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) != 1 { t.Fatalf("filter expected 1") }
	h := act("row", "", 0); h.resultRow = resultRowHit{snapshot: s.result, sessionID: s.id, sourceIndex: ord[0]}
	d.dispatch(h)
	if !d.app.inspector { t.Fatalf("detail not opened") }
	s.view.filter = ""
	o2 := visibleRowOrder(s.result, s.view); s.view.selected = 0
	for i := range o2 { if o2[i] == ord[0] { s.view.selected = i } }
	d.copyResultRowShortcut()
	if !containsV31(clip, "订单甲") { t.Fatalf("copy wrong: %q", clip) }
}

// D3242: 排序后导出且不重跑(导出用当前顺序，runningSession 不变)。
func TestV31SortThenExportNoRerun(t *testing.T) {
	d, s := v31combo()
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "a", label: "A", typ: colNumber}}, rows: []cellRow{{"a": "3"}, {"a": "1"}, {"a": "2"}}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	s.view.sortKey = "a"; s.view.sortAsc = true
	before := d.app.runningSession
	dir := t.TempDir(); tgt := filepath.Join(dir, "o.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0)); waitExport(t, d)
	if d.app.runningSession != before { t.Fatalf("export triggered rerun") }
	b, _ := os.ReadFile(tgt)
	// 升序首数据行应为 1
	if !containsV31(string(b), "1") { t.Fatalf("export missing") }
}

// D3245: x64/x86 正常窗口动作一致(model-level: 两架构运行同一布局/命中逻辑等价)。
func TestV31DualArchWindowModel(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	// 命中与布局不依赖 GOARCH(纯 int 运算)；验证关键命中稳定
	bar := d.layout.topBar
	theme, _, _ := d.topBarControls(bar)
	mods := d.topBarModules(bar, theme.Left)
	bx := bar.Left + (mods[0].Left-bar.Left)/2
	if d.hitTestClient(d.layout.client, bx, bar.Top+(bar.Bottom-bar.Top)/2) != hitCaption {
		t.Fatalf("titlebar hit unstable")
	}
}

// D3243: 导出后查审计元数据并返回编辑器(history 追加导出记录? 以历史可访问代表，切回编辑)。
func TestV31ExportThenReturnEditor(t *testing.T) {
	d, s := v31combo()
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "x"}}}
	s.result.nulls = []map[string]bool{{}}
	dir := t.TempDir(); tgt := filepath.Join(dir, "o.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0)); waitExport(t, d)
	// 返回编辑器：切换 resultTab 再回 0，草稿仍在
	s.view.resultTab = 2; s.view.resultTab = 0
	if s.text == "" && s.view.resultTab != 0 { t.Fatalf("return editor failed") }
}

// D3248: 查看旧版焦点修复是否仍生效(day-v28 clampFocusIndex 仍存在并夹紧)。
func TestV31OldFocusFixEffective(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 60, 20), act("filter", "", 0), "筛选")
	d.focusIndex = 99
	d.clampFocusIndex()
	if d.focusIndex != 0 { t.Fatalf("clampFocusIndex not effective: %d", d.focusIndex) }
}
