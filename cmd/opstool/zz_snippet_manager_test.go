package main

// zz_snippet_manager_test.go · 「SQL 快捷输入」独立管理弹窗（检查点 1）。

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/sqlident"
	"opstool/internal/sqlstore"
)

// ① 入口：打开独立弹窗，且不切换左侧对象树页签/筛选。
func TestSnippetManagerOpensWithoutSwitchingExplorer(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	s := &session{id: 1, name: "sql1", view: defaultView()}
	s.explorer.tab = v4TabObjects
	s.explorer.favFilter = 1
	d.app.sessions = []*session{s}
	d.app.active = 0
	d.dispatch(act("open-snippets-mgr", "", 0))
	if !d.snippetMgr.open || d.snippetMgr.hwnd == 0 {
		t.Fatal("snippet manager did not open")
	}
	if s.explorer.tab != v4TabObjects || s.explorer.favFilter != 1 {
		t.Fatalf("explorer must stay unchanged: tab=%v filter=%d", s.explorer.tab, s.explorer.favFilter)
	}
	d.closeSnippetManager()
	if d.snippetMgr.open || d.snippetMgr.hwnd != 0 {
		t.Fatal("manager must close cleanly")
	}
	_ = sqlident.Postgres
}

// ② 10 轮 open → paint → close：GDI 净增长为 0。
func TestSnippetManagerGDIStable(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.favoritesStore = sqlstore.OpenFavorites(t.TempDir() + "/favorites.json")
	s := &session{id: 1, name: "sql1", view: defaultView()}
	d.app.sessions = []*session{s}
	d.app.active = 0
	cycle := func() {
		d.openSnippetManager()
		if d.snippetMgr.hwnd != 0 {
			surface, _, ok := newIconBitmap(0, d.px(700))
			if ok {
				d.paintSnippetManager(surface.dc)
				surface.release()
			}
			d.closeSnippetManager()
		}
	}
	for i := 0; i < 1; i++ {
		cycle()
	}
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 10; i++ {
		cycle()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after != before {
		t.Fatalf("snippet manager GDI leak: before=%d after=%d net=%+d", before, after, after-before)
	}
}

// ③ 源码防坑断言：无 xc.RGB、无 MonitorFromPoint。
func TestSnippetManagerSourceGuards(t *testing.T) {
	raw, err := os.ReadFile("snippet_manager_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	for _, bad := range []string{"xc.RGB", "MonitorFromPoint"} {
		if strings.Contains(src, bad) {
			t.Fatalf("snippet_manager_windows.go must not use %s", bad)
		}
	}
}

// ④ 筛选纯函数：短语/SQL/标题、大小写、空词、无匹配。
func TestSnippetManagerFilterItems(t *testing.T) {
	items := []sqlstore.FavoriteItem{
		{ID: "1", Kind: sqlstore.FavoriteKindSnippet, Trigger: "bvi", Title: "业务访问", SQL: "SELECT * FROM biz_visit"},
		{ID: "2", Kind: sqlstore.FavoriteKindSnippet, Trigger: "cnt", Title: "计数", SQL: "SELECT COUNT(*) FROM t"},
		{ID: "3", Kind: sqlstore.FavoriteKindObject},
	}
	if got := len(snippetManagerFilterItems(items, "")); got != 2 {
		t.Fatalf("empty query must return all snippets: %d", got)
	}
	for _, q := range []string{"bvi", "BVI", "biz_visit", "业务"} {
		out := snippetManagerFilterItems(items, q)
		if len(out) != 1 || out[0].ID != "1" {
			t.Fatalf("query %q => %+v", q, out)
		}
	}
	// SQL 关键字命中两条（两条 SQL 都含 SELECT）
	if out := snippetManagerFilterItems(items, "select"); len(out) != 2 {
		t.Fatalf("select should match both, got %d", len(out))
	}
	if out := snippetManagerFilterItems(items, "zzz"); len(out) != 0 {
		t.Fatalf("no match expected: %+v", out)
	}
}

// ⑤ 滚动几何：行/按钮随 -scrollY 平移，命中与绘制一致；滚动钳位。
func TestSnippetManagerRowGeometryTracksScroll(t *testing.T) {
	list := box(20, 154, 600, 200)
	rowH := int32(44)
	_, cp0, ed0, del0, ok := snippetManagerRow(list, 0, rowH, 0)
	if !ok {
		t.Fatal("row 0 must be visible")
	}
	// 命中：按钮中心应返回对应动作
	for _, tc := range []struct {
		name string
		x, y int32
		want string
	}{
		{"copy", (cp0.Left + cp0.Right) / 2, (cp0.Top + cp0.Bottom) / 2, "copy"},
		{"edit", (ed0.Left + ed0.Right) / 2, (ed0.Top + ed0.Bottom) / 2, "edit"},
		{"del", (del0.Left + del0.Right) / 2, (del0.Top + del0.Bottom) / 2, "del"},
	} {
		idx, action := snippetManagerActionAt(list, 0, rowH, 3, tc.x, tc.y)
		if idx != 0 || action != tc.want {
			t.Fatalf("%s: idx=%d action=%q", tc.name, idx, action)
		}
	}
	// 滚 44px：第 1 行占据原第 0 行位置，按钮命中随之平移
	row1, cp1, _, _, ok := snippetManagerRow(list, rowH, rowH, 1)
	if !ok || row1.Top != list.Top {
		t.Fatalf("row1 top=%d want %d", row1.Top, list.Top)
	}
	idx, action := snippetManagerActionAt(list, rowH, rowH, 3, (cp1.Left+cp1.Right)/2, (cp1.Top+cp1.Bottom)/2)
	if idx != 1 || action != "copy" {
		t.Fatalf("scrolled hit idx=%d action=%q", idx, action)
	}
	// 不可见行
	if _, _, _, _, ok := snippetManagerRow(list, 0, rowH, 10); ok {
		t.Fatal("row 10 must be off-screen")
	}
	if got := snippetManagerScrollClamp(-5, 880, 200); got != 0 {
		t.Fatalf("clamp low=%d", got)
	}
	if got := snippetManagerScrollClamp(9999, 880, 200); got != 680 {
		t.Fatalf("clamp high=%d want 680", got)
	}
	if got := snippetManagerScrollClamp(20, 100, 200); got != 0 {
		t.Fatalf("short content clamp=%d", got)
	}
}

// ⑥ 主窗启用态：打开弹窗禁用主窗，关闭/销毁后必须恢复，绝不遗留 disabled。
func TestSnippetManagerRestoresMainWindowEnabled(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.favoritesStore = sqlstore.OpenFavorites(t.TempDir() + "/favorites.json")
	s := &session{id: 1, name: "sql1", view: defaultView()}
	d.app.sessions = []*session{s}
	d.app.active = 0
	d.openSnippetManager()
	if enabled, _, _ := isWindowEnabled.Call(d.hwnd); enabled != 0 {
		t.Fatal("main window must be disabled while manager is open")
	}
	d.closeSnippetManager()
	if enabled, _, _ := isWindowEnabled.Call(d.hwnd); enabled == 0 {
		t.Fatal("main window must be re-enabled after closing manager")
	}
}

// ⑦ 双模态：保存/取消关闭 dialog 后自动重开管理弹窗并恢复筛选词与滚动，主窗不锁死。
func TestSnippetManagerReopensAfterDialog(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.favoritesStore = sqlstore.OpenFavorites(t.TempDir() + "/favorites.json")
	s := &session{id: 1, name: "sql1", view: defaultView()}
	d.app.sessions = []*session{s}
	d.app.active = 0
	for _, tc := range []struct {
		name   string
		scroll int32
	}{{"save", 44}, {"cancel", 0}} {
		d.openSnippetManager()
		if !d.snippetMgr.open {
			t.Fatalf("%s: manager did not open", tc.name)
		}
		d.snippetMgr.filter = "bvi"
		d.snippetMgr.scroll = tc.scroll
		// 模拟管理弹窗拉起 dialog 的状态快照。
		d.snippetMgrPendingReturn = true
		d.snippetMgrReturnFilter = "bvi"
		d.snippetMgrReturnScroll = tc.scroll
		d.closeSnippetManager()
		d.openSnippetDialog(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, Trigger: "bvi", SQL: "SELECT 1"})
		d.closeSnippetDialog() // 保存与取消最终都走同一收尾
		if !d.snippetMgr.open {
			t.Fatalf("%s: manager must reopen after dialog closes", tc.name)
		}
		if d.snippetMgr.filter != "bvi" {
			t.Fatalf("%s: filter=%q want bvi", tc.name, d.snippetMgr.filter)
		}
		if d.snippetMgrPendingReturn {
			t.Fatalf("%s: pending flag must be cleared", tc.name)
		}
		d.closeSnippetManager()
		if enabled, _, _ := isWindowEnabled.Call(d.hwnd); enabled == 0 {
			t.Fatalf("%s: main window must stay enabled", tc.name)
		}
	}
}
