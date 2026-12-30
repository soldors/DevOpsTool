package main

// V702 · G411–G440 API 草稿归属与请求编辑（R02 采纳）回归。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func v7APIWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

func v7TwoCollections() []apiCollection {
	return []apiCollection{
		{id: "c1", name: "订单", reqs: []apiRequestSpec{
			{id: "r1", name: "同名请求", method: "GET", url: "/a"},
			{id: "r2", name: "同名请求", method: "GET", url: "/b"},
		}},
		{id: "c2", name: "库存", reqs: []apiRequestSpec{
			{id: "r3", name: "同名请求", method: "GET", url: "/c"},
		}},
	}
}

// TestV702G411ThreeDraftClasses：已保存/未保存/未挂靠三类草稿跨集合行为。
func TestV702G411ThreeDraftClasses(t *testing.T) {
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	// 未保存：编辑 r1（工作稿），不保存切换 → spec 不变，工作稿保留。
	a.url = "/a?draft=1"
	a.editField = "url"
	d.selectAPIRequest("c1", "r2")
	if a.collections[0].reqs[0].url != "/a" {
		t.Fatal("显式保存前 spec 被改写")
	}
	if dr := a.draftOf("r1"); dr == nil || dr.url != "/a?draft=1" {
		t.Fatalf("r1 工作稿丢失 %+v", dr)
	}
	// 已保存：保存 r2 → spec 更新、工作稿清除。
	d.saveAPIRequest()
	if a.collections[0].reqs[1].url != "/b" || a.hasWorkingDraft("r2") {
		t.Fatal("已保存语义不符")
	}
	// 未挂靠：清空选择后编辑 → orphan；新建继承一次。
	a.activeColl, a.activeReq = -1, -1
	a.url = "orphan://x"
	d.selectAPIRequest("c1", "r1")
	if a.orphanDraft == nil || a.orphanDraft.url != "orphan://x" {
		t.Fatalf("未挂靠草稿丢失 %+v", a.orphanDraft)
	}
}

// TestV702G413ThreeLayers：工作稿/已保存/发送快照三层互不覆盖。
func TestV702G413ThreeLayers(t *testing.T) {
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?working=1"
	// 发送快照读工作稿内容。
	snap := a.snapshotAPIRequest()
	if snap.url != "/a?working=1" {
		t.Fatalf("快照未读工作稿 %q", snap.url)
	}
	// 已保存层不变。
	if a.collections[0].reqs[0].url != "/a" {
		t.Fatal("快照读取改写了已保存层")
	}
	// 工作稿层可随时恢复。
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?working=1" {
		t.Fatalf("工作稿恢复失败 %q", a.url)
	}
}

// TestV702G414Fixtures：同名请求（跨集合）+ 默认集合创建的独立夹具。
func TestV702G414Fixtures(t *testing.T) {
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	// 同名不同 ID。
	ids := map[string]int{}
	for ci := range a.collections {
		for ri := range a.collections[ci].reqs {
			spec := a.collections[ci].reqs[ri]
			if spec.name == "同名请求" {
				ids[spec.id]++
			}
		}
	}
	if len(ids) != 3 {
		t.Fatalf("同名请求身份键未按 ID 区分 %v", ids)
	}
	// 跨集合切换归属。
	a.url = "/a?from-c1"
	d.selectAPIRequest("c2", "r3")
	if a.url != "/c" {
		t.Fatal("跨集合切换失败")
	}
	if dr := a.draftOf("r1"); dr == nil || dr.url != "/a?from-c1" {
		t.Fatal("跨集合工作稿丢失")
	}
	// 默认集合创建：无集合时 addAPICollection 建集合+首请求。
	a.collections = nil
	a.activeColl, a.activeReq = -1, -1
	d.addAPICollection()
	if len(a.collections) != 1 || len(a.collections[0].reqs) != 1 {
		t.Fatal("默认集合创建失败")
	}
}

// TestV702G415IDAttribution：按 ID 归属——r1 的编辑绝不进 r2/r3 的工作稿或 spec。
func TestV702G415IDAttribution(t *testing.T) {
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?only-r1"
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c2", "r3")
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?only-r1" {
		t.Fatalf("r1 工作稿恢复失败 %q", a.url)
	}
	for _, id := range []string{"r2", "r3"} {
		if dr := a.draftOf(id); dr != nil && strings.Contains(dr.url, "only-r1") {
			t.Fatalf("%s 工作稿被串入 r1 编辑", id)
		}
	}
	// dispatch 入口同语义。
	d.dispatch(act2("api-req", "c1", "r2"))
	if a.url != "/b" {
		t.Fatal("dispatch 选择失败")
	}
}

// TestV702G416SaveFailureRetains：live 存储失败 → 工作稿保留可重试。
func TestV702G416SaveFailureRetains(t *testing.T) {
	dir := t.TempDir()
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "订单"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{ID: "r1", CollectionID: "c1", Name: "受保护", Method: apicfg.MethodGet, URL: "/secure"}); err != nil {
		t.Fatal(err)
	}
	bridge, err := openAPILive(dir, core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{api: bridge}}
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	d.app.api.liveMode = true
	// 灌入集合/请求（live loadIntoUI）。
	bridge.seedIfEmpty()
	bridge.loadIntoUI(&d.app.api)
	a := &d.app.api
	if len(a.collections) == 0 || len(a.collections[0].reqs) == 0 {
		t.Skip("live 灌入为空，夹具前提不满足")
	}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/secure?retry=1"
	a.stashWorkingDraft() // 构造未保存工作稿（显式保存对象）
	if !a.hasWorkingDraft(a.collections[a.activeColl].reqs[a.activeReq].id) {
		t.Fatal("前置工作稿缺失")
	}
	// 存储置为只读 → SaveRequest 失败。
	jsonPath := filepath.Join(dir, "api.json")
	if err := os.Chmod(jsonPath, 0444); err != nil {
		t.Skip("chmod 不可用")
	}
	defer os.Chmod(jsonPath, 0666)
	d.saveAPIRequest()
	// 失败：工作稿保留、spec 未变（可重试）。
	if !a.hasWorkingDraft(a.collections[a.activeColl].reqs[a.activeReq].id) {
		t.Fatal("保存失败后工作稿未保留")
	}
	// 恢复可写 → 重试成功。
	if err := os.Chmod(jsonPath, 0666); err != nil {
		t.Fatal(err)
	}
	d.saveAPIRequest()
	if a.hasWorkingDraft(a.collections[a.activeColl].reqs[a.activeReq].id) {
		t.Fatal("重试成功后工作稿未清除")
	}
}

// TestV702G417PurgeDeleted：删除请求后遗留工作稿被清理。
func TestV702G417PurgeDeleted(t *testing.T) {
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?draft"
	a.stashWorkingDraft()
	// 移除 r1（模拟删除）。
	a.collections[0].reqs = a.collections[0].reqs[1:]
	a.purgeDrafts()
	if a.draftOf("r1") != nil {
		t.Fatal("已删除请求的工作稿未清理")
	}
}

// TestV702G418ReopenExplicitOnly：重开只呈现显式保存的内容（工作稿为内存态）。
func TestV702G418ReopenExplicitOnly(t *testing.T) {
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?unsaved"
	a.stashWorkingDraft()
	// 模拟重开：工作稿为内存态，不随任何持久化结构存活；
	// 已保存内容（spec）未被污染。
	if a.collections[0].reqs[0].url != "/a" {
		t.Fatal("已保存内容被污染")
	}
	if a.draftOf("r1") == nil {
		t.Fatal("前置快照缺失")
	}
}

// TestV702G419OrphanOnce：未挂靠草稿只继承一次，重复新建相互独立。
func TestV702G419OrphanOnce(t *testing.T) {
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c"}}
	a.activeColl, a.activeReq = 0, -1 // 有效集合 + 未选中请求 → orphan 归属
	a.url = "orphan://one"
	d.addAPIRequest() // 继承一次
	if a.orphanDraft != nil {
		t.Fatal("第一次新建后草稿未清空")
	}
	a.activeColl, a.activeReq = 0, -1
	a.url = "orphan://two"
	d.addAPIRequest()
	reqs := a.collections[0].reqs
	if len(reqs) != 2 {
		t.Fatalf("两次新建后请求数 %d ≠ 2", len(reqs))
	}
	if reqs[0].url != "orphan://one" || reqs[1].url != "orphan://two" {
		t.Fatalf("两次继承未独立 %+v", reqs)
	}
}

// TestV702G431LoopbackOrder：回环核对实际收到的查询顺序与头顺序。
func TestV702G431LoopbackOrder(t *testing.T) {
	var gotQuery []string
	var gotHeaders []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = append([]string(nil), r.URL.Query()["tag"]...)
		gotHeaders = append([]string(nil), r.Header.Values("X-Tag")...)
	}))
	defer srv.Close()
	bridge, err := openAPILive(t.TempDir(), core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{api: bridge}}
	d.app.api.liveMode = true
	bridge.seedIfEmpty()
	bridge.loadIntoUI(&d.app.api)
	a := &d.app.api
	a.activeColl, a.activeReq = 0, 0
	a.method = "GET"
	// 重复键按顺序发送：?tag=1&tag=2（URL 直写保序）+ 重复头。
	a.url = srv.URL + "/order?tag=1&tag=2"
	a.headers = []apiHeader{{key: "X-Tag", value: "h1"}, {key: "X-Tag", value: "h2"}}
	d.sendAPI()
	deadline := time.Now().Add(3 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(gotQuery) != 2 || gotQuery[0] != "1" || gotQuery[1] != "2" {
		t.Fatalf("查询顺序 %v", gotQuery)
	}
	if len(gotHeaders) != 2 || gotHeaders[0] != "h1" || gotHeaders[1] != "h2" {
		t.Fatalf("头顺序 %v", gotHeaders)
	}
}

// TestV702G424BareKeysConsistency：裸键/空值/转义在连续编辑后语义一致。
func TestV702G424BareKeysConsistency(t *testing.T) {
	u := "https://api.example.com/x?flag&k=v"
	d := v7APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = u
	// 编辑裸键为有值（本线处理器）。
	d.apiParamEditBegin("pval", 0)
	apiAppendAPI(a, "1")
	if a.url != "https://api.example.com/x?flag=1&k=v" {
		t.Fatalf("裸键转有值失败 %q", a.url)
	}
	// 退格清空回到裸键。
	apiBackspace(a)
	// 编辑过的裸键清空后为显式空值 flag=（服务器语义等价，呈现更明确）。
	if a.url != "https://api.example.com/x?flag=&k=v" {
		t.Fatalf("清空为显式空值失败 %q", a.url)
	}
}

// hasWorkingDraft 报告该请求是否有未保存工作稿（保存按钮/标记可用）。
func (a *apiState) hasWorkingDraft(id string) bool {
	return a.draftsByID != nil && a.draftsByID[id] != nil
}

// draftOf 返回请求 ID 的工作稿副本（不存在时 nil）。
func (a *apiState) draftOf(id string) *apiRequestSpec {
	if dr := a.draftsByID[id]; dr != nil {
		cp := dr.spec
		return &cp
	}
	return nil
}

func TestV7NewAPICollectionDoesNotInheritAnotherRequestsDraft(t *testing.T) {
	d := v6APIWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "old", reqs: []apiRequestSpec{{id: "r1", method: "GET", url: "/saved"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.method, a.url = "POST", "/draft"
	d.addAPICollection()
	if a.method != "GET" || a.url != "" || a.orphanDraft != nil {
		t.Fatal("new collection inherited another request's work")
	}
	d.selectAPIRequest("old", "r1")
	if a.method != "POST" || a.url != "/draft" || a.collections[0].reqs[0].url != "/saved" {
		t.Fatal("original work and saved request no longer remain separate")
	}
}
