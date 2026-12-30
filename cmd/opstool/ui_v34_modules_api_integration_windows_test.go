package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"opstool/internal/core/apicfg"
)

func TestV34APISearchAndDuplicateKeepDraftOwnership(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.module = moduleAPI
	d.app.api = *glmSampleState()
	a := &d.app.api
	a.url = "http://127.0.0.1/edited-original"
	a.body = "original draft"
	sidebar := box(0, 0, 210, 640)
	d.paintAPISidebar(0, sidebar)
	focusV34APIAction(t, d, "api-sidebar-search")
	if !d.applyTextToFocus("库存") || a.activeRequestID() != "r3" || a.url != a.activeRequestSpec().url || a.body != "" {
		t.Fatal("search did not load the selected request's editor")
	}
	d.hits.reset()
	d.paintAPISidebar(0, sidebar)
	focusV34APIAction(t, d, "api-sidebar-search")
	if !d.applyBackspaceToFocus() || !d.applyBackspaceToFocus() {
		t.Fatal("search clear through backspace failed")
	}
	d.dispatch(act2("api-req", "c1", "r1"))
	if a.body != "original draft" || !strings.HasSuffix(a.url, "/edited-original") {
		t.Fatal("switching back did not restore the original draft")
	}

	d.hits.reset()
	d.paintAPISidebar(0, sidebar)
	// 契约更新：请求行不再有裸「复制」按钮，复制入口移至 ··· 分组菜单。
	focusV34APIAction(t, d, "api-req-more")
	d.dispatch(act2("api-req-duplicate", "c1", "r1"))
	if a.activeRequestID() == "r1" || a.activeRequestID() == "" || a.body != "" {
		t.Fatal("复制动作未生成独立副本")
	}
	d.dispatch(act2("api-req", "c1", "r1"))
	if a.body != "original draft" {
		t.Fatal("copy discarded the original work in progress")
	}
}

func TestV34APIComparisonFollowsSentEnvironmentAndClear(t *testing.T) {
	httpStatus := make(chan int, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case code := <-httpStatus:
			w.WriteHeader(code)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	d, bridge, _ := newLiveSendWindow(t)
	d.app.module = moduleAPI
	d.paintHover = &d.windowHover
	a := &d.app.api
	a.collections = []apiCollection{{id: "c", reqs: []apiRequestSpec{{id: "r", method: "GET", url: server.URL}}}}
	a.environments = []apiEnvironment{{id: "env-a"}, {id: "env-b"}}
	a.activeColl, a.activeReq, a.activeEnv = -1, -1, 0
	d.selectAPIRequest("c", "r")
	send := func(code int, switchEnv bool) {
		t.Helper()
		httpStatus <- code
		d.sendAPI()
		if switchEnv {
			d.dispatch(act("api-env", "", 0))
		}
		bridge.wg.Wait()
		d.drainPending()
		if a.response == nil || a.response.code != code {
			t.Fatalf("missing loopback response %d", code)
		}
	}
	send(http.StatusOK, false)
	send(http.StatusAccepted, true)
	if a.lastResponse.RequestKey != apiCompareScope("r", "env-a") || a.visibleAPIComparison() != "" {
		t.Fatal("response was exposed as an env-b comparison after a mid-flight change")
	}
	send(http.StatusNoContent, false)
	if a.visibleAPIComparison() != "" {
		t.Fatal("first env-b response was compared against env-a")
	}
	send(http.StatusCreated, false)
	if !strings.Contains(a.visibleAPIComparison(), "状态码") {
		t.Fatal("two env-b responses did not produce a status-code comparison")
	}
	a.body = "unsaved draft"
	d.hits.reset()
	d.paintAPIResponse(0, box(0, 0, 320, 500))
	focusV34APIAction(t, d, "api-resp-overflow")
	items := d.toolPopupItems("api-resp-overflow")
	if len(items) == 0 || items[len(items)-1].value != "api-response-clear" {
		t.Fatal("missing clear action")
	}
	d.toolPopup = toolPopup{kind: "api-resp-overflow", items: items}
	d.toolPopupChoose(len(items) - 1)
	if !apiResponseReleased(a) || a.lastResponse.RequestKey != "" || a.body != "unsaved draft" {
		t.Fatal("clear failed to release response state or modified the draft")
	}
}

func TestV34APISaveKeepsConfiguredTimeout(t *testing.T) {
	store, path := glmStore(t)
	if err := store.SaveRequest(apicfg.Request{ID: "test-r", CollectionID: "c1", Name: "Timeout test",
		Method: apicfg.MethodGet, URL: "http://localhost/", TimeoutSec: 7}); err != nil {
		t.Fatal(err)
	}
	bridge := &apiLive{store: store}
	d := &nativeWindow{app: newAppState(), live: &liveWorkbench{api: bridge}}
	d.app.module = moduleAPI
	bridge.loadIntoUI(&d.app.api)
	d.selectAPIRequest("c1", "test-r")
	d.app.api.body = "new body"
	d.dispatch(act("api-req-save", "", 0))
	store, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	requests := store.ListRequests("c1")
	if len(requests) != 1 || requests[0].TimeoutSec != 7 || requests[0].Body != "new body" {
		t.Fatal("saving the edited request lost its configured timeout or body")
	}
}

func focusV34APIAction(t *testing.T, d *nativeWindow, kind string) {
	t.Helper()
	for i := range d.hits.focusCount() {
		hit, _ := d.hits.focusRect(i)
		if hit.action.kind == kind {
			d.focusIndex = i
			return
		}
	}
	t.Fatalf("missing focusable action %q", kind)
}
