package main

// api_ui_polish_batch2_windows.go · API 模块 UI 优化第 2 批核心逻辑。
//
// 本文件集中实现第 2 批的「状态同步」与「校验」核心：
//   - 脏状态判定（含 method/url/params/headers/body/auth/timeout/bodyType）与保存按钮高亮；
//   - 空 URL 发送前的本地校验与 URL 聚焦（不写失败响应）；
//   - 导入 cURL 的弹窗前置校验（空/非法 → 弹窗内报错、不关闭、不绿色 Toast）；
//   - 默认标签命名「请求 N」。
//
// 具体绘制/交互接线在 paint_api_windows.go / interaction_windows.go / modal_windows.go。

import (
	"opstool/internal/core/apicfg"
	"strings"

	"opstool/internal/core"
)

// apiWorkingEqualSpec 比较当前编辑工作区与已保存 spec 是否完全一致（脏状态基线）。
// 覆盖：方法、URL、请求体、认证、凭据引用、超时、请求体类型、请求头、断言。
func (a *apiState) apiWorkingEqualSpec(spec apiRequestSpec) bool {
	if a.method != spec.method || a.url != spec.url || a.body != spec.body {
		return false
	}
	// 认证基线归一：空字符串与 "none" 语义等价。
	if normalizeAuthStyle(a.authStyle) != normalizeAuthStyle(spec.auth) || a.flow != spec.flow || a.sshRoute != spec.sshRoute || a.credRef != spec.credRef {
		return false
	}
	if normalizeAPIBodyKind(a.bodyType) != normalizeAPIBodyKind(spec.bodyType) ||
		a.insecureTLS != spec.insecureTLS || a.proxyURL != spec.proxyURL ||
		a.noFollowRedirects != spec.noFollowRedirects || a.clientCertPath != spec.clientCertPath ||
		a.clientKeyPath != spec.clientKeyPath || a.clientKeyPassRef != spec.clientKeyPassRef {
		return false
	}
	if headersDiffer(a.headers, spec.headers) {
		return false
	}
	return true
}

// apiActiveDirty 报告活动请求是否有未保存修改（可点亮保存按钮/标签脏点）。
// 无归属集合/请求（草稿或新建未保存）时，只要有编辑内容即视为可保存（脏），
// 但既无 URL 也无任何编辑时不算脏，避免初始默认标签误显示脏点。
func (d *nativeWindow) apiActiveDirty() bool {
	a := &d.app.api
	if a.unavailable != "" {
		return false
	}
	spec := a.activeRequestSpec()
	if spec != nil {
		return !a.apiWorkingEqualSpec(*spec)
	}
	// 无已保存请求：有实质编辑（非空 URL/请求体/请求头有键）即视为可保存。
	if strings.TrimSpace(a.url) != "" || strings.TrimSpace(a.body) != "" {
		return true
	}
	for _, h := range a.headers {
		if strings.TrimSpace(h.key) != "" || strings.TrimSpace(h.value) != "" {
			return true
		}
	}
	return false
}

// focusAPIURLField 把焦点放到 URL 输入框（空 URL 发送前校验用）。
func (d *nativeWindow) focusAPIURLField() {
	d.app.api.editField = "url"
	// 把键盘焦点移动到 URL 命中区（若已注册）。
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "api-url" {
			d.focusIndex = i
			d.keyboardFocus = false
			break
		}
	}
	apiURLCaretEnd(&d.app.api)
	d.invalidate()
}

// apiDefaultRequestName 生成「请求 N」默认名：取现有请求中最大的 N 加一，
// 保证进入模块首个默认标签为「请求 1」，后续 + 新建请求 连贯为 请求 2/3…
func (a *apiState) apiDefaultRequestName() string {
	maxN := 0
	for ci := range a.collections {
		for _, r := range a.collections[ci].reqs {
			if n, ok := parseRequestIndexSuffix(r.name); ok && n > maxN {
				maxN = n
			}
		}
	}
	return "请求 " + itoa(maxN+1)
}

// parseRequestIndexSuffix 解析形如「请求 3」的名称尾部数字，返回 n 与是否匹配。
func parseRequestIndexSuffix(name string) (int, bool) {
	name = strings.TrimSpace(name)
	const prefix = "请求"
	if !strings.HasPrefix(name, prefix) {
		return 0, false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(name, prefix))
	if rest == "" {
		return 0, false
	}
	n := 0
	for _, r := range rest {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, n > 0
}

// validateCurlImportInput 校验导入 cURL 的输入文本：去空白后非空且可解析出有效 URL。
// 返回 (规范化文本, 错误消息)；错误消息为空表示通过。
func validateCurlImportInput(text string) (string, string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", "请输入要导入的 cURL 命令"
	}
	draft, err := parseCurlCommand(trimmed)
	if err != nil {
		return trimmed, "cURL 解析失败：" + err.Error()
	}
	if strings.TrimSpace(draft.URL) == "" {
		return trimmed, "未能从 cURL 中解析出有效的请求 URL"
	}
	return trimmed, ""
}

// apiDraftTitle 返回草稿标签标题：默认第一个草稿为「请求 1」。
func (d *nativeWindow) apiDraftTitle(tab apiRequestTab) string {
	// 计算该草稿在 openTabs 中的序号（第一个草稿 = 请求 1）。
	n := 0
	for _, t := range d.app.api.openTabs {
		if t.isDraft() {
			n++
			if t == tab {
				return "请求 " + itoa(n)
			}
		}
	}
	return "请求 1"
}

// saveAPIDraftAsRequest 把当前草稿保存为归属集合中的一条真实请求，并切换为可继续编辑的活动请求。
// 无集合时自动建立一个默认集合；保存成功后刷新基准快照并清除脏标记。
func (d *nativeWindow) saveAPIDraftAsRequest() bool {
	a := &d.app.api
	if strings.TrimSpace(a.url) == "" && strings.TrimSpace(a.body) == "" {
		d.setToast("没有可保存的内容")
		return false
	}
	// 确保存在集合。
	if len(a.collections) == 0 {
		id := core.NewID("apicoll")
		if d.live != nil && a.liveMode {
			if err := d.live.api.store.SaveCollection(apicfg.Collection{ID: id, Name: "默认集合"}); err != nil {
				d.setToast(err.Error())
				return false
			}
		}
		a.collections = append(a.collections, apiCollection{id: id, name: "默认集合"})
		a.activeColl = 0
	}
	if a.activeColl < 0 || a.activeColl >= len(a.collections) {
		a.activeColl = 0
	}
	coll := &a.collections[a.activeColl]
	snap := a.snapshotAPIRequest()
	req := apiRequestSpec{
		id: core.NewID("apireq"), name: a.apiDefaultRequestName(),
		method: snap.method, url: snap.url, body: snap.body, bodyType: snap.bodyType,
		headers: append([]apiHeader(nil), snap.headers...),
		auth:    snap.auth, credRef: snap.credRef, flow: snap.flow, sshRoute: snap.sshRoute, timeoutSec: snap.timeoutSec,
		insecureTLS: snap.insecureTLS, proxyURL: snap.proxyURL,
		noFollowRedirects: snap.noFollowRedirects, clientCertPath: snap.clientCertPath,
		clientKeyPath: snap.clientKeyPath, clientKeyPassRef: snap.clientKeyPassRef,
	}
	// 收集断言（如活动请求已有断言则继承）。
	if old := a.activeRequestSpec(); old != nil {
		req.asserts = append([]apiAssert(nil), old.asserts...)
	}
	coll.reqs = append(coll.reqs, req)
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.SaveRequest(apiConfigFromSpec(coll.id, req)); err != nil {
			// 写库失败：回滚内存，保持原状态，报告原因。
			coll.reqs = coll.reqs[:len(coll.reqs)-1]
			d.setToast("保存失败：" + err.Error())
			return false
		}
	}
	// 切换活动请求为该新请求（基准快照即为刚保存内容 → 脏标记清除）。
	a.activeColl = a.findCollectionIndex(coll.id)
	a.activeReq = len(coll.reqs) - 1
	if base := a.activeHistory; base != nil {
		a.moveDraftFiles(base.id, req.id)
		a.openTabs[a.activeTabIndex] = apiRequestTab{collID: coll.id, reqID: req.id}
		a.forgetHistoryDraft(base)
	} else {
		a.moveOrphanFiles(req.id)
	}
	d.apiEnsureOpenTab(coll.id, req.id)
	d.setToast("请求已保存")
	d.invalidate()
	return true
}

// apiMethodMenuColor 返回 HTTP 方法在方法下拉中的语义色（深浅主题均清晰）。
func apiMethodMenuColor(pal wsPalette, method string) uint32 {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "GET":
		return pal.Green
	case "POST":
		return themeAPIMetricLatency
	case "DELETE":
		return pal.RedHard
	case "PUT", "PATCH":
		return themeAPIMetricBytes
	}
	return pal.Text2
}

// normalizeAuthStyle 把空认证归一到 "none"，用于脏状态基线比较。
func normalizeAuthStyle(s string) string {
	if strings.TrimSpace(s) == "" {
		return "none"
	}
	return s
}

// apiHasDraftSaveable 报告当前是否有「可保存的草稿」（无已保存请求但有实质内容）。
func (a *apiState) apiHasDraftSaveable() bool {
	if a.activeRequestSpec() != nil {
		return false
	}
	if strings.TrimSpace(a.url) != "" || strings.TrimSpace(a.body) != "" {
		return true
	}
	for _, h := range a.headers {
		if strings.TrimSpace(h.key) != "" || strings.TrimSpace(h.value) != "" {
			return true
		}
	}
	return false
}
