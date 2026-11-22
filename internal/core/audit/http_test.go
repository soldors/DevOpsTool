package audit

// G31 · HTTP 审计接线口：脱敏摘要、幂等写入、取消/失败可追溯。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/httpsvc"
)

func TestRecordForHTTPSanitization(t *testing.T) {
	const secretQuery = "resolved-secret-value-881"
	const secretHeader = "Bearer super-secret-auth-token"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	events := core.NewDispatcher()
	svc := httpsvc.NewService(events)
	defer svc.Close()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})

	frozenURL := srv.URL + "/api/v1/check?token=" + secretQuery
	f := apicfg.FrozenRequest{Method: apicfg.MethodGet, URL: frozenURL}
	f.Headers = []apicfg.Header{{Key: "Authorization", Value: secretHeader}}
	id, resp, err := svc.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("请求失败: %v %d", err, resp.StatusCode)
	}
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
	terminal := waitForHTTPTerminal(t, snapshot, string(id), time.Second)

	store, err := Open(t.TempDir() + "/history.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	asvc := NewService(store)

	started := time.Now().Add(-time.Second)
	// 重复终态（模拟 UI 重放同一事件）只写入一次。
	rec1, ok1 := RecordForHTTP(terminal, frozenURL, started)
	if !ok1 {
		t.Fatal("终态应映射为审计记录")
	}
	wrote1, err := asvc.RecordOnce(rec1)
	if err != nil || !wrote1 {
		t.Fatalf("首次写入失败: %v %v", wrote1, err)
	}
	rec2, _ := RecordForHTTP(terminal, frozenURL, started)
	wrote2, err := asvc.RecordOnce(rec2)
	if err != nil || wrote2 {
		t.Fatalf("重复终态应跳过: %v %v", wrote2, err)
	}
	recs, total, err := store.Query(Filter{Modules: []Module{ModuleAPI}}, QueryPage{Limit: 10})
	if err != nil || total != 1 || len(recs) != 1 {
		t.Fatalf("应只有一条审计: total=%d", total)
	}
	rec := recs[0]
	// 摘要不含敏感参数、授权头与正文。
	if strings.Contains(rec.Target, secretQuery) || strings.Contains(rec.Target, "?token") {
		t.Fatalf("目标摘要泄漏查询参数: %s", rec.Target)
	}
	if strings.Contains(rec.Target, secretHeader) {
		t.Fatal("目标摘要泄漏授权头")
	}
	if !strings.HasSuffix(rec.Target, "/api/v1/check?(query-omitted)") {
		t.Fatalf("摘要形态: %s", rec.Target)
	}
	if rec.Counts["status"] != 200 || rec.Counts["bytes"] != int64(resp.BodyBytes) {
		t.Fatalf("计数错误: %+v", rec.Counts)
	}
}

func TestRecordForHTTPFailureAndCancelTraceable(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()

	events := core.NewDispatcher()
	svc := httpsvc.NewService(events)
	defer svc.Close()

	store, _ := Open(t.TempDir() + "/history.jsonl")
	defer store.Close()
	asvc := NewService(store)
	started := time.Now()

	// 失败（地址不可达）：Send 同步返回分类错误。
	_, _, err := svc.Send(context.Background(),
		apicfg.FrozenRequest{Method: apicfg.MethodGet, URL: "http://127.0.0.1:1/x"},
		core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrAddress) {
		t.Fatalf("应失败: %v", err)
	}
	// 失败事件由 httpsvc 发布；此处模拟订阅方收到的终态事件。
	recFail, ok := RecordForHTTP(core.Event{
		Kind: core.EventHTTPRequest, ID: "req-fail-1", State: "failed",
		Err: core.NewError(core.ErrAddress, "http.send", "请求无法送达", nil),
	}, "http://127.0.0.1:1/x", started)
	if !ok {
		t.Fatal("失败终态应映射")
	}
	if _, werr := asvc.RecordOnce(recFail); werr != nil {
		t.Fatal(werr)
	}
	if recFail.State != "failed" || recFail.ErrorKind != core.ErrAddress {
		t.Fatalf("失败记录错误: %+v", recFail)
	}

	// 取消。
	ctx, cancel := context.WithCancel(context.Background())
	go cancel()
	_, _, err = svc.Send(ctx,
		apicfg.FrozenRequest{Method: apicfg.MethodGet, URL: slow.URL}, core.Secrets{}, 0)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("应取消: %v", err)
	}
	recCancel, ok := RecordForHTTP(core.Event{
		Kind: core.EventHTTPRequest, ID: "req-cancel-1", State: "canceled",
		Err: core.NewError(core.ErrCanceled, "http.send", "请求已取消", nil),
	}, slow.URL, started)
	if !ok {
		t.Fatal("取消终态应映射")
	}
	if _, werr := asvc.RecordOnce(recCancel); werr != nil {
		t.Fatal(werr)
	}
	recs, total, _ := store.Query(Filter{Modules: []Module{ModuleAPI}}, QueryPage{Limit: 10})
	if total != 2 || len(recs) != 2 {
		t.Fatalf("失败+取消各一条: %d", total)
	}
}

func waitForHTTPTerminal(t *testing.T, got func() []core.Event, id string, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, ev := range got() {
			if ev.ID == id && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
				return ev
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("未收到 %s 终态: %+v", id, got())
	return core.Event{}
}

func TestSanitizeHTTPURLCases(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"https://h/p?token=x", "https://h/p?(query-omitted)"},
		{"https://user:pass@h/p", "https://h/p"},
		{"http://h", "http://h"},
		{"::::", "(url-unparseable)"},
	}
	for _, c := range cases {
		if got := SanitizeHTTPURL(c.raw); got != c.want {
			t.Fatalf("SanitizeHTTPURL(%q)=%q want %q", c.raw, got, c.want)
		}
	}
}
