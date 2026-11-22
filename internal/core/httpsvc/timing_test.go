package httpsvc

// G29 · 分段计时：实测阶段非负；复用连接等缺失阶段保持"未采集"；区分 0。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestStageTimingCollected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond) // 保证首字节 > 0 可测
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)

	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// IP 字面量：DNS 不触发 → 未采集（位不置）。
	if resp.StagesCollected&StageDNSBit != 0 {
		t.Fatalf("IP 直连不应采集 DNS: %x", resp.StagesCollected)
	}
	// TCP 建连与首字节已采集且非负。
	if resp.StagesCollected&StageConnectBit == 0 {
		t.Fatal("新连接应采集 TCP 建连")
	}
	if resp.StageConnect < 0 || resp.StageFirstByte < 0 {
		t.Fatalf("阶段耗时非负: %+v", resp)
	}
	if resp.StagesCollected&StageFirstByteBit == 0 || resp.StageFirstByte <= 0 {
		t.Fatalf("首字节阶段应已采集且大于 0: %v", resp.StageFirstByte)
	}
	if resp.Elapsed < resp.StageFirstByte {
		t.Fatalf("总耗时 %v 应不小于首字节 %v", resp.Elapsed, resp.StageFirstByte)
	}
	// 未采集的 DNS：时长 0 且位未置（UI 可区分）。
	if resp.StageDNS != 0 && resp.StagesCollected&StageDNSBit == 0 {
		t.Fatal("未采集阶段时长应为 0")
	}
}

func TestStageTimingTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	if resp.StagesCollected&StageTLSBit == 0 || resp.StageTLS < 0 {
		t.Fatalf("TLS 阶段应采集且非负: %v %v", resp.StageTLS, resp.StagesCollected)
	}
	if !resp.TLSUsed {
		t.Fatal("TLSUsed 应为真")
	}
}

func TestStageTimingConnectionReuse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)

	// 第一次：新连接（采集 Connect）。
	_, _, err := s.Send(context.Background(), frozen("GET", srv.URL+"/a"), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// 第二次：复用连接 → Connect 未采集（位不置），FirstByte 仍采集。
	_, second, err := s.Send(context.Background(), frozen("GET", srv.URL+"/b"), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if second.StagesCollected&StageConnectBit != 0 {
		t.Fatalf("复用连接不应采集建连: %x", second.StagesCollected)
	}
	if second.StagesCollected&StageFirstByteBit == 0 {
		t.Fatal("复用连接仍应采集首字节")
	}
	if second.StageFirstByte < 0 {
		t.Fatalf("首字节非负: %v", second.StageFirstByte)
	}
}
