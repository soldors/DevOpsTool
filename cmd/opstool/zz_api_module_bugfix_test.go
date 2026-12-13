package main

// zz_api_module_bugfix_test.go · API 模块 10 项缺陷修复的回归断言（已完成部分）。
//
// 覆盖：认证弹窗草稿隔离与 API 作用域凭据、末标签关闭进入空态、× 命中优先、
// 新建请求集合回落与名称去重、删除请求联动关闭标签、请求行 ··· 更多按钮、
// 10 轮状态/主题切换 GDI 净增长 <= 0。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// apiBugfixWindow 构造 API 模块窗口（应用/SSH/DB 凭据混在同一个共享库里）。
func apiBugfixWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiPolishWindow(t, 96)
	d.app.module = moduleAPI
	d.authProv = newMockAuthProvider()
	// 混入非 API 作用域凭据，验证弹窗列表不会跨模块泄露。
	_ = d.authProv.Put("cred://ssh/worker", credentials.KindPassword, map[string]string{"password": "x"})
	_ = d.authProv.Put("cred://local/default", credentials.KindUserPass, map[string]string{"username": "u", "password": "p"})
	_ = d.authProv.Put("cred://api/token", credentials.KindAPIKey, map[string]string{"apiKey": "t"})
	return d
}

// TestAPIModuleBugfixAuthDraftIsolation 切换认证方式只改草稿，取消完整回滚。
func TestAPIModuleBugfixAuthDraftIsolation(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.authStyle = "none"
	a.credRef = ""
	d.openAuthModal()
	if a.authDraftStyle != "none" {
		t.Fatalf("打开弹窗草稿未初始化：%q", a.authDraftStyle)
	}
	// 切到 apikey：只改草稿，不得改动请求配置。
	for i := 0; i < 3; i++ {
		d.cycleAPIAuth()
	}
	if a.authDraftStyle != "apikey" {
		t.Fatalf("草稿认证方式=%q want apikey", a.authDraftStyle)
	}
	if a.authStyle != "none" {
		t.Fatalf("切换认证方式提前落到请求配置：authStyle=%q", a.authStyle)
	}
	// 取消：完全丢弃草稿。
	d.cancelAuthModal()
	if a.authStyle != "none" || a.authModal {
		t.Fatalf("取消后未回滚：style=%q modal=%v", a.authStyle, a.authModal)
	}
}

// TestAPIModuleBugfixAuthRefsScopedToAPI 已有引用只含 API 作用域凭据。
func TestAPIModuleBugfixAuthRefsScopedToAPI(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.authStyle = "bearer"
	d.openAuthModal()
	if len(a.authRefs) == 0 {
		t.Fatal("API 作用域凭据未列出")
	}
	for _, r := range a.authRefs {
		if r.ref != "cred://api/token" {
			t.Fatalf("跨模块凭据泄露到认证弹窗：%q", r.ref)
		}
	}
}

// TestAPIModuleBugfixAuthCommitAppliesDraft 保存时才把草稿方式落到请求配置。
func TestAPIModuleBugfixAuthCommitAppliesDraft(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.authStyle = "none"
	d.openAuthModal()
	d.cycleAPIAuth() // none → bearer
	a.authDraftRef = "cred://api/token"
	a.authDraftKey = ""
	if !d.commitAuthDraft() {
		t.Fatalf("保存失败：%s", a.authErr)
	}
	if a.authStyle != "bearer" || a.credRef != "cred://api/token" {
		t.Fatalf("保存后未应用草稿：style=%q ref=%q", a.authStyle, a.credRef)
	}
	if a.authModal {
		t.Fatal("保存成功后弹窗应关闭")
	}
}

// TestAPIModuleBugfixCloseLastTabShowsEmpty 末标签关闭后 0 标签（空态页条件成立）。
func TestAPIModuleBugfixCloseLastTabShowsEmpty(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求 1", method: "GET", url: "http://h/a"},
	}}}
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}}
	a.activeTabIndex = 0
	a.activeColl, a.activeReq = -1, -1
	d.apiCloseTab(0)
	if len(a.openTabs) != 0 || a.activeTabIndex != -1 {
		t.Fatalf("末标签关闭后应进入空态：tabs=%d active=%d", len(a.openTabs), a.activeTabIndex)
	}
	// 空态欢迎页的判定条件必须成立。
	if !(len(a.openTabs) == 0 && !a.pending && a.response == nil && a.activeRequestSpec() == nil) {
		t.Fatal("空态欢迎页判定条件不成立")
	}
	// 左侧集合仍保留该请求（关闭标签不删除记录）。
	if len(a.collections[0].reqs) != 1 {
		t.Fatalf("关闭标签不应删除集合记录：%d", len(a.collections[0].reqs))
	}
}

// TestAPIModuleBugfixTabCloseHitPriority × 命中区在标签切换区之上。
func TestAPIModuleBugfixTabCloseHitPriority(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求 1", method: "GET", url: "http://h/a"},
		{id: "r2", name: "请求 2", method: "GET", url: "http://h/b"},
	}}}
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}, {collID: "c1", reqID: "r2"}}
	a.activeTabIndex = 0
	d.hits.reset()
	d.paintAPI(0, v5WorkArea(1280, 800))
	var closeRect, tabRect = wapiRectZero(), wapiRectZero()
	for _, h := range d.hits.regions {
		if h.action.kind == "api-request-tab-close" && h.action.n == 0 {
			closeRect = h.rect
		}
		if h.action.kind == "api-request-tab" && h.action.n == 0 {
			tabRect = h.rect
		}
	}
	if closeRect.Right <= closeRect.Left {
		t.Fatal("未渲染激活标签 × 命中区")
	}
	if closeRect.Left < tabRect.Left || closeRect.Right > tabRect.Right {
		t.Fatalf("× 命中区越出标签：close=%+v tab=%+v", closeRect, tabRect)
	}
	if hit, ok := d.hits.at((closeRect.Left+closeRect.Right)/2, (closeRect.Top+closeRect.Bottom)/2); ok {
		if hit.action.kind != "api-request-tab-close" {
			t.Fatalf("× 中心命中 %s（应优先 ×）", hit.action.kind)
		}
	}
}

// TestAPIModuleBugfixNewRequestFallbackAndNaming 未选集合可新建 + 名称不碰撞。
func TestAPIModuleBugfixNewRequestFallbackAndNaming(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合 1"}}
	a.activeColl, a.activeReq = -1, -1
	d.addAPIRequest()
	if len(a.collections[0].reqs) != 1 {
		t.Fatalf("未选集合时新建请求失败：%+v", a.collections[0].reqs)
	}
	if a.collections[0].reqs[0].name != "请求 1" {
		t.Fatalf("首个请求名=%q", a.collections[0].reqs[0].name)
	}
	// 再建两个：名称递增且互不重复。
	a.activeColl = 0
	d.addAPIRequest()
	names := map[string]bool{}
	for _, r := range a.collections[0].reqs {
		if names[r.name] {
			t.Fatalf("请求名重复：%q", r.name)
		}
		names[r.name] = true
	}
	if len(a.collections[0].reqs) != 2 {
		t.Fatalf("请求数=%d", len(a.collections[0].reqs))
	}
	// 0 集合：自动建默认集合并落请求。
	a.collections = nil
	a.activeColl, a.activeReq = -1, -1
	d.addAPIRequest()
	if len(a.collections) != 1 || len(a.collections[0].reqs) != 1 {
		t.Fatalf("0 集合未自动建默认集合：%+v", a.collections)
	}
}

// TestAPIModuleBugfixDeleteRequestClosesTabs 删除请求联动关闭绑定标签。
func TestAPIModuleBugfixDeleteRequestClosesTabs(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求 1", method: "GET", url: "http://h/a"},
		{id: "r2", name: "请求 2", method: "GET", url: "http://h/b"},
	}}}
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}, {collID: "c1", reqID: "r2"}}
	a.activeTabIndex = 1
	if !d.deleteAPIRequest("c1", "r1") {
		t.Fatal("删除请求失败")
	}
	if len(a.collections[0].reqs) != 1 || a.collections[0].reqs[0].id != "r2" {
		t.Fatalf("集合记录未移除：%+v", a.collections[0].reqs)
	}
	for _, tab := range a.openTabs {
		if tab.reqID == "r1" {
			t.Fatal("删除请求后仍残留绑定标签")
		}
	}
	if len(a.openTabs) != 1 || a.openTabs[0].reqID != "r2" {
		t.Fatalf("剩余标签异常：%+v", a.openTabs)
	}
}

// TestAPIModuleBugfixRequestRowMoreButton 请求行用 ··· 更多按钮，不再有裸「复制」。
func TestAPIModuleBugfixRequestRowMoreButton(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求 1", method: "GET", url: "http://h/a"},
	}}}
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}}
	a.activeTabIndex = 0
	a.activeColl, a.activeReq = 0, 0
	d.hits.reset()
	d.paintAPI(0, v5WorkArea(1280, 800))
	more, dup := 0, 0
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "api-req-more":
			more++
		case "api-req-duplicate":
			dup++
		}
	}
	if more == 0 {
		t.Fatal("请求行缺少 ··· 更多按钮命中（应为 api-req-more）")
	}
	if dup != 0 {
		t.Fatal("请求行仍注册了裸「复制」按钮命中")
	}
}

// TestAPIModuleBugfixGDINoLeak 10 轮弹窗/标签/主题切换后 GDI 净增长 <= 0。
func TestAPIModuleBugfixGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := apiBugfixWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(1280))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1280, 800)
	round := func(i int) {
		dark := i%2 == 0
		d.app.theme = newTheme(dark)
		d.painter.release()
		d.painter = newNativePainter(96, d.app.theme)
		a := &d.app.api
		a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
			{id: "r1", name: "请求 1", method: "GET", url: "http://h/a"},
		}}}
		d.addAPIRequest()
		d.openAuthModal()
		for k := 0; k < 4; k++ { // 四种认证方式
			d.cycleAPIAuth()
			d.hits.reset()
			d.paintAPI(surface.dc, area)
		}
		d.cancelAuthModal()
		a.respTab = 1
		d.hits.reset()
		d.paintAPI(surface.dc, area)
		a.respTab = 0
		d.paintAPI(surface.dc, area)
		d.tracerCloseAll() // 无关模块清理，确保无跨模块残留
		for len(a.openTabs) > 0 {
			d.apiCloseTabAt(len(a.openTabs) - 1)
		}
		d.hits.reset()
		d.paintAPI(surface.dc, area)
	}
	round(0)
	round(1)
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round(i)
	}
	after := gdiHandleCount()
	t.Logf("API 模块 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

// wapiRectZero 返回空矩形（避免各用例重复写字面量）。
func wapiRectZero() wapi.RECT { return wapi.RECT{} }

var _ = core.Target{}
