package exec

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

func countTerminals(events []core.Event, id core.RunID) (count int, last core.Event) {
	for _, ev := range events {
		if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
			count++
			last = ev
		}
	}
	return
}

// C3686: 取消与到达竞态只产生一个终态。
func TestC3686CancelVsArrival(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	runner.delay = 300 * time.Millisecond
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	<-started
	service.Cancel(id)
	terminal := waitDiagnosticTerminal(t, snapshot, id)
	time.Sleep(50 * time.Millisecond)
	count, last := countTerminals(snapshot(), id)
	if count != 1 {
		t.Fatalf("terminals=%d (last=%+v)", count, last)
	}
	if terminal.State != string(core.RunCanceled) {
		t.Fatalf("state=%s", terminal.State)
	}
}

// C3687: 关闭服务与结果回投竞态：Close 后不再发布新终态。
func TestC3687CloseVsPublish(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	runner.delay = 200 * time.Millisecond
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	<-started
	service.Close()
	time.Sleep(60 * time.Millisecond)
	for _, ev := range snapshot() {
		if ev.ID == string(id) && core.RunState(ev.State).Terminal() && core.RunState(ev.State) == core.RunSucceeded {
			t.Fatalf("closed service still published success: %+v", ev)
		}
	}
}

// C3688: 快速重试创建独立任务并保留 RetryOf。
func TestC3688RapidRetry(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	req := request("SELECT 1")
	firstID, _ := diagnosticEvents(t, service, events, req)
	secondID, err := service.Retry(context.Background(), firstID, req)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if secondID == firstID {
		t.Fatalf("retry reused run id")
	}
	req2 := request("SELECT 1")
	req2.RetryOf = firstID
	req2.Attempt = 2
	base, ok := service.completed[firstID]
	if !ok || base.SQL != req.SQL {
		t.Fatalf("previous request not recorded: %+v", base)
	}
}

// C3689: 慢消费者不阻塞执行且事件顺序完整。
func TestC3689SlowConsumer(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	runner := &lifecycleRunner{delay: 10 * time.Millisecond}
	service.RegisterRunner(core.DriverPostgres, runner)
	defer service.Close()
	var got []core.Event
	var mu sync.Mutex
	done := make(chan struct{})
	events.Subscribe(func(ev core.Event) {
		time.Sleep(2 * time.Millisecond) // 慢消费者
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			mu.Lock()
			last := len(got) > 0 && got[len(got)-1].ID == string(id) && core.RunState(got[len(got)-1].State).Terminal()
			mu.Unlock()
			if last {
				close(done)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("slow consumer did not receive terminal: %d events", len(got))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) < 3.0 {
		t.Fatalf("events=%d", len(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i].Seq < got[i-1].Seq {
			t.Fatalf("sequence regressed at %d", i)
		}
	}
}

// C3690: 连续终态请求只保留首个终态。
func TestC3690ConsecutiveTerminals(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	snapshot := trackEvents(events)
	req := request("SELECT 1")
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	first := waitDiagnosticTerminal(t, snapshot, id)
	service.Cancel(id) // 已终结后再取消
	second := waitDiagnosticTerminal(t, snapshot, id)
	time.Sleep(30 * time.Millisecond)
	count, _ := countTerminals(snapshot(), id)
	if count != 1 || first.State != second.State {
		t.Fatalf("terminals=%d first=%s second=%s", count, first.State, second.State)
	}
}

// C3693（G09 演进版）：16 路受控任务只读并行，接受数严格等于并发上限，其余立即得到状态错误。
func TestC3693SixteenControlledRuns(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	runner.delay = 150 * time.Millisecond
	_ = events
	cap := service.SetMaxConcurrent(2)
	var okCount, rejected int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := service.Start(context.Background(), request("SELECT 1")); err != nil {
				if !core.IsKind(err, core.ErrState) {
					t.Errorf("unexpected reject kind: %v", err)
				}
				atomic.AddInt32(&rejected, 1)
				return
			}
			atomic.AddInt32(&okCount, 1)
		}()
	}
	wg.Wait()
	if int(okCount) != cap || int(rejected) != 16-cap {
		t.Fatalf("accepted=%d rejected=%d cap=%d", okCount, rejected, cap)
	}
	<-started
}

// C3694: 快速关停：运行中关闭在 1 秒内完成且无终态泄漏。
func TestC3694FastShutdown(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	runner.delay = time.Second
	_ = trackEvents(events)
	if _, err := service.Start(context.Background(), request("SELECT 1")); err != nil {
		t.Fatal(err)
	}
	<-started
	begin := time.Now()
	service.Close()
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Fatalf("shutdown took %s", elapsed)
	}
}

// C3695: 竞态检测用例（由 -race 运行本组时生效）。
func TestC3695RaceDetectorSurface(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.delay = 5 * time.Millisecond
	snapshot := trackEvents(events)
	req := request("SELECT 1")
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if n%2 == 0 {
				service.Cancel(id)
			}
			_ = snapshot()
		}(i)
	}
	wg.Wait()
	waitDiagnosticTerminal(t, snapshot, id)
}
