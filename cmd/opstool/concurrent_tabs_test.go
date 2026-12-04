package main

// concurrent_tabs_test.go · 任务 4 首轮验收：有上限的跨标签只读并发。
//
// 覆盖四条验收：
//  1. 两个标签可并行执行只读查询；
//  2. 取消标签 A 不影响标签 B 正常完成；
//  3. 关闭标签后，迟到的查询结果/事件不会写回或触发 panic；
//  4. 同一标签最多只能运行一条查询（重复触发被明确拦截）。

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// gatedQueryService 是可精确控制的 queryService 测试替身：
// 每次 Submit 记录并发峰值，并阻塞到 release（或 ctx 取消）。
type gatedQueryService struct {
	mu       sync.Mutex
	inflight map[string]chan struct{} // runID -> release
	cancels  map[string]context.CancelFunc
	peak     int
	started  chan string
	submits  int
	seq      int
}

func newGatedQueryService() *gatedQueryService {
	return &gatedQueryService{
		inflight: map[string]chan struct{}{},
		cancels:  map[string]context.CancelFunc{},
		started:  make(chan string, 16),
	}
}

func (g *gatedQueryService) Submit(parent context.Context, req runRequest, emit func(runEvent)) string {
	ctx, cancel := context.WithCancel(parent)
	g.mu.Lock()
	g.seq++
	runID := req.assetID + "-run" + itoaSafeRepair(g.seq)
	release := make(chan struct{})
	g.inflight[runID] = release
	g.cancels[runID] = cancel
	g.submits++
	if n := len(g.inflight); n > g.peak {
		g.peak = n
	}
	g.mu.Unlock()

	emit(runEvent{sessionID: req.sessionID, runID: runID, kind: evtStatus, status: statusRunning})
	select {
	case g.started <- runID:
	default:
	}
	go func() {
		defer func() {
			cancel()
			g.mu.Lock()
			delete(g.inflight, runID)
			delete(g.cancels, runID)
			g.mu.Unlock()
		}()
		select {
		case <-ctx.Done():
			emit(runEvent{sessionID: req.sessionID, runID: runID, kind: evtResult,
				status: statusCanceled, message: "已取消本次查询"})
		case <-release:
			emit(runEvent{sessionID: req.sessionID, runID: runID, kind: evtResult,
				status: statusDone, result: &resultSnapshot{
					runID: runID, assetID: req.assetID, source: req.assetID,
					columns: []column{{key: "one", label: "one"}},
					rows:    []cellRow{{"one": "1"}}, eivedRows: 1,
					status: statusDone, completedAt: time.Now(),
				}})
		}
	}()
	return runID
}

func (g *gatedQueryService) Cancel(runID string) {
	g.mu.Lock()
	cancel := g.cancels[runID]
	g.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (g *gatedQueryService) releaseAll() {
	g.mu.Lock()
	chans := make([]chan struct{}, 0, len(g.inflight))
	for _, ch := range g.inflight {
		chans = append(chans, ch)
	}
	g.mu.Unlock()
	for _, ch := range chans {
		close(ch)
	}
}

func (g *gatedQueryService) currentPeak() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.peak
}

// tabsConcurrencyFixture 建两个可运行标签，并注入 gated 服务。
func tabsConcurrencyFixture(t *testing.T) (*nativeWindow, *gatedQueryService, []*session) {
	t.Helper()
	d, _, _ := completionTestWindow(t) // 提供 editorLib，便于关闭标签时重建面板
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	g := newGatedQueryService()
	d.querySvc = g
	a := &session{id: 101, name: "A.sql", text: "SELECT 1", assetID: "a1", view: defaultView()}
	b := &session{id: 102, name: "B.sql", text: "SELECT 2", assetID: "b1", view: defaultView()}
	d.app.sessions = []*session{a, b}
	d.app.active = 0
	return d, g, []*session{a, b}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

// ① 两个标签可并行执行只读查询。
func TestTwoTabsRunReadOnlyInParallel(t *testing.T) {
	d, g, tabs := tabsConcurrencyFixture(t)
	d.runCurrent()   // A
	d.app.active = 1 // 切到标签 B（无需创建编辑器面板）
	d.runCurrent()   // B

	if !tabs[0].running || !tabs[1].running {
		t.Fatalf("both tabs should be running: a=%v b=%v", tabs[0].running, tabs[1].running)
	}
	if peak := g.currentPeak(); peak < 2 {
		t.Fatalf("expected 2 concurrent runs, peak=%d", peak)
	}
	g.releaseAll()
	waitFor(t, "both tabs finished", func() bool {
		return !tabs[0].running && !tabs[1].running
	})
	if tabs[0].result == nil || tabs[1].result == nil {
		t.Fatal("both tabs should have results")
	}
}

// ④ 同一标签最多一条查询：重复触发被拦截。
func TestSameTabRejectsSecondRun(t *testing.T) {
	d, g, tabs := tabsConcurrencyFixture(t)
	d.runCurrent()
	firstRun := tabs[0].runID
	if firstRun == "" {
		t.Fatal("first run not assigned")
	}
	d.clearToast()
	d.runCurrent() // 同标签重复触发
	if tabs[0].runID != firstRun {
		t.Fatalf("second trigger must not replace run: %q -> %q", firstRun, tabs[0].runID)
	}
	if g.submits != 1 {
		t.Fatalf("duplicate trigger submitted %d runs, want 1", g.submits)
	}
	if d.app.toast == "" {
		t.Fatal("duplicate trigger should toast a clear reason")
	}
	g.releaseAll()
	waitFor(t, "tab finished", func() bool { return !tabs[0].running })
}

// ② 取消 A 不影响 B。
func TestCancelTabADoesNotAffectTabB(t *testing.T) {
	d, g, tabs := tabsConcurrencyFixture(t)
	d.runCurrent()
	d.app.active = 1
	d.runCurrent()
	runA := tabs[0].runID
	runB := tabs[1].runID

	d.cancelRun(tabs[0]) // 取消 A
	waitFor(t, "A canceled", func() bool {
		return tabs[0].status == statusCanceled
	})
	if tabs[1].status == statusCanceled || !tabs[1].running {
		t.Fatalf("B must keep running: status=%v running=%v", tabs[1].status, tabs[1].running)
	}

	// 只释放 B：A 必须保持取消态，B 正常完成。
	g.mu.Lock()
	releaseB := g.inflight[runB]
	g.mu.Unlock()
	if releaseB == nil {
		t.Fatal("B run missing")
	}
	close(releaseB)
	waitFor(t, "B done", func() bool {
		return tabs[1].status == statusDone && !tabs[1].running
	})
	if tabs[0].status != statusCanceled {
		t.Fatalf("A must stay canceled, got %v", tabs[0].status)
	}
	_ = runA
}

// ③ 关闭标签后，迟到结果/事件不得写回或 panic。
func TestClosedTabDropsLateEvents(t *testing.T) {
	d, g, tabs := tabsConcurrencyFixture(t)
	d.runCurrent() // A
	d.app.active = 1
	d.runCurrent() // B
	d.app.active = 0
	runA := tabs[0].runID
	runB := tabs[1].runID
	if runA == "" || runB == "" {
		t.Fatal("runs not assigned")
	}
	// 关闭标签 A（运行中）：应先中止其运行并解绑 runID。
	d.removeQuerySession(0)
	if len(d.app.sessions) != 1 || d.app.sessions[0].id != 102 {
		t.Fatalf("close removed wrong tab: %+v", d.app.sessions)
	}
	// 迟到的 A 事件（成功/失败都试一遍）必须被丢弃且不 panic。
	for _, st := range []status{statusDone, statusFailed, statusCanceled} {
		d.onRunEvent(runEvent{sessionID: 101, runID: runA, kind: evtResult, status: st,
			result: &resultSnapshot{runID: runA, status: st, eivedRows: 9}})
	}
	// B 不受影响，仍可正常完成并写回。
	g.mu.Lock()
	if releaseB := g.inflight[runB]; releaseB != nil {
		close(releaseB)
	}
	g.mu.Unlock()
	waitFor(t, "B done", func() bool { return !tabs[1].running })
	if tabs[1].result == nil {
		t.Fatal("B result should be written back")
	}
	if tabs[1].result.eivedRows == 9 {
		t.Fatal("late A result leaked into B")
	}
	// A 已不在会话表中，事件不产生任何副作用。
	for _, s := range d.app.sessions {
		if s.id == 101 {
			t.Fatal("closed tab resurrected")
		}
	}
}
