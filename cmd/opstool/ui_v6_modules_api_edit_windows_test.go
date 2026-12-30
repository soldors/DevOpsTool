package main

// V602 · G261–G290 API 请求编辑与保存工作流回归（GLM 本线处理器/绘制直测）。

import (
	"strings"
	"testing"
	"time"
)

// v6APIWindow 可 headless paint 的 API 窗口。
func v6APIWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

// v6APISamples G262 · 编辑样本：长 URL/重复头/空值/秘密引用。
func v6APISamples() (longURL string, dupHeaders []apiHeader) {
	longURL = "https://gateway.example.com/" + strings.Repeat("segment/", 24) + "leaf?filter=" + strings.Repeat("ab", 60) + "&tag=x"
	dupHeaders = []apiHeader{
		{key: "X-Tag", value: "one"},
		{key: "X-Tag", value: ""}, // 空值
		{key: "X-Tag", value: "two"},
		{key: "", value: "orphan-value"}, // 空键
	}
	return
}

// TestV602G263DraftOwnership：无选中草稿归属与新建继承；切换不串行。
func TestV602G263DraftOwnership(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "订单服务", reqs: []apiRequestSpec{
		{id: "r1", name: "健康检查", method: "GET", url: "/health"},
		{id: "r2", name: "订单列表", method: "GET", url: "/orders"},
	}}}
	// 场景 1：未选中请求时编辑 → 切换到请求 → 编辑进未挂靠草稿，不串到 r1。
	a.activeColl, a.activeReq = 0, -1
	a.method, a.url = "POST", "https://api.example.com/draft-only"
	a.headers = []apiHeader{{key: "X-Draft", value: "1"}}
	d.selectAPIRequest("c1", "r1")
	if a.orphanDraft == nil || a.orphanDraft.url != "https://api.example.com/draft-only" {
		t.Fatalf("未挂靠草稿丢失 %+v", a.orphanDraft)
	}
	if a.url != "/health" {
		t.Fatal("切换后编辑串入已选请求")
	}
	if a.collections[0].reqs[0].url == "https://api.example.com/draft-only" {
		t.Fatal("未挂靠编辑串入 r1")
	}
	// 场景 2（V702 显式保存语义）：切换回 r1 再切 r2——编辑进各自工作稿，
	// 已保存请求在显式保存前不变。
	a.url = "/health?v=2"
	d.selectAPIRequest("c1", "r2")
	if a.collections[0].reqs[0].url != "/health" {
		t.Fatalf("显式保存前 spec 被改写 %q", a.collections[0].reqs[0].url)
	}
	if dr := a.draftOf("r1"); dr == nil || dr.url != "/health?v=2" {
		t.Fatalf("r1 工作稿丢失 %+v", dr)
	}
	if a.url != "/orders" {
		t.Fatal("切换加载 r2 失败")
	}
	// 显式保存 r1：切回 → 编辑内容已在工作稿中恢复 → 保存落 spec。
	d.selectAPIRequest("c1", "r1")
	if a.url != "/health?v=2" {
		t.Fatalf("切回未恢复工作稿 %q", a.url)
	}
	d.saveAPIRequest()
	if a.collections[0].reqs[0].url != "/health?v=2" {
		t.Fatalf("显式保存未落盘 %q", a.collections[0].reqs[0].url)
	}
	if a.hasWorkingDraft("r1") {
		t.Fatal("保存后工作稿未清除")
	}
	// 场景 3：新建请求继承未挂靠草稿。
	a.activeColl = 0
	d.addAPIRequest()
	last := &a.collections[0].reqs[len(a.collections[0].reqs)-1]
	if last.url != "https://api.example.com/draft-only" || last.method != "POST" || len(last.headers) != 1 {
		t.Fatalf("新建请求未继承未挂靠草稿 %+v", last)
	}
	if a.orphanDraft != nil {
		t.Fatal("草稿未清空")
	}
	if a.url != "https://api.example.com/draft-only" {
		t.Fatal("新请求未加载")
	}
}

// TestV602G264FocusRetention：取消/预置响应/重新选择后的编辑焦点。
func TestV602G264FocusRetention(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://api.example.com/health"
	a.editField = "url"
	d.mock = newMockService()
	d.sendAPI()
	if !a.pending {
		t.Fatal("未进入发送")
	}
	if a.editField != "url" {
		t.Fatal("发送中丢失编辑焦点")
	}
	d.cancelAPI()
	if a.editField != "url" || a.url != "https://api.example.com/health" {
		t.Fatal("取消后编辑焦点/内容丢失")
	}
	// 预置响应（presetAPIResponse）不破坏编辑态。
	d.presetAPIResponse("ok")
	if a.editField != "url" {
		t.Fatal("预置响应丢失编辑焦点")
	}
	// 重新选择请求：重置编辑位为新请求（预期语义）。
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "/x"}}}}
	a.activeColl, a.activeReq = 0, -1
	d.selectAPIRequest("c1", "r1")
	if a.editField != "" || a.url != "/x" {
		t.Fatalf("重新选择未重置编辑位 %q/%q", a.editField, a.url)
	}
}

// TestV602G266URLCaretModel：URL 编辑模型（末尾插入/退格）与焦点光标绘制路径。
func TestV602G266URLCaretModel(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.editField = "url"
	a.url = "https://api.example.com"
	a.urlCaret = int32(len([]rune(a.url))) // V802：进入编辑光标在末尾
	apiAppendAPI(a, "/orders?page=")
	if a.url != "https://api.example.com/orders?page=" {
		t.Fatalf("插入失败 %q", a.url)
	}
	apiBackspace(a)
	if a.url != "https://api.example.com/orders?page" {
		t.Fatalf("退格失败 %q", a.url)
	}
	// 中文/多字节末尾退格按 rune 移除「单」。
	a.url = "https://api.example.com/订单"
	a.urlCaret = int32(len([]rune(a.url)))
	apiBackspace(a)
	if a.url != "https://api.example.com/订" {
		t.Fatalf("多字节退格异常 %q", a.url)
	}
	// 空字段退格安全。
	a.url = ""
	a.urlCaret = 0
	apiBackspace(a)
	if a.url != "" {
		t.Fatal("空字段退格异常")
	}
	// 光标绘制：焦点在 URL 时 paintAPIRequest 不 panic（光标渲染于文本末尾）。
	area := v5WorkArea(1000, 720)
	a.editField = "url"
	d.paintAPIRequest(0, area)
}

// TestV602G267ParamModel：参数模型——顺序/重复键保留、增删改写回 URL。
func TestV602G267ParamModel(t *testing.T) {
	u := "https://api.example.com/orders?a=1&b=2&a=3&flag"
	rows := apiParseParams(u)
	if len(rows) != 4 || rows[0].key != "a" || rows[0].value != "1" || rows[2].key != "a" || rows[2].value != "3" || rows[3].key != "flag" || rows[3].value != "" {
		t.Fatalf("解析不符 %+v", rows)
	}
	// 修改中间重复键。
	rows[2].value = "9"
	u2 := apiApplyParams(u, rows)
	if u2 != "https://api.example.com/orders?a=1&b=2&a=9&flag" {
		t.Fatalf("写回失败 %q", u2)
	}
	// 删除首个。
	u3 := apiParamDelete(u2, 0)
	if u3 != "https://api.example.com/orders?b=2&a=9&flag" {
		t.Fatalf("删除失败 %q", u3)
	}
	// 新增。
	u4 := apiParamAdd(u3, "zone", "cn-east")
	if u4 != "https://api.example.com/orders?b=2&a=9&flag&zone=cn-east" {
		t.Fatalf("新增失败 %q", u4)
	}
	// 编辑。
	u5 := apiParamEdit(u4, 1, "a", "8")
	if u5 != "https://api.example.com/orders?b=2&a=8&flag&zone=cn-east" {
		t.Fatalf("编辑失败 %q", u5)
	}
	// 值含保留字符：转义写回、解析还原。
	u6 := apiParamEdit(u5, 3, "zone", "a&b=c d")
	if !strings.Contains(u6, "zone=a%26b%3Dc+d") {
		t.Fatalf("转义失败 %q", u6)
	}
	if rows2 := apiParseParams(u6); len(rows2) != 4 || rows2[3].value != "a&b=c d" {
		t.Fatalf("转义还原失败 %+v", rows2)
	}
	// 无查询参数的 URL 新增首个参数（? 起始）。
	u7 := apiParamAdd("https://api.example.com/orders", "page", "1")
	if u7 != "https://api.example.com/orders?page=1" {
		t.Fatalf("首参失败 %q", u7)
	}
}

// TestV602G267ParamEditingFlow：参数点击编辑（编辑位复用 editHeader）+ 打字路由 + 删除。
func TestV602G267ParamEditingFlow(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://api.example.com/orders?page=1&size=20"
	area := v5WorkArea(1000, 720)
	d.paintAPIRequest(0, area)
	// 参数键/值命中已登记（本线新增动作）。
	hits := nightHits(d)
	if len(hits["api-pkey"]) != 2 || len(hits["api-pval"]) != 2 || len(hits["api-pdel"]) != 2 {
		t.Fatalf("参数命中 %v", map[string]int{"pkey": len(hits["api-pkey"]), "pval": len(hits["api-pval"]), "pdel": len(hits["api-pdel"])})
	}
	// 点击编辑值（本线处理器）。
	d.apiParamEditBegin("pval", 0)
	if a.editField != "pval" || a.editHeader != 0 {
		t.Fatalf("编辑位 %s/%d", a.editField, a.editHeader)
	}
	apiAppendAPI(a, "25")
	if a.url != "https://api.example.com/orders?page=125&size=20" {
		t.Fatalf("参数打字失败 %q", a.url)
	}
	apiBackspace(a)
	if a.url != "https://api.example.com/orders?page=12&size=20" {
		t.Fatalf("参数退格失败 %q", a.url)
	}
	// 删除参数（本线处理器）。
	d.apiParamDeleteAt(1)
	if a.url != "https://api.example.com/orders?page=12" {
		t.Fatalf("删除失败 %q", a.url)
	}
	// 新增参数（处理器 + 命中）。
	d.apiParamAddRow()
	if a.url != "https://api.example.com/orders?page=12&key=" {
		t.Fatalf("新增失败 %q", a.url)
	}
	if a.editField != "pkey" {
		t.Fatal("新增后应聚焦新键")
	}
}

// TestV602G268HeaderDeleteAndMask：请求头删除、重复键与受保护遮蔽。
func TestV602G268HeaderDeleteAndMask(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	sampleURL, dupHeaders := v6APISamples()
	a.url = sampleURL
	a.headers = append([]apiHeader(nil), dupHeaders...)
	a.headers[1].secret = true
	a.editField, a.editHeader = "hval", 2
	d.apiHeaderDeleteAt(0) // 删除第一行
	if len(a.headers) != 3 {
		t.Fatalf("删除后 %d 行", len(a.headers))
	}
	if a.headers[0].key != "X-Tag" || a.headers[0].value != "" {
		t.Fatalf("剩余行错位 %+v", a.headers[0])
	}
	// 编辑索引越界校正：原指向 2，删首行后应夹取。
	if a.editHeader != 1 {
		t.Fatalf("编辑索引未校正 %d", a.editHeader)
	}
	// 再删到空。
	d.apiHeaderDeleteAt(0)
	d.apiHeaderDeleteAt(0)
	d.apiHeaderDeleteAt(0)
	if len(a.headers) != 0 {
		t.Fatal("未删空")
	}
	if a.editField != "" {
		t.Fatal("删空后应清编辑位")
	}
	// 重复键允许保留（X-Tag ×2 已验证）；受保护头遮蔽复用（isProtectedAPIHeader）。
	a.headers = []apiHeader{{key: "Authorization", value: "Bearer sk-demo", secret: true}}
	if !isProtectedAPIHeader(a.headers[0]) {
		t.Fatal("受保护判定失败")
	}
	if mv := maskedValue(a.headers[0].value); strings.Contains(mv, "sk-demo") {
		t.Fatal("遮蔽失败")
	}
}

// TestV602G269BodyRoundtrip：正文长文本/多行原值进入发送快照。
func TestV602G269BodyRoundtrip(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.method = "POST"
	a.url = "https://api.example.com/orders"
	a.body = "{\n  \"items\": [\n    {\"sku\": \"A-1\", \"note\": \"多行\\n文本\", \"price\": 10.5}\n  ],\n  \"总件数\": 2\n}"
	a.editField = "body"
	snap := a.snapshotAPIRequest()
	req := snap.request()
	if req.Body != a.body {
		t.Fatalf("快照正文与编辑不一致")
	}
	if !strings.Contains(req.Body, "多行\\n文本") || !strings.Contains(req.Body, "总件数") {
		t.Fatal("正文内容缺失")
	}
	// mock 发送按快照走（UI 正文不被改写）。
	d.mock = newMockService()
	a.editField = "body"
	d.sendAPI()
	if a.body != req.Body {
		t.Fatal("发送后正文被改写")
	}
}

// TestV602G271EmptyPaths：无集合/无请求/空草稿/创建首条。
func TestV602G271EmptyPaths(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = nil
	// 无集合：新建集合自动创建首条请求并进入编辑。
	d.addAPICollection()
	if len(a.collections) != 1 || len(a.collections[0].reqs) != 1 || a.activeReq != 0 {
		t.Fatalf("首建路径 %+v", a.collections)
	}
	if a.editField != "url" {
		t.Fatal("首建未进入 URL 编辑")
	}
	// 空草稿保存（demo）不崩溃。
	d.saveAPIRequest()
	// 无集合时 addAPIRequest：自动建默认集合并创建请求（不再阻断）。
	a.collections = nil
	a.activeColl, a.activeReq = -1, -1
	d.addAPIRequest()
	if len(a.collections) != 1 || len(a.collections[0].reqs) != 1 {
		t.Fatalf("无集合时应自动建默认集合与请求，实得 %+v", a.collections)
	}
}

// TestV602G272SaveVisibility：保存命中随真实状态出现/撤下。
func TestV602G272SaveVisibility(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	area := v5WorkArea(1000, 720)
	_, row2, _ := d.apiWorkRows(area)
	// 未选请求：保存撤下（无目标）。
	a.collections = nil
	a.activeColl, a.activeReq = -1, -1
	d.hits.reset()
	d.paintAPIAddressBar(0, row2)
	if len(nightHits(d)["api-req-save"]) != 0 {
		t.Fatal("未选请求仍显示保存")
	}
	// 已选请求：出现。
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	d.hits.reset()
	d.paintAPIAddressBar(0, row2)
	if len(nightHits(d)["api-req-save"]) != 1 {
		t.Fatal("已选请求缺保存")
	}
	// 不可用：撤下（N02 语义）。
	a.unavailable = "演示模式"
	d.hits.reset()
	d.paintAPIAddressBar(0, row2)
	if len(nightHits(d)["api-req-save"]) != 0 || len(nightHits(d)["api-send"]) != 0 {
		t.Fatal("不可用态保存/发送未撤下")
	}
	a.unavailable = ""
	// 编辑中（orphan 场景无 spec）不显示但编辑保留：由 G263 覆盖。
}

// TestV602G274SameNameAndMultiEnv：同名请求与多环境切换的未保存/已保存状态。
func TestV602G274SameNameAndMultiEnv(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名请求", method: "GET", url: "/a"},
		{id: "r2", name: "同名请求", method: "GET", url: "/b"},
	}}}
	a.environments = []apiEnvironment{
		{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://test.example.com"}}},
		{id: "e2", name: "生产", vars: []apiVar{{key: "base_url", value: "https://prod.example.com"}}},
	}
	a.activeColl, a.activeReq = 0, 0
	// 编辑 r1（未保存），切 r2：编辑留在 r1 工作稿（V702 显式保存），r2 加载自身。
	d.selectAPIRequest("c1", "r1")
	a.url = "/a?patched=1"
	d.selectAPIRequest("c1", "r2")
	if a.collections[0].reqs[0].url != "/a" || a.collections[0].reqs[1].url != "/b" {
		t.Fatal("显式保存前 spec 被改写")
	}
	if dr := a.draftOf("r1"); dr == nil || dr.url != "/a?patched=1" {
		t.Fatalf("r1 工作稿丢失 %+v", dr)
	}
	// 环境切换不改变 URL 草稿（变量在发送时解析）。
	d.selectAPIRequest("c1", "r1")
	a.url = "{{base_url}}/a"
	d.cycleAPIEnv()
	if a.url != "{{base_url}}/a" {
		t.Fatal("环境切换改写了草稿 URL")
	}
	resolved, missing := a.resolveAPIVars(a.url)
	if len(missing) != 0 || !strings.HasPrefix(resolved, "https://") {
		t.Fatalf("解析异常 %q %v", resolved, missing)
	}
}

// TestV602G277EnvSwitchKeepsSnapshot：发送中切环境不影响已开始的发送快照。
func TestV602G277EnvSwitchKeepsSnapshot(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://t.example.com"}}}}
	a.activeEnv = 0
	a.url = "{{base_url}}/health"
	d.mock = newMockService()
	d.sendAPI()
	sentURL := a.url
	d.cycleAPIEnv() // 无第二环境 → 不变；有第二环境也不应影响进行中的快照
	if a.pending && a.url != sentURL {
		t.Fatal("发送中环境切换改写了快照")
	}
	deadline := time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.response == nil || a.response.code != 200 {
		t.Fatal("发送未按原快照完成")
	}
}

// TestV602G276VarHintsInParams：未解析变量在参数行/预览的就地提示。
func TestV602G276VarHintsInParams(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://gateway.example.com"}}}}
	a.activeEnv = 0
	a.url = "{{base_url}}/orders?q={{term}}&flag"
	area := v5WorkArea(1000, 720)
	d.paintAPIRequest(0, area)
	rows := apiParseParams(a.url)
	// 路径中的 {{base_url}} 不属于查询；参数行 = q 与 flag。
	if len(rows) != 2 || rows[0].key != "q" || rows[0].value != "{{term}}" || rows[1].key != "flag" {
		t.Fatalf("变量在参数行显示异常 %+v", rows)
	}
	resolved, missing := a.resolveAPIVars(a.url)
	if len(missing) != 1 || missing[0] != "term" {
		t.Fatalf("缺失变量 %v", missing)
	}
	if !strings.Contains(resolved, "https://gateway.example.com") {
		t.Fatalf("已解析预览失败 %q", resolved)
	}
	// 缺失变量徽标路径绘制（G88 语义）不 panic。
	d.paintAPIRequest(0, area)
}

// TestV602G278AuthModalFocusRestore：认证弹窗关闭后请求字段焦点恢复。
func TestV602G278AuthModalFocusRestore(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.editField = "url"
	a.url = "https://api.example.com/health"
	d.openAuthModal()
	d.dispatch(act("api-auth-cancel", "", 0))
	if a.authModal {
		t.Fatal("弹窗未关闭")
	}
	if a.editField != "url" || a.url != "https://api.example.com/health" {
		t.Fatal("关闭后请求字段焦点/内容丢失")
	}
	// 提交后同样恢复（D58 语义复验）。
	a.credRef = ""
	d.openAuthModal()
	a.authDraftRef = ""
	a.authStyle = "none"
	d.dispatch(act("api-auth-save", "", 0))
	if a.authModal {
		t.Fatal("提交未关闭")
	}
	if a.editField != "url" {
		t.Fatal("提交后焦点未恢复")
	}
}

// TestV602G283TypingRouting：既有键盘路由下 URL/请求头/正文打字与退格。
func TestV602G283TypingRouting(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "https://api.example.com"
	area := v5WorkArea(1000, 720)
	d.paintAPI(0, area)
	d.focusIndex = 0
	// 找到 URL 焦点位并打字。
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "api-url" {
			d.focusIndex = i
			break
		}
	}
	a.editField = "url" // 点击 URL（dispatch api-url）后的状态
	a.urlCaret = int32(len([]rune(a.url)))
	if !d.applyTextToFocus("/x") {
		t.Fatal("URL 打字路由失效")
	}
	if !strings.HasSuffix(a.url, "/x") {
		t.Fatalf("URL 内容异常 %q", a.url)
	}
	if !d.applyBackspaceToFocus() {
		t.Fatal("退格路由失效")
	}
	// 请求头编辑路由。
	a.editField, a.editHeader = "hval", 0
	d.applyTextToFocus("v1")
	if len(a.headers) == 0 || a.headers[0].value == "" {
		t.Fatal("请求头打字路由失效")
	}
}

// TestV602G284ThemeDPIDraftRetention：主题/DPI 切换不触碰草稿与选择。
func TestV602G284ThemeDPIDraftRetention(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "POST", url: "/x"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/draft"
	a.editField = "url"
	for _, theme := range []bool{true, false} {
		d.app.theme = newTheme(theme)
		d.painter = newNativePainter(d.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		defer p17ReleaseWindowGDI(d, d.painter)
		d.paintAPIRequest(0, v5WorkArea(1000, 720))
	}
	for _, dpi := range []int32{120, 144} {
		d.dpi = dpi
		d.painter = newNativePainter(d.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		defer p17ReleaseWindowGDI(d, d.painter)
		d.paintAPIRequest(0, v5WorkArea(1200, 800))
	}
	if a.url != "/draft" || a.editField != "url" || a.activeReq != 0 || a.collections[0].reqs[0].method != "POST" {
		t.Fatal("主题/DPI 切换破坏草稿或选择")
	}
}
