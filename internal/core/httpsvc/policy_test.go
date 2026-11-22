package httpsvc

// G55 · 认证请求/受保护头/秘密变量的 TLS 与重定向策略复查。
// 两组授权回环源：A 发起重定向到 B，验证目标边界与降级拒绝。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// dualTLSFixture 两组 TLS 回环源：A 重定向到 B，B 记录收到的 Authorization。
func dualTLSFixture(t *testing.T, status int) (*httptest.Server, *httptest.Server, *atomic.Int32, *atomic.Value) {
	t.Helper()
	var hitsB atomic.Int32
	var authB atomic.Value
	srvB := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsB.Add(1)
		authB.Store(r.Header.Get("Authorization"))
		w.WriteHeader(200)
	}))
	srvA := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", srvB.URL+"/final")
		w.WriteHeader(status)
	}))
	t.Cleanup(func() { srvA.Close(); srvB.Close() })
	return srvA, srvB, &hitsB, &authB
}

func tlsService(t *testing.T, srvA, srvB *httptest.Server) *Service {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events)
	// 合并两个证书池：信任 A 与 B 的证书，保留 CheckRedirect 策略。
	transportA := srvA.Client().Transport.(*http.Transport)
	transportB := srvB.Client().Transport.(*http.Transport)
	merged := transportA.Clone()
	merged.TLSClientConfig.RootCAs = transportB.TLSClientConfig.RootCAs
	s.client.Transport = merged
	return s
}

func TestCredentialledRedirectAcrossTwoTLSSources(t *testing.T) {
	srvA, srvB, hitsB, authB := dualTLSFixture(t, 302)
	s := tlsService(t, srvA, srvB)
	defer s.Close()

	f := frozen("GET", srvA.URL+"/secure")
	f.AuthStyle = apicfg.AuthBearer
	const token = "dual-origin-token-9922"
	_, resp, err := s.Send(context.Background(), f, core.Secrets{"password": token}, 0)
	if err != nil {
		t.Fatalf("凭据请求应显式返回 3xx: %v", err)
	}
	if resp.StatusCode != 302 {
		t.Fatalf("应原样返回 302: %d", resp.StatusCode)
	}
	if hitsB.Load() != 0 {
		t.Fatal("凭据请求不得跨源重发")
	}
	if authB.Load() != nil && strings.Contains(authB.Load().(string), token) {
		t.Fatal("授权头被转发到 B")
	}
}

func TestSecretQueryBlocksCrossOriginRedirect(t *testing.T) {
	srvA, srvB, hitsB, _ := dualTLSFixture(t, 302)
	s := tlsService(t, srvA, srvB)
	defer s.Close()

	// 秘密变量出现在查询（冻结后已解析值）→ 重定向阻断。
	f := frozen("GET", srvA.URL+"/start?q=resolved-query-secret-771")
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("显式流程: %v", err)
	}
	if resp.StatusCode != 302 {
		t.Fatalf("应 302: %d", resp.StatusCode)
	}
	if hitsB.Load() != 0 {
		t.Fatalf("查询秘密不得跨源: %d", hitsB.Load())
	}
}

func TestDowngradeBlockedWithCredentials(t *testing.T) {
	// HTTPS 源 → HTTP 目标：凭据请求的降级被阻断。
	var hitsPlain atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsPlain.Add(1)
		w.WriteHeader(200)
	}))
	defer plain.Close()
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", plain.URL+"/down")
		w.WriteHeader(302)
	}))
	defer tlsSrv.Close()

	events := core.NewDispatcher()
	s := NewService(events)
	s.client.Transport = tlsSrv.Client().Transport
	defer s.Close()

	f := frozen("GET", tlsSrv.URL+"/start")
	f.AuthStyle = apicfg.AuthBearer
	_, resp, err := s.Send(context.Background(), f, core.Secrets{"password": "downgrade-token-51"}, 0)
	// 凭据请求不自动跟随重定向（显式 3xx），降级目标不可达 —— 语义等价于阻断。
	if err != nil {
		t.Fatalf("凭据请求应显式返回: %v", err)
	}
	if resp.StatusCode != 302 {
		t.Fatalf("应显式 302: %d", resp.StatusCode)
	}
	if hitsPlain.Load() != 0 {
		t.Fatal("降级目标被访问")
	}
	// 匿名请求的降级 → 分类错误阻断（ErrTLS）。
	anon := frozen("GET", tlsSrv.URL+"/start")
	_, _, err = s.Send(context.Background(), anon, core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrTLS) {
		t.Fatalf("匿名降级应阻断并分类 TLS: %v", err)
	}
	if hitsPlain.Load() != 0 {
		t.Fatal("匿名降级目标被访问")
	}
}

func TestAnonymousRegressionAcrossPolicy(t *testing.T) {
	// 匿名回归：无查询/正文/凭据的请求允许跟随（含跨源）。
	srvA, srvB, hitsB, _ := dualTLSFixture(t, 302)
	s := tlsService(t, srvA, srvB)
	defer s.Close()

	_, resp, err := s.Send(context.Background(), frozen("GET", srvA.URL+"/anon"), core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("匿名跟随应成功: %v", err)
	}
	if resp.StatusCode != 200 || hitsB.Load() != 1 {
		t.Fatalf("匿名重定向应到达 B: %d %d", resp.StatusCode, hitsB.Load())
	}
	// 证书校验保留：不信任的证书仍被拒。
	untrusted := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer untrusted.Close()
	events := core.NewDispatcher()
	s2 := NewService(events)
	defer s2.Close()
	_, _, err = s2.Send(context.Background(), frozen("GET", untrusted.URL), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrTLS) {
		t.Fatalf("证书校验应保留: %v", err)
	}
}
