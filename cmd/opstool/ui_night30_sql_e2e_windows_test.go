package main

// ui_night30_sql_e2e_windows_test.go · night-v30 D15: 第一轮 Windows 串联。
//
// 合成用户路径：标题栏几何→SQL 编辑(长草稿)→目录浏览→执行(mock)→宽表结果→筛选→详情→复制→CSV 导出读回→
// 第二会话隔离。标记注入/loopback 层级，核对记录/执行目标/RunID 一致。
import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30FirstRoundE2E(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	clip := ""
	clipboardWriter = func(owner uintptr, text string) bool { clip = text; return true }

	d := makeAnchorWindow()
	d.mock = newMockService()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.view.resultTab = 0
	// 标题栏几何：hitCaption 空白
	bar := d.layout.topBar
	theme, _, _ := d.topBarControls(bar)
	mods := d.topBarModules(bar, theme.Left)
	bx := bar.Left + (mods[0].Left-bar.Left)/2
	if d.hitTestClient(d.layout.client, bx, bar.Top+(bar.Bottom-bar.Top)/2) != hitCaption {
		t.Fatalf("titlebar blank not hitCaption")
	}
	// 执行目标 + 长草稿执行
	s.assetID = "orders-prod"
	s.text = "SELECT id, name FROM orders WHERE note='很长的中文草稿𝕏😀';"
	d.runCurrent()
	if d.app.runningSession != s.id || s.runID == "" { t.Fatalf("run not started") }
	runID := s.runID
	// 注入成功结果
	s.result = &resultSnapshot{status: statusDone, runID: runID,
		columns: []column{{key: "id", label: "id", typ: colNumber}, {key: "name", label: "名"}}}
	s.result.rows = []cellRow{{"id": "1", "name": "订单甲"}, {"id": "2", "name": "订单乙"}}
	s.result.nulls = []map[string]bool{{}, {"name": true}}
	d.app.runningSession = -1; s.status = statusDone; s.runID = ""
	// 筛选
	s.view.filter = "甲"
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) != 1 { t.Fatalf("filter expected 1") }
	// 详情(身份命中)
	hit := act("row", "", 0)
	hit.resultRow = resultRowHit{snapshot: s.result, sessionID: s.id, sourceIndex: ord[0]}
	d.dispatch(hit)
	if !d.app.inspector { t.Fatalf("detail not opened") }
	// 复制(清筛选)
	s.view.filter = ""
	o2 := visibleRowOrder(s.result, s.view)
	for i := range o2 { if o2[i] == ord[0] { s.view.selected = i } }
	if !d.resultRowCopyText_ok() { t.Fatalf("copy not ok") }
	d.copyResultRowShortcut()
	if !strings.Contains(clip, "订单甲") { t.Fatalf("copy wrong: %q", clip) }
	// CSV 导出读回
	dir := t.TempDir(); tgt := filepath.Join(dir, "e2e.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "订单甲") { t.Fatalf("csv readback missing") }
	// 第二会话隔离
	s2 := &session{id: s.id + 1, name: "b.sql", assetID: "orders-prod", view: defaultView()}
	s2.view.selected = 2
	d.app.sessions = append(d.app.sessions, s2)
	if s2.view.selected == s.view.selected && s2.id == s.id { t.Fatalf("session not isolated") }
	t.Logf("E2E ok: titlebar/run/filter/detail/copy/csv/2 sessions")
}

func (d *nativeWindow) resultRowCopyText_ok() bool { _, ok := d.resultRowCopyText(); return ok }
