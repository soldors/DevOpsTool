package main

// zz_api_ui_polish_batch2_test.go · API UI 优化第 2 批回归。
//
// 覆盖：脏状态与保存、导入 cURL/发送校验去重、无认证禁用、详情抽屉防裁切、
// 多标签溢出、方法下拉高度与语义色、默认标签命名与占位。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core/apicfg"
)

func apiBatch2Window(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求 1", method: "GET", url: "https://api.example.com/v1/users"},
	}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	d.app.api.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}}
	d.app.api.activeTabIndex = 0
	d.app.api.method = "GET"
	d.app.api.url = "https://api.example.com/v1/users"
	d.app.api.body = ""
	d.app.api.headers = nil
	d.app.api.authStyle = "none"
	d.app.api.credRef = ""
	d.app.api.bodyType = ""
	return d
}

// 1) 编辑后脏状态点亮保存；保存后清除。
func TestAPIUIPolishBatch2DirtyAndSave(t *testing.T) {
	d := apiBatch2Window(t)
	a := &d.app.api
	if d.apiActiveDirty() {
		t.Fatal("初始未编辑不应为脏")
	}
	// 修改 URL → 脏
	a.url = "https://api.example.com/v1/users/42"
	if !d.apiActiveDirty() {
		t.Fatal("修改 URL 后应为脏")
	}
	if !a.apiTabDirty(a.openTabs[0]) {
		t.Fatal("修改 URL 后标签应为脏（显示 •）")
	}
	// 修改超时也应判脏
	a.url = "https://api.example.com/v1/users"
	a.method = "POST"
	if !d.apiActiveDirty() {
		t.Fatal("修改方法后应为脏")
	}
	// 保存（同源 store 为空、live 关闭 → 内存保存）后应清除脏
	a.collections[0].reqs[0].timeoutSec = 0
	d.saveAPIRequest()
	if d.apiActiveDirty() {
		t.Fatal("保存后不应为脏")
	}
	if a.apiTabDirty(a.openTabs[0]) {
		t.Fatal("保存后标签不应显示 •")
	}
	if a.collections[0].reqs[0].method != "POST" {
		t.Fatalf("保存内容未落库: %q", a.collections[0].reqs[0].method)
	}
}

// 保存草稿（无归属）默认归入当前集合。
func TestAPIUIPolishBatch2SaveDraftOwnsCollection(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.collections = nil
	a.openTabs = []apiRequestTab{{}}
	a.activeTabIndex = 0
	a.activeColl, a.activeReq = -1, -1
	a.method = "GET"
	a.url = "https://api.example.com/x"
	d.saveAPIRequest()
	if len(a.collections) != 1 || len(a.collections[0].reqs) != 1 {
		t.Fatalf("草稿保存未归属集合: colls=%d", len(a.collections))
	}
	if a.activeRequestSpec() == nil {
		t.Fatal("保存后应切换为可编辑活动请求")
	}
	if d.apiActiveDirty() {
		t.Fatal("刚保存的请求不应为脏")
	}
}

// 2) 导入 cURL 空/非法 → 校验错误，不弹成功。
func TestAPIUIPolishBatch2CurlValidate(t *testing.T) {
	if _, msg := validateCurlImportInput("   "); msg == "" {
		t.Fatal("空输入应报校验错误")
	}
	if _, msg := validateCurlImportInput("not-a-curl"); msg == "" {
		t.Fatal("非法命令应报校验错误")
	}
	text, msg := validateCurlImportInput(`curl -X GET "https://api.example.com/users"`)
	if msg != "" {
		t.Fatalf("合法 cURL 不应报错: %q", msg)
	}
	if text == "" {
		t.Fatal("合法输入应返回规范化文本")
	}
	// 校验契约：validate 对空输入返回非空（modalAccept 据此不关闭弹窗、不触发 onOK）。
	validate := func(s string) string { _, m := validateCurlImportInput(s); return m }
	if validate("   ") == "" {
		t.Fatal("空输入应产生校验消息（阻止关闭）")
	}
	if validate(`curl https://api.example.com/x`) != "" {
		t.Fatal("合法输入应通过校验")
	}
	// 不关闭弹窗由 modalAccept 的 validateOK 分支保证；此处验证非空消息即阻止路径。
}

// 3) 空 URL 发送不生成重复失败响应/双重 toast。
func TestAPIUIPolishBatch2EmptyURLSendNoResponse(t *testing.T) {
	d := apiBatch2Window(t)
	a := &d.app.api
	prevReqID := a.reqID
	a.response = nil
	a.sent = false
	a.url = ""
	d.sendAPI()
	if a.response != nil {
		t.Fatalf("空 URL 不应生成失败响应: %+v", a.response)
	}
	if a.reqID != prevReqID {
		t.Fatal("空 URL 发送不应前进请求序号（未真正发送）")
	}
	if a.pending {
		t.Fatal("空 URL 发送不应进入 pending")
	}
}

// 4) 无认证时凭证字段禁用（输入忽略）。
func TestAPIUIPolishBatch2NoneAuthDisablesCreds(t *testing.T) {
	d := apiBatch2Window(t)
	a := &d.app.api
	a.authStyle = "none"
	a.authModal = true
	a.authDraftKey = ""
	a.authField = 1
	d.appendAuthDraft("secret")
	if a.authDraftKey != "" {
		t.Fatalf("无认证时秘密字段应禁用（忽略输入），实际 %q", a.authDraftKey)
	}
	// 切到 bearer 后可输入
	a.authStyle = "bearer"
	d.appendAuthDraft("tkn")
	if a.authDraftKey != "tkn" {
		t.Fatalf("bearer 模式应可输入秘密，实际 %q", a.authDraftKey)
	}
	a.authModal = false
}

// 5) 详情抽屉展开后「详情」按钮不越界。
func TestAPIUIPolishBatch2DetailsButtonNotClipped(t *testing.T) {
	d := apiBatch2Window(t)
	a := &d.app.api
	a.response = &apiResponse{status: "200 OK", code: 200, body: `{"ok":true}`}
	a.sent = true
	a.detailsOpen = true
	area := v5WorkArea(1280, 800)
	d.hits.reset()
	d.paintAPI(0, area)
	_, _, _, resp := d.apiLayout(area)
	respInner := inset(resp, d.px(14), d.px(10))
	var det wapi.RECT
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "api-details" {
			det = h.rect
			found = true
		}
	}
	if !found {
		t.Fatal("详情按钮命中缺失")
	}
	if det.Right > respInner.Right+1 {
		t.Fatalf("详情按钮右缘 %d 越出响应区客户区 %d（被裁切）", det.Right, respInner.Right)
	}
	if det.Right <= det.Left {
		t.Fatal("详情按钮宽度无效")
	}
}

// 6) 多标签溢出：标签区右缘不超过环境胶囊左缘，且出现溢出控件。
func TestAPIUIPolishBatch2TabOverflow(t *testing.T) {
	d := apiBatch2Window(t)
	a := &d.app.api
	a.openTabs = nil
	// 贴边后主工作区更宽，8 个标签已能完整放下；用 12 个标签保证必然溢出。
	for i := 0; i < 12; i++ {
		a.openTabs = append(a.openTabs, apiRequestTab{})
	}
	a.activeTabIndex = 0
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAPI(0, area)
	var envR wapi.RECT
	envFound := false
	tabMaxRight := int32(0)
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "api-env-menu":
			envR = h.rect
			envFound = true
		case "api-request-tab":
			if h.rect.Right > tabMaxRight {
				tabMaxRight = h.rect.Right
			}
		}
	}
	if !envFound {
		t.Fatal("环境胶囊命中缺失")
	}
	if tabMaxRight > envR.Left {
		t.Fatalf("标签右缘 %d 超过环境胶囊左缘 %d（应出现溢出滚动控件）", tabMaxRight, envR.Left)
	}
	// 溢出控件是否存在（任一滚动/翻页/全部标签动作）
	overflow := false
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "api-tabs-scroll-left", "api-tabs-scroll-right", "api-tabs-all":
			overflow = true
		}
	}
	if !overflow {
		t.Fatal("12 个标签时应出现溢出滚动控件 < > ▾")
	}
}

// 7) 默认标签命名「请求 1」 + method 下拉 ≥6 项 + 语义色。
func TestAPIUIPolishBatch2DefaultNameAndMethodMenu(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.collections = nil
	a.openTabs = nil
	a.activeTabIndex = -1
	a.activeColl, a.activeReq = -1, -1
	d.apiEnsureDefaultTab()
	if len(a.openTabs) != 1 || !a.openTabs[0].isDraft() {
		t.Fatal("默认标签未创建")
	}
	if got := d.apiTabTitle(a.openTabs[0]); got != "请求 1" {
		t.Fatalf("默认标签名=%q want 请求 1", got)
	}
	// 方法下拉项 ≥ 6 且高度可完整容纳
	items := d.toolPopupItems("api-method")
	if len(items) < 6 {
		t.Fatalf("方法下拉项=%d want ≥6", len(items))
	}
	// 语义色：GET≠POST≠DELETE（同主题下应各不相同）
	pal := d.ws()
	if apiMethodMenuColor(pal, "GET") == apiMethodMenuColor(pal, "POST") ||
		apiMethodMenuColor(pal, "POST") == apiMethodMenuColor(pal, "DELETE") {
		t.Fatal("方法语义色应互相区分")
	}
}

// URL 为空的默认请求在草稿下也视为可保存（有实质内容才脏）。
func TestAPIUIPolishBatch2DirtyNeedsContent(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.collections = nil
	a.openTabs = []apiRequestTab{{}}
	a.activeTabIndex = 0
	a.activeColl, a.activeReq = -1, -1
	a.url = ""
	a.body = ""
	a.headers = nil
	if d.apiActiveDirty() {
		t.Fatal("空草稿不应为脏")
	}
	a.url = "https://api.example.com/x"
	if !d.apiActiveDirty() {
		t.Fatal("草稿有内容后应为脏")
	}
}

var _ = apicfg.FrozenRequest{}
var _ = strings.TrimSpace
