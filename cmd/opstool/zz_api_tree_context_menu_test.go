package main

// zz_api_tree_context_menu_test.go · API 集合树右键上下文菜单回归。
//
// 覆盖：
//  1) 三处右键（集合 / 接口 / 空白区）命中后自动切换选中态并弹出对应菜单项；
//  2) 完整 CRUD 与标签联动（重命名含空名拦截、新建请求、创建副本、删除集合/请求、标签回落）；
//  3) 删除/重命名全部走自绘弹窗（注入 seam 验证，非原生 MessageBoxW）；
//  4) F2 / Delete 快捷键；
//  5) 10 轮弹出/关闭菜单后 GR_GDIOBJECTS 净增长为 0。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func apiTreeWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{
		{id: "c1", name: "订单服务", reqs: []apiRequestSpec{
			{id: "r1", name: "健康检查", method: "GET", url: "https://api.example.com/health"},
			{id: "r2", name: "订单列表", method: "POST", url: "https://api.example.com/orders",
				headers: []apiHeader{{key: "Accept", value: "application/json"}},
				body:    `{"limit":20}`, bodyType: apiBodyJSON,
				asserts: []apiAssert{{Kind: apiAssertStatus, Op: "=", Value: "200"}}},
		}},
		{id: "c2", name: "用户服务", reqs: []apiRequestSpec{
			{id: "r3", name: "用户详情", method: "GET", url: "https://api.example.com/users/1"},
		}},
	}
	a.activeColl, a.activeReq = 0, 0
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}}
	a.activeTabIndex = 0
	a.sidebarTab = 0
	a.method, a.url = "GET", "https://api.example.com/health"
	return d
}

// paintTree 渲染侧栏并返回集合行 / 请求行的命中矩形。
func paintTree(t *testing.T, d *nativeWindow) (collRect, reqRect wapi.RECT, ok bool) {
	t.Helper()
	// 命中登记不依赖真实 DC：dc=0 时布局仍按 DPI 计算，足以验证右键目标。
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintAPI(0, area)
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "api-coll":
			// 集合行命中以集合下标编码在 action.n 中。
			if h.action.n == d.app.api.findCollectionIndex("c2") && collRect.Right <= collRect.Left {
				collRect = h.rect
			}
		case "api-req":
			if h.action.b == "r2" && reqRect.Right <= reqRect.Left {
				reqRect = h.rect
			}
		}
	}
	return collRect, reqRect, collRect.Right > collRect.Left && reqRect.Right > reqRect.Left
}

// TestAPITreeContextMenuCollection 右键集合：切选中 + 菜单项。
func TestAPITreeContextMenuCollection(t *testing.T) {
	d := apiTreeWindow(t)
	collRect, _, ok := paintTree(t, d)
	if !ok {
		t.Fatal("集合树未登记集合命中")
	}
	cx, cy := (collRect.Left+collRect.Right)/2, (collRect.Top+collRect.Bottom)/2
	if !d.openAPIContextMenuEx(cx, cy) {
		t.Fatal("集合右键未命中")
	}
	// 命中节点后自动切换选中态。
	if d.app.api.selectedAPICollectionID() != "c2" || d.app.api.activeCollectionID() != "c1" {
		t.Fatalf("右键集合目标或编辑器归属错误：%q / %q", d.app.api.selectedAPICollectionID(), d.app.api.activeCollectionID())
	}

	items := checkAPIMenu(t, d, "用户服务")
	want := []string{"new-request", "rename", "delete"}
	for _, w := range want {
		if !menuHasValue(items, w) {
			t.Fatalf("集合菜单缺 %q：%+v", w, items)
		}
	}
	// 危险项标记与分隔线存在。
	danger := 0
	sep := 0
	for _, it := range items {
		if it.danger {
			danger++
		}
		if it.sep {
			sep++
		}
	}
	if danger != 1 || sep < 2 {
		t.Fatalf("集合菜单危险项=%d 分隔线=%d", danger, sep)
	}
	// 删除集合文案应写明名称与请求数。
	for _, it := range items {
		if it.kind == "delete" {
			if !strings.Contains(it.label, "删除集合") {
				t.Fatalf("删除项标题=%q", it.label)
			}
		}
	}
	d.closeMenuPopup()
}

// TestAPITreeContextMenuRequest 右键接口：切选中 + 菜单项。
func TestAPITreeContextMenuRequest(t *testing.T) {
	d := apiTreeWindow(t)
	_, reqRect, ok := paintTree(t, d)
	if !ok {
		t.Fatal("集合树未登记请求命中")
	}
	cx, cy := (reqRect.Left+reqRect.Right)/2, (reqRect.Top+reqRect.Bottom)/2
	if !d.openAPIContextMenuEx(cx, cy) {
		t.Fatal("接口右键未命中")
	}
	if d.app.api.activeRequestID() != "r2" {
		t.Fatalf("右键未切换选中请求：%q", d.app.api.activeRequestID())
	}
	items := checkAPIMenu(t, d, "订单列表")
	for _, w := range []string{"open", "curl", "rename", "duplicate", "delete"} {
		if !menuHasValue(items, w) {
			t.Fatalf("接口菜单缺 %q：%+v", w, items)
		}
	}
	d.closeMenuPopup()
}

// TestAPITreeContextMenuBlank 右键空白区：仅集合视图生效，含新建集合。
func TestAPITreeContextMenuBlank(t *testing.T) {
	d := apiTreeWindow(t)
	// 侧栏树底部空白（集合视图）。
	x, y := d.px(30), d.px(700)
	if !d.openAPIContextMenuEx(x, y) {
		t.Fatal("空白区右键未命中")
	}

	items := checkAPIMenu(t, d, "")
	for _, w := range []string{"new-collection", "import-curl", "refresh"} {
		if !menuHasValue(items, w) {
			t.Fatalf("空白菜单缺 %q：%+v", w, items)
		}
	}
	d.closeMenuPopup()
	// 历史/环境视图不应弹出空白菜单。
	d.app.api.sidebarTab = 1
	if d.openAPIContextMenuEx(x, y) {
		t.Fatal("非集合视图不应弹出空白菜单")
	}
	d.app.api.sidebarTab = 0
}

func checkAPIMenu(t *testing.T, d *nativeWindow, title string) []explorerMenuEntry {
	t.Helper()
	m := d.explorerMenu
	if !m.open || m.header != title || m.onChoose == nil || d.toolPopup.open {
		t.Fatalf("API 菜单未使用对象浏览器组件: %q", m.header)
	}
	for _, it := range m.items {
		if !it.sep && it.icon == menuIconNone || it.kind == "rename" && it.shortcut != "F2" || it.kind == "delete" && (!it.danger || it.icon != menuIconTrash || it.shortcut != "Del") {
			t.Fatalf("菜单图标或快捷键异常: %+v", it)
		}
	}
	return m.items
}

func menuHasValue(items []explorerMenuEntry, want string) bool {
	for _, it := range items {
		if it.kind == want {
			return true
		}
	}
	return false
}

// TestAPITreeRenameCollection 集合重命名（含空名拦截）与持久化语义。
func TestAPITreeRenameCollection(t *testing.T) {
	d := apiTreeWindow(t)
	// 注入 seam：模拟弹窗输入（不进入消息循环）。
	var gotColl, gotReq string
	prev := apiTreePromptHook
	apiTreePromptHook = func(dd *nativeWindow, collID, reqID string) bool {
		gotColl, gotReq = collID, reqID
		return true
	}
	t.Cleanup(func() { apiTreePromptHook = prev })

	d.apiCtxColl, d.apiCtxReq = "c1", ""
	d.handleAPIContextChoice("rename")
	if gotColl != "c1" || gotReq != "" {
		t.Fatalf("重命名 seam 参数=%q/%q", gotColl, gotReq)
	}
	// 空名被拒绝（直接调用真实改名实现）。
	if d.renameAPICollection("c1", "   ") {
		t.Fatal("空名不应通过")
	}
	if d.app.api.collections[0].name != "订单服务" {
		t.Fatal("空名不应改名")
	}
	if !d.renameAPICollection("c1", "订单服务-新") {
		t.Fatal("改名失败")
	}
	if d.app.api.collections[0].name != "订单服务-新" {
		t.Fatalf("改名未生效：%q", d.app.api.collections[0].name)
	}
}

// TestAPITreeRenameRequestSyncsTabTitle 接口重命名同步已开标签标题。
func TestAPITreeRenameRequestSyncsTabTitle(t *testing.T) {
	d := apiTreeWindow(t)
	a := &d.app.api
	if !d.renameAPIRequest("c1", "r1", "健康检查-新") {
		t.Fatal("重命名失败")
	}
	tab := a.openTabs[0]
	if got := d.apiTabTitle(tab); got != "健康检查-新" {
		t.Fatalf("标签标题未同步：%q", got)
	}
	// 空名拦截。
	if d.renameAPIRequest("c1", "r1", "") {
		t.Fatal("空名不应通过")
	}
	if a.collections[0].reqs[0].name != "健康检查-新" {
		t.Fatal("空名不应改名")
	}
}

// TestAPITreeNewRequestUnderCollection 集合右键新建请求 → 展开并打开标签。
func TestAPITreeNewRequestUnderCollection(t *testing.T) {
	d := apiTreeWindow(t)
	a := &d.app.api
	before := len(a.collections[1].reqs)
	d.apiCtxColl, d.apiCtxReq = "c2", ""
	d.handleAPIContextChoice("new-request")
	if len(a.collections[1].reqs) != before+1 {
		t.Fatalf("未在集合下新建请求：%d", len(a.collections[1].reqs))
	}
	if a.activeCollectionID() != "c2" {
		t.Fatalf("未切换到目标集合：%q", a.activeCollectionID())
	}
	newID := a.collections[1].reqs[len(a.collections[1].reqs)-1].id
	if a.activeRequestID() != newID {
		t.Fatalf("新请求未成为活动请求：%q", a.activeRequestID())
	}
	if !a.expandedCollections["c2"] {
		t.Fatal("目标集合未展开")
	}
	// 对应标签页已打开。
	found := false
	for _, tab := range a.openTabs {
		if tab.collID == "c2" && tab.reqID == newID {
			found = true
		}
	}
	if !found {
		t.Fatal("新请求标签页未打开")
	}
}

// TestAPITreeDuplicateRequest 创建副本：深拷贝字段 + 名称后缀 + 持久化。
func TestAPITreeDuplicateRequest(t *testing.T) {
	d := apiTreeWindow(t)
	a := &d.app.api
	coll := &a.collections[0]
	before := len(coll.reqs)
	src := coll.reqs[1]
	d.apiCtxColl, d.apiCtxReq = "c1", "r2"
	d.handleAPIContextChoice("duplicate")
	if len(a.collections[0].reqs) != before+1 {
		t.Fatalf("副本未创建：%d", len(a.collections[0].reqs))
	}
	dup := a.collections[0].reqs[len(a.collections[0].reqs)-1]
	if dup.id == src.id {
		t.Fatal("副本 ID 未重新生成")
	}
	if dup.name != src.name+" 副本" {
		t.Fatalf("副本名称=%q want %q", dup.name, src.name+" 副本")
	}
	if dup.method != src.method || dup.url != src.url || dup.body != src.body ||
		dup.bodyType != src.bodyType || dup.auth != src.auth || dup.timeoutSec != src.timeoutSec {
		t.Fatalf("副本字段未保持一致：%+v vs %+v", dup, src)
	}
	if len(dup.headers) != len(src.headers) || len(dup.asserts) != len(src.asserts) {
		t.Fatalf("副本请求头/断言未深拷贝：%d/%d", len(dup.headers), len(dup.asserts))
	}
	// 深拷贝：修改副本不应影响源。
	dup.headers[0].value = "text/plain"
	if a.collections[0].reqs[1].headers[0].value == "text/plain" {
		t.Fatal("副本与源共享了请求头切片")
	}
	// 副本成为活动请求。
	if a.activeRequestID() != dup.id {
		t.Fatalf("副本未成为活动请求：%q", a.activeRequestID())
	}
}

// TestAPITreeDeleteRequestClosesTab 删除接口 → 关闭其标签并回落。
func TestAPITreeDeleteRequestClosesTab(t *testing.T) {
	d := apiTreeWindow(t)
	a := &d.app.api
	// 打开两个标签，删除其中一个。
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}, {collID: "c1", reqID: "r2"}}
	a.activeTabIndex = 1
	d.selectAPIRequest("c1", "r2")

	confirmed := false
	prevHook := apiTreeConfirmHook
	apiTreeConfirmHook = func(dd *nativeWindow, title, msg string, onOK func()) bool {
		confirmed = true
		if !strings.Contains(msg, "订单列表") {
			t.Fatalf("确认文案未含请求名：%q", msg)
		}
		onOK()
		return true
	}
	t.Cleanup(func() { apiTreeConfirmHook = prevHook })

	d.apiCtxColl, d.apiCtxReq = "c1", "r2"
	d.handleAPIContextChoice("delete")
	if !confirmed {
		t.Fatal("删除未走确认弹窗")
	}
	if a.findRequestIndex("c1", "r2") >= 0 {
		t.Fatal("请求未删除")
	}
	for _, tab := range a.openTabs {
		if tab.reqID == "r2" {
			t.Fatal("被删请求的标签未关闭")
		}
	}
	if len(a.openTabs) != 1 || a.openTabs[0].reqID != "r1" {
		t.Fatalf("剩余标签异常：%+v", a.openTabs)
	}
}

// TestAPITreeDeleteCollectionClosesTabsAndFallsBack 删除集合 → 关闭归属标签，无标签回落草稿。
func TestAPITreeDeleteCollectionClosesTabsAndFallsBack(t *testing.T) {
	d := apiTreeWindow(t)
	a := &d.app.api
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}, {collID: "c1", reqID: "r2"}}
	a.activeTabIndex = 0
	d.selectAPIRequest("c1", "r1")

	prevHook := apiTreeConfirmHook
	apiTreeConfirmHook = func(dd *nativeWindow, title, msg string, onOK func()) bool {
		if !strings.Contains(msg, "订单服务") || !strings.Contains(msg, "2 个请求") {
			t.Fatalf("确认文案不完整：%q", msg)
		}
		onOK()
		return true
	}
	t.Cleanup(func() { apiTreeConfirmHook = prevHook })

	d.apiCtxColl, d.apiCtxReq = "c1", ""
	d.handleAPIContextChoice("delete")
	if a.findCollectionIndex("c1") >= 0 {
		t.Fatal("集合未删除")
	}
	if len(a.openTabs) != 1 {
		t.Fatalf("应回落到 1 个默认标签，实得 %d：%+v", len(a.openTabs), a.openTabs)
	}
	if !a.openTabs[0].isDraft() {
		t.Fatal("回落标签应为草稿标签")
	}
	if got := d.apiTabTitle(a.openTabs[0]); got != "请求 1" {
		t.Fatalf("回落标签标题=%q want 请求 1", got)
	}
}

// TestAPITreeConfirmCancelKeepsData 确认弹窗取消不删数据。
func TestAPITreeConfirmCancelKeepsData(t *testing.T) {
	d := apiTreeWindow(t)
	prevHook := apiTreeConfirmHook
	apiTreeConfirmHook = func(dd *nativeWindow, title, msg string, onOK func()) bool {
		return true // 模拟用户点「取消」：不执行 onOK
	}
	t.Cleanup(func() { apiTreeConfirmHook = prevHook })

	d.apiCtxColl, d.apiCtxReq = "c1", "r2"
	d.handleAPIContextChoice("delete")
	if d.app.api.findRequestIndex("c1", "r2") < 0 {
		t.Fatal("取消后请求不应被删除")
	}
	d.apiCtxColl, d.apiCtxReq = "c2", ""
	d.handleAPIContextChoice("delete")
	if d.app.api.findCollectionIndex("c2") < 0 {
		t.Fatal("取消后集合不应被删除")
	}
}

// TestAPITreeOpenAndCopyCurl 打开请求与复制 cURL。
func TestAPITreeOpenAndCopyCurl(t *testing.T) {
	d := apiTreeWindow(t)
	a := &d.app.api
	d.apiCtxColl, d.apiCtxReq = "c2", "r3"
	d.handleAPIContextChoice("open")
	if a.activeRequestID() != "r3" {
		t.Fatalf("打开请求未生效：%q", a.activeRequestID())
	}
	prev := clipboardWriter
	var copied string
	clipboardWriter = func(_ uintptr, text string) bool { copied = text; return true }
	t.Cleanup(func() { clipboardWriter = prev })

	d.apiCtxColl, d.apiCtxReq = "c1", "r2"
	d.handleAPIContextChoice("curl")
	if !strings.Contains(copied, "curl -X POST") || !strings.Contains(copied, "/orders") {
		t.Fatalf("cURL 内容异常：%q", copied)
	}
	if !strings.Contains(copied, "--data-raw") {
		t.Fatalf("cURL 应含请求体：%q", copied)
	}
}

// TestAPITreeShortcutKeys F2 / Delete 映射与派发。
func TestAPITreeShortcutKeys(t *testing.T) {
	if apiTreeKeyAction(0x71) != "rename" || apiTreeKeyAction(0x2E) != "delete" {
		t.Fatal("F2/Delete 映射错误")
	}
	if apiTreeKeyAction(0x41) != "" {
		t.Fatal("其它按键不应映射")
	}
	d := apiTreeWindow(t)
	var renamed bool
	prev := apiTreePromptHook
	apiTreePromptHook = func(dd *nativeWindow, collID, reqID string) bool { renamed = true; return true }
	t.Cleanup(func() { apiTreePromptHook = prev })
	if !d.apiHandleTreeKey(0x71) {
		t.Fatal("F2 未消费")
	}
	if !renamed {
		t.Fatal("F2 未触发重命名")
	}
	// 非集合视图不消费。
	d.app.api.sidebarTab = 2
	if d.apiHandleTreeKey(0x71) {
		t.Fatal("非集合视图不应消费 F2")
	}
	d.app.api.sidebarTab = 0
}

// TestAPITreeMenuGDINoLeak 10 轮弹出/关闭集合与接口菜单，GDI 净增长为 0。
func TestAPITreeMenuGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := apiTreeWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1200, 800)

	round := func() {
		d.hits.reset()
		d.paintAPI(surface.dc, area)
		for _, req := range []string{"", "r1"} {
			d.apiCtxColl, d.apiCtxReq = "c1", req
			d.openAPIObjectMenu(wapi.POINT{})
			d.paintMenuAt(surface.dc, box(0, 0, d.px(240), d.px(320)))
			for i, r := range d.explorerMenu.itemRects {
				if !d.explorerMenu.items[i].sep && r.Bottom-r.Top != d.px(menuRowHeight) {
					t.Fatal("菜单行高未对齐")
				}
			}
			d.closeMenuPopup()
		}
	}
	round() // 预热
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round()
	}
	after := gdiHandleCount()
	t.Logf("集合树右键菜单 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after-before != 0 {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

var _ = wapi.RECT{}
