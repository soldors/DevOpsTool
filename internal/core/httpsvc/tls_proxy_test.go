package httpsvc

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// TestInsecureTLSPerRequestDoesNotPolluteSharedTransport 自签名证书仅按次跳过校验，
// 共享默认客户端的严格校验状态绝不受影响。
func TestInsecureTLSPerRequestDoesNotPolluteSharedTransport(t *testing.T) {
	_, s := fixture(t)
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("self-signed-ok"))
	}))
	defer tlsSrv.Close()

	before := s.client.Transport
	// 默认严格校验必须失败。
	_, resp, err := s.Send(context.Background(), frozen("GET", tlsSrv.URL), core.Secrets{}, 0)
	if err == nil && resp != nil && resp.StatusCode == 200 {
		t.Fatal("default strict TLS must reject self-signed certificate")
	}
	// 按次 InsecureTLS 放行，并在响应中透明标记。
	f := frozen("GET", tlsSrv.URL)
	f.InsecureTLS = true
	_, resp, err = s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil || resp == nil || resp.StatusCode != 200 {
		t.Fatalf("insecure request failed: resp=%v err=%v", resp, err)
	}
	if !resp.TLSUsed || !resp.TLSInsecure || !strings.Contains(resp.RemoteTLS, "跳过证书校验") {
		t.Fatalf("TLS status must transparently report insecure: used=%v insecure=%v tls=%q",
			resp.TLSUsed, resp.TLSInsecure, resp.RemoteTLS)
	}
	// 同一 service 的共享 Transport 未被替换，且严格校验未变。
	if s.client.Transport != before {
		t.Fatal("shared client Transport must not be replaced")
	}
	if tr, ok := s.client.Transport.(*http.Transport); ok && tr.TLSClientConfig != nil && tr.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("shared Transport TLSClientConfig.InsecureSkipVerify must remain false")
	}
	_, resp, err = s.Send(context.Background(), frozen("GET", tlsSrv.URL), core.Secrets{}, 0)
	if err == nil && resp != nil && resp.StatusCode == 200 {
		t.Fatal("strict validation must still reject after an insecure request")
	}
}

// TestHTTPProxyRouting 请求级 HTTP 代理生效，且不影响默认直连客户端。
func TestHTTPProxyRouting(t *testing.T) {
	var via int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Via-Proxy") == "1" {
			atomic.AddInt32(&via, 1)
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte("target-body"))
	}))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, err := http.NewRequest(r.Method, r.URL.String(), r.Body)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		req.Header = r.Header.Clone()
		req.Header.Set("X-Via-Proxy", "1")
		out, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer out.Body.Close()
		for k, vs := range out.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(out.StatusCode)
		_, _ = io.Copy(w, out.Body)
	}))
	defer proxy.Close()

	_, s := fixture(t)
	f := frozen("GET", target.URL)
	f.ProxyURL = proxy.URL
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil || resp == nil || resp.StatusCode != 200 || resp.BodyPreview != "target-body" {
		t.Fatalf("proxy request failed: resp=%+v err=%v", resp, err)
	}
	if atomic.LoadInt32(&via) != 1 {
		t.Fatal("request did not traverse HTTP proxy")
	}
	if tr, ok := s.client.Transport.(*http.Transport); ok && tr.Proxy != nil {
		t.Fatal("shared Transport must not inherit request proxy")
	}
	// 同一 service 直连请求不带代理标记。
	_, resp, err = s.Send(context.Background(), frozen("GET", target.URL), core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("direct request failed: %v", err)
	}
	if atomic.LoadInt32(&via) != 1 {
		t.Fatal("direct request must not traverse proxy")
	}
}

// TestSOCKS5ProxyRouting 验证 socks5:// 请求级代理握手与转发。
func TestSOCKS5ProxyRouting(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("socks5-body"))
	}))
	defer target.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var hits int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = serveTinySocks5(c, &hits)
			}(c)
		}
	}()

	_, s := fixture(t)
	f := frozen("GET", target.URL)
	f.ProxyURL = "socks5://" + ln.Addr().String()
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil || resp == nil || resp.StatusCode != 200 || resp.BodyPreview != "socks5-body" {
		t.Fatalf("socks5 request failed: resp=%+v err=%v", resp, err)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatal("SOCKS5 proxy handshake was not used")
	}
}

// serveTinySocks5 是测试专用的最小无认证 SOCKS5 CONNECT 代理。
func serveTinySocks5(c net.Conn, hits *int32) error {
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	greeting := make([]byte, 2)
	if _, err := io.ReadFull(c, greeting); err != nil || greeting[0] != 0x05 {
		return io.ErrUnexpectedEOF
	}
	methods := make([]byte, greeting[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return err
	}
	if _, err := c.Write([]byte{0x05, 0x00}); err != nil {
		return err
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(c, head); err != nil || head[0] != 0x05 || head[1] != 0x01 {
		return io.ErrUnexpectedEOF
	}
	var host string
	switch head[3] {
	case 0x01:
		b := make([]byte, 4)
		if _, err := io.ReadFull(c, b); err != nil {
			return err
		}
		host = net.IP(b).String()
	case 0x03:
		b := make([]byte, 1)
		if _, err := io.ReadFull(c, b); err != nil {
			return err
		}
		domain := make([]byte, b[0])
		if _, err := io.ReadFull(c, domain); err != nil {
			return err
		}
		host = string(domain)
	case 0x04:
		b := make([]byte, 16)
		if _, err := io.ReadFull(c, b); err != nil {
			return err
		}
		host = net.IP(b).String()
	default:
		return io.ErrUnexpectedEOF
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(c, portBuf); err != nil {
		return err
	}
	dst, err := net.Dial("tcp", net.JoinHostPort(host, itoaTest(int(binary.BigEndian.Uint16(portBuf)))))
	if err != nil {
		_, _ = c.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return err
	}
	defer dst.Close()
	if _, err := c.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		return err
	}
	atomic.AddInt32(hits, 1)
	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(dst, c)
		done <- struct{}{}
	}()
	_, _ = io.Copy(c, dst)
	<-done
	return nil
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// TestInsecureTLSDoesNotWeakenRedirectPolicy 跳过 TLS 校验不得放宽重定向安全门禁。
func TestInsecureTLSDoesNotWeakenRedirectPolicy(t *testing.T) {
	var targetHits int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&targetHits, 1)
		w.WriteHeader(200)
	}))
	defer target.Close()
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	_, s := fixture(t)

	// 携带认证头的请求：原样返回 302，绝不把凭据重发到降级目标。
	f := frozen("GET", redirect.URL)
	f.InsecureTLS = true
	f.Headers = []apicfg.Header{{Key: "Authorization", Value: "Bearer secret"}}
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil || resp == nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("credentialed redirect must be surfaced as 302: resp=%v err=%v", resp, err)
	}
	if atomic.LoadInt32(&targetHits) != 0 {
		t.Fatal("insecure TLS must not leak credentials across redirect")

	}
	// 匿名请求的 HTTPS→HTTP 降级仍被显式阻断。
	anon := frozen("GET", redirect.URL)
	anon.InsecureTLS = true
	_, _, err = s.Send(context.Background(), anon, core.Secrets{}, 0)
	if err == nil {
		t.Fatal("insecure TLS must not allow anonymous HTTPS->HTTP downgrade")
	}
}
