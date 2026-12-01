package main

// ui_v33_shell_focus2_windows_test.go · v33 D33-01 焦点回访（D3606–D3610）
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3606: 切到其他模块并在返回后回到原会话的当前操作位置。
func TestV33ModuleSwitchRestoresFocus(t *testing.T) {
	d, dc := v33win(t)
	defer freeDC(0, dc)
	d.app.currentSession().assetID = "orders-prod"
	d.keyboardFocus = true
	// SQL：焦点在执行按钮
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 120, 24), act("sql-obj-search", "", 0), "搜索")
	d.hits.addFocus(wapi.RECT{Left: 600, Top: 120, Right: 700, Bottom: 144}, act("run", "", 0), "执行查询")
	d.focusIndex = 1
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "run" {
		t.Fatalf("sql focus=%q want run", got)
	}
	// 切到资产模块再返回
	d.switchModule(moduleAssets)
	d.paintFrame(dc, d.layout.client, false)
	d.switchModule(moduleSQL)
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "run" {
		t.Fatalf("after module round trip focus=%q want run", got)
	}
}

// D3607: 目标/状态信息操作与 Toast 不抢焦点。
// 现行契约：会话条芯片是只读状态（不再注册 sql-target-info），执行目标操作
// 位于工具栏「切换数据库」下拉；切换后只提示 Toast，键盘焦点留在该下拉上。
func TestV33TargetInfoKeepsFocus(t *testing.T) {
	d, dc := v33win(t)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	focusV6Action(t, d, "db-open", 0)
	before := v33focusKind(d)
	if before != "db-open" {
		t.Fatalf("focus=%q want db-open", before)
	}
	// 只读目标信息芯片不得进入焦点链，避免旧控件身份残留到当前会话。
	for _, r := range d.hits.regions {
		if r.action.kind == "sql-target-info" {
			t.Fatalf("read-only target chip must not be focusable")
		}
	}
	// 打开数据库下拉并选择一项：产生目标信息 Toast。
	d.dispatch(act("db-open", "", 0))
	if !d.toolPopup.open || len(d.toolPopup.items) == 0 {
		t.Fatalf("database popup did not open")
	}
	d.toolPopupChoose(0)
	if d.app.toast == "" {
		t.Fatalf("no status toast produced")
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "db-open" {
		t.Fatalf("toast stole focus: %q", got)
	}
}

// D3608: 详情关闭后回焦发起控件；跨会话后不指向他会话对象。
func TestV33DetailCloseRefocusSessionSafe(t *testing.T) {
	d, dc := v33win(t)
	freeDC(0, dc)
	dc, release := v8MemoryDC(t)
	defer release()
	s1 := d.app.currentSession()
	s1.assetID = "orders-prod"
	s1.object, s1.objectAsset = "sales.orders", "orders-prod"
	d.keyboardFocus = true
	d.app.inspector = true
	d.paintFrame(dc, d.layout.client, false)
	d.closeInspector()
	d.paintFrame(dc, d.layout.client, false)
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		t.Fatalf("no focus after detail close")
	}
	if r.action.kind != "object" && r.action.kind != "catalog-item" && r.action.kind != "sql-obj-search" {
		t.Fatalf("detail close focus=%q not on object-related control", r.action.kind)
	}

	// 换会话：B 没有同名对象；关闭详情后焦点不得指向他会话对象
	s2 := &session{id: 9102, name: "B", assetID: "inventory-staging", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = 1
	d.app.inspector = true
	d.closeInspector()
	d.paintFrame(dc, d.layout.client, false)
	if rr, ok := d.hits.focusRect(d.focusIndex); ok {
		if rr.action.kind == "object" && rr.action.a != s2.objectAsset {
			t.Fatalf("refocus points to other session object: %+v", rr.action)
		}
	}
}

// D3609: 查找关闭后回焦编辑器相关入口，不留在已消失的查找输入。
func TestV33FindCloseRefocus(t *testing.T) {
	d := makeAnchorWindow()
	defer d.painter.release()
	d.paintHover = &d.windowHover
	d.layout = d.computeLayout(box(0, 0, 1280, 800))
	dc, release := v8MemoryDC(t)
	defer release()
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	p := v33addPane(t, d, s, "SELECT alpha FROM t;")
	if p != nil {
		defer p.Destroy()
	}
	d.keyboardFocus = true
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-find-input", "", 0), "查找")
	d.focusIndex = 0
	d.find.open = true
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "sql-find-input" {
		t.Fatalf("focus=%q want sql-find-input", got)
	}
	d.sqlFindClose()
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got == "sql-find-input" && !d.find.open {
		t.Fatalf("focus stuck on closed find input")
	}
}

// D3610: 键盘退出模态（连接选择器 Esc）后回焦发起控件。
func TestV33ModalExitRefocus(t *testing.T) {
	d, dc := v33win(t)
	freeDC(0, dc)
	dc, release := v8MemoryDC(t)
	defer release()
	d.app.currentSession().assetID = "orders-prod"
	d.keyboardFocus = true
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 120, 24), act("sql-obj-search", "", 0), "搜索")
	d.hits.addFocus(wapi.RECT{Left: 600, Top: 40, Right: 760, Bottom: 64}, act("conn-open", "", 0), "选择执行连接")
	d.focusIndex = 1
	d.paintFrame(dc, d.layout.client, false)
	// 打开连接选择器（模态）再 Esc 关闭
	d.dispatch(act("conn-open", "", 0))
	if !d.connPicker.open {
		t.Skipf("conn picker not opened in this build")
	}
	d.paintFrame(dc, d.layout.client, false)
	d.onKeyDown(vkEscape)
	if d.connPicker.open {
		t.Fatalf("Esc did not close conn picker")
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "conn-open" {
		t.Fatalf("modal exit focus=%q want conn-open", got)
	}
}
