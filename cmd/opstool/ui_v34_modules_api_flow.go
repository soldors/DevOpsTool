package main

// ui_v34_modules_api_flow.go · v34 G34-01 API 集合检索、请求复制与工作稿恢复
//
// 交付：集合内按名字检索、检索/折叠/前插/删除后的选择收敛、
// 按稳定 ID 复制请求（新 ID、原请求不变、重名区分）、敏感字段脱敏摘要、
// 磁盘配置与 UI 规格双向映射（供保存/重开）。
//
import (
	"strings"
	"unicode/utf8"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// apiRequestRef 是集合内请求的稳定定位。
type apiRequestRef struct {
	Coll int
	Req  int
}

// apiVisibleRequests 按当前 sidebarSearch 过滤请求；非检索态跳过折叠集合。
func apiVisibleRequests(a *apiState) []apiRequestRef {
	if a == nil {
		return nil
	}
	var out []apiRequestRef
	for ci, coll := range a.collections {
		if !a.collectionExpanded(ci) {
			continue
		}
		for _, ri := range apiSidebarVisibleReqs(a.sidebarSearch, coll) {
			out = append(out, apiRequestRef{Coll: ci, Req: ri})
		}
	}
	return out
}

// apiRequestByID 按稳定 ID 查找请求引用（不受检索与折叠影响）。
func apiRequestByID(a *apiState, id string) (apiRequestRef, bool) {
	if a == nil || id == "" {
		return apiRequestRef{}, false
	}
	for ci := range a.collections {
		for ri := range a.collections[ci].reqs {
			if a.collections[ci].reqs[ri].id == id {
				return apiRequestRef{Coll: ci, Req: ri}, true
			}
		}
	}
	return apiRequestRef{}, false
}

func (d *nativeWindow) reconcileAPISelection() int {
	a := &d.app.api
	visible := apiVisibleRequests(a)
	for _, ref := range visible {
		if ref.Coll == a.activeColl && ref.Req == a.activeReq {
			return len(visible)
		}
	}
	if len(visible) == 0 {
		d.selectEmptyAPICollection(-1)
		return 0
	}
	ref := visible[0]
	coll := a.collections[ref.Coll]
	d.selectAPIRequest(coll.id, coll.reqs[ref.Req].id)
	return len(visible)
}

// apiSetSearch 更新检索词并收敛选择；返回可见请求数。
func (d *nativeWindow) setAPISearch(query string) int {
	a := &d.app.api
	if a.sidebarTab == 2 {
		a.sidebarSearch = query
		a.envFirst = 0
		return len(a.apiEnvFiltered())
	}
	if a.sidebarSearch == "" && strings.TrimSpace(query) != "" {
		for i, coll := range a.collections {
			if _, ok := a.expandedCollections[coll.id]; !ok {
				if a.expandedCollections == nil {
					a.expandedCollections = make(map[string]bool)
				}
				a.expandedCollections[coll.id] = a.collectionExpanded(i)
			}
		}
	}
	a.sidebarSearch = query
	a.sidebarScroll = 0
	return d.reconcileAPISelection()
}

// apiToggleCollection 折叠/展开集合；折叠后若当前请求被隐藏则收敛选择。
func (d *nativeWindow) toggleAPICollection(collID string) {
	a := &d.app.api
	if !a.toggleCollection(collID) {
		return
	}
	if len(a.openTabs) == 0 && !a.pending && a.response == nil && a.activeRequestSpec() != nil {
		d.reconcileAPISelection()
	}
	d.invalidate()
}

// apiDuplicateRequest 按稳定 ID 复制请求：新 ID、原请求不变、字段深拷贝、重名区分。
func apiDuplicateRequest(a *apiState, srcID string) (apiRequestRef, bool) {
	if a == nil {
		return apiRequestRef{}, false
	}
	src, ok := apiRequestByID(a, srcID)
	if !ok {
		return apiRequestRef{}, false
	}
	coll := &a.collections[src.Coll]
	original := coll.reqs[src.Req]
	copyReq := original
	copyReq.headers = nil
	for _, header := range original.headers {
		if !isProtectedAPIHeader(header) {
			copyReq.headers = append(copyReq.headers, header)
		}
	}
	copyReq.id = apiNextRequestID(a)
	copyReq.name = apiUniqueRequestName(coll, original.name)
	coll.reqs = append(coll.reqs, copyReq)
	return apiRequestRef{Coll: src.Coll, Req: len(coll.reqs) - 1}, true
}

// apiNextRequestID 生成当前状态下未占用的请求 ID。
func apiNextRequestID(a *apiState) string {
	used := map[string]bool{}
	for _, coll := range a.collections {
		for _, req := range coll.reqs {
			used[req.id] = true
		}
	}
	for i := 1; ; i++ {
		id := "req-dup-" + itoa(i)
		if !used[id] {
			return id
		}
	}
}

// apiUniqueRequestName 在集合内生成不重名的副本名。
func apiUniqueRequestName(coll *apiCollection, base string) string {
	if coll == nil {
		return base + " 副本"
	}
	taken := map[string]bool{}
	for _, req := range coll.reqs {
		taken[strings.ToLower(req.name)] = true
	}
	name := base + " 副本"
	for i := 2; taken[strings.ToLower(name)]; i++ {
		name = base + " 副本" + itoa(i)
	}
	return name
}

// apiRequestSummary 返回脱敏摘要：不含 secret 头值与凭据明文。
func apiRequestSummary(req apiRequestSpec) string {
	method := req.method
	if method == "" {
		method = "GET"
	}
	parts := []string{method}
	if len(req.headers) > 0 {
		parts = append(parts, "头 "+itoa(len(req.headers)))
	}
	if req.body != "" {
		parts = append(parts, "体 "+itoa(utf8.RuneCountInString(req.body))+" 字符")
	}
	if req.credRef != "" || req.auth != "" {
		parts = append(parts, "凭据 ref")
	}
	return strings.Join(parts, " · ")
}

// apiSpecFromConfig 把磁盘配置转成 UI 请求规格（供重开恢复）。
func apiSpecFromConfig(req apicfg.Request) apiRequestSpec {
	spec := apiRequestSpec{id: req.ID, name: req.Name, method: string(req.Method), url: req.URL,
		body: req.Body, credRef: string(req.CredentialRef), auth: string(req.AuthStyle), flow: req.Flow, sshRoute: req.SSHHostID, timeoutSec: req.TimeoutSec,
		bodyType: apiBodyKind(req.BodyType), insecureTLS: req.InsecureTLS, proxyURL: req.ProxyURL,
		noFollowRedirects: req.NoFollowRedirects, clientCertPath: req.ClientCertPath, clientKeyPath: req.ClientKeyPath,
		clientKeyPassRef: string(req.ClientKeyPassRef), asserts: decodeAPIAsserts(req.Asserts)}
	for _, h := range req.Headers {
		spec.headers = append(spec.headers, apiHeader{key: h.Key, value: h.Value, secret: h.Secret, disabled: h.Disabled})
	}
	return spec
}

// apiConfigFromSpec 把 UI 规格写回磁盘模型（复制/保存共用同一映射）。
func apiConfigFromSpec(collID string, spec apiRequestSpec) apicfg.Request {
	req := apicfg.Request{ID: spec.id, CollectionID: collID, Name: spec.name,
		Method: apicfg.RequestMethod(spec.method), URL: spec.url, Body: spec.body, BodyType: string(spec.bodyType),
		Asserts:       encodeAPIAsserts(spec.asserts),
		CredentialRef: core.CredentialRef(spec.credRef), AuthStyle: apicfg.AuthStyle(spec.auth), Flow: spec.flow, SSHHostID: spec.sshRoute, TimeoutSec: spec.timeoutSec,
		InsecureTLS: spec.insecureTLS, ProxyURL: spec.proxyURL,
		NoFollowRedirects: spec.noFollowRedirects, ClientCertPath: spec.clientCertPath, ClientKeyPath: spec.clientKeyPath,
		ClientKeyPassRef: core.CredentialRef(spec.clientKeyPassRef)}
	for _, h := range spec.headers {
		req.Headers = append(req.Headers, apicfg.Header{Key: h.key, Value: h.value, Secret: h.secret, Disabled: h.disabled})
	}
	return req
}
