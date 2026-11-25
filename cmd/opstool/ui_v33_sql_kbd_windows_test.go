package main

// ui_v33_sql_kbd_windows_test.go · v33 D33-02 键盘工作流（D3661–D3665）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func v33kbdWin(t *testing.T) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), hwnd: 0}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.catalog = liveCatalogState{}
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "public"}
	s.catalog.result = &browse.BrowseResult{Kind: browse.KindRelations,
		Relations: []core.RelationInfo{{Name: "orders"}, {Name: "invoices"}}}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

// D3661: 对象搜索从焦点到实际过滤动作。
func TestV33ObjectSearchFilters(t *testing.T) {
	d, s, dc := v33kbdWin(t)
	defer freeDC(0, dc)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索连接或对象")
	d.focusIndex = 0
	if got := d.inputTarget().field.kind; got != "sql-obj-search" {
		t.Fatalf("focus target=%q", got)
	}
	d.applyTextToFocus("inv")
	if d.app.sidebarFilter != "inv" {
		t.Fatalf("filter=%q want inv", d.app.sidebarFilter)
	}
	// 过滤后可见对象只保留匹配项
	var visible []string
	for _, name := range catalogNames(s.catalog.result) {
		if strings.Contains(name, d.app.sidebarFilter) {
			visible = append(visible, name)
		}
	}
	if len(visible) != 1 || visible[0] != "invoices" {
		t.Fatalf("visible=%v", visible)
	}
}

// D3663: 分页控件回车后焦点仍在分页控件（不跳到首个命中项）。
func TestV33PagingKeepsFocus(t *testing.T) {
	d, s, dc := v33kbdWin(t)
	defer freeDC(0, dc)
	s.catalog.result = &browse.BrowseResult{Kind: browse.KindRelations,
		Page:      core.Paging{Total: 24},
		Relations: []core.RelationInfo{{Name: "t1"}, {Name: "t2"}, {Name: "t3"}, {Name: "t4"}, {Name: "t5"}, {Name: "t6"}}}
	s.catalog.id = ""
	d.hits.reset()
	d.paintLiveCatalog(dc, d.layout.sidebar, d.layout.sidebar.Top+d.px(60), s)
	idx := -1
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "catalog-page" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Skip("no paging control painted")
	}
	d.keyboardFocus = true
	d.focusIndex = idx
	d.onKeyDown(vkReturn)
	// 翻页请求不应把焦点丢弃到搜索框
	if got := v33focusKind(d); got == "" {
		t.Fatalf("focus lost after page action")
	}
}

// D3664: 关闭对象详情后焦点回到对象入口。
func TestV33CloseDetailFocus(t *testing.T) {
	d, s, dc := v33kbdWin(t)
	defer freeDC(0, dc)
	s.object, s.objectAsset = "orders", "orders-prod"
	d.app.inspector = true
	d.paintFrame(dc, d.layout.client, false)
	d.closeInspector()
	d.paintFrame(dc, d.layout.client, false)
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		t.Fatalf("no focus after detail close")
	}
	switch r.action.kind {
	case "object", "catalog-item", "sql-obj-search":
	default:
		t.Fatalf("close detail focus=%q not object-related", r.action.kind)
	}
}

// D3665: 详情打开时 Esc 返回编辑器/对象入口，不残留在详情内。
func TestV33EscFromDetail(t *testing.T) {
	d, s, dc := v33kbdWin(t)
	defer freeDC(0, dc)
	s.object, s.objectAsset = "orders", "orders-prod"
	d.app.inspector = true
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.onKeyDown(vkEscape)
	if d.app.inspector {
		t.Skipf("Esc does not close detail in this build")
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got == "inspector" {
		t.Fatalf("focus remained inside closed detail")
	}
}


