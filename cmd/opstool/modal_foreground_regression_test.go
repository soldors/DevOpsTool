package main

// modal_foreground_regression_test.go · 弹窗关闭后主窗必须保持前台/使能。
//
// 复现场景：外部顶层程序窗口在 OpsTool 下方（Z 序更低），从对象树右键打开的
// 模态窗关闭瞬间，Windows 会把前台交给 Z 序下一个候选（外部窗口），导致
// OpsTool 主窗"沉底"。本测试用真实 HWND 断言关闭后 GetForegroundWindow()
// 仍是主窗，且主窗保持 enabled。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

// createExternalTopWindow 创建一个"外部程序"顶层窗口，用于模拟被抢前台的场景。
func createExternalTopWindow(t *testing.T, title string) uintptr {
	t.Helper()
	instance := wapi.GetModuleHandleW("")
	hwnd := wapi.CreateWindowEx(0, "STATIC", title, 0x00CF0000, // WS_OVERLAPPEDWINDOW
		40, 40, 420, 260, 0, 0, instance, 0)
	if hwnd == 0 {
		t.Skip("cannot create external window")
	}
	t.Cleanup(func() {
		if procDestroyWindow != nil {
			procDestroyWindow.Call(hwnd)
		}
	})
	return hwnd
}

func modalRootOwnerIsMainWindow(t *testing.T, d *nativeWindow) {
	t.Helper()
	owner := d.modalOwnerHWND()
	if owner == 0 {
		t.Fatal("modal owner must not be 0")
	}
	if owner != d.hwnd {
		t.Fatalf("modal owner %#x must be root main window %#x", owner, d.hwnd)
	}
	if d.modal.hwnd == 0 {
		t.Fatal("dialog hwnd missing")
	}
	if got, _, _ := modalGetWindow.Call(d.modal.hwnd, 4 /*GW_OWNER*/); got != d.hwnd {
		t.Fatalf("dialog GW_OWNER=%#x want main %#x", got, d.hwnd)
	}
	if d.modal.backdrop != 0 {
		if got, _, _ := modalGetWindow.Call(d.modal.backdrop, 4); got != d.hwnd {
			t.Fatalf("backdrop GW_OWNER=%#x want main %#x", got, d.hwnd)
		}
	}
}

// 关闭对象树右键触发的「重命名表」弹窗后，主窗必须仍是前台且 enabled。
func TestModalCloseKeepsMainForeground(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	wapi.SetWindowPos(d.hwnd, 0, 120, 120, 1000, 720, 0x0004)

	external := createExternalTopWindow(t, "外部程序窗口")
	// 外部窗口先取得前台，再把主窗拉回前台 → 主窗在上，外部窗口在其下方。
	wapi.SetForegroundWindow(external)
	wapi.SetForegroundWindow(d.hwnd)
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("main window should be enabled before opening modal")
	}

	s.explorer.nodes = map[string]*explorerNode{}
	n := &explorerNode{id: "t1", asset: s.assetID, label: "biz_visit_info",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "biz_visit_info", Schema: "dbo", Database: "db"}}
	s.explorer.nodes[n.id] = n

	d.showModal(modalInput, "重命名表", "scope", "biz_visit_info", "", false, "preview", "", "执行重命名", nil)
	if !d.modal.open {
		t.Skip("modal unavailable in this environment")
	}
	// 打开后：owner 必须是根主窗；主窗被 disable（模态语义）。
	modalRootOwnerIsMainWindow(t, d)
	defer d.closeModal() // the foreground capability probe may skip
	requireForegroundCapability(t, d.hwnd)

	d.closeModal()

	if fg, _, _ := modalGetForeground.Call(); fg != d.hwnd {
		t.Fatalf("after close, foreground=%#x want main=%#x（主窗沉底）", fg, d.hwnd)
	}
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("main window must be enabled after modal close")
	}
	if alive, _, _ := modalIsWindow.Call(d.hwnd); alive == 0 {
		t.Fatal("main window destroyed unexpectedly")
	}
	_ = external
}

// 连接弹窗（对象树「编辑连接」路径）关闭后同样不得沉底。
func TestConnModalCloseKeepsMainForeground(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	wapi.SetWindowPos(d.hwnd, 0, 120, 120, 1000, 860, 0x0004)

	external := createExternalTopWindow(t, "外部程序窗口 2")
	wapi.SetForegroundWindow(external)
	wapi.SetForegroundWindow(d.hwnd)

	cd := newConnDialog()
	cd.live = true
	d.conn = cd
	d.openConnModalFrame(cd)
	if d.modal.kind != modalConn {
		t.Skip("conn modal unavailable")
	}
	modalRootOwnerIsMainWindow(t, d)
	defer d.closeModal() // the foreground capability probe may skip
	requireForegroundCapability(t, d.hwnd)
	d.closeModal()

	if fg, _, _ := modalGetForeground.Call(); fg != d.hwnd {
		t.Fatalf("after conn modal close, foreground=%#x want %#x（主窗沉底）", fg, d.hwnd)
	}
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("main window must be enabled after conn modal close")
	}
	_ = external
}

// 筛选对象弹窗（对象树右键）关闭后同样不得沉底。
func TestScopeFilterModalCloseKeepsMainForeground(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	wapi.SetWindowPos(d.hwnd, 0, 120, 120, 1000, 800, 0x0004)

	external := createExternalTopWindow(t, "外部程序窗口 3")
	wapi.SetForegroundWindow(external)
	wapi.SetForegroundWindow(d.hwnd)

	s.explorer.nodes = map[string]*explorerNode{}
	db := &explorerNode{id: "db1", asset: s.assetID, label: "IcsHis6",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: "IcsHis6"}}
	s.explorer.nodes[db.id] = db
	d.openScopeFilter(s, db)
	if d.modal.kind != modalScopeFilter || !d.modal.open || d.modal.winuiWin == nil {
		t.Fatalf("scope modal did not open as WinUI owned window: kind=%v open=%v", d.modal.kind, d.modal.open)
	}
	h := snapshotOwnedModal(t, d)
	if owner, _, _ := modalGetWindow.Call(h, 4 /*GW_OWNER*/); owner != d.hwnd {
		t.Fatalf("scope modal owner=%#x want main %#x", owner, d.hwnd)
	}
	defer d.closeModal() // the foreground capability probe may skip
	requireForegroundCapability(t, d.hwnd)
	d.closeModal()

	if fg, _, _ := modalGetForeground.Call(); fg != d.hwnd {
		t.Fatalf("after scope modal close, foreground=%#x want %#x（主窗沉底）", fg, d.hwnd)
	}
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("main window must be enabled after scope modal close")
	}
	_ = external
}

// 关闭顺序铁律：enable-main / activate-main 必须在 destroy-dialog 之前。
func TestCloseModalOrderStrict(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL

	d.showModal(modalInput, "新建表", "scope", "t", "", false, "", "", "创建", nil)
	if !d.modal.open {
		t.Skip("modal unavailable")
	}
	dialogBeforeClose := d.modal.hwnd
	modalCloseResetOrder()
	d.closeModal()
	steps := modalCloseSteps()
	pos := func(name string) int {
		for i, s := range steps {
			if s == name {
				return i
			}
		}
		return -1
	}
	for _, must := range []string{"enable-main", "activate-main", "raise-main", "destroy-dialog", "destroy-backdrop", "restore-focus"} {
		if pos(must) < 0 {
			t.Fatalf("missing close step %q in %v", must, steps)
		}
	}
	if pos("enable-main") > pos("destroy-dialog") {
		t.Fatalf("EnableWindow must precede destroy: %v", steps)
	}
	if pos("activate-main") > pos("destroy-dialog") {
		t.Fatalf("activate/foreground must precede destroy: %v", steps)
	}
	if pos("rise-main") > pos("destroy-dialog") {
		t.Fatalf("raise must precede destroy: %v", steps)
	}
	if pos("destroy-dialog") > pos("destroy-backdrop") {
		t.Fatalf("dialog must be destroyed before backdrop: %v", steps)
	}
	// 与前台归属无关的确定性断言：关闭后主窗必须 enabled、可见、仍存活。
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("main window must stay enabled after close")
	}
	if !wapi.IsWindowVisible(d.hwnd) {
		t.Fatal("main window must be visible after close")
	}
	if alive, _, _ := modalIsWindow.Call(d.hwnd); alive == 0 {
		t.Fatal("main window must survive modal close")
	}
	// 弹窗与遮罩必须都已销毁。
	if alive, _, _ := modalIsWindow.Call(dialogBeforeClose); alive != 0 {
		t.Fatal("dialog window still alive after close")
	}
}

// 右键菜单动作必须异步派发：同步栈内不得在菜单未销毁时执行动作。
func TestMenuActionDispatchedAsync(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.explorer.nodes = map[string]*explorerNode{}
	n := &explorerNode{id: "t1", asset: s.assetID, label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "orders", Schema: "dbo", Database: "db"}}
	s.explorer.nodes[n.id] = n

	ran := 0
	items := []explorerMenuEntry{
		{label: "重命名…", kind: "rename-table", icon: menuIconEdit},
	}
	d.explorerMenu = explorerMenuState{
		open: true, items: items, nodeID: n.id, assetID: s.assetID, session: s.id,
		subParent: -1, hover: -1, focus: -1,
		onChoose: func(kind string) { ran++ },
	}
	d.explorerMenuDispatch(0)
	if ran != 0 {
		t.Fatal("menu action must not run synchronously inside menu stack")
	}
	// 下一拍执行。
	d.drainPending()
	if ran != 1 {
		t.Fatalf("menu action should run exactly once on the next tick, got %d", ran)
	}
}

// ---------- 追补：详情抽屉不因开 DDL 新标签而回退成连接信息 ----------

func TestInspectorKeepsObjectAfterOpeningDDL(t *testing.T) {
	t.Skip("旧 SQL 右侧属性抽屉已移除；见 sidebar_and_detail_modals_windows_test.go 的全局左栏与详情弹窗回归")
	d, s, _ := completionTestWindow(t)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.explorer.nodes = map[string]*explorerNode{}
	n := &explorerNode{id: "t1", asset: s.assetID, label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "orders", Schema: "dbo", Database: "db"}}
	s.explorer.nodes[n.id] = n
	d.app.inspector = true
	d.followInspectorNode(s, n)
	if _, got := d.inspectedTreeNode(); got == nil || got.id != n.id {
		t.Fatalf("precondition: inspector should track %q", n.id)
	}

	sess := d.newExplorerQuery(n.asset, n.entry.Database, "DDL orders", "CREATE TABLE orders(...);")
	if sess == nil {
		t.Fatal("new query session not created")
	}
	// 打开 DDL 后抽屉必须仍展示该对象，而不是跳回连接信息。
	_, got := d.inspectedTreeNode()
	if got == nil || got.id != n.id {
		t.Fatalf("inspector lost the object after opening DDL (got %+v)", got)
	}
	if title := d.inspectorTitle(); !strings.Contains(title, "详情") {
		t.Fatalf("inspector title should stay an object detail, got %q", title)
	}
}

// ---------- 追补：其余 6 个弹窗也走"预绘后显示" ----------

func TestModalFirstFramePrerendered(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.showModal(modalInput, "新建表", "scope", "t", "", false, "", "", "创建", nil)
	if !d.modal.open {
		t.Skip("modal unavailable")
	}
	defer d.closeModal()
	// 预绘后应存在持久离屏缓冲，且窗口已可见。
	if popupBackBuffer(d.modal.hwnd, d.modal.width, d.modal.height) == nil {
		t.Fatal("modal first frame was not pre-rendered offscreen")
	}
	if !wapi.IsWindowVisible(d.modal.hwnd) {
		t.Fatal("modal should be visible after first-frame show")
	}
}

// requireForegroundCapability 在断言前做一次能力探测：
// 有些会话（锁屏、远程会话、前台被其它进程独占）根本不允许本进程切换前台，
// 此时"关闭后前台仍是主窗"这一物理属性不可观测，只能显式 Skip 并说明原因；
// 只要系统允许切换，后续断言仍严格生效（不放水）。
func requireForegroundCapability(t *testing.T, hwnd uintptr) {
	t.Helper()
	forceForegroundWindow(hwnd)
	if fg, _, _ := modalGetForeground.Call(); fg != hwnd {
		t.Skipf("当前会话拒绝前台切换（foreground=%#x main=%#x）：无法观测关闭后的前台归属", fg, hwnd)
	}
}
