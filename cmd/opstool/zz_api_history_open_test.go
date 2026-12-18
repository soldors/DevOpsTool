package main

// zz_api_history_open_test.go · 阶段二：历史单击选中、双击打开独立草稿、快照归属与失配提示。

import (
	"strings"
	"testing"
	"time"
)

func apiHistoryWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{
		{id: "c1", name: "集合A", reqs: []apiRequestSpec{
			{id: "r1", name: "请求一", method: "GET", url: "http://127.0.0.1/old"},
		}},
	}
	d.app.api.environments = []apiEnvironment{{id: "e1", name: "测试"}}
	d.app.api.activeColl, d.app.api.activeReq, d.app.api.activeEnv = 0, 0, 0
	d.app.api.history = []apiHistoryEntry{
		{id: 1, method: "POST", url: "http://127.0.0.1/a", label: "旧请求", code: 200, at: time.Now(),
			collID: "c1", reqID: "r1", envID: "e1"},
		{id: 2, method: "GET", url: "http://127.0.0.1/gone", label: "已删请求", code: 404, at: time.Now(),
			collID: "c1", reqID: "rX", envID: "eX"},
	}
	d.app.api.historySeq = 2
	d.app.api.historySel = -1
	return d
}

func TestAPIHistorySingleClickSelects(t *testing.T) {
	d := apiHistoryWindow(t)
	d.selectAPIHistory(1)
	if d.app.api.historySel != 1 {
		t.Fatalf("historySel=%d", d.app.api.historySel)
	}
	// 单击不应改变当前请求视图
	if d.app.api.method != "GET" {
		t.Fatal("single click must not load method")
	}
}

func TestAPIHistoryDoubleClickOpensExistingRequest(t *testing.T) {
	d := apiHistoryWindow(t)
	d.openAPIHistoryDraft(1) // 原请求 r1 存在（较旧项，倒序下标 1）
	if d.app.api.activeColl != 0 || d.app.api.activeReq != 0 {
		t.Fatalf("active=%d/%d", d.app.api.activeColl, d.app.api.activeReq)
	}
	// 用历史快照（POST /a）覆盖当前视图
	if d.app.api.method != "POST" || d.app.api.url != "http://127.0.0.1/a" {
		t.Fatalf("history snapshot not applied: %s %s", d.app.api.method, d.app.api.url)
	}
	// 不应改动已保存请求本身
	if d.app.api.collections[0].reqs[0].method != "GET" {
		t.Fatal("saved request must not be mutated by opening history")
	}
}

func TestAPIHistoryDoubleClickDeletedRequestDraft(t *testing.T) {
	d := apiHistoryWindow(t)
	d.openAPIHistoryDraft(0) // 原请求 rX 不存在（最新项，倒序下标 0）
	msg := d.app.toast
	if d.app.api.activeReq != -1 {
		t.Fatalf("deleted-request history should open an orphan draft, activeReq=%d", d.app.api.activeReq)
	}
	if d.app.api.method != "GET" || d.app.api.url != "http://127.0.0.1/gone" {
		t.Fatalf("draft not populated: %s %s", d.app.api.method, d.app.api.url)
	}
	// 原请求未被新增/破坏
	if len(d.app.api.collections[0].reqs) != 1 {
		t.Fatal("collections must not change when opening deleted-request draft")
	}
	// 提示应包含原因
	found := strings.Contains(msg, "已删除") || strings.Contains(msg, "环境")
	if !found {
		t.Fatalf("toast should explain missing request/env, got %q", msg)
	}
}

func TestAPIHistoryDraftTwoTabsIsolated(t *testing.T) {
	d := apiHistoryWindow(t)
	// 打开原请求 r1，改成 POST /a
	d.openAPIHistoryDraft(1)
	// 再打开已删请求草稿：认证/头隔离（草稿无头、无认证）
	d.app.api.headers = nil
	d.openAPIHistoryDraft(0)
	if len(d.app.api.headers) != 0 || d.app.api.authStyle != "none" {
		t.Fatalf("orphan draft must reset headers/auth: %+v %s", d.app.api.headers, d.app.api.authStyle)
	}
}

func TestAPIHistoryIndependentTabs(t *testing.T) {
	d := apiHistoryWindow(t)
	a := &d.app.api
	a.openTabs = nil
	a.activeTabIndex = -1
	d.openAPIHistoryDraft(0)
	if len(a.openTabs) != 1 || a.apiTabDirty(a.openTabs[0]) {
		t.Fatal("missing or dirty history tab")
	}
	a.body = "edited"
	d.dispatch(act("api-request-tab-new", "", 0))
	if len(a.openTabs) != 2 || a.url != "" || a.body != "" {
		t.Fatal("history leaked into new request")
	}
	a.url = "https://example.test/new"
	d.dispatch(act("api-request-tab", "", 0))
	if a.body != "edited" || a.url != "http://127.0.0.1/gone" {
		t.Fatal("lost history edit")
	}
	d.openAPIHistoryDraft(0)
	if len(a.openTabs) != 3 || a.body != "" {
		t.Fatal("shared history draft")
	}
	d.dispatch(act("api-request-tab-close", "", 2))
	if len(a.openTabs) != 2 || a.url != "https://example.test/new" {
		t.Fatal("lost new request")
	}
	d.apiCloseTabAt(1)
	if a.body != "edited" {
		t.Fatal("failed to restore history")
	}
	d.saveAPIRequest()
	if len(a.openTabs) != 1 || a.activeHistory != nil || a.activeRequestID() == "" {
		t.Fatal("save should convert history tab in place")
	}
}
