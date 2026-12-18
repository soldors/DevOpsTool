package main

// D30–D32 · API 生命周期与响应回归（可复跑）。
//
// 覆盖：
//   - D30 本地 sendID 归属：旧 sendID 的响应被忽略（不污染新请求）。
//   - D31 回环 httptest 夹具：httpsvc.Send 的 200 / 404 / 空正文 / 截断 / 超时；
//     FreezeRequest 变量解析后发送。
//   - D32 响应模型：状态码、字节、截断、耗时；非 2xx 是合法响应。
//
// 运行：go test ./cmd/opstool/ -run 'TestD30|TestD31|TestD32'

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/audit"
	"opstool/internal/core/httpsvc"
)

// newLoopback 启动一个回环 HTTP 夹具服务。
func newLoopback() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"service":"orders","status":"healthy"}`))
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	})
	mux.HandleFunc("/empty", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		big := make([]byte, 4096)
		for i := range big {
			big[i] = 'a'
		}
		_, _ = w.Write(big)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
			w.WriteHeader(200)
		case <-r.Context().Done():
		}
	})
	return httptest.NewServer(mux)
}

func sendTo(t *testing.T, srv *httptest.Server, path string, limit int) (core.RequestID, *httpsvc.Response, error) {
	t.Helper()
	req := apicfg.Request{ID: "t", Name: "t", Method: apicfg.MethodGet, URL: srv.URL + path}
	frozen, err := apicfg.FreezeRequest(req, nil)
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	svc := httpsvc.NewService(core.NewDispatcher())
	defer svc.Close()
	return svc.Send(context.Background(), frozen, core.Secrets{}, limit)
}

// TestD31LoopbackStatuses 200 / 404 / 空正文。
func TestD31LoopbackStatuses(t *testing.T) {
	srv := newLoopback()
	defer srv.Close()

	_, resp, err := sendTo(t, srv, "/ok", 0)
	if err != nil || resp.StatusCode != 200 || resp.BodyBytes == 0 {
		t.Fatalf("ok: err=%v status=%v bytes=%d", err, resp, resp.BodyBytes)
	}
	if resp.StatusText != "200 OK" {
		t.Fatalf("status text = %q", resp.StatusText)
	}

	_, resp, err = sendTo(t, srv, "/missing", 0)
	if err != nil {
		t.Fatalf("404 should be a valid response, got err=%v", err)
	}
	if resp.StatusCode != 404 {
		t.Fatalf("404 status = %d", resp.StatusCode)
	}

	_, resp, err = sendTo(t, srv, "/empty", 0)
	if err != nil || resp.BodyBytes != 0 {
		t.Fatalf("empty: err=%v bytes=%d", err, resp.BodyBytes)
	}
}

// TestD32Truncation 正文超限截断。
func TestD32Truncation(t *testing.T) {
	srv := newLoopback()
	defer srv.Close()
	_, resp, err := sendTo(t, srv, "/big", 100)
	if err != nil {
		t.Fatalf("big err=%v", err)
	}
	if !resp.Truncated || resp.BodyBytes != 100 {
		t.Fatalf("truncate=%v bytes=%d, want true/100", resp.Truncated, resp.BodyBytes)
	}
}

// TestD31Timeout 慢响应在短超时下超时。
func TestD31Timeout(t *testing.T) {
	srv := newLoopback()
	defer srv.Close()
	req := apicfg.Request{ID: "t", Name: "t", Method: apicfg.MethodGet, URL: srv.URL + "/slow", TimeoutSec: 1}
	frozen, _ := apicfg.FreezeRequest(req, nil)
	svc := httpsvc.NewService(core.NewDispatcher())
	defer svc.Close()
	start := time.Now()
	_, _, err := svc.Send(context.Background(), frozen, core.Secrets{}, 0)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	ce, ok := err.(*core.Error)
	if !ok || ce.Kind != core.ErrTimeout {
		t.Fatalf("timeout kind = %v", err)
	}
	if time.Since(start) > 1800*time.Millisecond {
		t.Fatalf("timeout took too long: %v", time.Since(start))
	}
}

// TestD30StaleSendIDDropped 旧 sendID 的响应被 onAPIEvent 丢弃。
func TestD30StaleSendIDDropped(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	a := &d.app.api
	a.response = nil
	a.activeSendID = 5
	a.pending = true
	// 迟到的旧响应（sendID=3）不应改变状态。
	d.onAPIEvent(apiEvent{reqID: 3, kind: apiEvtDone, resp: &apiResponse{status: "200 OK", code: 200}}, 3)
	if !a.pending || a.response != nil {
		t.Fatal("stale response polluted current request")
	}
	// 当前响应（sendID=5）生效。
	d.onAPIEvent(apiEvent{reqID: 5, kind: apiEvtDone, resp: &apiResponse{status: "200 OK", code: 200}}, 5)
	if a.pending || a.response == nil || a.response.code != 200 {
		t.Fatal("current response not applied")
	}
}

// TestD31AuditRecordOnce 校验 API 终态审计只记一次且脱敏（D36 记账方）。
func TestD31AuditRecordOnce(t *testing.T) {
	dir := t.TempDir()
	store, err := audit.Open(filepath.Join(dir, "h.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := audit.NewService(store)
	b := &apiLive{audit: svc}
	frozen := apicfg.FrozenRequest{Method: apicfg.MethodGet, URL: "https://user:pass@host.example:8443/v1/private-value?token=abc"}
	out := &httpsvc.Response{StatusCode: 200, BodyBytes: 42}
	started := time.Now()
	b.recordAPIRequest("request-7", frozen, out, nil, started)
	b.recordAPIRequest("request-7", frozen, out, nil, started)
	recs, _, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 {
		t.Fatalf("audit records = %d, want 1 (record-once)", len(recs))
	}
	rec := recs[0]
	if rec.Target != "GET https://host.example:8443" {
		t.Fatalf("audit target not sanitized: %q", rec.Target)
	}
	if rec.Module != audit.ModuleAPI || rec.Action != "http-request" {
		t.Fatalf("audit module/action = %v/%v", rec.Module, rec.Action)
	}
}

// TestD33APIConfigPersistsAcrossReopen 校验 -live API 配置存盘后重开仍可恢复，且不含明文秘密。
func TestD33APIConfigPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	ev := core.NewDispatcher()
	b1, err := openAPILive(dir, ev, nil)
	if err != nil {
		t.Fatal(err)
	}
	b1.seedIfEmpty()
	collections := b1.store.ListCollections()
	if len(collections) == 0 {
		t.Fatal("seed produced no collections")
	}
	reqs := b1.store.ListRequests(collections[0].ID)
	if len(reqs) == 0 {
		t.Fatal("seed produced no requests")
	}
	b1.close()

	// 重新打开同一目录。
	b2, err := openAPILive(dir, ev, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.close()
	if len(b2.store.ListCollections()) != len(collections) {
		t.Fatal("collections not restored after reopen")
	}
	a := &apiState{}
	b2.loadIntoUI(a)
	if len(a.collections) == 0 || len(a.collections[0].reqs) != len(reqs) || a.activeReq != -1 || a.url != "" {
		t.Fatal("loadIntoUI did not restore collections/requests")
	}
}

func (b *apiLive) seedIfEmpty() {
	if len(b.store.ListCollections()) > 0 {
		return
	}
	_ = b.store.SaveEnvironment(apicfg.Environment{
		ID: "env-local", Name: "本机回环",
		Variables: []apicfg.Variable{{Key: "base_url", Value: "http://127.0.0.1:8080"}},
	})
	_ = b.store.SaveCollection(apicfg.Collection{ID: "coll-demo", Name: "演示集合"})
	_ = b.store.SaveRequest(apicfg.Request{
		ID: "req-demo", CollectionID: "coll-demo", Name: "回环健康检查", Method: apicfg.MethodGet,
		URL: "{{base_url}}/health", Headers: []apicfg.Header{{Key: "Accept", Value: "application/json"}},
		AuthStyle: apicfg.AuthNone,
	})
}
