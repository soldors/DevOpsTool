package main

// ui_v34_modules_api_flow.go · v34 G34-01 API 集合检索、请求复制与工作稿恢复
//
// 交付：集合内按名字检索、检索/折叠/前插/删除后的选择收敛、
// 按稳定 ID 复制请求（新 ID、原请求不变、重名区分）、敏感字段脱敏摘要、
// 磁盘配置与 UI 规格双向映射（供保存/重开）。
//
// 边界：仅操作现有 apiState 字段；新逻辑全部集中在本文件，避免侵入共享入口。

import (
	"net/url"
	"strings"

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
	query := strings.TrimSpace(a.sidebarSearch)
	lower := strings.ToLower(query)
	var out []apiRequestRef
	for ci := range a.collections {
		if lower == "" && apiCollectionCollapsed(a, a.collections[ci].id) {
			continue
		}
		for ri := range a.collections[ci].reqs {
			req := a.collections[ci].reqs[ri]
			if lower != "" && !strings.Contains(strings.ToLower(req.name), lower) {
				continue
			}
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

// apiClampSelection 让当前选择落在可见集合内；无可见项时收敛为 -1。
func apiClampSelection(a *apiState) {
	if a == nil {
		return
	}
	visible := apiVisibleRequests(a)
	if len(visible) == 0 {
		a.activeColl, a.activeReq = -1, -1
		return
	}
	for _, ref := range visible {
		if ref.Coll == a.activeColl && ref.Req == a.activeReq {
			return
		}
	}
	a.activeColl, a.activeReq = visible[0].Coll, visible[0].Req
}

// apiSetSearch 更新检索词并收敛选择；返回可见请求数。
func apiSetSearch(a *apiState, query string) int {
	if a == nil {
		return 0
	}
	if a.expandedCollections == nil {
		a.expandedCollections = make(map[string]bool, len(a.collections))
		for i, coll := range a.collections {
			a.expandedCollections[coll.id] = a.collectionExpanded(i)
		}
	}
	a.sidebarSearch = query
	apiClampSelection(a)
	return len(apiVisibleRequests(a))
}

// apiToggleCollection 折叠/展开集合；折叠后若当前请求被隐藏则收敛选择。
func apiToggleCollection(a *apiState, collID string) bool {
	if a == nil || collID == "" {
		return false
	}
	if !a.toggleCollection(collID) {
		return false
	}
	if len(apiVisibleRequests(a)) > 0 {
		apiClampSelection(a)
	}
	for index, coll := range a.collections {
		if coll.id == collID {
			return a.collectionExpanded(index)
		}
	}
	return false
}

// apiCollectionCollapsed 报告集合是否折叠。
func apiCollectionCollapsed(a *apiState, collID string) bool {
	if a == nil || a.expandedCollections == nil {
		if a == nil {
			return false
		}
		for index, coll := range a.collections {
			if coll.id == collID {
				return index != a.activeColl
			}
		}
		return false
	}
	return !a.expandedCollections[collID]
}

// apiDeleteActiveRequest 删除当前请求并收敛选择；返回被删请求 ID。
func apiDeleteActiveRequest(a *apiState) (string, bool) {
	if a == nil || a.activeColl < 0 || a.activeColl >= len(a.collections) {
		return "", false
	}
	coll := &a.collections[a.activeColl]
	if a.activeReq < 0 || a.activeReq >= len(coll.reqs) {
		return "", false
	}
	deleted := coll.reqs[a.activeReq]
	coll.reqs = append(coll.reqs[:a.activeReq], coll.reqs[a.activeReq+1:]...)
	apiClampSelection(a)
	return deleted.id, true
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
	copyReq.headers = append([]apiHeader(nil), original.headers...)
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
		taken[req.name] = true
	}
	name := base + " 副本"
	for i := 2; taken[name]; i++ {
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
	parts := []string{method, apiSafeURL(req.url)}
	if len(req.headers) > 0 {
		parts = append(parts, "头 "+itoa(len(req.headers)))
	}
	if req.body != "" {
		parts = append(parts, "体 "+itoa(len([]rune(req.body)))+"字符")
	}
	if req.credRef != "" || req.auth != "" {
		parts = append(parts, "凭据 ref")
	}
	return strings.Join(parts, " · ")
}

func apiSafeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(u.Query()) == 0 {
		return raw
	}
	q := u.Query()
	for key := range q {
		if isSensitiveAPIQueryKey(key) {
			q.Set(key, "***")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func isSensitiveAPIQueryKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "token", "access_token", "api_key", "apikey", "key", "secret", "password", "passwd", "authorization":
		return true
	default:
		return false
	}
}

// apiHeaderDigest 把请求头折叠为摘要，secret 值不参与。
func apiHeaderDigest(headers []apiHeader) string {
	if len(headers) == 0 {
		return ""
	}
	keys := make([]string, 0, len(headers))
	for _, h := range headers {
		key := strings.TrimSpace(h.key)
		if key == "" {
			continue
		}
		if h.secret || isProtectedAPIHeader(h) {
			keys = append(keys, key+"=***")
			continue
		}
		keys = append(keys, key+"="+h.value)
	}
	return strings.Join(keys, "; ")
}

// apiSpecFromConfig 把磁盘配置转成 UI 请求规格（供重开恢复）。
func apiSpecFromConfig(req apicfg.Request) apiRequestSpec {
	spec := apiRequestSpec{id: req.ID, name: req.Name, method: string(req.Method), url: req.URL,
		body: req.Body, credRef: string(req.CredentialRef), auth: string(req.AuthStyle)}
	for _, h := range req.Headers {
		spec.headers = append(spec.headers, apiHeader{key: h.Key, value: h.Value, secret: h.Secret})
	}
	return spec
}

// apiConfigFromSpec 把 UI 规格写回磁盘模型（复制/保存共用同一映射）。
func apiConfigFromSpec(collID string, spec apiRequestSpec) apicfg.Request {
	req := apicfg.Request{ID: spec.id, CollectionID: collID, Name: spec.name,
		Method: apicfg.RequestMethod(spec.method), URL: spec.url, Body: spec.body,
		CredentialRef: core.CredentialRef(spec.credRef), AuthStyle: apicfg.AuthStyle(spec.auth)}
	for _, h := range spec.headers {
		req.Headers = append(req.Headers, apicfg.Header{Key: h.key, Value: h.value, Secret: h.secret})
	}
	return req
}
