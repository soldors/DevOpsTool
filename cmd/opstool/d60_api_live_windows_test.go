package main

// D60 · 受保护认证发送：后台凭据解析 + 既存 HTTP 服务，循环夹具。
//
// 覆盖：有效 Bearer 认证经凭据解析到达回环服务、无凭据零出站、取消、跨请求隔离。

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// newLiveSendWindow 构造带 live API 桥与 mock 凭据的窗口，用于发送测试。
func newLiveSendWindow(t *testing.T) (*nativeWindow, *apiLive, *mockAuthProvider) {
	t.Helper()
	bridge, err := openAPILive(t.TempDir(), core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mp := newMockAuthProvider()
	d := &nativeWindow{dpi: 96, hwnd: 1, app: newAppState(), live: &liveWorkbench{api: bridge}, authProv: mp}
	t.Cleanup(bridge.close)
	d.app.api.liveMode = true
	d.app.api.response = nil
	return d, bridge, mp
}

func TestD60BearerReachesLoopback(t *testing.T) {
	var gotAuth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	d, bridge, mp := newLiveSendWindow(t)
	_ = mp.Put("cred://api/token", credentials.KindAPIKey, map[string]string{"apiKey": "loopback-token-777"})
	d.app.api.url = srv.URL
	d.app.api.method = "GET"
	d.app.api.authStyle = "bearer"
	d.app.api.credRef = "cred://api/token"
	d.app.api.activeSendID = 1
	d.app.api.sendViewID = d.app.api.viewID

	snap := d.app.api.snapshotAPIRequest()
	d.sendLiveAPI(1, snap)
	bridge.wg.Wait()
	// 等待 UI 回投。
	d.drainPending()

	if v, _ := gotAuth.Load().(string); v != "Bearer loopback-token-777" {
		t.Fatalf("server Authorization=%q want Bearer loopback-token-777", v)
	}
	if d.app.api.response == nil || d.app.api.response.code != 200 {
		t.Fatalf("response not applied: %+v", d.app.api.response)
	}
}

func TestD60NoCredentialZeroOutbound(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	d, bridge, _ := newLiveSendWindow(t)
	d.app.api.url = srv.URL
	d.app.api.authStyle = "bearer" // 受保护但无 credRef
	d.app.api.credRef = ""
	d.app.api.activeSendID = 1
	snap := d.app.api.snapshotAPIRequest()
	d.sendLiveAPI(1, snap)
	bridge.wg.Wait()
	d.drainPending()
	if hits.Load() != 0 {
		t.Fatalf("protected request without credential reached server (%d)", hits.Load())
	}
	if d.app.api.response == nil || d.app.api.response.errKind == "" {
		t.Fatal("expected invalid response shown")
	}
}

func TestD60BasicDraftAndExistingReference(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); ok && user == "test-user" && password == "test-password" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.authStyle = "basic"
	d.openAuthModal()
	a.authDraftRef, a.authDraftUser, a.authDraftKey = "cred://api/basic", "test-user", "test-password"
	if !d.commitAuthDraft() {
		t.Fatal(a.authErr)
	}
	d.openAuthModal()
	if !d.commitAuthDraft() {
		t.Fatalf("reusing saved reference: %s", a.authErr)
	}
	d.openAuthModal()
	d.cycleAPIAuth()
	d.cancelAuthModal()
	if a.authStyle != "basic" {
		t.Fatalf("cancel changed authentication style: %q", a.authStyle)
	}
	a.url, a.method, a.activeSendID, a.sendViewID = srv.URL, "GET", 1, a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if got := a.response; got == nil || got.code != http.StatusNoContent {
		t.Fatalf("Basic authentication result: %+v", got)
	}
}

func TestD60Cancel(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()
	d, bridge, mp := newLiveSendWindow(t)
	_ = mp.Put("cred://api/token", credentials.KindAPIKey, map[string]string{"apiKey": "k"})
	d.app.api.url = srv.URL
	d.app.api.authStyle = "bearer"
	d.app.api.credRef = "cred://api/token"
	d.app.api.activeSendID = 1
	d.app.api.sendViewID = d.app.api.viewID
	snap := d.app.api.snapshotAPIRequest()
	d.sendLiveAPI(1, snap)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not reach loopback")
	}
	d.cancelLiveAPI()
	// 等待 goroutine 收口（取消后应快速返回）。
	done := make(chan struct{})
	go func() { bridge.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not terminate send")
	}
	d.drainPending()
	if got := d.app.api.response; got == nil || got.errKind != "canceled" {
		t.Fatalf("missing canceled response: %+v", got)
	}
}

func TestD60CrossRequestIsolation(t *testing.T) {
	var mu sync.Mutex
	order := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		order = append(order, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/slow" {
			time.Sleep(120 * time.Millisecond)
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	d, bridge, _ := newLiveSendWindow(t)
	// 请求 A（slow）然后立刻切到请求 B（fast）；A 的结果不应覆盖 B 视图。
	d.app.api.activeSendID = 1
	d.app.api.sendViewID = 1
	d.app.api.viewID = 1
	snapA := apiSendSnapshot{sendID: 1, method: "GET", url: srv.URL + "/slow"}
	d.sendLiveAPI(1, snapA)
	// 模拟切换草稿：viewID 变化 → A 结果作废。
	d.app.api.viewID = 2
	d.app.api.activeSendID = 2
	d.app.api.sendViewID = 2
	snapB := apiSendSnapshot{sendID: 2, method: "GET", url: srv.URL + "/fast"}
	d.sendLiveAPI(2, snapB)
	bridge.wg.Wait()
	d.drainPending()
	// B 为当前活动请求，其响应应被应用；A 的迟到结果因 viewID 不符被丢弃。
	if got := d.app.api.response; got == nil || got.code != http.StatusNoContent {
		t.Fatalf("response for B missing or overwritten: %+v", got)
	}
}
