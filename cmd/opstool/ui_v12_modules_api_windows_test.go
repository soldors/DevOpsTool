package main

// V1202 · G1461–G1510 API 实际窗口、保护门禁及保存重开终验。

import (
	"net/http"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core/apicfg"
)

func v12API(t *testing.T) *nativeWindow {
	t.Helper()
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

// TestV1202G1463WiredEntries：检查请求行和参数编辑的可用命中区域。
func TestV1202G1463WiredEntries(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "https://x.com/p?k=1&z=2"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "https://x.com/p?k=1&z=2"
	area := v5WorkArea(1000, 720)
	a.tab = 0
	d.hits.reset()
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	hits := nightHits(d)
	for _, k := range []string{"api-url", "api-send", "api-req-save", "api-pkey", "api-pval", "api-pdel", "api-padd", "api-method"} {
		if len(hits[k]) == 0 {
			t.Fatalf("v12 终验缺 %s", k)
		}
	}
}

// TestV1202G1464Fixtures：切换环境后，回环服务收到按实际选中环境解析的请求。
func TestV1202G1464Fixtures(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	for _, label := range []string{"test", "production-fixture"} {
		env := apicfg.Environment{ID: label, Name: label, Variables: []apicfg.Variable{
			{Key: "base_url", Value: e.srv.URL},
			{Key: "route", Value: label},
		}}
		if err := bridge.store.SaveEnvironment(env); err != nil {
			t.Fatal(err)
		}
		a.environments = append(a.environments, apiEnvironment{id: label, name: label})
	}
	a.activeEnv = len(a.environments) - 2
	a.method, a.url = http.MethodGet, "{{base_url}}/{{route}}"
	for _, path := range []string{"/test", "/production-fixture"} {
		runV12LiveRequest(t, d, bridge)
		if actual := e.path.Load(); actual != path {
			t.Fatalf("选中环境的请求路径 = %v，期望 %s", actual, path)
		}
		d.cycleAPIEnv()
	}
	if count := e.hits.Load(); count != 2 {
		t.Fatalf("回环服务器收到 %d 次请求，期望 2 次", count)
	}
}

// TestV1202G1466UnicodeCaretInsert：Unicode URL 中段插入（终验）。
func TestV1202G1466UnicodeCaretInsert(t *testing.T) {
	a := &apiState{url: "https://x.com/订单服务/api", urlCaret: int32(len([]rune("https://x.com/订单服务")))}
	apiURLInsertAt(a, "/v2")
	if a.url != "https://x.com/订单服务/v2/api" {
		t.Fatalf("Unicode 中段插入 %q", a.url)
	}
	if int(a.urlCaret) != len([]rune("https://x.com/订单服务/v2")) {
		t.Fatalf("光标 %d", a.urlCaret)
	}
}

// TestV1202G1469CompactReachable：紧凑窗发送/保存/取消仍可达。
func TestV1202G1469CompactReachable(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	area := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(220)), Bottom: int32(d.px(620))}
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	hits := nightHits(d)
	if len(hits["api-send"]) != 1 || len(hits["api-req-save"]) != 1 {
		t.Fatalf("紧凑窗发送/保存 %+v", map[string]int{"send": len(hits["api-send"]), "save": len(hits["api-req-save"])})
	}
	a.pending = true
	d.hits.reset()
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	hits = nightHits(d)
	if len(hits["api-cancel"]) != 1 || len(hits["api-send"]) != 0 {
		t.Fatalf("进行中紧凑窗命中: cancel=%d send=%d", len(hits["api-cancel"]), len(hits["api-send"]))
	}
}

// TestV1202G1471EchoServerReceived：回显服务器确认收到的方法和 URL。
func TestV1202G1471EchoServerReceived(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.method = http.MethodPut
	a.url = e.srv.URL + "/api/v2/items?filter=active"
	a.body = `{"id":42}`
	a.headers = []apiHeader{{key: "X-Tag", value: "v12"}}
	runV12LiveRequest(t, d, bridge)
	if got := e.method.Load(); got != a.method {
		t.Fatalf("收到方法 %v", got)
	}
	if got := e.path.Load(); got != "/api/v2/items" {
		t.Fatalf("收到路径 %v", got)
	}
	if got := e.hits.Load(); got != 1 {
		t.Fatalf("回环服务器收到 %d 次请求，期望 1 次", got)
	}
}

// TestV1202G1472DupQueryOrder：重复参数顺序/空值/编码终验。
func TestV1202G1472DupQueryOrder(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	const query = "tag=first&tag=second&empty=&encoded=%E4%B8%AD"
	d.app.api.method, d.app.api.url = http.MethodGet, e.srv.URL+"/check?"+query
	runV12LiveRequest(t, d, bridge)
	if got := e.query.Load(); got != query {
		t.Fatalf("收到参数 %q，期望 %q", got, query)
	}
}

// TestV1202G1473HeadersAndBodyBytes：回显收到的头与完整 JSON 正文字节。
func TestV1202G1473HeadersAndBodyBytes(t *testing.T) {
	e := newV11Echo()
	t.Cleanup(e.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.method, a.url = http.MethodPost, e.srv.URL+"/batch"
	a.body = `{"items":[{"sku":"中文-A","qty":3},{"sku":"B","qty":1}],"total":2}`
	a.headers = []apiHeader{{key: "Content-Type", value: "application/json"}, {key: "X-Tag", value: "v12-final"}}
	runV12LiveRequest(t, d, bridge)
	if got := e.body.Load(); got != a.body {
		t.Fatalf("实际正文 %q，与发送快照不一致", got)
	}
	if got := e.header.Load(); got != "v12-final" {
		t.Fatalf("自定义头 %v", got)
	}
}

// TestV1202G1474MultilineUnicodeDraft：多行及 Unicode 草稿在切请求后保持。
func TestV1202G1474MultilineUnicodeDraft(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	a.body = "{\n  \"items\": [\n    {\"sku\": \"中文-A\"}\n  ]\n}"
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c1", "r1")
	if a.body != "{\n  \"items\": [\n    {\"sku\": \"中文-A\"}\n  ]\n}" {
		t.Fatalf("多行 Unicode 草稿丢失 %q", a.body)
	}
}

// TestV1202G1475SameNameOwnership：两个同名请求的编辑草稿归属。
func TestV1202G1475SameNameOwnership(t *testing.T) {
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名", method: "GET", url: "/a"},
		{id: "r2", name: "同名", method: "GET", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?r1-edit"
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	if a.url != "/b" {
		t.Fatal("r2 加载失败")
	}
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?r1-edit" {
		t.Fatalf("r1 工作稿恢复 %q", a.url)
	}
}

// TestV1202G1482DarkErrorOkUnavailable：深色模式错误/正常/不可用状态可区分。
func TestV1202G1482DarkErrorOkUnavailable(t *testing.T) {
	c := newTheme(true).color
	tokens := []uint32{c.Danger, c.Success, c.DisabledBg, c.Primary}
	seen := map[uint32]bool{}
	for _, v := range tokens {
		if seen[v] {
			t.Fatal("深色关键令牌重复")
		}
		seen[v] = true
	}
}

// TestV1202G1487KeyboardProbeNoBlanks：键盘探针无新增空白焦点标签。
func TestV1202G1487KeyboardProbeNoBlanks(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	area := v5WorkArea(1000, 720)
	d.paintAPI(0, area)
	if d.hits.focusCount() == 0 {
		t.Fatal("API 页面无键盘焦点")
	}
	for i := 0; i < d.hits.focusCount(); i++ {
		r, ok := d.hits.focusRect(i)
		if !ok {
			continue
		}
		if strings.TrimSpace(r.label) == "" {
			t.Fatalf("空白焦点标签 at %d", i)
		}
	}
}

func runV12LiveRequest(t *testing.T, d *nativeWindow, bridge *apiLive) {
	t.Helper()
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	if response := d.app.api.response; response == nil || response.code != http.StatusOK {
		t.Fatalf("真实 Live 路径未收到 HTTP 200: %+v", response)
	}
}
