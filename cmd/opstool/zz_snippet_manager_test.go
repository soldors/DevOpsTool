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
