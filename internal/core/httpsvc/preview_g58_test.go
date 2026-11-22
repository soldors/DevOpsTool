package httpsvc

// G58 · 响应加固回归：回显秘密、敏感头、无效 UTF-8、分块与大响应边界；
// 原请求 ID 保留；状态与错误类型可区分。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestErrorPathPreservesRequestID(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	events, s := fixture(t)
	var got []core.Event
	var muS sync.Mutex
	events.Subscribe(func(ev core.Event) {
		muS.Lock()
		got = append(got, ev)
		muS.Unlock()
	})
	// 带取消源的 ctx：取消传播 → canceled。
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	id, _, err := s.Send(ctx, frozen("GET", slow.URL), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("应取消: %v", err)
	}
	// 错误路径返回的 ID 与终态事件 ID 一致。
	found := false
	for _, ev := range got {
		if ev.ID == string(id) && (ev.State == "canceled" || ev.State == "failed") {
			found = true
		}
	}
	if !found {
		t.Fatalf("终态事件 ID 与返回 ID 不一致: %q", id)
	}
	// 地址错误路径同样保留 ID。
	id2, _, err2 := s.Send(context.Background(), frozen("GET", "http://127.0.0.1:1/x"), core.Secrets{}, 0)
	if !core.IsKind(err2, core.ErrAddress) {
		t.Fatalf("应地址错误: %v", err2)
	}
	if id2 == "" {
		t.Fatal("错误路径应返回请求 ID")
	}
	found = false
	for _, ev := range got {
		if ev.ID == string(id2) && ev.State == "failed" {
			found = true
		}
	}
	if !found {
		t.Fatal("地址错误终态事件缺失")
	}
}

func TestInvalidUTF8BodySafe(t *testing.T) {
	// 无效 UTF-8（连续非法字节）+ 有效部分混合。
	raw := []byte("合法前缀\n\xff\xfe\x80\n\xed\xa0\x80\n尾")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(raw)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.BodyBytes != int64(len(raw)) {
		t.Fatalf("字节数: %d ≠ %d", resp.BodyBytes, len(raw))
	}
	// JSON 序列化安全（事件载荷可编码）。
	if _, err := json.Marshal(resp); err != nil {
		t.Fatalf("响应载荷不可序列化: %v", err)
	}
	// 不 panic 即通过（文本保持原字节）。
}

func TestChunkedEchoWithSecretScrubbed(t *testing.T) {
	const secret = "chunked-echo-secret-556"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 分块回显请求头中的秘密（Trailer 场景）。
		w.Header().Set("Transfer-Encoding", "chunked")
		w.WriteHeader(200)
		fmt.Fprintln(w, "auth="+r.Header.Get("Authorization"))
		fmt.Fprintln(w, "tail")
	}))
	defer srv.Close()
	_, s := fixture(t)
	f := frozen("GET", srv.URL)
	f.AuthStyle = apicfg.AuthBearer
	_, resp, err := s.Send(context.Background(), f, core.Secrets{"password": secret}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.TotalBytes != -1 {
		t.Fatalf("分块响应总长应为 -1: %d", resp.TotalBytes)
	}
	if strings.Contains(resp.BodyPreview, secret) {
		t.Fatal("分块正文预览含秘密")
	}
	// 事件载荷同样脱敏。
	events, s2 := fixture(t)
	var got *Response
	events.Subscribe(func(ev core.Event) {
		if p, ok := ev.Payload.(*Response); ok {
			got = p
		}
	})
	f2 := frozen("GET", srv.URL)
	f2.AuthStyle = apicfg.AuthBearer
	if _, _, err := s2.Send(context.Background(), f2, core.Secrets{"password": secret}, 0); err != nil {
		t.Fatal(err)
	}
	if got != nil && strings.Contains(got.BodyPreview, secret) {
		t.Fatal("事件载荷含秘密")
	}
}

func TestLargeResponseBoundaryStable(t *testing.T) {
	// 恰好等于/超过上限两种边界。
	for _, size := range []int{64 << 10, 64<<10 + 1} {
		payload := strings.Repeat("y", size)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(payload))
		}))
		_, s := fixture(t)
		_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 64<<10)
		if err != nil {
			t.Fatal(err)
		}
		if size == 64<<10 && resp.Truncated {
			t.Fatal("恰好达到上限不应截断")
		}
		if size > 64<<10 && !resp.Truncated {
			t.Fatal("超限应截断")
		}
		srv.Close()
	}
}

func TestStatusVsErrorDistinguishable(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404) // 非成功状态码：是响应
	}))
	defer okSrv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", okSrv.URL), core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 404 {
		t.Fatalf("404 应为响应: %v %d", err, resp.StatusCode)
	}
	// 网络错误：是错误。
	_, _, err = s.Send(context.Background(), frozen("GET", "http://127.0.0.1:1/x"), core.Secrets{}, 0)
	if err == nil || !core.IsKind(err, core.ErrAddress) {
		t.Fatalf("网络错误应分类: %v", err)
	}
}
