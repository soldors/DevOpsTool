package main

// explorer_scroll_menu_test.go · 对象树滚动条（拖拽/穿透）、空态双击预览、
// 超长名称横向滚动与 Tooltip、多屏浮层工作区（联审 8/9/10/11/7）。

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	coreexec "opstool/internal/core/exec"
	"opstool/internal/core/sqlident"
)

// 构造一棵"行数很多 + 名字很长"的树，保证纵横两个滚动条都出现。
func explorerScrollFixture(t *testing.T, rows int) (*nativeWindow, *session) {
	t.Helper()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.explorerV4 = true
	d.layout = d.computeLayout(box(0, 0, d.px(1400), d.px(900)))

	rootID := explorerRootID("pg1")
	root := s.explorer.nodes[rootID]
	root.open = true
	db := s.explorer.nodes[root.children[0]]
	db.open = true
	schema := s.explorer.nodes[db.children[0]]
	schema.open = true
	tables := s.explorer.nodes[schema.children[0]]
	tables.open = true
	tables.children = nil
	for i := 0; i < rows; i++ {
		name := "1681874198_2_1_All_2026-10-14_very_long_table_name_" + itoaSafeRepair(i)
		id := tables.id + "/long" + itoaSafeRepair(i)
		s.explorer.nodes[id] = &explorerNode{id: id, parent: tables.id, asset: "pg1", label: name,
			entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: name}}
		tables.children = append(tables.children, id)
	}
	d.app.sidebarScroll = 0
	s.explorer.scrollX = 0
	return d, s
}

func paintExplorerForTest(t *testing.T, d *nativeWindow, s *session) {
	t.Helper()
	_, _, _, release := v4PaintPanel(t, d, s)
	release()
}

func hitCenter(r wapi.RECT) (int32, int32) {
	return (r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2
}

// ⑧ 拖动竖向滚动条：scrollY 真实变化，且不选中树节点。
func TestExplorerVerticalScrollbarDrag(t *testing.T) {
	d, s := explorerScrollFixture(t, 120)
	paintExplorerForTest(t, d, s)
	if s.explorer.maxScrollY <= 0 {
		t.Fatalf("fixture should overflow vertically: maxScrollY=%d", s.explorer.maxScrollY)
	}
	var thumb wapi.RECT
	found := false
	for _, r := range d.hits.regions {
		if r.action.kind == "explorer-scroll-v" {
			thumb, found = r.rect, true
			break
		}
	}
	if !found {
		t.Fatal("vertical scrollbar thumb hit region missing")
	}
	selected := s.explorer.selected
	x, y := hitCenter(thumb)
	d.onMouseDown(uintptr(int32Pack(x, y)))
	// 向下拖动 40px。
	d.onMouseMove(uintptr(int32Pack(x, y+40)))
	d.onMouseUp(uintptr(int32Pack(x, y+40)))
	if d.app.sidebarScroll <= 0 {
		t.Fatalf("vertical drag did not scroll: scrollY=%d", d.app.sidebarScroll)
	}
	if s.explorer.selected != selected {
		t.Fatalf("scrollbar drag must not select tree nodes: %q -> %q", selected, s.explorer.selected)
	}
	if s.explorer.scrollDrag != 0 {
		t.Fatal("drag state must be cleared on mouse up")
	}
}

// ⑧⑨ 横向拖动与轨道翻页都不穿透到树节点。
func TestExplorerHorizontalScrollbarDrag(t *testing.T) {
	d, s := explorerScrollFixture(t, 20)
	paintExplorerForTest(t, d, s)
	if s.explorer.maxScrollX <= 0 {
		t.Fatalf("fixture should overflow horizontally: maxScrollX=%d", s.explorer.maxScrollX)
	}
	var thumb wapi.RECT
	found := false
	for _, r := range d.hits.regions {
		if r.action.kind == "explorer-scroll-h" {
			thumb, found = r.rect, true
			break
		}
	}
	if !found {
		t.Fatal("horizontal scrollbar thumb hit region missing")
	}
	selected := s.explorer.selected
	x, y := hitCenter(thumb)
	d.onMouseDown(uintptr(int32Pack(x, y)))
	d.onMouseMove(uintptr(int32Pack(x+50, y)))
	d.onMouseUp(uintptr(int32Pack(x+50, y)))
	if s.explorer.scrollX <= 0 {
		t.Fatalf("horizontal drag did not scroll: scrollX=%d", s.explorer.scrollX)
	}
	if s.explorer.selected != selected {
		t.Fatalf("horizontal drag must not select tree nodes: %q -> %q", selected, s.explorer.selected)
	}
}

func TestExplorerScrollbarsWithoutQueryTabs(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, tree := explorerScrollFixture(t, 120)
	d.app.sessions, d.app.active = nil, -1
	tree.id = -1
	d.emptyExplorer = tree
	defer func() {
		if capture, _, _ := getCapture.Call(); capture == d.hwnd {
			procReleaseCapture.Call()
		}
	}()
	d.layout = d.computeLayout(box(0, 0, 1100, 820))
	// 全量套件末尾运行时进程内 DIB/DC 余额可能已被前面重负载测试压低：
	// 逐级缩小离屏表面重试（本用例只断言命中/滚动，不采样像素，缩小不影响断言）。
	surface, _, ok := newIconBitmap(0, 1100)
	for _, edge := range []int32{1100, 820, 600, 420, 300, 220, 160, 128} {
		if ok {
			break
		}
		runtime.GC()
		time.Sleep(5 * time.Millisecond)
		surface, _, ok = newIconBitmap(0, edge)
	}
	if !ok {
		t.Skip("GDI 资源耗尽：无法分配对象树离屏表面")
	}
	defer surface.release()
	paint := func() {
		d.hits.reset()
		d.paintSidebar(surface.dc, d.layout)
	}
	for _, vertical := range []bool{true, false} {
		name := "horizontal"
		if vertical {
			name = "vertical"
		}
		d.app.sidebarScroll, tree.explorer.scrollX = 0, 0
		paint()
		e := &tree.explorer
		track, thumb, limit := e.hTrack, e.hThumb, e.maxScrollX
		if vertical {
			track, thumb, limit = e.vTrack, e.vThumb, e.maxScrollY
		}
		if limit <= 0 {
			t.Fatal("expected a visible scrollbar")
		}
		x, y := hitCenter(thumb)
		d.onMouseDown(uintptr(int32Pack(x, y)))
		if capture, _, _ := getCapture.Call(); capture != d.hwnd {
			t.Fatalf("%s scrollbar did not acquire native mouse capture, captured=%#x want=%#x", name, capture, d.hwnd)
		}
		// Drag beyond the visible rail before releasing.
		if vertical {
			y = track.Bottom + 30
		} else {
			x = track.Right + 30
		}
		d.onMouseMove(uintptr(int32Pack(x, y)))
		d.onMouseUp(uintptr(int32Pack(x, y)))
		pos := e.scrollX
		if vertical {
			pos = d.app.sidebarScroll
		}
		if pos != limit || e.scrollDrag != 0 {
			t.Fatalf("%s scroll position=%d, want %d, drag=%d", name, pos, limit, e.scrollDrag)
		}
		if capture, _, _ := getCapture.Call(); capture == d.hwnd {
			t.Fatalf("%s mouse capture remained after releasing the thumb", name)
		}
	}

	d.app.sidebarScroll, tree.explorer.scrollX = 0, 0
	paint()
	d.windowHover.active = true
	d.windowHover.x, d.windowHover.y = hitCenter(d.layout.sidebar)
	d.onMouseWheel(uintptr(0xff88) << 16) // -120
	d.onMouseHWheel(uintptr(120) << 16)
	if d.app.sidebarScroll == 0 || tree.explorer.scrollX == 0 {
		t.Fatalf("wheel events did not reach empty-workspace explorer: x=%d y=%d", tree.explorer.scrollX, d.app.sidebarScroll)
	}
}

// ⑨ 点击滚动条轨道翻页：滚动变化且不选中节点。
func TestExplorerScrollbarTrackPageDoesNotSelectNode(t *testing.T) {
	d, s := explorerScrollFixture(t, 120)
	paintExplorerForTest(t, d, s)
	selected := s.explorer.selected
	var track wapi.RECT
	found := false
	for _, r := range d.hits.regions {
		if r.action.kind == "explorer-scroll-v-page" {
			track, found = r.rect, true
			break
		}
	}
	if !found {
		t.Fatal("vertical track page hit missing")
	}
	// 点击轨道底部（滑块下方）→ 向下翻页。
	x := (track.Left + track.Right) / 2
	y := track.Bottom - d.px(4)
	d.onMouseDown(uintptr(int32Pack(x, y)))
	d.onMouseUp(uintptr(int32Pack(x, y)))
	if d.app.sidebarScroll <= 0 {
		t.Fatalf("track page click did not scroll: scrollY=%d", d.app.sidebarScroll)
	}
	if s.explorer.selected != selected {
		t.Fatalf("track click must not select tree nodes: %q -> %q", selected, s.explorer.selected)
	}
}

// ⑩ 空状态（无查询标签）双击表节点：新建预览标签，而不是只高亮。
func TestExplorerDoubleClickTableInEmptyStateOpensPreview(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.explorerV4 = true
	d.layout = d.computeLayout(box(0, 0, d.px(1400), d.px(900)))
	d.app.assets = []asset{{id: "pg1", name: "orders-prod", driver: "PostgreSQL", db: "orders", kind: moduleSQL}}

	// 对象树需要 live 工作台（真实工作台天然具备）。
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "pg1", Name: "orders-prod", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "localhost", Port: 5432, Database: "orders",
		CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	catalog := browse.NewService(events, v7CatalogCredentials{})
	defer catalog.Close()
	catalog.RegisterReader(core.DriverPostgres, explorerTestReader{})
	runner := d24RecordingQueryAdapter{sql: make(chan string, 1)}
	queries := coreexec.NewService(events, runner)
	defer queries.Close()
	queries.RegisterRunner(core.DriverPostgres, runner)
	// creds 需要 *credentials.Store；本用例的预览草稿不解析凭据，故留空。
	d.live = &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog, queries: queries}
	t.Cleanup(func() {
		for id := range d.panes {
			d.releasePane(id)
		}
	})

	rootID := explorerRootID("pg1")
	table := &explorerNode{id: rootID + "/t1", parent: rootID, asset: "pg1", label: "2022年121",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: "2022年121"}}
	root := &explorerNode{id: rootID, asset: "pg1", label: "orders-prod", open: true, loaded: true,
		request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}, children: []string{table.id}}
	s.explorer.nodes = map[string]*explorerNode{rootID: root, table.id: table}
	s.assetID, s.browse = "pg1", "pg1"
	// 进入空态欢迎页：没有查询标签。
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	d.app.sessions, d.app.active = nil, -1
	t.Cleanup(func() {
		for id := range d.panes {
			d.releasePane(id)
		}
	})
	if d.app.currentSession() != nil {
		t.Fatal("precondition: empty state should have no current session")
	}
	d.hits.reset()
	d.hits.addFocus(box(0, 0, d.px(240), d.px(24)), d.explorerHit(d.emptyExplorer, "explorer-node", table.id), table.label)

	before := len(d.app.sessions)
	if !d.onExplorerMouse(uintptr(int32Pack(d.px(120), d.px(12))), false) {
		t.Fatal("double click in empty state must be handled")
	}
	if len(d.app.sessions) <= before {
		t.Fatal("double click on a table in empty state must open a preview tab")
	}
	opened := d.app.sessions[len(d.app.sessions)-1]
	if opened == nil || strings.TrimSpace(opened.text) == "" {
		t.Fatalf("preview tab should carry generated SQL: %+v", opened)
	}
	if !strings.Contains(strings.ToUpper(opened.text), "LIMIT 100") {
		t.Fatalf("preview SQL should be bounded to 100 rows: %q", opened.text)
	}
	// 等后台查询结束（有界），确保测试结束时没有在途 goroutine。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(queries.ActiveRuns()) == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ⑪ 超长表名：横向滚动后文本绘制偏移，悬停时 Tooltip 给出完整名称。
func TestExplorerLongNameHorizontalScrollAndTooltip(t *testing.T) {
	d, s := explorerScrollFixture(t, 20)
	paintExplorerForTest(t, d, s)
	if s.explorer.maxScrollX <= 0 {
		t.Fatalf("long names should overflow horizontally: maxScrollX=%d", s.explorer.maxScrollX)
	}
	longName := ""
	for _, id := range s.explorer.nodes[s.explorer.nodes[explorerRootID("pg1")].children[0]].children {
		_ = id
	}
	for _, n := range s.explorer.nodes {
		if strings.HasPrefix(n.label, "1681874198_2_1") {
			longName = n.label
			break
		}
	}
	if longName == "" {
		t.Fatal("fixture long-name node missing")
	}
	// 文本绘制偏移：v4PaintRowFixed 以 scrollX 左移内容（同一换算函数）。
	indent := d.v4RowIndent(d.layout.sidebar, 3)
	base := v4RowContentX(indent, 0)
	if got := v4RowContentX(indent, d.px(40)); got != base-d.px(40) {
		t.Fatalf("content X must shift left by scrollX: base=%d got=%d", base, got)
	} else if got >= base {
		t.Fatal("scrollX must move text left")
	}
	// Tooltip 必须包含完整名称。
	key, text := d.explorerRowTooltip(longName)
	if key == "" || text != longName {
		t.Fatalf("truncated row tooltip should expose the full name: key=%q text=%q", key, text)
	}
}

// ⑦ 多屏/负坐标：工作区查询不再用 MonitorFromPoint 的指针误传。
func TestWorkAreaAtPointHandlesNegativeAndRightScreens(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)

	for _, pt := range []wapi.POINT{{X: -800, Y: 300}, {X: 2400, Y: 300}, {X: 40, Y: 40}} {
		work := d.workAreaAtPoint(pt.X, pt.Y)
		if work.Right <= work.Left || work.Bottom <= work.Top {
			t.Fatalf("invalid work area for (%d,%d): %+v", pt.X, pt.Y, work)
		}
		// 菜单矩形必须钳位在该工作区内（不跳屏）。
		menu := d.menuScreenRect(pt.X, pt.Y, d.px(240), d.px(320))
		if menu.Left < work.Left || menu.Right > work.Right || menu.Top < work.Top || menu.Bottom > work.Bottom {
			t.Fatalf("menu escaped work area at (%d,%d): menu=%+v work=%+v", pt.X, pt.Y, menu, work)
		}
	}
	// 源码断言：不得再以指针形式调用 MonitorFromPoint。
	raw, err := os.ReadFile("explorer_menu_popup_windows.go")
	if err != nil {
		t.Skip(err)
	}
	if strings.Contains(string(raw), "monitorFromPoint.Call(uintptr(unsafe.Pointer(") {
		t.Fatal("monitorFromPoint must not be called with a POINT pointer (ABI bug)")
	}
	for _, name := range []string{"sql_completion_popup_windows.go", "sql_toolbar_popup_windows.go"} {
		if raw, err := os.ReadFile(name); err == nil {
			if strings.Contains(string(raw), "monitorFromPoint.Call(uintptr(unsafe.Pointer(") {
				t.Fatalf("%s still passes a POINT pointer to MonitorFromPoint", name)
			}
		}
	}
}

// 空态双击所需的列表行命中：确保 explorerHit 的 session id 与空态会话一致。
func TestExplorerEmptyStateHitIdentity(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	a := d.explorerHit(d.emptyExplorer, "explorer-node", "node-1")
	if a.n != -1 || a.a != "node-1" || a.kind != "explorer-node" {
		t.Fatalf("empty-state hit identity wrong: %+v", a)
	}
	_ = sqlident.Postgres
	_ = core.DriverPostgres
	_ = assets.Record{}
	_ = filepath.Join
	_ = context.Background
	_ = time.Now
}

// int32Pack 把客户区坐标打包成 WM_* 消息的 lParam。
func int32Pack(x, y int32) uintptr {
	return uintptr(uint32(uint16(int16(x))) | uint32(uint16(int16(y)))<<16)
}
