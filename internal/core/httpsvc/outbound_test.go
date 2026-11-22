package httpsvc

// G25 · 方法/多值头/受保护认证/目标校验（受控 TLS 与回环服务）。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestMethodsAndBodyAndMultiValueHeaders(t *testing.T) {
	var gotMethod, gotBody, gotTrace string
	var gotMulti []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		gotTrace = r.Header.Get("X-Trace")
		gotMulti = r.Header.Values("X-Tag")
		w.WriteHeader(201)
	}))
	defer srv.Close()

	_, s := fixture(t)
	// POST + 正文 + 多值头。
	f := frozen("POST", srv.URL+"/submit",
		apicfg.Header{Key: "X-Trace", Value: "t-1"},
		apicfg.Header{Key: "X-Tag", Value: "a"},
		apicfg.Header{Key: "X-Tag", Value: "b"})
	f.Body = `{"name": "中文值"}`
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 201 {
		t.Fatalf("状态码: %d", resp.StatusCode)
	}
	if gotMethod != "POST" {
		t.Fatalf("方法: %s", gotMethod)
	}
	if gotBody != `{"name": "中文值"}` {
		t.Fatalf("正文: %s", gotBody)
	}
	if gotTrace != "t-1" {
		t.Fatalf("头: %s", gotTrace)
	}
	if len(gotMulti) != 2 || gotMulti[0] != "a" || gotMulti[1] != "b" {
		t.Fatalf("多值头: %v", gotMulti)
	}
	// GET（无正文）。
	_, _, err = s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != "GET" || gotBody != "" {
		t.Fatalf("GET 应无正文: %q", gotBody)
	}
}

func TestProtectedAuthOverHTTPSPolicy(t *testing.T) {
	// 受控 TLS 服务（客户端信任其证书）。
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer https-token-xyz" {
			http.Error(w, "unauthorized", 401)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	events := core.NewDispatcher()
	s := NewService(events)
	s.client = srv.Client() // 信任测试证书
	defer s.Close()

	// HTTPS + Bearer：通过。
	f := frozen("GET", srv.URL+"/secure", apicfg.Header{Key: "Authorization", Value: "Bearer stale"})
	f.AuthStyle = apicfg.AuthBearer
	_, resp, err := s.Send(context.Background(), f, core.Secrets{"password": "https-token-xyz"}, 0)
	if err != nil {
		t.Fatalf("HTTPS 凭据应通过: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("状态码: %d", resp.StatusCode)
	}

	// 明文 HTTP + 凭据 → 拒绝（非回环主机）。
	httpF := frozen("GET", "http://10.255.255.1:8/secure")
	httpF.AuthStyle = apicfg.AuthBearer
	_, _, err = s.Send(context.Background(), httpF, core.Secrets{"password": "pw"}, 0)
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("HTTP+凭据应拒绝: %v", err)
	}

	// 明文 HTTP + 回环豁免：策略放行（无监听 → 地址错误而非策略拒绝）。
	loop := frozen("GET", "http://127.0.0.1:1/secure")
	loop.AuthStyle = apicfg.AuthBearer
	_, _, err = s.Send(context.Background(), loop, core.Secrets{"password": "pw"}, 0)
	if core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("回环豁免未生效: %v", err)
	}

	// 匿名请求 + TLS 服务但不信任证书 → TLS 错误而非策略错误（策略未拦匿名）。
	anon := frozen("GET", srv.URL)
	_, _, err = s.Send(context.Background(), anon, core.Secrets{}, 0)
	if core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("匿名请求不应被凭据策略拦截: %v", err)
	}
}

func TestAuthStyleRequiresSecrets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)
	f := frozen("GET", srv.URL) // 回环
	f.AuthStyle = apicfg.AuthBearer
	_, _, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("认证无凭据应拒绝: %v", err)
	}
	bad := frozen("GET", srv.URL)
	bad.AuthStyle = "magic"
	if _, _, err := s.Send(context.Background(), bad, core.Secrets{"password": "x"}, 0); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未知认证方式应拒绝: %v", err)
	}
	badMethod := frozen("BREW", srv.URL)
	if _, _, err := s.Send(context.Background(), badMethod, core.Secrets{}, 0); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("非法方法应拒绝: %v", err)
	}
}

func TestControlCharacterURLRejected(t *testing.T) {
	_, s := fixture(t)
	// 控制字符路径：Go url.Parse 拒绝 ASCII 控制字符 → invalid。
	bad2 := frozen("GET", "http://127.0.0.1/\x01path")
	if _, _, err := s.Send(context.Background(), bad2, core.Secrets{}, 0); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("控制字符路径应拒绝: %v", err)
	}
}
