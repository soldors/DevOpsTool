package main

// ui_v34_modules_api_flow_test.go · v34 G34-01 集合检索 / 搜索状态 / 副本 / 敏感字段
import (
	"strings"
	"testing"
)

func glmAPIState(colls ...apiCollection) *apiState {
	a := &apiState{collections: colls, expandedCollections: map[string]bool{}, activeColl: 0, activeReq: 0}
	for _, c := range colls {
		a.expandedCollections[c.id] = true
	}
	return a
}

func glmSpec(id, name, method, url string) apiRequestSpec {
	return apiRequestSpec{id: id, name: name, method: method, url: url}
}

func glmSampleState() *apiState {
	return glmAPIState(
		apiCollection{id: "c1", name: "订单服务", reqs: []apiRequestSpec{
			glmSpec("r1", "健康检查", "GET", "http://127.0.0.1:1/health"),
			glmSpec("r2", "创建订单", "POST", "http://127.0.0.1:1/orders"),
		}},
		apiCollection{id: "c2", name: "库存服务", reqs: []apiRequestSpec{
			glmSpec("r3", "库存健康检查", "GET", "http://127.0.0.1:1/stock/health"),
		}},
	)
}

func glmAPIWindow(a *apiState) *nativeWindow {
	return &nativeWindow{app: &appState{module: moduleAPI, api: *a}}
}

// G3851: 空集合检索返回零可见项且选择收敛为 -1。
func TestG3851EmptyCollection(t *testing.T) {
	d := glmAPIWindow(glmAPIState(apiCollection{id: "c1", name: "空集合"}))
	a := &d.app.api
	if got := d.setAPISearch(""); got != 0 {
		t.Fatalf("visible=%d", got)
	}
	if a.activeColl != -1 || a.activeReq != -1 {
		t.Fatalf("selection=%d/%d", a.activeColl, a.activeReq)
	}
}

// G3852: 无匹配检索隐藏全部项且不残留旧选择。
func TestG3852NoMatch(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	if got := d.setAPISearch("不存在"); got != 0 {
		t.Fatalf("visible=%d", got)
	}
	if a.activeColl != -1 || a.activeReq != -1 {
		t.Fatalf("stale selection %d/%d", a.activeColl, a.activeReq)
	}
}

// G3853: 中文检索按名称子串命中。
func TestG3853Chinese(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	if got := d.setAPISearch("创建订单"); got != 1 {
		t.Fatalf("visible=%d", got)
	}
	ref := apiVisibleRequests(a)[0]
	if got := a.collections[ref.Coll].reqs[ref.Req].name; got != "创建订单" {
		t.Fatalf("name=%q", got)
	}
}

// G3854: 近似名（大小写不敏感 + 子串）命中。
func TestG3854NearName(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	if got := d.setAPISearch("HEALTH"); got != 2 {
		t.Fatalf("case-insensitive URL matches = %d, want 2", got)
	}
	if got := d.setAPISearch("健康"); got != 2 {
		t.Fatalf("visible=%d", got)
	}
}

// G3855: 跨集合检索返回多集合命中且保持顺序。
func TestG3855CrossCollection(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	if got := d.setAPISearch("检查"); got != 2 {
		t.Fatalf("visible=%d", got)
	}
	refs := apiVisibleRequests(a)
	if refs[0].Coll != 0 || refs[1].Coll != 1 {
		t.Fatalf("cross order=%+v", refs)
	}
}

// G3856: 清空检索后恢复全部项并保留首个选择。
func TestG3856SearchClear(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	d.setAPISearch("创建")
	if got := d.setAPISearch(""); got != 3 {
		t.Fatalf("visible=%d", got)
	}
	if a.activeColl != 0 || a.activeReq != 1 {
		t.Fatalf("selection not preserved: %d/%d", a.activeColl, a.activeReq)
	}
}

// G3857: 折叠集合后选择收敛到可见项。
func TestG3857CollapseSelection(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	d.toggleAPICollection("c1")
	if a.collectionExpanded(0) {
		t.Fatalf("c1 not collapsed")
	}
	if a.activeColl == 0 {
		t.Fatalf("selection stayed in collapsed collection")
	}
	d.toggleAPICollection("c1")
	if !a.collectionExpanded(0) {
		t.Fatalf("c1 not expanded")
	}
}

// G3858: 前插请求后索引与选择保持一致。
func TestG3858PrependSelection(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	prepended := apiRequestSpec{id: "r0", name: "新请求", method: "GET", url: "http://127.0.0.1:1/x"}
	a.collections[0].reqs = append([]apiRequestSpec{prepended}, a.collections[0].reqs...)
	a.activeColl, a.activeReq = 0, 2 // 原 r2 现在位于索引 2
	d.reconcileAPISelection()
	if a.collections[0].reqs[a.activeReq].id != "r2" {
		t.Fatalf("selection drifted: %+v", a.collections[0].reqs[a.activeReq])
	}
}

// G3859: 删除当前请求后选择落到相邻项。
func TestG3859DeleteCurrentSelection(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	a.collections[0].reqs = a.collections[0].reqs[1:]
	a.activeReq = -1
	d.reconcileAPISelection()
	if a.collections[0].reqs[0].id != "r2" {
		t.Fatalf("remaining=%+v", a.collections[0].reqs)
	}
	if a.activeColl != 0 || a.activeReq != 0 {
		t.Fatalf("selection=%d/%d", a.activeColl, a.activeReq)
	}
}

// G3860: 切环境返回后检索与选择仍有效。
func TestG3860EnvSwitchReturn(t *testing.T) {
	d := glmAPIWindow(glmSampleState())
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "e1", name: "测试"}, {id: "e2", name: "生产"}}
	d.setAPISearch("健康")
	a.activeEnv = 1
	d.reconcileAPISelection()
	if got := len(apiVisibleRequests(a)); got != 2 {
		t.Fatalf("visible after env switch=%d", got)
	}
	ref := apiVisibleRequests(a)[0]
	if a.collections[ref.Coll].reqs[ref.Req].name == "" {
		t.Fatalf("selection lost")
	}
}

// G3861: 匿名请求复制得到新 ID 且原请求不变。
func TestG3861DuplicateAnonymous(t *testing.T) {
	a := glmSampleState()
	ref, ok := apiDuplicateRequest(a, "r1")
	if !ok {
		t.Fatalf("duplicate failed")
	}
	dup := a.collections[ref.Coll].reqs[ref.Req]
	if dup.id == "r1" || dup.id == "" {
		t.Fatalf("dup id=%q", dup.id)
	}
	if a.collections[0].reqs[0].id != "r1" || a.collections[0].reqs[0].name != "健康检查" {
		t.Fatalf("original mutated: %+v", a.collections[0].reqs[0])
	}
}

// G3862: 副本独立：改副本字段不影响原请求。
func TestG3862DuplicateIndependent(t *testing.T) {
	a := glmSampleState()
	ref, _ := apiDuplicateRequest(a, "r2")
	a.collections[ref.Coll].reqs[ref.Req].url = "http://127.0.0.1:1/changed"
	a.collections[ref.Coll].reqs[ref.Req].headers = append(a.collections[ref.Coll].reqs[ref.Req].headers,
		apiHeader{key: "X-Test", value: "1"})
	if a.collections[0].reqs[1].url != "http://127.0.0.1:1/orders" || len(a.collections[0].reqs[1].headers) != 0 {
		t.Fatalf("original changed: %+v", a.collections[0].reqs[1])
	}
}

// G3863: 同名复制自动加区分后缀。
func TestG3863DuplicateSameName(t *testing.T) {
	a := glmSampleState()
	first, _ := apiDuplicateRequest(a, "r1")
	second, _ := apiDuplicateRequest(a, "r1")
	name1 := a.collections[first.Coll].reqs[first.Req].name
	name2 := a.collections[second.Coll].reqs[second.Req].name
	if name1 == name2 || !strings.Contains(name1, "副本") || !strings.Contains(name2, "副本") {
		t.Fatalf("names=%q %q", name1, name2)
	}
}

// G3864: 未保存草稿在复制后仍保留在原状态。
func TestG3864DuplicateDraftKept(t *testing.T) {
	a := glmSampleState()
	a.draft = "未保存的草稿正文"
	apiDuplicateRequest(a, "r1")
	if a.draft != "未保存的草稿正文" {
		t.Fatalf("draft lost: %q", a.draft)
	}
}

// G3865: 已有请求 ID 冲突时仍生成唯一新 ID。
func TestG3865DuplicateExistingConflict(t *testing.T) {
	a := glmSampleState()
	a.collections[0].reqs = append(a.collections[0].reqs, glmSpec("req-dup-1", "既有", "GET", "http://127.0.0.1:1/y"))
	ref, ok := apiDuplicateRequest(a, "r1")
	if !ok {
		t.Fatalf("duplicate failed")
	}
	if got := a.collections[ref.Coll].reqs[ref.Req].id; got == "req-dup-1" || got == "" {
		t.Fatalf("conflicting id reused: %q", got)
	}
}

// G3866: 无认证请求的摘要不含凭据字段。
func TestG3866NoAuth(t *testing.T) {
	spec := glmSpec("r1", "匿名", "GET", "http://127.0.0.1:1/a")
	if got := apiRequestSummary(spec); strings.Contains(got, "凭据") {
		t.Fatalf("unexpected credential hint: %q", got)
	}
}

// G3867: 受保护引用只保留 ref，不复制明文。
func TestG3867ProtectedRef(t *testing.T) {
	spec := glmSpec("r1", "受保护", "GET", "http://127.0.0.1:1/a")
	spec.credRef = "cred-abc"
	spec.headers = []apiHeader{{key: "Authorization", value: "Bearer secret", secret: true}}
	a := glmAPIState(apiCollection{id: "c1", reqs: []apiRequestSpec{spec}})
	ref, _ := apiDuplicateRequest(a, "r1")
	dup := a.collections[ref.Coll].reqs[ref.Req]
	if dup.credRef != "cred-abc" {
		t.Fatalf("cred ref lost: %q", dup.credRef)
	}
	if len(dup.headers) != 0 {
		t.Fatal("copy retained a protected header")
	}
}

// G3868: 环境秘密变量不进入摘要。
func TestG3868EnvSecret(t *testing.T) {
	a := glmSampleState()
	a.environments = []apiEnvironment{{id: "e1", name: "测试",
		vars: []apiVar{{key: "token", value: "s3cr3t", secret: true}}}}
	sum := apiRequestSummary(a.collections[0].reqs[0])
	if strings.Contains(sum, "s3cr3t") {
		t.Fatalf("env secret leaked: %q", sum)
	}
}

// G3869: 不可解析引用仍可复制，错误留给发送阶段。
func TestG3869UnresolvableRef(t *testing.T) {
	spec := glmSpec("r1", "坏引用", "GET", "http://127.0.0.1:1/{{missing}}")
	spec.credRef = "cred-missing"
	a := glmAPIState(apiCollection{id: "c1", reqs: []apiRequestSpec{spec}})
	ref, ok := apiDuplicateRequest(a, "r1")
	if !ok || a.collections[ref.Coll].reqs[ref.Req].url != spec.url {
		t.Fatalf("duplicate lost url")
	}
}

// G3870: 摘要脱敏：头摘要里 secret 值替换为 ***。
func TestG3870SummaryRedacted(t *testing.T) {
	spec := glmSpec("r1", "脱敏", "GET", "http://name:secret@localhost/%ZZ?other_key=secret#secret")
	spec.headers = []apiHeader{{key: "X-Api-Key", value: "secret", secret: true}, {key: "Accept", value: "secret"}}
	spec.body = "secret"
	if got := apiRequestSummary(spec); strings.Contains(got, "secret") || !strings.Contains(got, "头 2") {
		t.Fatal("request metadata omitted the count or exposed a value")
	}
}
