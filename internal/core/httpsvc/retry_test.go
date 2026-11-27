package httpsvc

// G77 · 显式重试、结果摘要分类与比较契约验证。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestRetryIndependentRequestIDAndSummary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	events, s := fixture(t)
	collect(t, events)

	id1, resp1, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	prev := OutcomeOf(frozen("GET", srv.URL), id1, resp1, nil, 1)
	if prev.Outcome != OutcomeSucceeded || prev.Attempt != 1 || prev.LogicalID != "cfg-1" {
		t.Fatalf("首 发摘要不符: %+v", prev)
	}
	id2, resp2, sum, err := s.SendRetry(context.Background(), prev, frozen("GET", srv.URL), core.Secrets{}, 0, RetryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if id2 == id1 {
		t.Fatal("重试必须生成独立 RequestID")
	}
	if sum == nil || sum.Attempt != 2 || sum.Outcome != OutcomeSucceeded || sum.LogicalID != "cfg-1" {
		t.Fatalf("重试摘要不符: %+v", sum)
	}
	if resp2.RequestID != string(id2) {
		t.Fatal("响应归属应为本次发送")
	}
	if !CanCompare(prev, sum) {
		t.Fatal("同逻辑同环境的两次确定性结果应允许比较")
	}
}

func TestRetryRejectsForeignLogicalID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	_, s := fixture(t)
	prev := &SendSummary{LogicalID: "cfg-other", Attempt: 1}
	_, _, _, err := s.SendRetry(context.Background(), prev, frozen("GET", srv.URL), core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("跨逻辑请求重试应拒绝: %v", err)
	}
}

func TestRetrySideEffectRequiresExplicitConsent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "done")
	}))
	defer srv.Close()
	_, s := fixture(t)

	// 无副作用的 GET：无需确认即可重试。
	if _, _, _, err := s.SendRetry(context.Background(), nil, frozen("GET", srv.URL), core.Secrets{}, 0, RetryOptions{}); err != nil {
		t.Fatalf("GET 重试不应要求确认: %v", err)
	}
	// 副作用 POST：未确认拒绝，零出站。
	_, _, _, err := s.SendRetry(context.Background(), nil, frozen("POST", srv.URL), core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("POST 重试未经确认应拒绝: %v", err)
	}
	// 上次取消 + POST：提示必须包含结果不确定警示（Binding 与冻结内容一致）。
	canceledPrev := &SendSummary{LogicalID: "cfg-1", Outcome: OutcomeCanceled, Attempt: 1, SideEffect: true,
		Binding: frozen("POST", srv.URL).Binding()}
	_, _, _, err = s.SendRetry(context.Background(), canceledPrev, frozen("POST", srv.URL), core.Secrets{}, 0, RetryOptions{})
	if err == nil || !strings.Contains(err.Error(), "结果不确定") {
		t.Fatalf("取消后的副作用重试应携带不确定警示: %v", err)
	}
	// 显式确认后放行。
	_, _, sum, err := s.SendRetry(context.Background(), canceledPrev, frozen("POST", srv.URL), core.Secrets{}, 0, RetryOptions{ConfirmSideEffect: true})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Attempt != 2 || sum.Outcome != OutcomeSucceeded {
		t.Fatalf("确认后的重试摘要不符: %+v", sum)
	}
}

func TestSummaryOutcomeClassification(t *testing.T) {
	// 500：确定性 status-error。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	sum := OutcomeOf(frozen("GET", srv.URL), "req-x", resp, nil, 1)
	if sum.Outcome != OutcomeStatusError || sum.StatusCode != 500 || sum.SideEffect {
		t.Fatalf("500 分类不符: %+v", sum)
	}
	if !CanCompare(sum, sum) {
		t.Fatal("status-error 属确定性结果，应允许比较")
	}

	// 超时：结果不确定。
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer slow.Close()
	tf := frozen("GET", slow.URL)
	tf.TimeoutSec = 1
	start := time.Now()
	_, _, err = s.Send(context.Background(), tf, core.Secrets{}, 0)
	if err == nil || !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("应超时: %v", err)
	}
	tsum := OutcomeOf(tf, "req-y", nil, err, 1)
	if tsum.Outcome != OutcomeTimeout || !tsum.RemoteStateUncertain() {
		t.Fatalf("超时分类不符: %+v", tsum)
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatal("超时未按冻结配置生效")
	}
	if CanCompare(sum, tsum) {
		t.Fatal("超时结果不允许与确定性结果比较")
	}
}

func TestSummaryTruncation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat("A", 100))
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	sum := OutcomeOf(frozen("GET", srv.URL), "req-t", resp, nil, 1)
	if !sum.Truncated || sum.Outcome != OutcomeSucceeded || sum.StatusCode != 200 {
		t.Fatalf("截断摘要不符: %+v", sum)
	}
}

func TestCanCompareRules(t *testing.T) {
	a := &SendSummary{LogicalID: "cfg-1", EnvironmentID: "env-a", Outcome: OutcomeSucceeded}
	b := &SendSummary{LogicalID: "cfg-1", EnvironmentID: "env-a", Outcome: OutcomeSucceeded}
	if !CanCompare(a, b) {
		t.Fatal("同逻辑同环境成功结果应可比较")
	}
	// 换环境：不可比较。
	c := &SendSummary{LogicalID: "cfg-1", EnvironmentID: "env-b", Outcome: OutcomeSucceeded}
	if CanCompare(a, c) {
		t.Fatal("换环境后不可比较")
	}
	// 取消：结果不确定，不可比较。
	d := &SendSummary{LogicalID: "cfg-1", EnvironmentID: "env-a", Outcome: OutcomeCanceled}
	if CanCompare(a, d) || CanCompare(d, d) {
		t.Fatal("取消结果不可比较")
	}
	// 不同逻辑请求：不可比较。
	e := &SendSummary{LogicalID: "cfg-2", EnvironmentID: "env-a", Outcome: OutcomeSucceeded}
	if CanCompare(a, e) {
		t.Fatal("跨逻辑请求不可比较")
	}
}

func TestRapidResendEachRequestExactlyOneTerminal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"n":1}`)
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

	const n = 20
	var wg sync.WaitGroup
	ids := make(chan core.RequestID, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, resp, sum, err := s.SendRetry(context.Background(), nil, frozen("GET", srv.URL), core.Secrets{}, 0, RetryOptions{})
			if err != nil || sum.Outcome != OutcomeSucceeded {
				t.Errorf("并发发送失败: %v", err)
				return
			}
			ids <- core.RequestID(resp.RequestID)
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]int{}
	for id := range ids {
		seen[string(id)]++
	}
	if len(seen) != n {
		t.Fatalf("并发重试应产生 %d 个独立身份，实际 %d", n, len(seen))
	}
	// 每个 RequestID 恰有一次终态，且阶段/响应归属本次发送。
	terminals := map[string]int{}
	for _, ev := range snapshot() {
		switch ev.State {
		case "succeeded", "failed", "canceled":
			terminals[ev.ID]++
			if p, ok := ev.Payload.(*Response); ok && p.RequestID != ev.ID {
				t.Fatalf("响应归属串扰: %s vs %s", p.RequestID, ev.ID)
			}
		}
	}
	for id, cnt := range terminals {
		if cnt != 1 {
			t.Fatalf("请求 %s 终态数 %d ≠ 1", id, cnt)
		}
	}
	if len(terminals) != n {
		t.Fatalf("终态请求数 %d ≠ %d", len(terminals), n)
	}
	s.Close() // 全部任务退出，无泄漏等待
}

func TestCancelThenRetryWithLateResponse(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		io.WriteString(w, "late-response")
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

	type sendRes struct {
		id  core.RequestID
		err error
	}
	resCh := make(chan sendRes, 1)
	go func() {
		id, _, err := s.Send(context.Background(), frozen("POST", srv.URL), core.Secrets{}, 0)
		resCh <- sendRes{id, err}
	}()
	// 等待 sending 事件出现后取消。
	var firstID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, ev := range snapshot() {
			if ev.State == "sending" {
				firstID = ev.ID
			}
		}
		if firstID != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if firstID == "" {
		t.Fatal("未捕获 sending 事件")
	}
	s.Cancel(firstID)
	close(release) // 旧响应迟到：不得为已取消请求产生第二个终态
	res := <-resCh
	if res.err == nil || !core.IsKind(res.err, core.ErrCanceled) || res.id != core.RequestID(firstID) {
		t.Fatalf("取消结果不符: id=%s err=%v", res.id, res.err)
	}
	terminals := 0
	state := ""
	for _, ev := range snapshot() {
		if ev.ID == firstID {
			switch ev.State {
			case "succeeded", "failed", "canceled":
				terminals++
				state = ev.State
			}
		}
	}
	time.Sleep(100 * time.Millisecond) // 迟到响应窗口
	for _, ev := range snapshot() {
		if ev.ID == firstID && ev.State == "succeeded" {
			t.Fatal("迟到响应不得覆盖取消终态")
		}
	}
	if terminals != 1 || state != "canceled" {
		t.Fatalf("终态应恰为一次取消: %d/%s", terminals, state)
	}

	// 取消后立即重试（POST 需显式确认；上次结果不确定）。
	prev := OutcomeOf(frozen("POST", srv.URL), res.id, nil, res.err, 1)
	id2, resp2, sum, err := s.SendRetry(context.Background(), prev, frozen("POST", srv.URL), core.Secrets{}, 0, RetryOptions{ConfirmSideEffect: true})
	if err != nil {
		t.Fatalf("取消后重试失败: %v", err)
	}
	if id2 == res.id || sum.Attempt != 2 || sum.Outcome != OutcomeSucceeded || resp2.BodyPreview != "late-response" {
		t.Fatalf("重试结果不符: %+v", sum)
	}
	if !CanCompare(prev, sum) {
		t.Log("取消结果与成功结果不可比较（符合契约）")
	}
}

func TestRetryKeepsOutboundGate(t *testing.T) {
	_, s := fixture(t)
	// 携带受保护值 + 非 HTTPS 非回环：出站门禁在重试路径同样拒绝（零出站）。
	gf := frozen("GET", "http://api.example.com/v1/data", apicfg.Header{Key: "Authorization", Value: "Bearer tok-secret", Secret: true})
	_, _, _, err := s.SendRetry(context.Background(), nil, gf, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("重试应沿用出站门禁: %v", err)
	}
}

func TestConnectionInterruptClassifiedAsFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("无法劫持连接")
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			t.Fatal(err)
		}
		conn.Close() // 中断：无响应直接断开
	}))
	defer srv.Close()
	_, s := fixture(t)
	_, _, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err == nil {
		t.Fatal("连接中断应报错")
	}
	sum := OutcomeOf(frozen("GET", srv.URL), "req-z", nil, err, 1)
	if sum.Outcome != OutcomeFailed || !sum.RemoteStateUncertain() {
		t.Fatalf("连接中断分类不符: %+v", sum)
	}
}

func TestCloseRejectsRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	_, s := fixture(t)
	s.Close()
	_, _, _, err := s.SendRetry(context.Background(), nil, frozen("GET", srv.URL), core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后重试应拒绝: %v", err)
	}
}

// G80 · 重试必须绑定原始发送的冻结内容（换环境/目标/方法/头/正文拒绝，零出站）。

func TestRetryBindingRejectsChangedContent(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, "hit")
	}))
	defer srv.Close()

	_, s := fixture(t)
	original := frozen("GET", srv.URL+"/v1")
	original.Headers = []apicfg.Header{{Key: "X-Trace", Value: "t1"}}
	original.Body = ""
	id, resp, err := s.Send(context.Background(), original, core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	prev := OutcomeOf(original, id, resp, nil, 1)
	before := hits.Load()

	// 换环境。
	envChanged := frozen("GET", srv.URL+"/v1")
	envChanged.EnvironmentID = "env-b"
	_, _, _, err = s.SendRetry(context.Background(), prev, envChanged, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("换环境重试应拒绝: %v", err)
	}
	// 换解析后目标。
	urlChanged := frozen("GET", srv.URL+"/v2")
	_, _, _, err = s.SendRetry(context.Background(), prev, urlChanged, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("换目标重试应拒绝: %v", err)
	}
	// 换方法。
	methodChanged := frozen("POST", srv.URL+"/v1")
	_, _, _, err = s.SendRetry(context.Background(), prev, methodChanged, core.Secrets{}, 0, RetryOptions{ConfirmSideEffect: true})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("换方法重试应拒绝: %v", err)
	}
	// 换头。
	headerChanged := frozen("GET", srv.URL+"/v1")
	headerChanged.Headers = []apicfg.Header{{Key: "X-Trace", Value: "t2"}}
	_, _, _, err = s.SendRetry(context.Background(), prev, headerChanged, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("换头重试应拒绝: %v", err)
	}
	// 换正文。
	bodyChanged := frozen("GET", srv.URL+"/v1")
	bodyChanged.Headers = []apicfg.Header{{Key: "X-Trace", Value: "t1"}}
	bodyChanged.Body = `{"changed":true}`
	_, _, _, err = s.SendRetry(context.Background(), prev, bodyChanged, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("换正文重试应拒绝: %v", err)
	}
	if hits.Load() != before {
		t.Fatalf("被拒绝的重试必须零出站: before=%d after=%d", before, hits.Load())
	}

	// 原始内容原样重冻结：绑定一致，重试成功并产生独立 RequestID。
	refrozen := frozen("GET", srv.URL+"/v1")
	refrozen.Headers = []apicfg.Header{{Key: "X-Trace", Value: "t1"}}
	id2, _, sum, err := s.SendRetry(context.Background(), prev, refrozen, core.Secrets{}, 0, RetryOptions{})
	if err != nil {
		t.Fatalf("原样重试应成功: %v", err)
	}
	if id2 == id || sum.Attempt != 2 || sum.Binding != prev.Binding {
		t.Fatalf("原样重试结果不符: %+v", sum)
	}
}

func TestRetryBindingDetectsSecretSourceRelocation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	a := frozen("GET", srv.URL)
	a.SecretSources = []apicfg.SecretSource{{Key: "token", Location: apicfg.LocURLQuery}}
	b := frozen("GET", srv.URL)
	b.SecretSources = []apicfg.SecretSource{{Key: "token", Location: apicfg.LocHeader, Name: "X-Token"}}
	if a.Binding() == b.Binding() {
		t.Fatal("受保护变量换位应改变绑定摘要")
	}
	if a.Binding() == "" {
		t.Fatal("绑定摘要不得为空")
	}
}


// G82 · 携带上次摘要的重试必须携带 Binding：缺失即拒绝（同一内容也不放行），零出站。
func TestRetryRejectsMissingBinding(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, "hit")
	}))
	defer srv.Close()

	_, s := fixture(t)
	original := frozen("GET", srv.URL+"/v1")
	id, resp, err := s.Send(context.Background(), original, core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	prev := OutcomeOf(original, id, resp, nil, 1)
	before := hits.Load()

	// 缺失 Binding + 换 URL：拒绝，零出站。
	noBinding := *prev
	noBinding.Binding = ""
	changed := frozen("GET", srv.URL+"/v2")
	_, _, _, err = s.SendRetry(context.Background(), &noBinding, changed, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) || !strings.Contains(err.Error(), "缺少内容绑定") {
		t.Fatalf("缺失 Binding 应明确拒绝: %v", err)
	}
	// 缺失 Binding + 同一内容：同样拒绝（无降级路径）。
	_, _, _, err = s.SendRetry(context.Background(), &noBinding, original, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("缺失 Binding 对同内容也应拒绝: %v", err)
	}
	// 换环境（Binding 完整）：仍然拒绝。
	envChanged := frozen("GET", srv.URL+"/v1")
	envChanged.EnvironmentID = "env-b"
	_, _, _, err = s.SendRetry(context.Background(), prev, envChanged, core.Secrets{}, 0, RetryOptions{})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("换环境应拒绝: %v", err)
	}
	if hits.Load() != before {
		t.Fatalf("被拒绝的重试必须零出站: before=%d after=%d", before, hits.Load())
	}
	// 合法重试（原内容 + Binding 完整）：成功并生成独立 RequestID。
	id2, _, sum, err := s.SendRetry(context.Background(), prev, original, core.Secrets{}, 0, RetryOptions{})
	if err != nil {
		t.Fatalf("合法重试应成功: %v", err)
	}
	if id2 == id || sum.Attempt != 2 || sum.Binding != prev.Binding {
		t.Fatalf("合法重试结果不符: %+v", sum)
	}
	if hits.Load() != before+1 {
		t.Fatalf("合法重试应恰好出站一次: %d -> %d", before, hits.Load())
	}
}
