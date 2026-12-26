package main

// 工具栏 v6 回归：状态文案去重、连接/数据库/超时下拉、切库联动、芯片只读。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV6ToolbarStatusSinglePrefix(t *testing.T) {
	d, s := v4TestSession()
	_ = s
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	label := d.wsToolbarStatus()
	if strings.Count(label, "UTF-8") != 1 || strings.Count(label, "LF")+strings.Count(label, "CRLF") != 1 {
		t.Fatalf("状态文案重复: %q", label)
	}
	if !strings.Contains(label, "第 1 行") {
		t.Fatalf("状态缺少行列: %q", label)
	}
}

func TestV6ToolPopupItemsAndChoose(t *testing.T) {
	d, s := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	root := s.explorer.nodes[explorerRootID("pg1")]
	db := s.explorer.nodes[root.children[0]]
	s.assetID = "pg1"
	s.explorer.nodes[root.id].children = append(s.explorer.nodes[root.id].children, db.id)
	root.open = true

	connItems := d.toolPopupItems("conn")
	if len(connItems) == 0 {
		t.Fatal("连接下拉为空")
	}
	for _, it := range connItems {
		if strings.HasSuffix(strings.TrimSpace(it.sub), "/") {
			t.Fatalf("副标题残留斜杠: %q", it.sub)
		}
		if it.badge == "" {
			t.Fatalf("缺少驱动徽章: %+v", it)
		}
	}
	dbItems := d.toolPopupItems("db")
	if len(dbItems) == 0 {
		t.Fatal("数据库下拉为空")
	}
	dbName := dbItems[0].value
	d.selectQueryDatabase(s, dbName)
	if s.queryDatabase != dbName {
		t.Fatalf("切库失败: %q", s.queryDatabase)
	}
	timeoutItems := d.toolPopupItems("timeout")
	// 新增「不限（不设执行超时）」后共 4 项。
	if len(timeoutItems) != 4 {
		t.Fatalf("超时项数量 %d", len(timeoutItems))
	}
	// 连接选择：写入会话并清空库上下文。
	d.toolPopup = toolPopup{open: true, kind: "conn", items: connItems}
	d.toolPopupChoose(0)
	if s.assetID == "" {
		t.Fatal("连接选择未生效")
	}
	// 超时选择。
	d.toolPopup = toolPopup{open: true, kind: "timeout", items: timeoutItems}
	d.toolPopupChoose(2)
	if d.app.sqlTimeoutSec != 300 {
		t.Fatalf("超时未生效: %d", d.app.sqlTimeoutSec)
	}
}

// TestV6ChipNotInteractive 顶部芯片不再是连接选择入口。
func TestV6ChipNotInteractive(t *testing.T) {
	d, s := v4TestSession()
	edge := d.px(268)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	d.hits.reset()
	d.paintSessionBar(surface.dc, d.layout)
	for _, r := range d.hits.regions {
		if r.action.kind == "conn-open" || r.action.kind == "sql-target-info" {
			t.Fatal("顶部芯片仍注册了连接选择命中")
		}
	}
	_ = s
}

func TestSQLToolsMenuAndToolbarAnchors(t *testing.T) {
	d := d24EditorWindow(t)
	d.app.module = moduleSQL
	d.painter = newNativePainter(96, newTheme(false))
	defer d.painter.release()
	d.layout = d.computeLayout(box(0, 0, 1400, 800))
	surface, _, ok := newIconBitmap(0, 1400)
	if !ok {
		t.Fatal("DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintToolbar(surface.dc, d.layout)
	var explain, tools wapi.RECT
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "explain-plan":
			explain = h.rect
		case "sql-tools-open":
			tools = h.rect
			if !h.focus || h.label == "" {
				t.Fatal("missing focus or label")
			}
		case "proc-debug", "schema-compare", "save-snippet", "open-snippets-mgr":
			t.Fatalf("duplicate %s", h.action.kind)
		}
	}
	if explain.Right == 0 || tools.Left < explain.Right || tools != d.sqlToolsAnchor || tools.Right > d.toolbarRects[0].Left {
		t.Fatalf("anchors %v %v %v", explain, tools, d.toolbarRects)
	}
	for i, r := range d.toolbarRects {
		if i > 0 && r.Left < d.toolbarRects[i-1].Right {
			t.Fatal("selector overlap")
		}
		if i < 2 && (r.Right-r.Left < d.px(84) || r.Right-r.Left > d.px(160)) {
			t.Fatalf("width %v", r)
		}
	}
	d.dispatch(act("sql-tools-open", "", 0))
	defer d.closeToolPopup()
	want := []string{"proc-debug", "schema-compare", "save-snippet", "open-snippets-mgr"}
	if d.toolPopup.hwnd == 0 || len(d.toolPopup.items) != len(want) {
		t.Fatalf("tools %v", d.toolPopup.items)
	}
	for i, it := range d.toolPopup.items {
		if it.value != want[i] || it.title == "" {
			t.Fatalf("item %d: %v", i, it)
		}
	}
	d.toolPopupChoose(3)
	if d.toolPopup.open || !d.snippetMgr.open {
		t.Fatal("shortcut manager did not replace popup")
	}
	d.closeSnippetManager()
	pumpMessages()
}

func TestSQLEditorStatusFitsWholeFields(t *testing.T) {
	const pos = "第 123 行, 第 45 列"
	const full = "UTF-8 · CRLF · " + pos
	width := func(s string) int32 { return int32(len(s)) }
	for w, want := range map[int32]string{width(full): full, width(full) - 1: pos, width(pos): pos, width(pos) - 1: ""} {
		if got := fitSQLEditorStatus(full, w, width); got != want {
			t.Fatalf("width %d: %q", w, got)
		}
	}
}
