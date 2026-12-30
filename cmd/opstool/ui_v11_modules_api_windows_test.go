package main

// V1102 · G1211–G1260 API 前台工作流与真实回环请求验收。

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func v11API() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

// v11EchoServer 创建回显服务器记录方法/路径/查询/头/正文（G1214）。
type v11Echo struct {
	srv    *httptest.Server
	method atomic.Value
	path   atomic.Value
	query  atomic.Value
	body   atomic.Value
	header atomic.Value
	hits   atomic.Int64
}

func newV11Echo() *v11Echo {
	e := &v11Echo{}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.method.Store(r.Method)
		e.path.Store(r.URL.Path)
		e.query.Store(r.URL.RawQuery)
		b, _ := io.ReadAll(r.Body)
		e.body.Store(string(b))
		e.header.Store(r.Header.Get("X-Tag"))
		e.hits.Add(1)
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true}`))
	}))
	return e
}

// TestV1102G1214EchoFixture：回环夹具方法/路径/查询/头/正文回显。
func TestV1102G1214EchoFixture(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.method = "PUT"
	a.url = e.srv.URL + "/api/v2/items?filter=active&sort=desc"
	a.body = `{"name":"test","count":3}`
	a.headers = []apiHeader{{key: "X-Tag", value: "v11-echo"}}
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != http.StatusOK {
		t.Fatalf("应用未收到回环响应: %+v", a.response)
	}
	if e.method.Load() != "PUT" || e.path.Load() != "/api/v2/items" ||
		e.query.Load() != "filter=active&sort=desc" || e.body.Load() != a.body ||
		e.header.Load() != "v11-echo" || e.hits.Load() != 1 {
		t.Fatal("服务端请求与应用发送快照不一致")
	}
}

// TestV1102G1216UnicodeClickEdit：中文字符位置点击后插入。
func TestV1102G1216UnicodeClickEdit(t *testing.T) {
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://x.com/订单服务/api"
	a.editField = "url"
	a.urlCaret = int32(len([]rune("https://x.com/订单服务")))
	apiURLInsertAt(a, "/v2")
	if a.url != "https://x.com/订单服务/v2/api" {
		t.Fatalf("中文位置插入 %q", a.url)
	}
}

// TestV1102G1219TabFocusMutex：URL/参数/请求头编辑互斥焦点。
func TestV1102G1219TabFocusMutex(t *testing.T) {
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://local.invalid/?first=one"
	a.editField = "url"
	a.urlCaret = 5
	d.dispatch(act("api-pkey", "", 0))
	if a.editField != "pkey" || a.editHeader != 0 {
		t.Fatalf("参数编辑焦点 %q/%d", a.editField, a.editHeader)
	}
}

// TestV1102G1221DupQueryOrder：重复 query 键按顺序发出。
func TestV1102G1221DupQueryOrder(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	d.app.api.url = e.srv.URL + "/check?tag=first&tag=second&tag=third"
	d.app.api.method = "GET"
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	if q := e.query.Load(); q != "tag=first&tag=second&tag=third" {
		t.Fatalf("重复键顺序 %q", q)
	}
}

// TestV1102G1222SameNameDraftRetention：同名请求各自编辑保留。
func TestV1102G1222SameNameDraftRetention(t *testing.T) {
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名", method: "GET", url: "/a?from=r1"},
		{id: "r2", name: "同名", method: "GET", url: "/b?from=r2"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?edited-r1"
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	a.url = "/b?edited-r2"
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?edited-r1" {
		t.Fatalf("r1 草稿 %q", a.url)
	}
	d.selectAPIRequest("c1", "r2")
	if a.url != "/b?edited-r2" {
		t.Fatalf("r2 草稿 %q", a.url)
	}
}

// TestV1102G1224JSONBodyRoundtrip：JSON 正文照实发送。
func TestV1102G1224JSONBodyRoundtrip(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.url, a.method = e.srv.URL+"/batch", "POST"
	a.body = `{"items":[{"sku":"中文-A","qty":3}],"total":3}`
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	if body := e.body.Load(); body != a.body {
		t.Fatalf("JSON 正文改写: %q", body)
	}
}

// TestV1102G1236SingleRequestPerClick：连续点击只发一个请求（ID 守卫）。
func TestV1102G1236SingleRequestPerClick(t *testing.T) {
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://api.example.com/health"
	events := v11DemoEvents(d)
	d.sendAPI()
	if !a.pending || a.reqID == 0 {
		t.Fatal("未进入 pending")
	}
	id := a.reqID
	d.sendAPI()
	if a.reqID != id {
		t.Fatal("重复点击发起第二次请求")
	}
	waitV11API(t, d, events)
}

// TestV1102G1237SnapshotFrozen：发送前冻结 URL/头，切标签不改。
func TestV1102G1237SnapshotFrozen(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.url, a.method = e.srv.URL+"/frozen", "GET"
	a.headers = []apiHeader{{key: "X-Tag", value: "original"}}
	d.sendAPI()
	a.url, a.headers[0].value = "/changed", "changed"
	bridge.wg.Wait()
	d.drainPending()
	if e.path.Load() != "/frozen" || e.header.Load() != "original" {
		t.Fatal("实际请求使用了已修改的草稿")
	}
}

// TestV1102G1238OutOfOrderResponses：sendID/viewID 双守卫（直调 onAPIEvent）。
func TestV1102G1238OutOfOrderResponses(t *testing.T) {
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.activeSendID, a.sendViewID, a.viewID, a.pending = 2, 1, 2, true
	a.response = nil
	d.onAPIEvent(apiEvent{reqID: 1, kind: apiEvtDone, resp: &apiResponse{code: 200}}, 1)
	if !a.pending || a.response != nil {
		t.Fatal("过期发送修改了当前请求")
	}
	d.onAPIEvent(apiEvent{reqID: 2, kind: apiEvtDone, resp: &apiResponse{code: 200}}, 2)
	if a.pending || a.response != nil {
		t.Fatal("旧视图响应覆盖了当前视图")
	}
	a.activeSendID, a.sendViewID = 3, 2
	d.onAPIEvent(apiEvent{reqID: 3, kind: apiEvtDone, resp: &apiResponse{code: 201}}, 3)
	if a.response == nil || a.response.code != 201 {
		t.Fatal("匹配请求的终态未应用")
	}
}

// TestV1102G1239CancelTimeoutRetry：超时、取消和重试。
func TestV1102G1239CancelTimeoutRetry(t *testing.T) {
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	events := v11DemoEvents(d)
	a.url = "https://api.example.com/timeout"
	d.sendAPI()
	waitV11API(t, d, events)
	if a.response == nil || a.response.err == "" {
		t.Fatal("超时未产生错误")
	}
	a.url = "https://api.example.com/health"
	d.sendAPI()
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消失败")
	}
	d.sendAPI()
	waitV11API(t, d, events)
	if a.response == nil || a.response.code != 200 {
		t.Fatal("取消后重发失败")
	}
}

func v11DemoEvents(d *nativeWindow) <-chan func() {
	events := make(chan func(), 8)
	d.mock = newMockService()
	d.mock.emitToUI = func(fn func()) { events <- fn }
	return events
}

func waitV11API(t *testing.T, d *nativeWindow, events <-chan func()) {
	t.Helper()
	timeout := time.NewTimer(4 * time.Second)
	defer timeout.Stop()
	for d.app.api.pending {
		select {
		case fn := <-events:
			fn()
		case <-timeout.C:
			t.Fatal("等待 API 终态超时")
		}
	}
}
