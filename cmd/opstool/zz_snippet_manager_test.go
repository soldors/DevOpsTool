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
	if owner, _, _ := getWindow.Call(d.snippetMgr.hwnd, 4); owner != parent || wapi.GetWindowLongPtrW(d.snippetMgr.hwnd, -20)&8 != 0 {
		t.Fatal("manager must be owned by the main window and use normal Z-order")
	}
	peer := v22CreateParent(t)
	var bounds wapi.RECT
	wapi.GetWindowRect(d.snippetMgr.hwnd, &bounds)
	shown, _, err := procSetWindowPos.Call(peer, 0, uintptr(bounds.Left), uintptr(bounds.Top),
		uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), popupSwinShowWindow|popupSwinNoActivate)
	if shown == 0 {
		t.Fatalf("show independent window: %v", err)
	}
	covered := false
	for above, _, _ := getWindow.Call(d.snippetMgr.hwnd, 3); above != 0; above, _, _ = getWindow.Call(above, 3) {
		if above == peer {
			covered = true
			break
		}
	}
	if !covered {
		t.Fatal("an independent window must be able to cover the snippet manager")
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
	d.shortcutStore = sqlstore.OpenFavorites(t.TempDir() + "/sql_shortcuts.json")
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
	t.Logf("10 open/close cycles: before=%d after=%d delta=%d", before, after, after-before)
	if after != before {
		t.Fatalf("snippet manager GDI leak: before=%d after=%d net=%+d", before, after, after-before)
	}
}

func TestSnippetManagerClosesShadowAndSignalsReclaim(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.shortcutStore = sqlstore.OpenFavorites(t.TempDir() + "/sql_shortcuts.json")
	s := &session{id: 1, name: "sql1", view: defaultView()}
	d.app.sessions = []*session{s}
	d.app.active = 0
	d.reclaim.enabled = true
	t.Cleanup(d.reclaim.stop)

	d.openSnippetManager()
	shadow := d.snippetMgr.shadowHwnd
	if shadow == 0 || !wapi.IsWindow(shadow) {
		t.Fatalf("snippet manager floating shadow was not created: %#x", shadow)
	}
	d.closeSnippetManager()
	if wapi.IsWindow(shadow) {
		t.Fatalf("snippet manager shadow window %#x was not destroyed on close", shadow)
	}
	if !d.reclaim.checkLast || d.reclaim.timer == nil {
		t.Fatalf("snippet manager close did not signal reclaim: checkLast=%v timer=%v", d.reclaim.checkLast, d.reclaim.timer != nil)
	}

	d.openSnippetManager()
	d.openSnippetConfirm("片段", "id-1")
	confirmShadow := d.snippetConfirm.shadowHwnd
	if confirmShadow == 0 || !wapi.IsWindow(confirmShadow) {
		t.Fatalf("snippet confirm floating shadow was not created: %#x", confirmShadow)
	}
	d.closeSnippetConfirm()
	if wapi.IsWindow(confirmShadow) {
		t.Fatalf("snippet confirm shadow window %#x was not destroyed on close", confirmShadow)
	}
	d.closeSnippetManager()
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
	const dpi = 96
	rowH := int32(44)
	_, cp0, ed0, del0, ok := snippetManagerRow(list, 0, dpi, 0)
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
		idx, action := snippetManagerActionAt(list, 0, dpi, 3, tc.x, tc.y)
		if idx != 0 || action != tc.want {
			t.Fatalf("%s: idx=%d action=%q", tc.name, idx, action)
		}
	}
	// 滚 44px：第 1 行占据原第 0 行位置，按钮命中随之平移
	row1, cp1, _, _, ok := snippetManagerRow(list, rowH, dpi, 1)
	if !ok || row1.Top != list.Top {
		t.Fatalf("row1 top=%d want %d", row1.Top, list.Top)
	}
	idx, action := snippetManagerActionAt(list, rowH, dpi, 3, (cp1.Left+cp1.Right)/2, (cp1.Top+cp1.Bottom)/2)
	if idx != 1 || action != "copy" {
		t.Fatalf("scrolled hit idx=%d action=%q", idx, action)
	}
	// 不可见行
	if _, _, _, _, ok := snippetManagerRow(list, 0, dpi, 10); ok {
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
	for _, dpi := range []int32{96, 144, 192} {
		_, _, edit, del, _ := snippetManagerRow(list, 0, dpi, 0)
		if edit.Right-edit.Left != coreScale(24, dpi) || del.Left-edit.Right != coreScale(6, dpi) {
			t.Fatalf("DPI %d: icon buttons do not scale together", dpi)
		}
		_, _, _, partial, _ := snippetManagerRow(list, coreScale(20, dpi), dpi, 0)
		if row, _ := snippetManagerActionAt(list, coreScale(20, dpi), dpi, 3, partial.Left+1, list.Top-1); row >= 0 {
			t.Fatalf("DPI %d: partially clipped button accepted a click outside the list", dpi)
		}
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
	d.shortcutStore = sqlstore.OpenFavorites(t.TempDir() + "/sql_shortcuts.json")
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

func TestSnippetManagerKeepsItsWindowDuringAddAndEdit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.shortcutStore = sqlstore.OpenFavorites(t.TempDir() + "/sql_shortcuts.json")
	s := &session{id: 1, name: "sql1", view: defaultView()}
	d.app.sessions = []*session{s}
	d.app.active = 0
	for i := range 10 {
		if err := d.shortcutStore.Upsert(sqlstore.FavoriteItem{
			Kind: sqlstore.FavoriteKindSnippet, Title: "bvi " + itoaSmall(i), SQL: "SELECT 1",
		}); err != nil {
			t.Fatal(err)
		}
	}
	d.openSnippetManager()
	t.Cleanup(d.closeSnippetManager)
	manager, filter := d.snippetMgr.hwnd, d.snippetMgr.filterHwnd
	if manager == 0 || filter == 0 {
		t.Fatal("manager and filter must open")
	}
	wapi.SetFocus(filter)
	wapi.SendMessageW(filter, 0x000C, 0, uintptrOfUTF16("bvi"))
	d.snippetManagerRefreshFilter(filter)
	d.snippetMgr.scroll = 44
	layout := d.snippetManagerLayout()
	_, _, edit, _, _ := snippetManagerRow(layout.list, d.snippetMgr.scroll, d.dpi, 1)
	for index, rect := range []wapi.RECT{layout.addBtn, layout.addBtn, edit, layout.addBtn} {
		point := mousePoint(rect)
		wapi.SendMessageW(manager, wapi.WM_LBUTTONDOWN, 1, point)
		if d.snippetDlg.open {
			t.Fatal("the form must not open on mouse down")
		}
		wapi.SendMessageW(manager, wapi.WM_LBUTTONUP, 0, point)
		form := d.snippetDlg.hwnd
		owner, _, _ := getWindow.Call(form, 4)
		if form == 0 || owner != manager || isWindowEnabledTest(manager) || isWindowEnabledTest(parent) {
			t.Fatal("the form must be modal to the existing manager")
		}
		layout := d.snippetDlg.layout
		if d.snippetDlg.groupEdit != 0 || layout.groupEdit != (wapi.RECT{}) || d.snippetDlg.triggerEdit == 0 ||
			layout.triggerEdit.Left != layout.titleEdit.Left || layout.triggerEdit.Right != layout.titleEdit.Right {
			t.Fatal("shortcut form must show a full-width trigger field in place of the group")
		}
		wapi.SendMessageW(d.snippetDlg.backdrop, wapi.WM_LBUTTONUP, 0, 0)
		if d.snippetDlg.hwnd != form {
			t.Fatal("a release on the backdrop dismissed the manager's form")
		}
		closeR := d.snippetDlg.layout.closeR
		if d.snippetDlg.layout.width-closeR.Right != d.px(12) {
			t.Fatalf("close button is not inset 12 pixels from the right: %+v", closeR)
		}
		if index == 0 {
			buf := popupBackBuffer(form, d.snippetDlg.layout.width, d.snippetDlg.layout.height)
			if buf == nil {
				t.Fatal("create snippet form buffer")
			}
			sample := int(closeR.Top+d.px(7))*int(buf.w) + int(closeR.Left+d.px(6))
			closeFill := func() uint32 {
				d.paintSnippetDialog(buf.mem)
				flushIconGDI.Call()
				return popupPixels(buf)[sample] & 0xffffff
			}
			before := closeFill()
			wapi.SendMessageW(form, wapi.WM_MOUSEMOVE, 0, mousePoint(closeR))
			if hovered := closeFill(); hovered == before {
				t.Fatal("close button background did not change on hover")
			}
			wapi.SendMessageW(form, wmMouseLeave, 0, 0)
			if after := closeFill(); after != before {
				t.Fatal("close button background did not reset on mouse leave")
			}
		}
		button := closeR
		if index == 1 {
			button = d.snippetDlg.layout.cancelR
		} else if index == 3 {
			wapi.SendMessageW(d.snippetDlg.titleEdit, 0x000C, 0, uintptrOfUTF16("bvi saved"))
			wapi.SendMessageW(d.snippetDlg.sqlEdit, 0x000C, 0, uintptrOfUTF16("SELECT 2"))
			button = d.snippetDlg.layout.saveR
			wapi.SendMessageW(form, wapi.WM_LBUTTONDOWN, 1, mousePoint(button))
			wapi.SendMessageW(form, wapi.WM_LBUTTONUP, 0, mousePoint(button))
			if !d.snippetDlg.open || d.snippetDlg.err != "触发词不能为空" || d.snippetManagerCount() != 10 {
				t.Fatal("mouse save with no trigger must leave the form open and report the required field")
			}
			wapi.SendMessageW(d.snippetDlg.triggerEdit, 0x000C, 0, uintptrOfUTF16("   "))
			d.snippetDlg.err = ""
			sendSnippetSaveShortcut(t, d.snippetDlg.triggerEdit)
			if !d.snippetDlg.open || d.snippetDlg.err != "触发词不能为空" || d.snippetManagerCount() != 10 {
				t.Fatal("keyboard save must reject a whitespace-only trigger")
			}
			wapi.SendMessageW(d.snippetDlg.triggerEdit, 0x000C, 0, uintptrOfUTF16("  bvi_new  "))
		}
		for _, message := range []uint32{wapi.WM_LBUTTONDOWN, wapi.WM_LBUTTONUP} {
			wapi.SendMessageW(form, message, 0, mousePoint(button))
		}
		if d.snippetDlg.open || d.snippetMgr.hwnd != manager || d.snippetMgr.filterHwnd != filter ||
			nativeEditText(filter) != "bvi" || d.snippetMgr.scroll != 44 || !isWindowEnabledTest(manager) || isWindowEnabledTest(parent) {
			t.Fatal("closing the form must restore the same enabled manager, filter and scroll")
		}
	}
	if saved, ok := sqlstore.MatchSnippetByTrigger(d.shortcutStore, "", "bvi_new"); !ok ||
		saved.Group != "" || saved.SQL != "SELECT 2" || d.snippetManagerCount() != 11 {
		t.Fatalf("saved shortcut should keep the trigger and SQL without a group: %+v", saved)
	}
	d.closeSnippetManager()
	if !isWindowEnabledTest(parent) {
		t.Fatal("main window must be enabled after closing the manager")
	}
}

func sendSnippetSaveShortcut(t *testing.T, edit uintptr) {
	t.Helper()
	// ctrlDown 使用异步键态，SetKeyboardState 无法可靠模拟。仅注入修饰键，
	// 仍通过实际 EDIT 子类处理 Enter、保存和校验。
	old := ctrlDownOverride
	pressed := true
	ctrlDownOverride = &pressed
	defer func() { ctrlDownOverride = old }()
	wapi.SendMessageW(edit, wapi.WM_KEYDOWN, vkReturn, 1)
}

func TestSnippetManagerFirstFrameFilter(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			d := &nativeWindow{hwnd: v22CreateParent(t), instance: wapi.GetModuleHandleW(""), dpi: 96, app: newAppState()}
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(d.dpi, d.app.theme)
			defer d.painter.release()
			defer d.releaseFieldBrush()
			d.openSnippetManager()
			defer d.closeSnippetManager()
			parent, edit := d.snippetMgr.hwnd, d.snippetMgr.filterHwnd
			if parent == 0 || edit == 0 || !wapi.IsWindowVisible(edit) {
				t.Fatal("filter EDIT not visible on first frame")
			}
			if wapi.GetWindowLongPtrW(parent, -20)&0x02000000 == 0 {
				t.Error("missing WS_EX_COMPOSITED")
			}
			var r wapi.RECT
			wapi.GetClientRect(edit, &r)
			if r.Right < 8 || r.Bottom < 2 {
				t.Fatalf("empty filter: %+v", r)
			}
			edge := max(r.Right, r.Bottom)
			surface, pixels, ok := newIconBitmap(0, edge)
			if !ok {
				t.Fatal("cannot create EDIT capture bitmap")
			}
			defer surface.release()
			// Start with a contrasting sentinel. GDI paints BGRX, not a meaningful alpha byte.
			want := d.modalFieldFill()
			for i := range pixels {
				pixels[i] = want ^ 0xffffff
			}
			wapi.SendMessageW(edit, 0x0318 /* WM_PRINTCLIENT */, surface.dc, 0xC /* PRF_CLIENT | PRF_ERASEBKGND */)
			flushIconGDI.Call()
			for y := int32(0); y < r.Bottom; y++ {
				for x := r.Right - 6; x < r.Right; x++ {
					if got := pixels[y*edge+x] & 0xffffff; got != want {
						t.Fatalf("filter background at (%d,%d)=%x want %x", x, y, got, want)
					}
				}
			}
			stock, _, _ := getStockObject.Call(18)
			for _, msg := range []uint32{0x0133, 0x0138} {
				brush := uintptr(wapi.SendMessageW(parent, msg, surface.dc, edit))
				if brush == 0 || brush == stock || brush != d.modalFieldBrush() {
					t.Fatalf("message %x returned brush %x", msg, brush)
				}
			}
		})
	}
}

func TestSnippetManagerCenterUsesOwner(t *testing.T) {
	d := &nativeWindow{hwnd: v22CreateParent(t), dpi: 96}
	moveWindow.Call(d.hwnd, 37, 51, 960, 640, 0)
	var owner wapi.RECT
	if !wapi.GetWindowRect(d.hwnd, &owner) {
		t.Fatal("owner rectangle unavailable")
	}
	got := d.snippetManagerCenter(snippetMgrWidth, snippetMgrHeight)
	want := box(owner.Left+160, owner.Top+60, snippetMgrWidth, snippetMgrHeight)
	if got != want {
		t.Fatalf("owner=%+v center=%+v want=%+v", owner, got, want)
	}
}
