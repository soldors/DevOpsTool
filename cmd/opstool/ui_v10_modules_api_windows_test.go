package main

// V1002 · G961–G1010 API 请求真实编辑、发送和恢复终验。

import (
	"strings"
	"testing"
	"time"
)

func v10API() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

// TestV1002G961EntryMapping：新建/编辑/保存/发送/取消全动作映射终验。
func TestV1002G961EntryMapping(t *testing.T) {
	d := v10API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "https://x.com/api?k=1&z=2"
	area := v5WorkArea(1000, 720)
	a.tab = 0
	d.hits.reset()
	// 统一工作区后 URL 位于整行地址栏（Row2），与请求子标签面板一并绘制。
	_, row2, _ := d.apiWorkRows(area)
	d.paintAPIAddressBar(0, row2)
	d.paintAPIRequest(0, area)
	hits := nightHits(d)
	for _, k := range []string{"api-url", "api-send", "api-req-save", "api-pkey", "api-pval", "api-pdel", "api-padd", "api-method"} {
		if len(hits[k]) == 0 {
			t.Fatalf("终验缺动作 %s", k)
		}
	}
}

// TestV1002G966G967CaretModel：点击定位 + Home/End/Left/Right/Delete 终验（caret 模型）。
func TestV1002G966G967CaretModel(t *testing.T) {
	a := &apiState{url: "https://x.com/订单服务?tag=🎉"}
	a.editField = "url"
	apiURLCaretEnd(a)
	if int(a.urlCaret) != len([]rune(a.url)) {
		t.Fatal("End 不在末尾")
	}
	apiURLCaretHome(a)
	if a.urlCaret != 0 {
		t.Fatal("Home 不在开头")
	}
	apiURLCaretMove(a, 3)
	if int(a.urlCaret) != 3 {
		t.Fatalf("右移 3 光标 %d", a.urlCaret)
	}
	apiURLInsertAt(a, "X")
	if !strings.Contains(a.url, "X") || int(a.urlCaret) != 4 {
		t.Fatalf("光标插入 %q/%d", a.url, a.urlCaret)
	}
	// Delete：移除光标处字符（X 在 3，光标在 4 → 先回退再删）。
	apiURLCaretMove(a, -1)
	apiURLDeleteAt(a)
	if strings.Contains(a.url, "X") {
		t.Fatal("Delete 未移除光标处字符")
	}
}

// TestV1002G970SameNameIndependence：同名请求草稿和光标独立终验。
func TestV1002G970SameNameIndependence(t *testing.T) {
	d := v10API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名", method: "GET", url: "/a"},
		{id: "r2", name: "同名", method: "GET", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?draft-r1"
	a.urlCaret = 8
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	if a.url != "/b" {
		t.Fatal("r2 加载失败")
	}
	a.url = "/b?draft-r2"
	a.urlCaret = 5
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?draft-r1" || int(a.urlCaret) != 8 {
		t.Fatalf("r1 独立恢复失败 %q/%d", a.url, a.urlCaret)
	}
	d.selectAPIRequest("c1", "r2")
	if a.url != "/b?draft-r2" || int(a.urlCaret) != 5 {
		t.Fatalf("r2 独立恢复失败 %q/%d", a.url, a.urlCaret)
	}
}

// TestV1002G971G973ParamsHeaders：重复键/空值/裸键/转义/头操作终验。
func TestV1002G971G973ParamsHeaders(t *testing.T) {
	a := &apiState{url: "https://x.com/p?a=1&b&a=2&c=%E4%B8%AD"}
	rows := apiParseParams(a.url)
	if len(rows) != 4 || !rows[1].bare {
		t.Fatalf("解析不符 %+v", rows)
	}
	rows[1].value = "filled"
	rows[1].bare = false
	u2 := apiApplyParams(a.url, rows)
	if !strings.Contains(u2, "b=filled") {
		t.Fatalf("裸键转值 %q", u2)
	}
	// 头操作（通过真实窗口）。
	d := v10API()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.api.headers = []apiHeader{{key: "Accept", value: "json"}, {key: "X-Old", value: "old"}}
	d.apiHeaderDeleteAt(1)
	if len(d.app.api.headers) != 1 || d.app.api.headers[0].key != "Accept" {
		t.Fatalf("头删除失败 %+v", d.app.api.headers)
	}
}

func TestV1002G975G979DemoSend(t *testing.T) {
	d := v10API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.method = "POST"
	a.url = "https://api.example.com/orders"
	a.body = `{"id":42}`
	a.headers = []apiHeader{{key: "Content-Type", value: "application/json"}}
	a.editField = "body"
	runV10DemoAPI(t, d)
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("发送完成 %+v", a.response)
	}
	if a.body != `{"id":42}` {
		t.Fatal("发送后正文被改写")
	}
}

func runV10DemoAPI(t *testing.T, d *nativeWindow) {
	t.Helper()
	callbacks := make(chan func(), 2)
	d.mock = newMockService()
	d.mock.emitToUI = func(fn func()) { callbacks <- fn }
	d.sendAPI()
	if !d.app.api.pending {
		t.Fatal("未进入 pending")
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for d.app.api.pending {
		select {
		case fn := <-callbacks:
			fn()
		case <-timer.C:
			t.Fatal("等待 API 终态超时")
		}
	}
}
