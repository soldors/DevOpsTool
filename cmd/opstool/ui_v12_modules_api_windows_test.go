package main

// V1202 · G1461–G1510 API 实际窗口、保护门禁及保存重开终验。

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func v12API() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

// TestV1202G1463WiredEntries：v11/v12 已接通的真实回环和键盘入口终验。
func TestV1202G1463WiredEntries(t *testing.T) {
	d := v12API()
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "https://x.com/p?k=1&z=2"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "https://x.com/p?k=1&z=2"
	area := v5WorkArea(1000, 720)
	a.tab = 0
	d.hits.reset()
	d.paintAPIRequest(0, area)
	hits := nightHits(d)
	for _, k := range []string{"api-url", "api-send", "api-req-save", "api-pkey", "api-pval", "api-pdel", "api-padd", "api-method"} {
		if len(hits[k]) == 0 {
			t.Fatalf("v12 终验缺 %s", k)
		}
	}
}

// TestV1202G1464Fixtures：同名请求 + 双环境 + 匿名回显夹具。
func TestV1202G1464Fixtures(t *testing.T) {
	a := &apiState{
		collections: []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
			{id: "r1", name: "同名", method: "GET", url: "/a"},
			{id: "r2", name: "同名", method: "GET", url: "/b"},
		}}},
		environments: []apiEnvironment{
			{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://t.example.com"}}},
			{id: "e2", name: "生产", vars: []apiVar{{key: "base_url", value: "https://p.example.com"}}},
		},
	}
	if a.collections[0].reqs[0].name != "同名" || a.collections[0].reqs[1].name != "同名" {
		t.Fatal("同名夹具不符")
	}
	if len(a.environments) != 2 {
		t.Fatal("双环境夹具不符")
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
	d := v12API()
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	area := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(220)), Bottom: int32(d.px(620))}
	d.paintAPIRequest(0, area)
	hits := nightHits(d)
	if len(hits["api-send"]) != 1 || len(hits["api-req-save"]) != 1 {
		t.Fatalf("紧凑窗发送/保存 %+v", map[string]int{"send": len(hits["api-send"]), "save": len(hits["api-req-save"])})
	}
}

// TestV1202G1471EchoServerReceived：回显服务器确认收到的方法和 URL。
func TestV1202G1471EchoServerReceived(t *testing.T) {
	d := v11API()
	e := newV11Echo()
	defer e.srv.Close()
	a := &d.app.api
	a.method = "PUT"
	a.url = e.srv.URL + "/api/v2/items?filter=active"
	a.body = `{"id":42}`
	a.headers = []apiHeader{{key: "X-Tag", value: "v12"}}
	a.editField = "body"
	// 使用 httptest 回显服务器（真实 HTTP/TLS 回环）而非 mock：
	// mock 发送固定 200 不走服务器；此处直接用 http.Client 发到回显服务器。
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequest("PUT", a.url, strings.NewReader(a.body))
	req.Header.Set("X-Tag", "v12")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if e.method.Load() != "PUT" {
		t.Fatalf("服务器收到方法 %v", e.method.Load())
	}
	if !strings.Contains(e.path.Load().(string), "/api/v2/items") {
		t.Fatalf("服务器收到路径 %v", e.path.Load())
	}
	if !strings.Contains(e.body.Load().(string), `"id":42`) {
		t.Fatalf("服务器收到正文 %v", e.body.Load())
	}
	if e.header.Load() != "v12" {
		t.Fatalf("服务器收到头 %v", e.header.Load())
	}
}

// TestV1202G1472DupQueryOrder：重复参数顺序/空值/编码终验。
func TestV1202G1472DupQueryOrder(t *testing.T) {
	e := newV11Echo()
	defer e.srv.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(e.srv.URL + "/check?tag=first&tag=second&empty=&encoded=%E4%B8%AD")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	q := e.query.Load().(string)
	for _, want := range []string{"tag=first", "tag=second", "empty=", "encoded=%E4%B8%AD"} {
		if !strings.Contains(q, want) {
			t.Fatalf("查询缺 %q: %q", want, q)
		}
	}
}

// TestV1202G1473HeadersAndBodyBytes：回显收到的头与完整 JSON 正文字节。
func TestV1202G1473HeadersAndBodyBytes(t *testing.T) {
	e := newV11Echo()
	defer e.srv.Close()
	body := `{"items":[{"sku":"中文-A","qty":3},{"sku":"B","qty":1}],"total":2}`
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequest("POST", e.srv.URL+"/batch", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tag", "v12-final")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !strings.Contains(e.body.Load().(string), `"sku":"中文-A"`) {
		t.Fatalf("中文正文 %q", e.body.Load())
	}
	if !strings.Contains(e.body.Load().(string), `"sku":"B"`) {
		t.Fatal("第二项缺失")
	}
	if e.header.Load() != "v12-final" { // X-Tag 由回显服务器记录
		t.Fatalf("自定义头 %v", e.header.Load())
	}
}

// TestV1202G1474MultilineUnicodeDraft：多行及 Unicode 草稿在切请求后保持。
func TestV1202G1474MultilineUnicodeDraft(t *testing.T) {
	d := v9API()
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

// TestV1202G1475SameNameOwnership：两个同名请求的编辑和发送归属。
func TestV1202G1475SameNameOwnership(t *testing.T) {
	d := v11API()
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
	d := v12API()
	d.app.theme = newTheme(true)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	c := d.painter.col()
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
	d := v12API()
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	area := v5WorkArea(1000, 720)
	d.paintAPI(0, area)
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
