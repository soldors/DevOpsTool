package httpsvc

// G61 · 发送竞争回归：先取消后响应、证书校验中关闭、服务关闭、响应流阻塞。
// 并发验收用事件触发取消；报告实际重复终态次数。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func hangServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
			w.WriteHeader(200)
		case <-r.Context().Done():
		}
	}))
}

func TestCancelBeforeResponseLoop(t *testing.T) {
	srv := hangServer(t)
	defer srv.Close()
	events, s := fixture(t)
	var mu sync.Mutex
	duplicateTerminals := 0
	ids := map[string]int{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if isTerminalState(ev.State) {
			ids[ev.ID]++
			if ids[ev.ID] > 1 {
				duplicateTerminals++
			}
		}
		mu.Unlock()
	})

	const n = 10
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				time.Sleep(20 * time.Millisecond)
				cancel()
			}()
			_, _, err := s.Send(ctx, frozen("GET", srv.URL+"/loop"), core.Secrets{}, 0)
			if err != nil && !core.IsKind(err, core.ErrCanceled) {
				t.Errorf("取消分类: %v", err)
			}
		}()
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	t.Logf("G61 先取消后响应：%d 并发，重复终态 %d 次", n, duplicateTerminals)
	if duplicateTerminals != 0 {
		t.Fatalf("出现重复终态: %d", duplicateTerminals)
	}
}

func TestCloseDuringCertificateVerification(t *testing.T) {
	// 不可信证书服务器：握手/校验期间 Close。
	untrusted := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer untrusted.Close()
	events := core.NewDispatcher()
	s := NewService(events)
	var got []core.Event
	var mu sync.Mutex
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	done := make(chan error, 1)
	go func() {
		_, _, err := s.Send(context.Background(), frozen("GET", untrusted.URL), core.Secrets{}, 0)
		done <- err
	}()
	time.Sleep(10 * time.Millisecond)
	s.Close() // 校验期间关闭
	select {
	case err := <-done:
		// 可判定终态：校验失败（TLS）或服务关闭（state）——两者均可接受。
		if !core.IsKind(err, core.ErrTLS) && !core.IsKind(err, core.ErrState) && !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("校验期关闭应有可判定终态: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("关闭未让 Send 返回")
	}
}

func TestResponseStreamBlockedThenCancel(t *testing.T) {
	// 头已发送、正文挂起：Send 阻塞在读取 → Cancel → canceled + 连接释放。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(200)
		w.Write([]byte(strings.Repeat("a", 10)))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	events, s := fixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	var rid string
	done := make(chan error, 1)
	go func() {
		id, _, err := s.Send(context.Background(), frozen("GET", srv.URL+"/stream"), core.Secrets{}, 0)
		rid = string(id)
		done <- err
	}()
	// 等 sending 事件后按 ID 取消。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ridNow := ""
		for _, ev := range got {
			if ev.State == "sending" {
				ridNow = ev.ID
			}
		}
		mu.Unlock()
		if ridNow != "" {
			s.Cancel(ridNow)
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("流阻塞取消应 canceled: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消未打断阻塞读")
	}
	if rid == "" {
		t.Fatal("请求 ID 缺失")
	}
	// 终态唯一。
	mu.Lock()
	defer mu.Unlock()
	count := 0
	for _, ev := range got {
		if ev.ID == rid && isTerminalState(ev.State) {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("终态数 %d ≠ 1", count)
	}
}

func TestConcurrentEventTriggeredCancelReport(t *testing.T) {
	srv := hangServer(t)
	defer srv.Close()
	events, s := fixture(t)
	var mu sync.Mutex
	duplicates := 0
	total := 0
	ids := map[string]int{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if isTerminalState(ev.State) {
			total++
			ids[ev.ID]++
			if ids[ev.ID] > 1 {
				duplicates++
			}
		}
		if ev.State == "sending" {
			// 事件触发取消：一半请求在 sending 时取消。
			if len(ids)%2 == 0 || ev.ID != "" {
				go s.Cancel(ev.ID)
			}
		}
		mu.Unlock()
	})

	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Send(context.Background(), frozen("GET", srv.URL+"/c"), core.Secrets{}, 0)
		}()
	}
	wg.Wait()
	s.Close()
	mu.Lock()
	defer mu.Unlock()
	t.Logf("G61 并发事件触发取消：%d 请求，终态 %d，重复终态 %d", n, total, duplicates)
	if duplicates != 0 {
		t.Fatalf("重复终态: %d", duplicates)
	}
	if total != n {
		t.Fatalf("终态总数 %d ≠ %d（每请求恰一终态）", total, n)
	}
}
