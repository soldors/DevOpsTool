package main

// zz_sidebar_filter_input_test.go · API / SSH 侧栏筛选框的原生 EDIT 与实时过滤回归。
//
// 覆盖：
//  1) 点击筛选框 → 原生 EDIT 可见、落在筛选框客户区内并获得焦点；
//  2) 真实 WM_CHAR 输入驱动实时过滤（集合名/请求名/URL 片段/无命中）；
//  3) 清空 ×、Esc 清空并恢复完整列表；
//  4) SSH 主机筛选同样可聚焦/输入/过滤；
//  5) SQL→API→SSH→SQL 切换时非当前模块的编辑框均已隐藏；
//  6) 10 轮「切模块→输入→清空→切回」GDI 净增长为 0。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// newFilterHostWindow 创建真实宿主窗口（承载原生 EDIT 子控件）。
// 必须锁定 OS 线程：跨线程创建子窗口会向父窗口线程同步派发消息而阻塞。
func newFilterHostWindow(t *testing.T) uintptr {
	t.Helper()
	runtime.LockOSThread()
	hInst := wapi.GetModuleHandleW("")
	// WS_POPUP|WS_VISIBLE
	hwnd := wapi.CreateWindowEx(0, "STATIC", "", 0x80000000|0x10000000, 0, 0, 1280, 800, 0, 0, hInst, 0)
	if hwnd == 0 {
		t.Fatal("无法创建宿主窗口")
	}
	t.Cleanup(func() {
		procDestroyWindow.Call(hwnd)
		runtime.UnlockOSThread()
	})
	return hwnd
}

// sidebarFilterFixture 构造带宿主窗口、已绘制一帧（含筛选框矩形）的 API 窗口。
func sidebarFilterFixture(t *testing.T) (*nativeWindow, uintptr, wapi.RECT) {
	t.Helper()
	d := apiUXWindow(t)
	d.hwnd = newFilterHostWindow(t)
	area := v5WorkArea(1280, 800)
	d.layout.workArea = area
	a := &d.app.api
	a.collections = []apiCollection{
		{id: "c1", name: "订单服务", reqs: []apiRequestSpec{
			{id: "r1", name: "健康检查", method: "GET", url: "https://api.example.com/health"},
			{id: "r2", name: "订单列表", method: "POST", url: "https://api.example.com/orders"},
		}},
		{id: "c2", name: "用户服务", reqs: []apiRequestSpec{
			{id: "r3", name: "用户详情", method: "GET", url: "https://api.example.com/users/1"},
		}},
	}
	a.activeColl, a.activeReq = 0, 0
	a.sidebarTab = 0
	a.method, a.url = "GET", "https://api.example.com/health"
	d.hits.reset()
	d.paintAPI(0, area)
	t.Cleanup(func() {
		for _, kind := range []string{sidebarFilterAPI, sidebarFilterSSH} {
			if h := d.sidebarFilterEdit(kind); h != 0 {
				procDestroyWindow.Call(h)
			}
		}
	})
	return d, d.hwnd, a.sidebarSearchRect
}

// TestSidebarFilterInputAPIFocusAndPlacement 点击筛选框 → EDIT 可见、位置正确、可获焦。
func TestSidebarFilterInputAPIFocusAndPlacement(t *testing.T) {
	d, _, field := sidebarFilterFixture(t)
	if field.Right <= field.Left {
		t.Fatal("筛选框矩形未登记")
	}
	edit := d.sidebarFilterEdit(sidebarFilterAPI)
	if edit == 0 {
		t.Fatal("API 筛选框未创建原生 EDIT")
	}
	if !wapi.IsWindowVisible(edit) {
		t.Fatal("API 筛选框 EDIT 不可见")
	}
	// 位置严格落在筛选框客户区内。
	var wr wapi.RECT
	wapi.GetWindowRect(edit, &wr)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	left, top := wr.Left-origin.X, wr.Top-origin.Y
	if left < field.Left || top < field.Top || wr.Right-origin.X > field.Right || wr.Bottom-origin.Y > field.Bottom {
		t.Fatalf("EDIT 越出筛选框：edit=(%d,%d,%d,%d) field=%+v",
			left, top, wr.Right-origin.X, wr.Bottom-origin.Y, field)
	}
	// 点击外框（含放大镜周边留白）也能激活焦点。
	if !d.focusSidebarFilter(sidebarFilterAPI) {
		t.Fatal("focusSidebarFilter 失败")
	}
	if f, _, _ := uiaNativeFocus.Call(); f != edit {
		t.Fatalf("焦点未落到筛选框：focus=%d edit=%d", f, edit)
	}
}

// TestSidebarFilterInputAPILiveFiltering 真实 WM_CHAR 驱动实时过滤。
func TestSidebarFilterInputAPILiveFiltering(t *testing.T) {
	d, _, _ := sidebarFilterFixture(t)
	edit := d.sidebarFilterEdit(sidebarFilterAPI)
	if edit == 0 {
		t.Fatal("缺少原生 EDIT")
	}
	typeIn := func(s string) {
		for _, r := range s {
			wapi.SendMessageW(edit, 0x0102, uintptr(r), 1) // WM_CHAR
		}
	}
	// 1) 集合名命中
	typeIn("用户")
	if d.app.api.sidebarSearch != "用户" {
		t.Fatalf("过滤词=%q want 用户", d.app.api.sidebarSearch)
	}
	if !apiSidebarMatches(d.app.api.sidebarSearch, d.app.api.collections[1]) {
		t.Fatal("集合名应命中")
	}
	if apiSidebarMatches(d.app.api.sidebarSearch, d.app.api.collections[0]) {
		t.Fatal("非命中集合不应通过")
	}
	// 2) 请求 URL 片段命中（且自动展开以便展示命中接口）
	d.clearSidebarFilter(sidebarFilterAPI)
	d.app.api.expandedCollections = map[string]bool{}
	typeIn("orders")
	nodes := d.app.api.apiTreeNodes()
	hit := false
	for _, n := range nodes {
		if n.reqID == "r2" {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("URL 片段应命中订单列表，节点=%+v", nodes)
	}
	// 3) HTTP 方法命中
	d.clearSidebarFilter(sidebarFilterAPI)
	typeIn("post")
	foundMethod := false
	for _, n := range d.app.api.apiTreeNodes() {
		if n.reqID == "r2" {
			foundMethod = true
		}
	}
	if !foundMethod {
		t.Fatal("HTTP 方法应命中")
	}
	// 4) 无命中 → 树为空（驱动「无匹配集合或请求」空态）
	d.clearSidebarFilter(sidebarFilterAPI)
	typeIn("不存在xyz")
	if nodes := d.app.api.apiTreeNodes(); len(nodes) != 0 {
		t.Fatalf("无命中时树应为空，实得 %d 个节点", len(nodes))
	}
	// 5) Esc 清空并恢复
	wapi.SendMessageW(edit, 0x0100, uintptr(vkEscape), 0) // WM_KEYDOWN VK_ESCAPE
	if d.app.api.sidebarSearch != "" {
		t.Fatalf("Esc 未清空筛选：%q", d.app.api.sidebarSearch)
	}
	if n := len(d.app.api.apiTreeNodes()); n == 0 {
		t.Fatal("清空后应恢复集合树")
	}
}

// TestSidebarFilterInputAPIClearButton 清空 × 生效。
func TestSidebarFilterInputAPIClearButton(t *testing.T) {
	d, _, _ := sidebarFilterFixture(t)
	edit := d.sidebarFilterEdit(sidebarFilterAPI)
	for _, r := range "订单" {
		wapi.SendMessageW(edit, 0x0102, uintptr(r), 1)
	}
	if d.app.api.sidebarSearch == "" {
		t.Fatal("输入未生效")
	}
	// 非空时应登记清空按钮命中。
	d.hits.reset()
	d.paintAPI(0, v5WorkArea(1280, 800))
	hasClear := false
	for _, h := range d.hits.regions {
		if h.action.kind == "api-sidebar-search-clear" {
			hasClear = true
		}
	}
	if !hasClear {
		t.Fatal("非空筛选应显示清空 ×")
	}
	d.clearSidebarFilter(sidebarFilterAPI)
	if d.app.api.sidebarSearch != "" {
		t.Fatalf("清空失败：%q", d.app.api.sidebarSearch)
	}
	if got := nativeEditText(edit); got != "" {
		t.Fatalf("EDIT 文本未清空：%q", got)
	}
}

// TestSidebarFilterInputHistoryAndEnvTabs 历史/环境页签同样可过滤。
func TestSidebarFilterInputHistoryAndEnvTabs(t *testing.T) {
	d, _, _ := sidebarFilterFixture(t)
	a := &d.app.api
	a.sidebarTab = 1
	a.history = []apiHistoryEntry{
		{id: 1, method: "GET", url: "https://api.example.com/health", label: "健康检查", code: 200},
		{id: 2, method: "POST", url: "https://api.example.com/orders", label: "订单列表", code: 500},
	}
	if got := len(a.apiHistoryFiltered()); got != 2 {
		t.Fatalf("历史无筛选应全量：%d", got)
	}
	a.sidebarSearch = "post"
	if got := a.apiHistoryFiltered(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("历史按方法过滤异常：%v", got)
	}
	// historyEntries 按 id 倒序（最新在前）：id=2 排在索引 0。
	a.sidebarSearch = "500"
	if got := a.apiHistoryFiltered(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("历史按状态码过滤异常：%v", got)
	}
	a.sidebarSearch = "200"
	if got := a.apiHistoryFiltered(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("历史按状态码过滤异常(200)：%v", got)
	}
	a.sidebarSearch = ""
	// 环境按名称/变量键过滤
	a.environments = []apiEnvironment{
		{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://t"}}},
		{id: "e2", name: "生产", vars: []apiVar{{key: "token", value: "x"}}},
	}
	a.sidebarSearch = "生产"
	if got := a.apiEnvFiltered(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("环境按名称过滤异常：%v", got)
	}
	a.sidebarSearch = "base_url"
	if got := a.apiEnvFiltered(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("环境按变量键过滤异常：%v", got)
	}
}

// TestSidebarFilterInputSSH SSH 主机筛选同样可聚焦/输入/过滤。
func TestSidebarFilterInputSSH(t *testing.T) {
	d := apiUXWindow(t)
	d.hwnd = newFilterHostWindow(t)
	area := v5WorkArea(1280, 800)
	d.layout.workArea = area
	d.app.module = moduleSSH
	s := &d.app.ssh
	s.hosts = []sshHost{
		{id: "h1", name: "alpha", host: "10.0.0.1", port: "22", user: "root"},
		{id: "h2", name: "beta", host: "10.0.0.2", port: "2222", user: "ops"},
	}
	s.hostSel = -1
	d.hits.reset()
	d.paintSSH(0, area)
	edit := d.sidebarFilterEdit(sidebarFilterSSH)
	if edit == 0 {
		t.Fatal("SSH 筛选框未创建原生 EDIT")
	}
	if !wapi.IsWindowVisible(edit) {
		t.Fatal("SSH 筛选框 EDIT 不可见")
	}
	if field := d.app.ssh.filterRect; field.Right <= field.Left {
		t.Fatal("SSH 筛选框矩形未登记")
	}
	if !d.focusSidebarFilter(sidebarFilterSSH) {
		t.Fatal("SSH 筛选框聚焦失败")
	}
	if f, _, _ := uiaNativeFocus.Call(); f != edit {
		t.Fatalf("SSH 焦点未落到筛选框：focus=%d edit=%d", f, edit)
	}
	for _, r := range "beta" {
		wapi.SendMessageW(edit, 0x0102, uintptr(r), 1)
	}
	if d.app.ssh.hostFilter != "beta" {
		t.Fatalf("hostFilter=%q want beta", d.app.ssh.hostFilter)
	}
	filtered := d.app.ssh.sshFilteredHosts()
	if len(filtered) != 1 || d.app.ssh.hosts[filtered[0]].id != "h2" {
		t.Fatalf("主机过滤异常：%v", filtered)
	}
	// 无匹配时文案应为「无匹配主机」
	d.app.ssh.hostFilter = "zzz"
	if filtered := d.app.ssh.sshFilteredHosts(); len(filtered) != 0 {
		t.Fatalf("无匹配过滤异常：%v", filtered)
	}
	if title, detail := sshHostsEmptyCopy(true); title != "无匹配主机" || detail == "" {
		t.Fatalf("无匹配文案=%q/%q", title, detail)
	}
}

// TestSidebarFilterInputCrossModuleHide 模块切换不穿透残留。
func TestSidebarFilterInputCrossModuleHide(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	d, _, _ := sidebarFilterFixture(t)
	// 先让 SSH 侧也创建出 EDIT（便于断言隐藏）。
	d.app.module = moduleSSH
	d.hits.reset()
	d.paintSSH(0, v5WorkArea(1280, 800))
	apiEdit := d.sidebarFilterEdit(sidebarFilterAPI)
	sshEdit := d.sidebarFilterEdit(sidebarFilterSSH)
	if apiEdit == 0 || sshEdit == 0 {
		t.Fatal("两个筛选框 EDIT 均应已创建")
	}

	d.switchModule(moduleSQL)
	if wapi.IsWindowVisible(apiEdit) || wapi.IsWindowVisible(sshEdit) {
		t.Fatal("SQL 模块下不应显示 API/SSH 筛选框")
	}
	d.switchModule(moduleAPI)
	d.paintAPI(0, v5WorkArea(1280, 800))
	if !wapi.IsWindowVisible(apiEdit) {
		t.Fatal("API 模块下筛选框应可见")
	}
	if wapi.IsWindowVisible(sshEdit) {
		t.Fatal("API 模块下 SSH 筛选框不应可见")
	}
	d.switchModule(moduleSSH)
	d.paintSSH(0, v5WorkArea(1280, 800))
	if !wapi.IsWindowVisible(sshEdit) {
		t.Fatal("SSH 模块下筛选框应可见")
	}
	if wapi.IsWindowVisible(apiEdit) {
		t.Fatal("SSH 模块下 API 筛选框不应可见")
	}
	d.switchModule(moduleSQL)
	if wapi.IsWindowVisible(apiEdit) || wapi.IsWindowVisible(sshEdit) {
		t.Fatal("回到 SQL 后两个筛选框都应隐藏")
	}
}

// TestSidebarFilterInputGDINoLeak 10 轮切换/输入/清空后 GDI 净增长为 0。
func TestSidebarFilterInputGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("APPDATA", t.TempDir())
	d, _, _ := sidebarFilterFixture(t)
	area := v5WorkArea(1280, 800)

	round := func() {
		d.switchModule(moduleAPI)
		d.paintAPI(0, area)
		if e := d.sidebarFilterEdit(sidebarFilterAPI); e != 0 {
			if !d.focusSidebarFilter(sidebarFilterAPI) {
				t.Fatal("聚焦失败")
			}
			for _, r := range "订单" {
				wapi.SendMessageW(e, 0x0102, uintptr(r), 1)
			}
			d.clearSidebarFilter(sidebarFilterAPI)
		}
		d.switchModule(moduleSSH)
		d.paintSSH(0, area)
		if e := d.sidebarFilterEdit(sidebarFilterSSH); e != 0 {
			d.focusSidebarFilter(sidebarFilterSSH)
			for _, r := range "beta" {
				wapi.SendMessageW(e, 0x0102, uintptr(r), 1)
			}
			d.clearSidebarFilter(sidebarFilterSSH)
		}
		d.switchModule(moduleSQL)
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
	t.Logf("侧栏筛选框 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after-before != 0 {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}
