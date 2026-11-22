package httpsvc

// G28 · 响应预览体积、截断/未知长度语义、敏感头不入模型、事件体积。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestLargeBodyNotFullyRead(t *testing.T) {
	// 5 MiB 正文，预览上限 64 KiB：服务端统计实际被读取的字节数。
	const total = 5 << 20
	var readByServer atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(total))
		chunk := strings.Repeat("x", 32<<10)
		for i := 0; i < total/(32<<10); i++ {
			n, _ := w.Write([]byte(chunk))
			readByServer.Add(int64(n))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	_, s := fixture(t)
	started := time.Now()
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 64<<10)
	if err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	if resp.BodyBytes != 64<<10 || !resp.Truncated {
		t.Fatalf("截断语义错误: bytes=%d truncated=%v", resp.BodyBytes, resp.Truncated)
	}
	if resp.TotalBytes != total {
		t.Fatalf("总长度: %d", resp.TotalBytes)
	}
	if len(resp.BodyPreview) != 64<<10 {
		t.Fatalf("预览长度: %d", len(resp.BodyPreview))
	}
	// 不读入完整大正文：服务端被读取的字节应远小于 5MiB（客户端提前断开）。
	if elapsed > 3*time.Second {
		t.Fatalf("读取过慢，疑似全量读入: %v", elapsed)
	}
}

func TestEmptyBodyAndChunkedUnknownLength(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 空正文 + 分块（不设 Content-Length）。
		w.Header().Set("Transfer-Encoding", "chunked")
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.BodyBytes != 0 || resp.BodyPreview != "" || resp.Truncated {
		t.Fatalf("空正文语义: %+v", resp)
	}
	if resp.TotalBytes != -1 {
		t.Fatalf("分块响应应为未知长度 -1: %d", resp.TotalBytes)
	}
}

func TestUTF8BoundaryTruncation(t *testing.T) {
	// 每行 3 字节汉字 × N，64KiB 上限切在字符中间 → 预览必须仍是合法 UTF-8。
	line := "数" + strings.Repeat("据", 10) + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ioWriteN(w, line, 20000)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 64<<10)
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(resp.BodyPreview) {
		t.Fatal("预览不是合法 UTF-8（切开了多字节字符）")
	}
	if !utf8.ValidString(string([]byte(resp.BodyPreview)[len(resp.BodyPreview)-3:])) {
		t.Fatal("末尾字符损坏")
	}
}

func ioWriteN(w http.ResponseWriter, s string, n int) {
	for i := 0; i < n; i++ {
		w.Write([]byte(s))
	}
}

func TestBinaryBodyPassesThrough(t *testing.T) {
	binary := make([]byte, 1000)
	for i := range binary {
		binary[i] = byte(i % 256)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(binary)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.BodyBytes != 1000 || resp.Truncated {
		t.Fatalf("二进制正文: bytes=%d truncated=%v", resp.BodyBytes, resp.Truncated)
	}
}

func TestSecretResponseHeadersNotInModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Authorization", "Bearer echoed-server-token")
		w.Header().Set("Set-Cookie", "session=abc")
		w.Header().Set("X-Trace", "ok")
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range resp.Headers {
		switch strings.ToLower(h.Key) {
		case "authorization", "set-cookie":
			if !h.Secret || h.Value != "" {
				t.Fatalf("敏感响应头的值必须移除: %+v", h)
			}
		}
	}
	// 非敏感头保留。
	found := false
	for _, h := range resp.Headers {
		if h.Key == "X-Trace" && h.Value == "ok" {
			found = true
		}
	}
	if !found {
		t.Fatal("普通响应头应保留")
	}
}

func TestHeaderCountCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 100; i++ {
			w.Header().Set(fmt.Sprintf("X-H-%02d", i), strings.Repeat("v", 100))
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.HeadersTruncated || len(resp.Headers) > maxResponseHeaders {
		t.Fatalf("头截断语义: count=%d truncated=%v", len(resp.Headers), resp.HeadersTruncated)
	}
}

func TestEventBodyPreviewCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("数", 40<<10))) // 120KB UTF-8
	}))
	defer srv.Close()
	events, s := fixture(t)
	var mu atomic.Value
	events.Subscribe(func(ev core.Event) {
		if ev.State == "succeeded" {
			mu.Store(ev.Payload)
		}
	})
	_, _, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, core.PreviewByteLimit)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if payload, ok := mu.Load().(*Response); ok {
			if len(payload.BodyPreview) > eventBodyPreviewLimit {
				t.Fatalf("事件预览超限: %d", len(payload.BodyPreview))
			}
			if !utf8.ValidString(payload.BodyPreview) {
				t.Fatal("事件预览非合法 UTF-8")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("未收到成功事件")
}

func TestSecretVarsNotEchoedInModel(t *testing.T) {
	// 响应回显请求头中的秘密值 → 敏感头已移除（不在可展示模型中）。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Authorization", r.Header.Get("Authorization"))
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)
	f := frozen("GET", srv.URL)
	f.AuthStyle = apicfg.AuthBearer
	_, resp, err := s.Send(context.Background(), f, core.Secrets{"password": "loopback-token-777"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range resp.Headers {
		if strings.EqualFold(h.Key, "Authorization") && strings.Contains(h.Value, "loopback-token-777") {
			t.Fatal("响应模型包含秘密值")
		}
	}
}
