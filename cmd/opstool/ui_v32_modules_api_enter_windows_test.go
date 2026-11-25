package main

// G3435 接线回归：URL 编辑态 Enter 触发 sendAPI（修后行为；修前仅聚焦、回环零出站）。

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNV32G3435EnterSendWiring(t *testing.T) {
	var gotPath atomic.Value
	var requests atomic.Int32
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		gotPath.Store(r.URL.Path)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer echo.Close()
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.url = echo.URL + "/g3435-wire"
	a.editField = "url"
	d.app.module = moduleAPI
	d.paintHover = &hoverState{}
	d.hits.reset()
	area := box(0, 52, 1280, 800)
	d.paintAPI(0, area)
	idx := auditFocusIndex(d, "api-url", -1)
	if idx < 0 {
		t.Fatal("焦点链缺 api-url")
	}
	d.focusIndex = idx
	// 通道一：WM_KEYDOWN 路径。
	if !d.onKeyDown(vkReturn) {
		t.Fatal("keydown Return 未被消费（修前仅聚焦路径）")
	}
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != http.StatusOK {
		t.Fatalf("keydown Enter 未触发发送 response=%+v", a.response)
	}
	if p, _ := gotPath.Load().(string); p != "/g3435-wire" {
		t.Fatalf("回环路径 %q", p)
	}
	firstID := a.response.reqID
	if firstID == 0 {
		t.Fatalf("响应归属 reqID=%d", firstID)
	}
	// 通道二（负例）：WM_CHAR 的 Return 不得重复触发——真实键盘一次按键
	// 先后派发 WM_KEYDOWN 与 WM_CHAR，双通道都发送即一次 Enter 两条请求。
	a.url = echo.URL + "/g3435-wire-char"
	a.editField = "url"
	if d.onChar(vkReturn) {
		t.Fatal("WM_CHAR Return 不应消费（防一次按键双发）")
	}
	bridge.wg.Wait()
	d.drainPending()
	if n := requests.Load(); n != 1 {
		t.Fatalf("one Enter should send one request, got %d", n)
	}
	if a.response == nil || a.response.reqID != firstID {
		t.Fatalf("WM_CHAR changed the response owner: got %+v, want %d", a.response, firstID)
	}
}
