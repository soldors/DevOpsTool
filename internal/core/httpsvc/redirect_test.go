package httpsvc

// G26 · 重定向与出站凭据防护（双源回环夹具）。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// 双源夹具：A 发起重定向到 B；B 计数收到的请求。
func dualOriginFixture(t *testing.T, redirectStatus int) (*httptest.Server, *httptest.Server, *atomic.Int32) {
	t.Helper()
	var hitsB atomic.Int32
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsB.Add(1)
		w.WriteHeader(200)
	}))
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", srvB.URL+"/final")
		w.WriteHeader(redirectStatus)
	}))
	t.Cleanup(func() { srvA.Close(); srvB.Close() })
	return srvA, srvB, &hitsB
}

func TestAnonymousRedirectFollowedWithinPolicy(t *testing.T) {
	srvA, _, hitsB := dualOriginFixture(t, 302)
	_, s := fixture(t)
	// 匿名、无查询、无正文 → 允许跟随（跨主机）。
	id, resp, err := s.Send(context.Background(), frozen("GET", srvA.URL+"/start"), core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("匿名重定向应跟随: %v", err)
	}
	_ = id
	if resp.StatusCode != 200 {
		t.Fatalf("应到达最终目标: %d", resp.StatusCode)
	}
	if hitsB.Load() != 1 {
		t.Fatalf("B 应收到 1 次: %d", hitsB.Load())
	}
}

func TestQueryParamsBlockCrossOriginRedirect(t *testing.T) {
	// 查询参数可能携带已解析变量 → 显式流程：3xx 原样返回，B 不被访问。
	srvA, _, hitsB := dualOriginFixture(t, 302)
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(),
		frozen("GET", srvA.URL+"/start?token=resolved-var-value"), core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("显式流程应原样返回: %v", err)
	}
	if resp.StatusCode != 302 {
		t.Fatalf("应返回 3xx: %d", resp.StatusCode)
	}
	if hitsB.Load() != 0 {
		t.Fatalf("带查询参数不得自动跨目标: B 收到 %d 次", hitsB.Load())
	}
}

func TestCredentialledRedirectNeverFollowed(t *testing.T) {
	srvA, _, hitsB := dualOriginFixture(t, 302)
	events := core.NewDispatcher()
	s := NewService(events)
	defer s.Close()

	f := frozen("GET", srvA.URL+"/secure")
	f.AuthStyle = apicfg.AuthBearer
	_, resp, err := s.Send(context.Background(), f, core.Secrets{"password": "secret-token-9911"}, 0)
	if err != nil {
		t.Fatalf("凭据请求应显式返回 3xx: %v", err)
	}
	if resp.StatusCode != 302 {
		t.Fatalf("应返回 3xx: %d", resp.StatusCode)
	}
	if hitsB.Load() != 0 {
		t.Fatalf("凭据请求不得自动重发到 B: %d", hitsB.Load())
	}
}

func TestBodyRedirectNeverFollowed(t *testing.T) {
	srvA, _, hitsB := dualOriginFixture(t, 307)
	_, s := fixture(t)
	f := frozen("POST", srvA.URL+"/submit")
	f.Body = `{"payload": "sensitive-body-content"}`
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("带正文应显式返回 3xx: %v", err)
	}
	if resp.StatusCode != 307 {
		t.Fatalf("应返回 3xx: %d", resp.StatusCode)
	}
	if hitsB.Load() != 0 {
		t.Fatalf("带正文不得自动重发: %d", hitsB.Load())
	}
}

func TestHTTPSDowngradeBlocked(t *testing.T) {
	// HTTPS 源重定向到 HTTP 目标 → 分类错误阻断。
	var hitsPlain atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsPlain.Add(1)
		w.WriteHeader(200)
	}))
	defer plain.Close()
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", plain.URL+"/downgraded")
		w.WriteHeader(302)
	}))
	defer tlsSrv.Close()

	events := core.NewDispatcher()
	s := NewService(events)
	s.client.Transport = tlsSrv.Client().Transport // 信任测试证书，保留重定向策略
	defer s.Close()

	_, _, err := s.Send(context.Background(), frozen("GET", tlsSrv.URL+"/start"), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrTLS) {
		t.Fatalf("降级重定向应阻断并分类 TLS: %v", err)
	}
	if hitsPlain.Load() != 0 {
		t.Fatalf("降级目标不应被访问: %d", hitsPlain.Load())
	}
}

func TestRedirectLoopCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/loop")
		w.WriteHeader(302)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, _, err := s.Send(context.Background(), frozen("GET", srv.URL+"/loop"), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("重定向循环应返回上限错误: %v", err)
	}
}
