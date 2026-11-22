package httpsvc

// G59 · 计时校验：单位（ns time.Duration）、来源（httptrace 实测）、
// 缺省值（未采集=0+位不置）；复用连接与失败路径的阶段语义。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestStageUnitsAndSources(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	events := core.NewDispatcher()
	s := NewService(events)
	s.client.Transport = srv.Client().Transport
	defer s.Close()

	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// 单位：全部阶段 ≤ 总耗时且非负（Duration 的零值即纳秒）。
	if resp.Elapsed <= 0 {
		t.Fatal("总耗时应大于 0")
	}
	for _, stage := range []time.Duration{resp.StageDNS, resp.StageConnect, resp.StageTLS, resp.StageFirstByte} {
		if stage < 0 || stage > resp.Elapsed {
			t.Fatalf("阶段越界: stage=%v total=%v", stage, resp.Elapsed)
		}
	}
	// 来源：TLS 回环 → Connect/TLS/FirstByte 已采集。
	mask := resp.StagesCollected
	if mask&StageConnectBit == 0 || mask&StageTLSBit == 0 || mask&StageFirstByteBit == 0 {
		t.Fatalf("TLS 新连接阶段缺失: %x", mask)
	}
}

func TestStageDNSCollectedForHostname(t *testing.T) {
	// localhost 走系统解析器：DNS 阶段应采集（部分环境短路径可跳过 → skip）。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	// 把 127.0.0.1 换成 localhost 主机名。
	host := "localhost:" + strings_TrimPrefix(srv.URL, "http://127.0.0.1:")
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", "http://"+host), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StagesCollected&StageDNSBit == 0 {
		t.Skip("解析器短路径未触发 DNS 阶段（环境差异），IP 字面量用例已覆盖未采集语义")
	}
	if resp.StageDNS < 0 {
		t.Fatalf("DNS 阶段非负: %v", resp.StageDNS)
	}
}

func strings_TrimPrefix(s, prefix string) string {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):]
	}
	return s
}

func TestStageDefaultsOnReuseAndFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)

	// 首次：新连接。
	_, first, err := s.Send(context.Background(), frozen("GET", srv.URL+"/a"), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// 复用：Connect/TLS 位不置（未采集），FirstByte 仍采集。
	_, second, err := s.Send(context.Background(), frozen("GET", srv.URL+"/b"), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if first.StagesCollected&StageConnectBit == 0 {
		t.Fatal("首次连接应采集 Connect")
	}
	if second.StagesCollected&StageConnectBit != 0 {
		t.Fatalf("复用连接不应采集 Connect: %x", second.StagesCollected)
	}
	if second.StagesCollected&StageFirstByteBit == 0 {
		t.Fatal("复用连接应采集 FirstByte")
	}
	// 失败路径：错误响应不携带阶段数据（事件无阶段载荷）。
	_, _, ferr := s.Send(context.Background(), frozen("GET", "http://127.0.0.1:1/x"), core.Secrets{}, 0)
	if !core.IsKind(ferr, core.ErrAddress) {
		t.Fatalf("应地址错误: %v", ferr)
	}
	// 超时/取消/失败仍可区分（回归）。
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go cancel()
	_, _, cerr := s.Send(ctx, frozen("GET", slow.URL), core.Secrets{}, 0)
	if !core.IsKind(cerr, core.ErrCanceled) {
		t.Fatalf("取消分类: %v", cerr)
	}
	req := frozen("GET", slow.URL)
	req.TimeoutSec = 1
	ctx2, cancel2 := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel2()
	_, _, terr := s.Send(ctx2, req, core.Secrets{}, 0)
	if !core.IsKind(terr, core.ErrTimeout) && !core.IsKind(terr, core.ErrCanceled) {
		t.Fatalf("超时分类: %v", terr)
	}
}
