package httpsvc

// G27 · Send/取消/关闭的资源归属与终态唯一性。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestSlowResponseCancelBeforeReturn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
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
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}

	done := make(chan error, 1)
	var id core.RequestID
	go func() {
		rid, _, err := s.Send(context.Background(), frozen("GET", srv.URL+"/slow"), core.Secrets{}, 0)
		id = rid
		done <- err
	}()
	// 等 sending 事件出现后按 ID 取消（取消先于 Send 返回）。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		rid := ""
		for _, ev := range got {
			if ev.State == "sending" {
				rid = ev.ID
			}
		}
		mu.Unlock()
		if rid != "" {
			s.Cancel(rid)
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("应取消: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消未让 Send 返回")
	}
	terminal := waitTerminal(t, snapshot, string(id), time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("终态应 canceled: %+v", terminal)
	}
	// 终态唯一：同一 ID 只有一个终态事件。
	count := 0
	for _, ev := range snapshot() {
		if ev.ID == string(id) && isTerminalState(ev.State) {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("终态事件数 %d ≠ 1", count)
	}
}

func isTerminalState(state string) bool {
	return state == "succeeded" || state == "failed" || state == "canceled"
}

func TestFastCompleteThenCancelIsNoop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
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
	id, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("快速完成失败: %v", err)
	}
	// 完成后取消：无效果、无新事件。
	before := len(got)
	s.Cancel(string(id))
	time.Sleep(50 * time.Millisecond)
	if len(got) != before {
		t.Fatalf("完成后的取消不应产生事件: %+v", got[before:])
	}
}

func TestServiceCloseCancelsInFlight(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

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
		_, _, err := s.Send(context.Background(), frozen("GET", srv.URL+"/slow"), core.Secrets{}, 0)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond) // 进入发送

	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("Close 应取消进行中的请求: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close 未及时回收")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close 未返回")
	}
	// 关闭后拒绝新请求。
	_, _, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝: %v", err)
	}
}

func TestConcurrentSendsOneTerminalEach(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(1500 * time.Millisecond):
			w.WriteHeader(200)
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer fast.Close()

	events, s := fixture(t)
	var mu sync.Mutex
	terminals := map[string][]string{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if isTerminalState(ev.State) {
			terminals[ev.ID] = append(terminals[ev.ID], ev.State)
		}
		mu.Unlock()
	})

	const n = 20
	var wg sync.WaitGroup
	cancelList := make([]string, 0, n)
	var listMu sync.Mutex
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			target := fast.URL
			if k%2 == 0 {
				target = slow.URL
			}
			id, _, err := s.Send(context.Background(), frozen("GET", target), core.Secrets{}, 0)
			if err != nil {
				if core.IsKind(err, core.ErrCanceled) || core.IsKind(err, core.ErrState) {
					return
				}
				t.Errorf("send %d: %v", k, err)
				return
			}
			if k%4 == 0 { // 部分快速取消
				listMu.Lock()
				cancelList = append(cancelList, string(id))
				listMu.Unlock()
				s.Cancel(string(id))
			}
		}(i)
	}
	// 取消列表随发送推进（延迟一点让 sending 先注册）。
	go func() {
		time.Sleep(30 * time.Millisecond)
		listMu.Lock()
		defer listMu.Unlock()
		for _, id := range cancelList {
			s.Cancel(id)
		}
	}()
	wg.Wait()
	s.Close()

	mu.Lock()
	defer mu.Unlock()
	for id, states := range terminals {
		if len(states) != 1 {
			t.Fatalf("ID %s 终态数量 %d ≠ 1: %v", id, len(states), states)
		}
	}
}
