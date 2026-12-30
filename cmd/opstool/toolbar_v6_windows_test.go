package main

// 工具栏 v6 回归：状态文案去重、连接/数据库/超时下拉、切库联动、芯片只读。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV6ToolbarStatusSinglePrefix(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	_ = s
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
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
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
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
	defer p17ReleaseWindowGDI(d, d.painter)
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
	defer p17ReleaseWindowGDI(d, d.painter)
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

func TestSQLToolsMenuIcons(t *testing.T) {
	probe := uiGateWindow(96, false)
	items := probe.toolPopupItems("sql-tools")
	probe.painter.release()
	wantByValue := map[string]int{
		"proc-debug":        menuIconProcedure,
		"schema-compare":    menuIconCompare,
		"save-snippet":      menuIconStar,
		"open-snippets-mgr": menuIconBolt,
	}
	if len(items) != 4 {
		t.Fatalf("sql-tools item count=%d want 4", len(items))
	}
	for _, it := range items {
		got := toolMenuIcon("sql-tools", it)
		want, ok := wantByValue[it.value]
		if !ok || got == menuIconNone || got != want {
			t.Fatalf("toolMenuIcon(sql-tools, %q)=%d want %d (ok=%v)", it.value, got, want, ok)
		}
	}

	for _, dpi := range []int32{96, 144} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			t.Cleanup(func() { p17ReleaseWindowGDI(d) })
			menuItems := d.toolPopupItems("sql-tools")
			w, h := d.toolMenuSizeFor("sql-tools", menuItems, 0)
			buf := testOffscreenSurface(t, max(w, d.px(600)))
			d.toolPopup = toolPopup{open: true, kind: "sql-tools", items: menuItems, rect: box(0, 0, w, h), hover: 0, focus: 0}

			// 预热一次字体/画刷惰性初始化，随后测量稳态净增长。
			d.paintToolPopup(buf.dc)
			d.layout = d.computeLayout(box(0, 0, d.px(1400), d.px(800)))
			d.hits.reset()
			d.paintToolbar(buf.dc, d.layout)
			flushIconGDI.Call()
			before := gdiHandleCount()
			for i := 0; i < 3; i++ {
				d.toolPopup.hover = i
				d.paintToolPopup(buf.dc)
				d.toolPopup.hover = -1
				d.toolPopup.focus = -1
				d.paintToolPopup(buf.dc)
				d.hits.reset()
				d.paintToolbar(buf.dc, d.layout)
			}
			flushIconGDI.Call()
			after := gdiHandleCount()
			if after > before {
				t.Fatalf("dpi=%d dark=%v GDI leak: before=%d after=%d", dpi, dark, before, after)
			}
			t.Logf("sql-tools icons dpi=%d dark=%v size=(%d,%d) GDI before=%d after=%d", dpi, dark, w, h, before, after)
		}
	}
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
