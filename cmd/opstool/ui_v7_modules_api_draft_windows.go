package main

// V702 · API 草稿归属与请求编辑（R02 采纳：DevTools api_client 的 tab identity
// ——页签/工作稿以请求 ID 为唯一键；发送前 buildSpec 读取当前工作稿快照，
// 结果按 tabID 归属）。保存、模板与受保护发送继续走 OpsTool 的集合 ID、
// apicfg 与 httpsvc（受保护门禁不变）。
//
// 三层状态（G413）：
//   1. 内存工作稿  draftsByID[请求ID]（含编辑位），切换时自动保存/恢复；
//   2. 已保存请求  collections[c].reqs[r]（demo）或 apicfg store（live）；
//   3. 发送快照    snapshotAPIRequest()（sendID/viewID 归属，与 1/2 解耦）。
//
// 显式保存：saveAPIRequest 成功才把工作稿落到已保存请求并清除工作稿；
// 失败（校验/存储错误）保留工作稿供重试。未挂靠草稿（orphanDraft）语义不变。

// apiWorkingDraft 是一个请求的内存工作稿（含编辑位置）。
type apiWorkingDraft struct {
	historyDirty    bool
	paused          []apiPausedParam
	spec            apiRequestSpec
	editField       string
	editHeader      int
	requestRowFirst [2]int
	urlCaret        int32 // V802/G569：每请求 URL 光标
	urlView         int32 // V802/G570：可见窗口起始
}

// stashWorkingDraft 把当前编辑保存到对应请求 ID 的工作稿（切换时调用）。
func (a *apiState) stashWorkingDraft() {
	spec := a.activeRequestSpec()
	if a.activeHistory != nil {
		spec = a.activeHistory
	}
	if spec == nil {
		// 未挂靠：沿用 orphanDraft（新建请求时继承一次）。
		if (a.method != "" && a.method != "GET") || a.url != "" || a.body != "" || len(a.headers) > 0 || a.credRef != "" {
			if a.orphanDraft == nil {
				a.orphanDraft = &apiRequestSpec{}
			}
			a.orphanDraft.method, a.orphanDraft.url, a.orphanDraft.body = a.method, a.url, a.body
			a.orphanDraft.bodyType = a.bodyType
			a.orphanDraft.headers = append([]apiHeader(nil), a.headers...)
			a.orphanDraft.flow = a.flow
			a.orphanDraft.sshRoute = a.sshRoute
			a.orphanDraft.insecureTLS, a.orphanDraft.proxyURL = a.insecureTLS, a.proxyURL
			a.orphanDraft.noFollowRedirects, a.orphanDraft.clientCertPath = a.noFollowRedirects, a.clientCertPath
			a.orphanDraft.clientKeyPath, a.orphanDraft.clientKeyPassRef = a.clientKeyPath, a.clientKeyPassRef
			a.orphanDraft.auth, a.orphanDraft.credRef = a.authStyle, a.credRef
		}
		return
	}
	if a.draftsByID == nil {
		a.draftsByID = map[string]*apiWorkingDraft{}
	}
	a.draftsByID[spec.id] = &apiWorkingDraft{
		historyDirty: a.activeHistory != nil && (!a.apiWorkingEqualSpec(*spec) || len(a.fileDrafts[spec.id]) > 0),
		paused:       append([]apiPausedParam(nil), a.pausedParams...),
		spec: apiRequestSpec{
			id: spec.id, name: spec.name, method: a.method, url: a.url, body: a.body, bodyType: a.bodyType,
			headers: append([]apiHeader(nil), a.headers...), auth: a.authStyle, flow: a.flow, sshRoute: a.sshRoute, credRef: a.credRef,
			insecureTLS: a.insecureTLS, proxyURL: a.proxyURL,
			noFollowRedirects: a.noFollowRedirects, clientCertPath: a.clientCertPath,
			clientKeyPath: a.clientKeyPath, clientKeyPassRef: a.clientKeyPassRef,
		},
		editField:       a.editField,
		editHeader:      a.editHeader,
		requestRowFirst: a.requestRowFirst,
		urlCaret:        a.urlCaret,
		urlView:         a.urlView,
	}
}

// loadWorkingDraft 按 ID 恢复工作稿到当前编辑字段（无工作稿时回落已保存请求）。
func (a *apiState) loadWorkingDraft(id string) {
	a.pausedParams = nil
	a.bodyEditor = apiBodyEditor{}
	if dr := a.draftsByID[id]; dr != nil {
		a.pausedParams = append([]apiPausedParam(nil), dr.paused...)
		a.method, a.url, a.body = dr.spec.method, dr.spec.url, dr.spec.body
		a.bodyType = dr.spec.bodyType
		a.headers = append([]apiHeader(nil), dr.spec.headers...)
		a.authStyle, a.credRef = dr.spec.auth, dr.spec.credRef
		a.flow = dr.spec.flow
		a.sshRoute = dr.spec.sshRoute
		a.insecureTLS, a.proxyURL = dr.spec.insecureTLS, dr.spec.proxyURL
		a.noFollowRedirects, a.clientCertPath = dr.spec.noFollowRedirects, dr.spec.clientCertPath
		a.clientKeyPath, a.clientKeyPassRef = dr.spec.clientKeyPath, dr.spec.clientKeyPassRef
		a.editField, a.editHeader = dr.editField, dr.editHeader
		a.requestRowFirst = dr.requestRowFirst
		a.urlCaret, a.urlView = dr.urlCaret, dr.urlView
		return
	}
	// V802/G569：无工作稿时回落已保存请求——光标落在末尾（打字即追加）。
	if spec := a.activeRequestSpec(); spec != nil {
		a.bodyType = spec.bodyType
		a.insecureTLS, a.proxyURL = spec.insecureTLS, spec.proxyURL
		a.noFollowRedirects, a.clientCertPath = spec.noFollowRedirects, spec.clientCertPath
		a.clientKeyPath, a.clientKeyPassRef = spec.clientKeyPath, spec.clientKeyPassRef
	}
	a.urlCaret = int32(len([]rune(a.url)))
	a.urlView = 0
	a.editField, a.editHeader = "", -1
}

// resetWorkingFields initializes an empty request view without consuming orphanDraft.
func (a *apiState) resetWorkingFields() {
	a.activeHistory = nil
	delete(a.fileDrafts, "")
	delete(a.fileScopes, "")
	a.flow = apiFlow{}
	a.sshRoute = ""
	a.insecureTLS, a.proxyURL = false, ""
	a.noFollowRedirects, a.clientCertPath, a.clientKeyPath, a.clientKeyPassRef = false, "", "", ""
	a.pausedParams = nil
	a.bodyEditor = apiBodyEditor{}
	a.bodyType = ""
	a.method, a.url, a.body, a.authStyle, a.credRef = "GET", "", "", "none", ""
	a.headers, a.editField, a.editHeader = nil, "", -1
	a.requestRowFirst = [2]int{}
	a.urlCaret, a.urlView = 0, 0
}

// purgeDrafts 清理已删除请求的遗留工作稿（G417）。
func (a *apiState) purgeDrafts() {
	if len(a.draftsByID) == 0 {
		return
	}
	live := map[string]bool{}
	for _, tab := range a.openTabs {
		if tab.history != nil {
			live[tab.history.id] = true
		}
	}
	for ci := range a.collections {
		for ri := range a.collections[ci].reqs {
			live[a.collections[ci].reqs[ri].id] = true
		}
	}
	for id := range a.draftsByID {
		if !live[id] {
			delete(a.draftsByID, id)
		}
	}
}
