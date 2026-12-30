package main

// API 统一改造回归：历史记录、环境变量视图、cURL 脱敏、按请求超时。

import (
	"strings"
	"testing"
	"time"
)

func apiUnifyWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.paintHover = &hoverState{}
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	return d
}

// 历史按发送顺序记录，最新在前；只保存脱敏摘要。
func TestAPIHistoryRecordsNewestFirst(t *testing.T) {
	d := apiUnifyWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "订单查询", method: "GET", url: "https://api.example.com/v1/orders"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.method, a.url = "GET", "https://api.example.com/v1/orders"

	a.recordAPIHistory(&apiResponse{status: "200 OK", code: 200, elapsed: 12 * time.Millisecond, size: 10}, "s1")
	a.method = "POST"
	a.recordAPIHistory(&apiResponse{status: "500", code: 500, elapsed: 40 * time.Millisecond, errKind: "failed"}, "s1")

	entries := a.historyEntries()
	if len(entries) != 2 {
		t.Fatalf("history=%d want 2", len(entries))
	}
	if entries[0].method != "POST" || entries[0].code != 500 {
		t.Fatalf("newest entry not first: %+v", entries[0])
	}
	if entries[1].method != "GET" || entries[1].code != 200 {
		t.Fatalf("oldest entry wrong: %+v", entries[1])
	}
	if entries[0].id <= entries[1].id {
		t.Fatalf("history ids must increase: %d vs %d", entries[0].id, entries[1].id)
	}
}

// 历史条数有上限，超出后丢弃最旧项。
func TestAPIHistoryBounded(t *testing.T) {
	a := newAPIState()
	for i := 0; i < apiHistoryMax+25; i++ {
		a.recordAPIHistory(&apiResponse{status: "200 OK", code: 200}, "s")
	}
	if len(a.history) != apiHistoryMax {
		t.Fatalf("history=%d want %d", len(a.history), apiHistoryMax)
	}
	entries := a.historyEntries()
	if entries[0].id <= entries[len(entries)-1].id {
		t.Fatal("bounded history must keep newest")
	}
}

// 载入历史只回填方法与 URL，不触碰请求头、认证与凭据。
func TestAPIHistoryLoadOnlyMethodAndURL(t *testing.T) {
	d := apiUnifyWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求", method: "GET", url: "https://old.example.com/a"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.method, a.url = "GET", "https://old.example.com/a"
	a.headers = []apiHeader{{key: "X-Trace", value: "keep-me"}}
	a.authStyle, a.credRef = "bearer", "ref-1"
	a.recordAPIHistory(&apiResponse{status: "200 OK", code: 200}, "s")

	a.method, a.url = "DELETE", "https://changed.example.com/b"
	d.loadAPIHistoryEntry(0)

	if a.method != "GET" || a.url != "https://old.example.com/a" {
		t.Fatalf("history not loaded: %s %s", a.method, a.url)
	}
	if len(a.headers) != 1 || a.headers[0].value != "keep-me" {
		t.Fatalf("headers must be untouched: %+v", a.headers)
	}
	if a.authStyle != "bearer" || a.credRef != "ref-1" {
		t.Fatalf("auth must be untouched: %s/%s", a.authStyle, a.credRef)
	}
}

// 载入越界索引是安全的空操作。
func TestAPIHistoryLoadOutOfRange(t *testing.T) {
	d := apiUnifyWindow(t)
	a := &d.app.api
	a.method, a.url = "GET", "https://keep.example.com"
	d.loadAPIHistoryEntry(-1)
	d.loadAPIHistoryEntry(99)
	if a.url != "https://keep.example.com" {
		t.Fatalf("out-of-range load mutated url: %s", a.url)
	}
}

// cURL 不含受保护请求头，也不含任何认证凭据。
func TestAPICurlOmitsProtectedHeadersAndSecrets(t *testing.T) {
	a := newAPIState()
	a.method = "POST"
	a.url = "https://api.example.com/v1/orders"
	a.headers = []apiHeader{
		{key: "Content-Type", value: "application/json"},
		{key: "Authorization", value: "Bearer super-secret"},
		{key: "X-Api-Key", value: "key-secret"},
		{key: "X-Trace", value: "trace-1", secret: true},
	}
	a.body = `{"a":1}`
	a.authStyle, a.credRef = "bearer", "ref-1"

	cmd := apiCurlCommand(&a)
	if !strings.Contains(cmd, "curl -X POST") {
		t.Fatalf("missing method: %s", cmd)
	}
	if !strings.Contains(cmd, "Content-Type: application/json") {
		t.Fatalf("public header missing: %s", cmd)
	}
	for _, forbidden := range []string{"super-secret", "key-secret", "trace-1", "ref-1", "Authorization", "X-Api-Key"} {
		if strings.Contains(cmd, forbidden) {
			t.Fatalf("cURL leaked %q: %s", forbidden, cmd)
		}
	}
	if !strings.Contains(cmd, "--data-raw") {
		t.Fatalf("body missing: %s", cmd)
	}
}

// GET 请求不带 --data-raw（避免误导）。
func TestAPICurlSkipsBodyForGET(t *testing.T) {
	a := newAPIState()
	a.method = "GET"
	a.url = "https://api.example.com/v1/orders"
	a.body = `{"ignored":true}`
	if cmd := apiCurlCommand(&a); strings.Contains(cmd, "--data-raw") {
		t.Fatalf("GET must not carry body: %s", cmd)
	}
}

// 单引号转义正确。
func TestShellQuoteEscapesSingleQuote(t *testing.T) {
	got := shellQuote("it's")
	want := `'it'\''s'`
	if got != want {
		t.Fatalf("shellQuote=%q want %q", got, want)
	}
}

// 超时按请求保存，不写全局 SQL 设置。
func TestAPITimeoutIsPerRequest(t *testing.T) {
	d := apiUnifyWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求一", method: "GET", timeoutSec: 30},
		{id: "r2", name: "请求二", method: "GET", timeoutSec: 30},
	}}}
	a.activeColl, a.activeReq = 0, 0
	sqlBefore := d.app.settings.TimeoutSec

	d.setAPIRequestTimeout(60)
	if got := apiTimeoutSec(a); got != 60 {
		t.Fatalf("timeout=%d want 60", got)
	}
	if d.app.settings.TimeoutSec != sqlBefore {
		t.Fatalf("API timeout must not touch SQL settings: %d -> %d", sqlBefore, d.app.settings.TimeoutSec)
	}
	// 另一个请求不受影响。
	a.activeReq = 1
	if got := apiTimeoutSec(a); got != 30 {
		t.Fatalf("sibling request timeout=%d want 30", got)
	}
}

// 「不限」哨兵为负值，标签走统一文案。
func TestAPITimeoutUnlimitedSentinel(t *testing.T) {
	d := apiUnifyWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求", method: "GET"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	d.setAPIRequestTimeout(-1)
	if got := apiTimeoutSec(a); got != -1 {
		t.Fatalf("timeout=%d want -1", got)
	}
	if label := timeoutLabelForSec(apiTimeoutSec(a)); label != timeoutUnlimitedLabel {
		t.Fatalf("label=%q want %q", label, timeoutUnlimitedLabel)
	}
}

// 环境页签登记变量行命中，受保护变量不暴露明文。
func TestAPIEnvTabPaintsVariablesWithoutSecrets(t *testing.T) {
	d := apiUnifyWindow(t)
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "e1", name: "生产", vars: []apiVar{
		{key: "base_url", value: "https://api.example.com"},
		{key: "read_token", value: "plain-secret", secret: true, credRef: "ref-1"},
	}}}
	a.activeEnv = 0
	a.sidebarTab = 2
	a.url = "{{base_url}}/v1/orders"
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)
	if len(nightHits(d)["api-env-pick"]) == 0 {
		t.Fatal("env rows not registered")
	}
	views := buildEnvVarViews(a.activeEnvironment(), nil)
	if len(views) != 2 {
		t.Fatalf("views=%d want 2", len(views))
	}
	for _, v := range views {
		if v.secret && strings.Contains(v.shown, "plain-secret") {
			t.Fatalf("secret variable leaked: %+v", v)
		}
	}
}

// 缺失变量被标记出来。
func TestAPIEnvTabMarksMissingVariables(t *testing.T) {
	env := &apiEnvironment{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://x"}}}
	views := buildEnvVarViews(env, []string{"base_url"})
	if len(views) != 1 || !views[0].missing {
		t.Fatalf("missing flag not set: %+v", views)
	}
}

// 历史页签在无历史时仍给出空态，且不登记历史命中。
func TestAPIHistoryTabEmptyState(t *testing.T) {
	d := apiUnifyWindow(t)
	d.app.api.sidebarTab = 1
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)
	if len(nightHits(d)["api-history-pick"]) != 0 {
		t.Fatal("empty history must not register row hits")
	}
}

// 历史页签有条目时登记可点击行。
func TestAPIHistoryTabRegistersRows(t *testing.T) {
	d := apiUnifyWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "订单查询", method: "GET", url: "https://api.example.com/v1/orders"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.method, a.url = "GET", "https://api.example.com/v1/orders"
	a.recordAPIHistory(&apiResponse{status: "200 OK", code: 200, elapsed: 8 * time.Millisecond}, "s")
	a.sidebarTab = 1
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)
	if len(nightHits(d)["api-history-pick"]) != 1 {
		t.Fatalf("history rows=%d want 1", len(nightHits(d)["api-history-pick"]))
	}
}

// 侧栏底色改用 v4 令牌后仍与 SQL 对象浏览器同源。
func TestAPISidebarUsesV4Palette(t *testing.T) {
	d := apiUnifyWindow(t)
	area := v5WorkArea(1440, 900)
	_, side, _, _ := d.apiLayout(area)
	edge := max(side.Right-side.Left, side.Bottom-side.Top)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintAPISidebar(surface.dc, box(0, 0, side.Right-side.Left, side.Bottom-side.Top))
	// 采样点取标题栏之下的面板底色（标题栏是 Surface2）。
	want := d.ideSidePanel().Surface & 0xffffff
	y := d.px(v4HeaderH) + d.px(4)
	if got := pixels[y*edge+2] & 0xffffff; got != want {
		t.Fatalf("sidebar bg=%06X want v4 Surface %06X", got, want)
	}
	// 标题栏应是 Surface2（与 SQL 对象浏览器同源）。
	if got, wantHead := pixels[2*edge+2]&0xffffff, d.v4Panel().Surface2&0xffffff; got != wantHead {
		t.Fatalf("sidebar header=%06X want v4 Surface2 %06X", got, wantHead)
	}
}

// 新增动作有手型光标。
func TestAPIUnifyCursorMapping(t *testing.T) {
	for _, kind := range []string{"api-curl-copy", "api-timeout", "api-history-pick"} {
		if got := apiCursorID(kind); got != 32649 {
			t.Fatalf("cursor for %s = %d want 32649", kind, got)
		}
	}
}
