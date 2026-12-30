package main

// zz_assets_module_bugfix_test.go · 资产模块 9 项修复的回归断言。
//
// 覆盖：无「环境」分组、三大类真实聚合与计数、按分类新建文案、
// 按类型打开（SQL 先建标签再切模块，标题不含内部 id）、侧栏最小宽度钳制、
// 编辑回填用户名 + 密码留空沿用已存密码。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// assetsBugfixWindow 构造资产模块窗口，并混入 API 集合与 SSH 主机真实数据。
func assetsBugfixWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleAssets
	d.app.assets = []asset{
		{id: "db1", name: "orders-prod", driver: "PostgreSQL", host: "10.0.0.8", port: "5432", db: "orders", kind: moduleSQL},
	}
	d.app.api.collections = []apiCollection{
		{id: "c1", name: "订单接口", reqs: []apiRequestSpec{{id: "r1", name: "列表"}, {id: "r2", name: "详情"}}},
	}
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "worker-01", host: "10.0.0.9", port: "22", user: "ops", authKind: sshAuthPassword},
	}
	d.refreshAssetsFromModules()
	return d
}

// TestAssetsModuleBugfixNoEnvironmentGroup 左侧与卡片不再出现任何「环境」节点/胶囊。
func TestAssetsModuleBugfixNoEnvironmentGroup(t *testing.T) {
	d := assetsBugfixWindow(t)
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAssets(0, area)
	hits := nightHits(d)
	if len(hits["inv-env-pick"]) != 0 {
		t.Fatalf("仍渲染环境筛选节点 %d 个", len(hits["inv-env-pick"]))
	}
	if len(hits["inv-kind-pick"]) != 4 {
		t.Fatalf("分类节点应为 4 个，实得 %d", len(hits["inv-kind-pick"]))
	}
	for _, label := range hits["inv-kind-pick"] {
		if strings.Contains(label, "环境") {
			t.Fatalf("分类中出现环境文案：%q", label)
		}
	}
}

// TestAssetsModuleBugfixAggregatesThreeKinds 三大类真实聚合与计数。
func TestAssetsModuleBugfixAggregatesThreeKinds(t *testing.T) {
	d := assetsBugfixWindow(t)
	counts := map[string]int{"db": 0, "api": 0, "ssh": 0}
	for _, a := range d.app.assets {
		switch a.kind {
		case moduleSQL:
			counts["db"]++
		case moduleAPI:
			counts["api"]++
		case moduleSSH:
			counts["ssh"]++
		}
	}
	if counts["db"] != 1 || counts["api"] != 1 || counts["ssh"] != 1 {
		t.Fatalf("聚合结果 db/api/ssh = %d/%d/%d want 1/1/1", counts["db"], counts["api"], counts["ssh"])
	}
	// API 集合卡片摘要展示真实请求数。
	var apiAsset asset
	for _, a := range d.app.assets {
		if a.kind == moduleAPI {
			apiAsset = a
		}
	}
	if !strings.Contains(apiAsset.host, "2 个请求") {
		t.Fatalf("API 集合摘要未反映真实请求数：%q", apiAsset.host)
	}
	// 幂等：重复刷新不得重复累加。
	before := len(d.app.assets)
	d.refreshAssetsFromModules()
	if len(d.app.assets) != before {
		t.Fatalf("重复聚合导致条目膨胀 %d → %d", before, len(d.app.assets))
	}
}

// TestAssetsModuleBugfixNewLabelPerKind 左下角新建按钮文案随分类变化。
func TestAssetsModuleBugfixNewLabelPerKind(t *testing.T) {
	d := assetsBugfixWindow(t)
	cases := []struct{ kind, want string }{
		{"sql", "新建数据库"},
		{"api", "新建集合"},
		{"ssh", "新建主机"},
		{"all", "新建资产"},
	}
	for _, c := range cases {
		d.app.inventory.kind = c.kind
		if got := d.assetsNewLabel(); got != c.want {
			t.Fatalf("分类 %q 的按钮文案=%q want %q", c.kind, got, c.want)
		}
	}
}

// TestAssetsModuleBugfixOpenQueryTitleAndBinding 打开查询：标题不含内部 id、绑定真实连接。
func TestAssetsModuleBugfixOpenQueryTitleAndBinding(t *testing.T) {
	d := assetsBugfixWindow(t)
	d.assetsOpen("db1")
	if d.app.module != moduleSQL {
		t.Fatalf("未切到 SQL 模块：%v", d.app.module)
	}
	s := d.app.currentSession()
	if s == nil {
		t.Fatal("未创建查询标签")
	}
	if s.assetID != "db1" {
		t.Fatalf("查询标签未绑定真实连接：%q", s.assetID)
	}
	if strings.Contains(s.name, "asset-") || strings.Contains(s.name, "db1") {
		t.Fatalf("标签标题暴露内部 id：%q", s.name)
	}
	if !strings.Contains(s.name, "orders-prod") || !strings.Contains(s.name, "查询") {
		t.Fatalf("标签标题不符合可读命名规范：%q", s.name)
	}
}

// TestAssetsModuleBugfixSidebarMinWidth 侧栏拖到极左时被钳制在 208 逻辑像素。
func TestAssetsModuleBugfixSidebarMinWidth(t *testing.T) {
	d := assetsBugfixWindow(t)
	if got := d.clampExplorerWidth(60, d.px(1440)); got != int32(SidebarCompactWidth) {
		t.Fatalf("侧栏最小宽度=%d want %d", got, SidebarCompactWidth)
	}
	// 常规宽度不被改动。
	if got := d.clampExplorerWidth(268, d.px(1440)); got != 268 {
		t.Fatalf("常规宽度被改写：%d", got)
	}
}

// TestAssetsModuleBugfixEditPrefillsUsername 编辑连接回填用户名；密码留空沿用已存密码。
func TestAssetsModuleBugfixEditPrefillsUsername(t *testing.T) {
	d := assetsBugfixWindow(t)
	d.authProv = newMockAuthProvider()
	// 模拟已保存凭据：用户名 + 密码。
	if err := d.authProv.Put("cred://local/orders", "userpass", map[string]string{
		"username": "ops_user", "password": "secret",
	}); err != nil {
		t.Fatal(err)
	}
	// 直接验证提交语义：仅有用户名、密码留空时保留凭据并更新用户名。
	dlg := &connDialogState{ref: "cred://local/orders", name: "orders", driver: "PostgreSQL",
		host: "10.0.0.8", port: "5432", db: "orders", username: "ops_user"}
	rec, secrets, err := dlg.connectionInput()
	if err != nil {
		t.Fatalf("用户名已填、密码留空不应报错：%v", err)
	}
	if rec.Name != "orders" {
		t.Fatalf("记录名=%q", rec.Name)
	}
	if secrets["username"] != "ops_user" {
		t.Fatalf("未保留用户名：%v", secrets)
	}
	if _, hasPwd := secrets["password"]; hasPwd {
		t.Fatal("密码留空时不应写入空密码，应沿用已存密码")
	}
}

// TestAssetsModuleBugfixSidebarSplitter 资产页侧栏可拖拽、钳制在 [208,420] 且与其它模块 0px 跳动。
func TestAssetsModuleBugfixSidebarSplitter(t *testing.T) {
	d := assetsBugfixWindow(t)
	area := v5WorkArea(1440, 900)

	// 默认宽度必须与 API / SQL 同源（切换模块分割线 0px 跳动）。
	if got, want := d.assetsSidebarWidth(area), d.apiSidebarWidth(area, 0); got != want {
		t.Fatalf("资产侧栏默认宽度 %d ≠ API %d（会跳动）", got, want)
	}

	// 绘制后必须存在 8px 拖拽热区，且中心落在侧栏右缘。
	d.hits.reset()
	d.paintAssets(0, area)
	var sash wapi.RECT
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "inv-sidebar-resize" {
			sash, found = h.rect, true
		}
	}
	if !found {
		t.Fatal("资产页缺少 inv-sidebar-resize 拖拽热区")
	}
	if w := sash.Right - sash.Left; w < d.px(6) {
		t.Fatalf("拖拽热区过窄：%d", w)
	}
	edge := area.Left + d.assetsSidebarWidth(area)
	if cx := (sash.Left + sash.Right) / 2; cx < edge-d.px(6) || cx > edge+d.px(6) {
		t.Fatalf("热区中心 %d 偏离侧栏右缘 %d", cx, edge)
	}

	// 拖到极左：钳制到 208 逻辑像素。
	d.assetsResizeSidebar(d.px(60))
	if got, want := d.assetsSidebarWidth(area), d.px(sidebarCompact); got != want {
		t.Fatalf("极左拖拽未钳制：%d want %d", got, want)
	}
	// 拖到 320：按实际位置生效，并且卡片区左移。
	d.assetsResizeSidebar(d.px(320))
	if got, want := d.assetsSidebarWidth(area), d.px(320); got != want {
		t.Fatalf("拖拽宽度 %d want %d", got, want)
	}
	if left := d.assetCardsRect(area).Left; left < area.Left+d.px(320) {
		t.Fatalf("卡片区未随侧栏右移：%d", left)
	}
	// 超过上限：钳制到 420。
	d.assetsResizeSidebar(d.px(900))
	if got, want := d.assetsSidebarWidth(area), d.px(assetsSidebarMax); got != want {
		t.Fatalf("超上限拖拽未钳制：%d want %d", got, want)
	}
}
