package main

// D27–D38 · API 视图操作与发送边界（Demo 走 mockService；-live 走 apicfg/httpsvc）。
//
// 发送流程：从当前视图构建不可变发送快照（snapshotAPIRequest），分配本地 sendID，
// 再交后台服务。响应/终态事件按 sendID 归属；旧请求结果不污染新请求。

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// varRefPattern 匹配 {{key}} 变量引用。
var varRefPattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// apiSendSnapshot 是一次发送冻结的请求（不随草稿变化）。
type apiSendSnapshot struct {
	flow              apiFlow
	files             []apiFile
	download          string
	sendID            int
	method            string
	url               string
	headers           []apiHeader
	body              string
	envID             string
	auth              string
	credRef           string
	sshRoute          string
	timeoutSec        int
	bodyType          apiBodyKind
	insecureTLS       bool
	proxyURL          string
	noFollowRedirects bool
	clientCertPath    string
	clientKeyPath     string
	clientKeyPassRef  string
}

// snapshotAPIRequest 从当前视图生成稳定发送快照（D29）。
func (a *apiState) snapshotAPIRequest() apiSendSnapshot {
	envID := ""
	if env := a.activeEnvironment(); env != nil {
		envID = env.id
	}
	hdrs := append([]apiHeader(nil), a.headers...)
	timeoutSec := 0
	if spec := a.activeRequestSpec(); spec != nil {
		timeoutSec = spec.timeoutSec
	}
	return apiSendSnapshot{
		files: append([]apiFile(nil), a.fileDrafts[a.fileDraftKey()]...), download: a.downloadNext, sendID: 0, method: a.method, url: a.url, headers: hdrs, body: a.body,
		envID: envID, auth: a.authStyle, flow: a.flow, sshRoute: a.sshRoute, credRef: a.credRef, timeoutSec: timeoutSec, bodyType: a.bodyType,
		insecureTLS: a.insecureTLS, proxyURL: a.proxyURL,
		noFollowRedirects: a.noFollowRedirects, clientCertPath: a.clientCertPath,
		clientKeyPath: a.clientKeyPath, clientKeyPassRef: a.clientKeyPassRef,
	}
}

func (s apiSendSnapshot) request() apicfg.Request {
	ct, body := prepareAPIBody(s.bodyType, s.body, s.headers)
	req := apicfg.Request{Method: apicfg.RequestMethod(s.method), URL: s.url, Body: body,
		AuthStyle: apicfg.AuthStyle(s.auth), CredentialRef: core.CredentialRef(s.credRef), SSHHostID: s.sshRoute, TimeoutSec: s.timeoutSec,
		InsecureTLS: s.insecureTLS, ProxyURL: s.proxyURL,
		NoFollowRedirects: s.noFollowRedirects, ClientCertPath: s.clientCertPath,
		ClientKeyPath: s.clientKeyPath, ClientKeyPassRef: core.CredentialRef(s.clientKeyPassRef)}
	for _, h := range s.headers {
		req.Headers = append(req.Headers, apicfg.Header{Key: h.key, Value: h.value, Secret: h.secret, Disabled: h.disabled})
	}
	if ct != "" {
		req.Headers = append(req.Headers, apicfg.Header{Key: "Content-Type", Value: ct})
	}
	return req
}

func isProtectedAPIHeader(h apiHeader) bool {
	if h.secret {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(h.key)) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key":
		return true
	}
	return false
}

// apiAppendAPI 把字符追加到当前编辑字段（url/body/header）。
func apiAppendAPI(a *apiState, text string) {
	switch a.editField {
	case "url":
		// V802/G566：URL 在光标处插入（rune 安全，IME/打字共用）。
		apiURLInsertAt(a, text)
	case "body":
		a.body += text
	case "hkey":
		if a.editHeader >= 0 && a.editHeader < len(a.headers) {
			a.headers[a.editHeader].key += text
		}
	case "hval":
		if a.editHeader >= 0 && a.editHeader < len(a.headers) {
			a.headers[a.editHeader].value += text
		}
	case "pkey", "pval":
		// V602/G267：参数编辑——editHeader 复用为参数索引，打字即时写回 URL。
		if a.editHeader >= 0 {
			rows := apiParseParams(a.url)
			if a.editHeader == 0 && len(rows) == 0 && len(a.pausedParams) == 0 && text != "" {
				rows = append(rows, apiParamRow{})
			}
			if a.editHeader < len(rows) {
				if a.editField == "pkey" {
					rows[a.editHeader].key += text
				} else {
					rows[a.editHeader].value += text
				}
				a.applyEditedParams(rows)
				clampCaretAfterURLRewrite(a)
			}
		}
	}
}

// apiBackspace 删除当前编辑字段末尾一个字符。
func apiBackspace(a *apiState) {
	del := func(s string) string { return trimLastRune(s) }
	switch a.editField {
	case "url":
		// V802/G568：退格删除光标前一 rune。
		apiURLDeleteBefore(a)
	case "body":
		a.body = del(a.body)
	case "hkey":
		if a.editHeader >= 0 && a.editHeader < len(a.headers) {
			a.headers[a.editHeader].key = del(a.headers[a.editHeader].key)
		}
	case "hval":
		if a.editHeader >= 0 && a.editHeader < len(a.headers) {
			a.headers[a.editHeader].value = del(a.headers[a.editHeader].value)
		}
	case "pkey", "pval":
		if a.editHeader >= 0 {
			if rows := apiParseParams(a.url); a.editHeader < len(rows) {
				if a.editField == "pkey" {
					rows[a.editHeader].key = trimLastRune(rows[a.editHeader].key)
				} else {
					rows[a.editHeader].value = trimLastRune(rows[a.editHeader].value)
				}
				a.applyEditedParams(rows)
				clampCaretAfterURLRewrite(a)
			}
		}
	}
}

// apiHeaderDeleteAt 删除请求头行并校正编辑位（V602/G268）。
func (d *nativeWindow) apiHeaderDeleteAt(i int) {
	a := &d.app.api
	if i < 0 || i >= len(a.headers) {
		return
	}
	a.headers = append(a.headers[:i], a.headers[i+1:]...)
	switch {
	case len(a.headers) == 0:
		a.editField, a.editHeader = "", -1
	case a.editHeader > i:
		a.editHeader--
	case a.editHeader == i:
		if a.editHeader >= len(a.headers) {
			a.editHeader = len(a.headers) - 1
		}
	}
	d.invalidate()
}

// apiParamEditBegin 进入参数键/值编辑（kind: pkey/pval，i 为参数索引）。
func (d *nativeWindow) apiParamEditBegin(kind string, i int) {
	a := &d.app.api
	rows := apiParseParams(a.url)
	if i < 0 || (i >= len(rows) && !(i == 0 && len(a.pausedParams) == 0)) {
		return
	}
	a.editField, a.editHeader = kind, i
	d.invalidate()
}

// apiParamDeleteAt 删除第 i 个查询参数并校正编辑位（V602/G267）。
func (d *nativeWindow) apiParamDeleteAt(i int) {
	a := &d.app.api
	n := len(apiParseParams(a.url))
	if i >= n {
		k := i - n
		if k < len(a.pausedParams) {
			a.pausedParams = append(a.pausedParams[:k], a.pausedParams[k+1:]...)
			for j := k; j < len(a.pausedParams); j++ {
				a.pausedParams[j].slot--
			}
		}
		d.invalidate()
		return
	}
	for j := range a.pausedParams {
		if a.pausedParams[j].slot-j > i {
			a.pausedParams[j].slot--
		}
	}
	a.url = apiParamDelete(a.url, i)
	clampCaretAfterURLRewrite(a)
	rows := apiParseParams(a.url)
	if a.editField == "pkey" || a.editField == "pval" {
		if i >= len(rows) {
			if len(rows) == 0 {
				a.editField = ""
			}
			a.editHeader = len(rows) - 1
		}
	}
	d.invalidate()
}

// apiParamAddRow 追加空参数并聚焦新键（V602/G267）。
func (d *nativeWindow) apiParamAddRow() {
	a := &d.app.api
	if len(apiParseParams(a.url)) == 0 && len(a.pausedParams) == 0 {
		d.apiParamEditBegin("pkey", 0)
		return
	}
	a.url = apiParamAdd(a.url, "key", "")
	clampCaretAfterURLRewrite(a)
	a.editField, a.editHeader = "pkey", len(apiParseParams(a.url))-1
	d.invalidate()
}

// cycleAPIEnv 切换环境：只影响下一次发送（D34）。
func (d *nativeWindow) cycleAPIEnv() {
	a := &d.app.api
	if len(a.environments) == 0 {
		return
	}
	a.activeEnv = (a.activeEnv + 1) % len(a.environments)
	if env := a.activeEnvironment(); env != nil {
		d.setToast("环境切换：" + env.name + "（仅影响下次发送）")
	}
	d.invalidate()
}

// selectAPIRequest 保持编辑器、集合选中项和活动标签指向同一请求。
func (d *nativeWindow) selectAPIRequest(collID, reqID string) {
	a := &d.app.api
	for ci := range a.collections {
		if a.collections[ci].id != collID {
			continue
		}
		for ri := range a.collections[ci].reqs {
			if a.collections[ci].reqs[ri].id == reqID {
				a.sidebarCollID = ""
				d.apiEnsureOpenTab(collID, reqID)
				if ci == a.activeColl && ri == a.activeReq {
					d.invalidate()
					return
				}
				a.stashWorkingDraft()
				a.activeHistory = nil
				a.activeColl = ci
				a.activeReq = ri
				spec := a.collections[ci].reqs[ri]
				a.method = spec.method
				a.url = spec.url
				a.body = spec.body
				a.headers = append([]apiHeader(nil), spec.headers...)
				a.authStyle, a.credRef = spec.auth, spec.credRef
				a.flow = spec.flow
				a.sshRoute = spec.sshRoute
				a.requestRowFirst = [2]int{}
				a.loadWorkingDraft(reqID)
				a.respTab = 0
				a.viewID++
				d.dropAPIResponse(a, true)
				a.purgeDrafts()
				d.invalidate()
				return
			}
		}
	}
}

func (a *apiState) showAPIWelcome() bool {
	return len(a.openTabs) == 0 && !a.pending && a.response == nil && a.activeRequestSpec() == nil && !a.apiHasDraftSaveable()
}
func (a *apiState) selectedAPICollectionID() string {
	return firstNonEmptyString(a.sidebarCollID, a.activeCollectionID())
}

// 集合单击、右键和更多菜单只改变新建及批量操作的目标，不卸载已打开的请求。
func (d *nativeWindow) browseAPICollection(index int) {
	a := &d.app.api
	if index < 0 || index >= len(a.collections) {
		return
	}
	if a.showAPIWelcome() {
		expanded := a.collectionExpanded(index)
		d.selectEmptyAPICollection(index)
		if a.expandedCollections == nil {
			a.expandedCollections = map[string]bool{}
		}
		a.expandedCollections[a.collections[index].id] = expanded
	} else {
		a.sidebarCollID = a.collections[index].id
		d.invalidate()
	}
}
func (d *nativeWindow) selectEmptyAPICollection(index int) {
	d.app.api.sidebarCollID = ""
	a := &d.app.api
	if a.activeColl == index && a.activeReq == -1 {
		return
	}
	a.rememberAPIDraft()
	a.viewID++
	d.dropAPIResponse(a, true)
	a.activeColl, a.activeReq = index, -1
	a.resetWorkingFields()
	d.invalidate()
}

// rememberAPIDraft 兼容入口：V702 起语义为「保存工作稿」——编辑写入
// draftsByID[请求ID]（或未挂靠 orphanDraft），不再直接改写已保存请求。
// 显式保存（saveAPIRequest）成功才落盘。
func (a *apiState) rememberAPIDraft() {
	a.stashWorkingDraft()
}

func (d *nativeWindow) addAPICollection() {
	a := &d.app.api
	if a.unavailable != "" {
		d.setToast(a.unavailable)
		return
	}
	coll := apiCollection{id: core.NewID("apicoll"), name: fmt.Sprintf("集合 %d", len(a.collections)+1)}
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.SaveCollection(apicfg.Collection{ID: coll.id, Name: coll.name}); err != nil {
			d.setToast(err.Error())
			return
		}
	}
	a.rememberAPIDraft()
	a.collections = append(a.collections, coll)
	a.sidebarCollID = ""
	a.activeColl, a.activeReq = len(a.collections)-1, -1
	a.resetWorkingFields()
	d.addAPIRequest()
}

func (d *nativeWindow) addAPIRequest() {
	a := &d.app.api
	if ci := a.findCollectionIndex(a.sidebarCollID); a.sidebarCollID != "" && ci >= 0 {
		d.selectEmptyAPICollection(ci)
	}

	// 未显式选中集合时，回落到当前展开/首个可用集合；0 集合则自动建默认集合。
	// 此前直接报「请先新建或选择集合」，导致已有集合时 + 新建请求 被误拦截。
	if a.activeColl < 0 || a.activeColl >= len(a.collections) {
		if len(a.collections) == 0 {
			id := core.NewID("apicoll")
			if d.live != nil && a.liveMode {
				if err := d.live.api.store.SaveCollection(apicfg.Collection{ID: id, Name: "集合 1"}); err != nil {
					d.setToast(err.Error())
					return
				}
			}
			a.collections = append(a.collections, apiCollection{id: id, name: "集合 1"})
		}
		a.activeColl = 0
		if roots := a.apiChildCollections(""); len(roots) > 0 {
			a.activeColl = roots[0]
		}
	}
	// V702/G419：先把当前编辑归档（无选中请求 → orphan），随后继承一次。
	a.stashWorkingDraft()
	coll := &a.collections[a.activeColl]
	if a.expandedCollections == nil {
		a.expandedCollections = map[string]bool{}
	}
	a.expandedCollections[coll.id] = true
	req := apiRequestSpec{id: core.NewID("apireq"), name: apiNextRequestName(coll.reqs), method: "GET", auth: "none"}
	// V602/G263：新建请求继承未挂靠草稿（此前被静默丢弃的编辑）。
	if a.orphanDraft != nil {
		req.method, req.url, req.body = a.orphanDraft.method, a.orphanDraft.url, a.orphanDraft.body
		req.bodyType = a.orphanDraft.bodyType
		req.headers = append([]apiHeader(nil), a.orphanDraft.headers...)
		a.moveOrphanFiles(req.id)
		req.flow = a.orphanDraft.flow
		req.sshRoute = a.orphanDraft.sshRoute
		req.auth, req.credRef = a.orphanDraft.auth, a.orphanDraft.credRef
		a.orphanDraft = nil
	}
	coll.reqs = append(coll.reqs, req)
	d.selectAPIRequest(coll.id, req.id)
	// V702/G419：继承后 select 的 stash 会以相同内容重建孤儿快照——
	// 新请求已承载该内容，孤儿必须清除（只继承一次）。
	a.orphanDraft = nil
	a.editField = "url"
}

func (d *nativeWindow) saveAPIRequest() bool {
	a := &d.app.api
	if a.unavailable != "" {
		return false
	}
	// 未归属集合/请求（草稿或新建未保存）：保存时默认归入当前集合，
	// 若当前无集合则自动建立一个默认集合，避免「侧栏生成了请求项但保存按钮长期灰置」。
	spec := a.activeRequestSpec()
	if spec == nil {
		return d.saveAPIDraftAsRequest()
	}
	snap := a.snapshotAPIRequest()
	current := apiRequestSpec{id: spec.id, name: spec.name, method: snap.method, url: snap.url,
		body: snap.body, headers: snap.headers, auth: snap.auth, credRef: snap.credRef, flow: snap.flow, sshRoute: snap.sshRoute, timeoutSec: snap.timeoutSec,
		bodyType: snap.bodyType, insecureTLS: snap.insecureTLS, proxyURL: snap.proxyURL,
		noFollowRedirects: snap.noFollowRedirects, clientCertPath: snap.clientCertPath,
		clientKeyPath: snap.clientKeyPath, clientKeyPassRef: snap.clientKeyPassRef,
		asserts: append([]apiAssert(nil), spec.asserts...)}
	req := apiConfigFromSpec(a.collections[a.activeColl].id, current)
	for _, h := range snap.headers {
		if h.disabled {
			continue
		}
		if isProtectedAPIHeader(h) {
			d.setToast("敏感请求头请使用受保护凭据配置")
			return false
		}
	}
	if u, err := url.Parse(req.URL); err == nil && u.User != nil {
		d.setToast("地址不能包含用户名或密码")
		return false
	}
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.SaveRequest(req); err != nil {
			d.setToast(err.Error())
			return false
		}
		d.setToast("请求已保存")
	} else {
		d.setToast("已保存到本次演示会话")
	}
	// V702/G416：显式保存成功——当前编辑落为已保存内容并清除工作稿；
	// 失败（上方校验/store 错误）时工作稿保留，可重试。
	*spec = current
	if a.draftsByID != nil {
		delete(a.draftsByID, spec.id)
	}
	return true
}

func (d *nativeWindow) duplicateAPIRequest(collID, reqID string) {
	a := &d.app.api
	spec := a.activeRequestSpec()
	if d.app.module != moduleAPI || a.authModal || a.pending || a.unavailable != "" ||
		spec == nil || spec.id != reqID || a.collections[a.activeColl].id != collID {
		return
	}
	ref, ok := apiDuplicateRequest(a, spec.id)
	if !ok {
		return
	}
	copySpec := a.collections[ref.Coll].reqs[ref.Req]
	d.selectAPIRequest(collID, copySpec.id)
	d.setToast("已复制请求：" + copySpec.name)
	d.invalidate()
}

// cancelAPI 取消进行中的请求（按本地 sendID 映射）。
func (d *nativeWindow) cancelAPI() {
	a := &d.app.api
	if !a.pending {
		return
	}
	if d.live != nil && a.liveMode {
		if a.batch.active {
			a.batch.cancel = true
		}
		d.cancelLiveAPI()
		return
	}
	if a.batch.active {
		a.batch.cancel = true
	}
	defer d.finishAPIBatch("已取消")
	d.mock.CancelAPI(a.activeSendID)
	a.pending = false
	a.activeSendID = 0
	a.runID++
	if a.sendViewID != a.viewID {
		d.invalidate()
		return
	}
	a.acceptAPIResponse(&apiResponse{err: "请求已取消", errKind: "canceled"})
	d.setToast("已取消请求")
	d.invalidate()
}

// sendAPI 分配本地 sendID 并发起请求。
func (d *nativeWindow) sendAPI() {
	a := &d.app.api
	if a.pending {
		return
	}
	if a.unavailable != "" {
		d.setToast(a.unavailable)
		return
	}
	// 本地前置校验：URL 为空时不发送、不生成失败响应、不写审计，
	// 只聚焦 URL 输入框并给出一次轻提示，避免响应区红底「请求失败」与底部 Toast 双重报错。
	if strings.TrimSpace(a.url) == "" {
		d.focusAPIURLField()
		d.setToast("请输入请求 URL 后再发送")
		return
	}
	snap := a.snapshotAPIRequest()
	a.downloadNext = ""
	a.transferStatus = ""
	a.flowRun = nil
	a.sendWindow = apiTimeWindow{start: time.Now()}
	a.sendHost, a.sendRoute = "", snap.sshRoute
	if _, u, e := apiFlowURL(snap, a.flowEnvironment()); e == nil {
		a.sendHost = u.Hostname()
	}
	a.sendScope = apiCompareScope(a.activeRequestID(), snap.envID)
	a.compareLine = ""
	a.reqID++
	sendID := a.reqID
	a.runID++
	a.sendRunID = a.runID
	a.activeSendID = sendID
	a.sendViewID = a.viewID
	a.sendAsserts = d.freezeAssertionsForSend()
	a.pending = true
	d.dropAPIResponse(a, false)
	// -live：交 apicfg/httpsvc；Demo：mockService
	if d.live != nil && a.liveMode {
		d.sendLiveAPI(sendID, snap)
		return
	}
	mode := apiOK
	if containsFold(snap.url, "timeout") {
		mode = apiTimeout
	} else if containsFold(snap.url, "error") || containsFold(snap.url, "bad") {
		mode = apiError
	}
	req := apiRequest{reqID: sendID, method: snap.method, url: snap.url, mode: mode}
	d.mock.Send(context.Background(), req, func(e apiEvent) {
		d.onAPIEvent(e, sendID)
	})
	d.invalidate()
}

// onAPIEvent 处理 mock 响应，按 sendID 归属（旧响应不污染新请求）。
func (d *nativeWindow) onAPIEvent(e apiEvent, sendID int) {
	a := &d.app.api
	if !apiLatestSendWins(a.activeSendID, sendID) || a.sendRunID != a.runID {
		return
	}
	switch e.kind {
	case apiEvtPending:
		a.pending = true
	case apiEvtDone:
		a.pending = false
		a.activeSendID = 0
		if a.sendViewID != a.viewID {
			d.finishAPIBatch("请求已切换，批量停止")
		} else {
			if e.resp != nil {
				e.resp.reqID = sendID
				a.linkDiagnostics(e.resp)
				e.resp.assertResults = evaluateAPIAsserts(a.sendAsserts, e.resp)
				a.acceptAPIResponse(e.resp)
			}
			d.onAPIBatchResult(apiBatchSuccess(e.resp))
		}
	}
	if d.app.module == moduleAPI {
		d.invalidate()
	}
}

// cycleAPIMethod 循环 HTTP 方法。
func (d *nativeWindow) cycleAPIMethod() {
	if d.app.api.pending {
		return
	}
	methods := []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}
	cur := 0
	for i, m := range methods {
		if strings.EqualFold(m, d.app.api.method) {
			cur = i
		}
	}
	d.app.api.method = methods[(cur+1)%len(methods)]
	d.invalidate()
}

// resolveAPIVars 用当前环境解析 {{var}}（Demo 内存态）；缺失返回变量名列表。
func (a *apiState) resolveAPIVars(text string) (string, []string) {
	env := a.activeEnvironment()
	var missing []string
	out := varRefPattern.ReplaceAllStringFunc(text, func(match string) string {
		m := varRefPattern.FindStringSubmatch(match)
		key := strings.TrimSpace(m[1])
		if env != nil {
			for _, v := range env.vars {
				if v.key == key {
					return v.value
				}
			}
		}
		missing = append(missing, key)
		return match
	})
	return out, missing
}

// presetAPIResponse 用于 D32 回归截图：预置响应显示各终态。
func (d *nativeWindow) presetAPIResponse(kind string) {
	a := &d.app.api
	a.sent = true
	a.pending = false
	switch kind {
	case "404":
		a.response = &apiResponse{status: "404 Not Found", code: 404, body: "{\n  \"error\": \"not found\"\n}", size: 24, elapsed: 41 * time.Millisecond, headers: []apiHeader{{key: "Content-Type", value: "application/json"}}}
	case "empty":
		a.response = &apiResponse{status: "204 No Content", code: 204, body: "", size: 0, elapsed: 18 * time.Millisecond}
	case "err":
		a.response = &apiResponse{err: "请求无法送达，请检查地址与网络", errKind: "failed"}
	case "timeout":
		a.response = &apiResponse{err: "请求超时（30s）", errKind: "timeout"}
	default:
		// ok：保留默认 200
	}
}

// apiTimeoutSec 返回当前请求生效的超时秒数；无选中请求时回落 30s。
// 负值为「不限」哨兵（与 SQL 执行超时同一约定）。
func apiTimeoutSec(a *apiState) int {
	if a == nil {
		return 30
	}
	if spec := a.activeRequestSpec(); spec != nil && spec.timeoutSec != 0 {
		return spec.timeoutSec
	}
	return 30
}

// setAPIRequestTimeout 写入当前请求的超时并标脏（需显式保存才落盘）。
func (d *nativeWindow) setAPIRequestTimeout(sec int) {
	a := &d.app.api
	spec := a.activeRequestSpec()
	if spec == nil {
		d.setToast("请先选择请求")
		return
	}
	spec.timeoutSec = sec
	if sec < 0 {
		d.setToast("请求超时已设为不限（可随时点「取消」终止）")
	} else {
		d.setToast(fmt.Sprintf("请求超时已设为 %ds（保存后生效于下次发送）", sec))
	}
	d.invalidate()
}

// cycleAPIAuth 循环认证方式（D35：none/bearer/basic/apikey）。
func (d *nativeWindow) cycleAPIAuth() {
	a := &d.app.api
	if a.pending {
		return
	}
	order := []string{"none", "bearer", "basic", "apikey"}
	cur := 0
	// 弹窗打开时只改草稿，绝不提前落盘到请求配置（取消可完整回滚）。
	target := &a.authStyle
	if a.authModal {
		target = &a.authDraftStyle
	}
	for i, v := range order {
		if v == *target {
			cur = i
		}
	}
	*target = order[(cur+1)%len(order)]
	d.invalidate()
}

// apiNextRequestName 生成同集合内不重复的请求名（请求 1、请求 2…）。
//
// 以已有名称集合为依据递增，避免删除中间项后 len+1 与现存名称碰撞，
// 杜绝顶栏出现两个同名标签。
func apiNextRequestName(reqs []apiRequestSpec) string {
	used := make(map[string]bool, len(reqs))
	for _, r := range reqs {
		used[r.name] = true
	}
	for i := 1; ; i++ {
		name := "请求 " + itoa(i)
		if !used[name] {
			return name
		}
	}
}

func (a *apiState) applyEditedParams(rows []apiParamRow) {
	if len(rows) == 1 && rows[0].key == "" && rows[0].value == "" {
		rows = nil
	}
	a.url = apiApplyParams(a.url, rows)
}
