package httpsvc

// G30 · HTTP 失败分类与 TLS 信任回归（回环全覆盖）。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// TestSystemCertificateValidationDefault 默认客户端不跳过证书校验。
func TestSystemCertificateValidationDefault(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events)
	defer s.Close()
	transport, ok := s.client.Transport.(*http.Transport)
	if ok && transport.TLSClientConfig != nil && transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("默认客户端不得跳过证书校验")
	}
	if s.client.Transport == nil {
		// nil Transport = http.DefaultTransport 行为（系统证书池）✓
		return
	}
}

// TestFailureClassificationMatrix 失败分类矩阵：合法/取消/超时/非 2xx/证书。
func TestFailureClassificationMatrix(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
			w.WriteHeader(200)
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer fast.Close()
	err500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "server boom", 500)
	}))
	defer err500.Close()
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer tlsSrv.Close()

	_, s := fixture(t)
	const secret = "matrix-secret-token-001"

	// 1. 合法响应：无错误。
	_, resp, err := s.Send(context.Background(), frozen("GET", fast.URL), core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("合法响应: %v", err)
	}
	// 2. 非 2xx：仍是响应。
	_, resp, err = s.Send(context.Background(), frozen("GET", err500.URL), core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 500 {
		t.Fatalf("非 2xx 应为响应: %v", err)
	}
	// 3. 超时：ErrTimeout，文案不含凭据。
	f := frozen("GET", slow.URL)
	f.TimeoutSec = 1
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _, err = s.Send(ctx, f, core.Secrets{"password": secret}, 0)
	if !core.IsKind(err, core.ErrTimeout) && !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("超时应分类: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("超时错误包含凭据")
	}
	// 4. 取消。
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel2() }()
	_, _, err = s.Send(ctx2, frozen("GET", slow.URL), core.Secrets{"password": secret}, 0)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("取消应分类: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("取消错误包含凭据")
	}
	// 5. 证书失败：ErrTLS。
	_, _, err = s.Send(context.Background(), frozen("GET", tlsSrv.URL), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrTLS) {
		t.Fatalf("证书失败应分类 TLS: %v", err)
	}
	// 6. 地址不可达：ErrAddress。
	_, _, err = s.Send(context.Background(), frozen("GET", "http://127.0.0.1:1/nope"), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrAddress) {
		t.Fatalf("不可达应分类 address: %v", err)
	}
}
