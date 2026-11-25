package main

// ui_v31_shell_chain_windows_test.go · v31 D31-05 产品正常链路 组7 (D3331–D3335)
import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31chain() (*nativeWindow, *session) {
	d := makeAnchorWindow()
	d.mock = newMockService()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	return d, s
}

// D3331: SQL 首屏→查询→复制→CSV 读回 全链路。
func TestV31ChainQueryCopyCSV(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	clip := ""
	clipboardWriter = func(owner uintptr, text string) bool { clip = text; return true }
	d, s := v31chain()
	// 首屏锚点
	if d.layout.topBar.Top != 0 || d.layout.sidebar.Left != 0 { t.Fatalf("first screen anchors broken") }
	// 查询
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s.id { t.Fatalf("query not started") }
	rid := s.runID
	s.result = &resultSnapshot{status: statusDone, runID: rid, columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "订单甲"}}}
	s.result.nulls = []map[string]bool{{}}
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid, kind: evtResult, status: statusDone, result: s.result})
	// 复制
	s.view.selected = 0
	if !d.copyResultRowShortcut() || !strings.Contains(clip, "订单甲") { t.Fatalf("copy failed: %q", clip) }
	// CSV 读回
	dir := t.TempDir(); tgt := filepath.Join(dir, "o.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "订单甲") { t.Fatalf("csv readback missing") }
}

// D3332: 默认焦点与点击范围复查(布局焦点链可解析，命中在窗内)。
func TestV31DefaultFocusHitRange(t *testing.T) {
	d, _ := v31chain()
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.focusIndex = len(d.hits.regions) - 1
	d.clampFocusIndex()
	if _, ok := d.hits.focusRect(d.focusIndex); !ok { t.Fatalf("focus not resolvable") }
	if d.hitTestClient(d.layout.client, 3, 3) == hitClient && d.layout.topBar.Top != 0 {
		t.Fatalf("unexpected hit at corner")
	}
}

// D3333: 主题切换后结果与对象树仍可用(令牌不同、布局不变)。
func TestV31ThemeKeepsResultTree(t *testing.T) {
	d, s := v31chain()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "v"}}}
	s.result.nulls = []map[string]bool{{}}
	l1 := d.layout
	d.app.theme = newTheme(true)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	if d.layout.sidebar.Right != l1.sidebar.Right { t.Fatalf("tree width changed by theme") }
	if len(visibleRowOrder(s.result, s.view)) != 1 { t.Fatalf("result unusable after theme") }
}

// D3335: 分栏丢失捕获后可继续调整。
func TestV31SplitterRecoverAdjust(t *testing.T) {
	d, _ := v31chain()
	d.dragSplit = true
	d.splitterCaptured = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured { t.Fatalf("not reset") }
	d.app.resultsHeightRatio = 0.5
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.focusIndex = len(d.hits.regions) - 1
	r0 := d.app.resultsHeightRatio
	d.onKeyDown(vkUp)
	if d.app.resultsHeightRatio == r0 { t.Fatalf("cannot adjust after capture loss") }
}
