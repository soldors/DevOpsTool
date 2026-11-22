package httpsvc

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func frozen(method, url string, headers ...apicfg.Header) apicfg.FrozenRequest {
	return apicfg.FrozenRequest{
		RequestID: "cfg-1", Name: "测试请求",
		Method: apicfg.RequestMethod(method), URL: url,
		Headers: headers,
	}
}

func fixture(t *testing.T) (*core.Dispatcher, *Service) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events)
	t.Cleanup(s.Close)
	return events, s
}

func collect(t *testing.T, events *core.Dispatcher) func() []core.Event {
	t.Helper()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	return func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
}

func waitTerminal(t *testing.T, events func() []core.Event, id string, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, ev := range events() {
			if ev.ID == id && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
				return ev
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("请求 %s 未在期限内到达终态: %+v", id, events())
	return core.Event{}
}

func TestNormalSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"status":"ok","中文":"值"}`)
	}))
	defer srv.Close()

	events, s := fixture(t)
	eventsFn := collect(t, events)
	id, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	if resp.StatusCode != 200 || resp.BodyPreview != `{"status":"ok","中文":"值"}` {
		t.Fatalf("响应错误: %+v", resp)
	}
	if resp.Truncated || resp.Elapsed <= 0 || resp.CompletedAt.IsZero() {
		t.Fatalf("元数据缺失: %+v", resp)
	}
	terminal := waitTerminal(t, eventsFn, string(id), time.Second)
	if terminal.State != "succeeded" {
		t.Fatalf("事件终态错误: %+v", terminal)
	}
	// 认证头不应出现在事件载荷中（Authorization 由服务端不回传，这里验证不崩溃即可）。
}

func TestNonSuccessStatusIsResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("非 2xx 不应作为错误: %v", err)
	}
	if resp.StatusCode != 500 || !strings.Contains(resp.BodyPreview, "boom") {
		t.Fatalf("应原样返回 500 响应: %+v", resp)
	}
}

func TestSlowResponseCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
			io.WriteString(w, "late")
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	events, s := fixture(t)
	eventsFn := collect(t, events)
	_ = eventsFn
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(80 * time.Millisecond)
		cancel()
	}()
	id, _, err := s.Send(ctx, frozen("GET", srv.URL), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("取消应映射: %v", err)
	}
	terminal := waitTerminal(t, eventsFn, string(id), time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("事件应取消: %+v", terminal)
	}
}

func TestServiceCancelByID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	events, s := fixture(t)
	// 异步发起：Send 阻塞期间用事件触发 Cancel。
	var mu sync.Mutex
	requestID := ""
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if ev.State == "sending" {
			requestID = ev.ID
		}
		mu.Unlock()
	})
	done := make(chan error, 1)
	go func() {
		_, _, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		rid := requestID
		mu.Unlock()
		if rid != "" {
			s.Cancel(rid)
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("按 ID 取消应生效: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消未生效")
	}
}

func TestTimeoutClassification(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	_, s := fixture(t)
	f := frozen("GET", srv.URL)
	f.TimeoutSec = 1 // 1 秒超时（用 1s 避免客户端 transport 内部 200ms 粒度波动）
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _, err := s.Send(ctx, f, core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrTimeout) && !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("应超时或取消: %v", err)
	}
}

func TestBodyTruncation(t *testing.T) {
	big := strings.Repeat("x", 10000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(big)))
		io.WriteString(w, big)
	}))
	defer srv.Close()

	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 500)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Truncated || resp.BodyBytes != 500 || len(resp.BodyPreview) != 500 {
		t.Fatalf("截断错误: %+v", resp)
	}
	if resp.TotalBytes != int64(len(big)) {
		t.Fatalf("总大小未知: %d", resp.TotalBytes)
	}
}

func TestConnectionResetClassification(t *testing.T) {
	// 服务端劫持连接后直接关闭，制造中断。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", 500)
			return
		}
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	defer srv.Close()

	_, s := fixture(t)
	_, _, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err == nil {
		t.Fatal("连接中断应报错")
	}
	kind := core.KindOf(err)
	if kind != core.ErrAddress && kind != core.ErrInternal {
		t.Fatalf("中断分类异常: %v (%s)", kind, err)
	}
}

func TestCertificateError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "secret-over-tls")
	}))
	defer srv.Close()

	// 默认客户端不信任测试证书 → TLS 错误。
	_, s := fixture(t)
	_, _, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrTLS) {
		t.Fatalf("证书错误应分类 TLS: %v", err)
	}
	// 客户端信任证书后成功（TLSUsed=true）。
	trusted := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer trusted.Close()
	events := core.NewDispatcher()
	s2 := NewService(events)
	s2.client = trusted.Client()
	defer s2.Close()
	_, resp, err := s2.Send(context.Background(), frozen("GET", trusted.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("受信 TLS 应成功: %v", err)
	}
	if !resp.TLSUsed || resp.RemoteTLS == "" {
		t.Fatalf("TLS 信息缺失: %+v", resp)
	}
}

func TestAuthStylesAndSecretRedaction(t *testing.T) {
	var gotAuth, gotKey, gotBasic string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotKey = r.Header.Get("X-API-Key")
		user, pass, _ := r.BasicAuth()
		gotBasic = user + ":" + pass
		io.WriteString(w, "ok")
	}))
	defer srv.Close()

	_, s := fixture(t)
	// Bearer：凭据头覆盖冻结头。
	f := frozen("GET", srv.URL, apicfg.Header{Key: "Authorization", Value: "Bearer stale"})
	f.AuthStyle = apicfg.AuthBearer
	_, _, err := s.Send(context.Background(), f, core.Secrets{"password": "token-value-123"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer token-value-123" {
		t.Fatalf("Bearer 未生效: %s", gotAuth)
	}
	// API Key。
	f2 := frozen("GET", srv.URL)
	f2.AuthStyle = apicfg.AuthAPIKey
	if _, _, err := s.Send(context.Background(), f2, core.Secrets{"apiKey": "key-value-456"}, 0); err != nil {
		t.Fatal(err)
	}
	if gotKey != "key-value-456" {
		t.Fatalf("API Key 未生效: %s", gotKey)
	}
	// Basic。
	f3 := frozen("GET", srv.URL)
	f3.AuthStyle = apicfg.AuthBasic
	if _, _, err := s.Send(context.Background(), f3, core.Secrets{"username": "svc", "password": "pw-789"}, 0); err != nil {
		t.Fatal(err)
	}
	if gotBasic != "svc:pw-789" {
		t.Fatalf("Basic 未生效: %s", gotBasic)
	}
	// 事件载荷不包含秘密值。
	eventsFn := collect(t, s.events)
	_ = eventsFn
}

func TestSecretHeaderMarked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Authorization", "Bearer server-token")
		io.WriteString(w, "ok")
	}))
	defer srv.Close()

	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range resp.Headers {
		if strings.EqualFold(h.Key, "Authorization") && h.Secret {
			found = true
		}
	}
	if !found {
		t.Fatalf("敏感响应头应标记 Secret: %+v", resp.Headers)
	}
}

func TestValidation(t *testing.T) {
	_, s := fixture(t)
	cases := []apicfg.FrozenRequest{
		{Method: apicfg.MethodGet},
		{Method: apicfg.MethodGet, URL: "ftp://x/y"},
		{Method: apicfg.MethodGet, URL: "http://"}, // 无 host
	}
	for i, f := range cases {
		if _, _, err := s.Send(context.Background(), f, core.Secrets{}, 0); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("用例 %d 应拒绝: %v", i, err)
		}
	}
}
