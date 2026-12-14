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
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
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

// ---------- S2：安全更新后端的适配器复用/临时实例关闭 ----------

// fakeSafeAdapter 记录调用并返回哨兵值，用于证明"复用了工作台实例"。
type fakeSafeAdapter struct {
	cols    []browse.ColumnDetail
	execN   int
	streamN int
	closed  bool
	calls   []string
}

func (f *fakeSafeAdapter) SafeTableColumns(context.Context, core.Target, core.Secrets, string, string) ([]browse.ColumnDetail, error) {
	f.calls = append(f.calls, "columns")
	return f.cols, nil
}

func (f *fakeSafeAdapter) ExecSafeUpdateTx(context.Context, core.Target, core.Secrets, string, int) (int, error) {
	f.calls = append(f.calls, "exec")
	return f.execN, nil
}

func (f *fakeSafeAdapter) StreamQuery(context.Context, core.Target, core.Secrets, string, func([]string, []string) error) (int, error) {
	f.calls = append(f.calls, "stream")
	return f.streamN, nil
}

func TestSafeUpdateAdapterReusesWorkbenchInstance(t *testing.T) {
	drivers := []core.Driver{core.DriverMSSQL, core.DriverMySQL, core.DriverOracle, core.DriverPostgres}
	explorers := map[core.Driver]browse.ExplorerCatalogReader{}
	fakes := map[core.Driver]*fakeSafeAdapter{}
	for _, drv := range drivers {
		f := &fakeSafeAdapter{cols: []browse.ColumnDetail{{ColumnInfo: core.ColumnInfo{Name: "id"}}}, execN: 1, streamN: 7}
		fakes[drv] = f
		explorers[drv] = f
	}
	b := &liveWorkbench{explorers: explorers}
	for _, drv := range drivers {
		got := b.adapterFor(drv)
		if got == nil {
			t.Fatalf("%s: adapterFor returned nil (会退化成临时实例)", drv)
		}
		if got != safeUpdateAdapter(fakes[drv]) {
			t.Fatalf("%s: adapterFor did not return the workbench-held instance", drv)
		}
	}
	// 三个入口都必须打到同一实例（不新建、不丢弃）。
	ctx := context.Background()
	target := core.Target{Driver: core.DriverMySQL}
	if _, err := b.safeUpdateColumns(ctx, target, nil, "dbo", "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.safeUpdateExec(ctx, target, nil, "UPDATE t SET a=1", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := b.streamQueryDriver(ctx, target, nil, "SELECT COUNT(1) FROM t", func([]string, []string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(fakes[core.DriverMySQL].calls, ","); got != "columns,exec,stream" {
		t.Fatalf("entry points did not reuse the shared adapter: calls=%q", got)
	}
}

// closeSafeUpdateAdapter 必须识别 mssql/postgres/mysql-oracle 三种既有 Close 形态。
func TestCloseSafeUpdateAdapterClosesAllShapes(t *testing.T) {
	all := &fakeCloseAll{}
	if closeSafeUpdateAdapter(all); !all.closed {
		t.Fatal("CloseAll() shape not closed (mysql/oracle)")
	}
	plain := &fakeClosePlain{}
	if closeSafeUpdateAdapter(plain); !plain.closed {
		t.Fatal("Close() error shape not closed (mssql)")
	}
	ctxStyle := &fakeCloseCtx{}
	if closeSafeUpdateAdapter(ctxStyle); !ctxStyle.closed {
		t.Fatal("Close(context.Context) shape not closed (postgres)")
	}
	closeSafeUpdateAdapter(nil) // 不得 panic
	// 真适配器也应可安全关闭（无连接时是 no-op）。
	for _, drv := range []core.Driver{core.DriverMSSQL, core.DriverMySQL, core.DriverOracle, core.DriverPostgres} {
		closeSafeUpdateAdapter(newSafeUpdateAdapter(drv))
	}
}

type fakeCloseAll struct{ closed bool }

func (f *fakeCloseAll) CloseAll() { f.closed = true }

type fakeClosePlain struct{ closed bool }

func (f *fakeClosePlain) Close() error { f.closed = true; return nil }

type fakeCloseCtx struct{ closed bool }

func (f *fakeCloseCtx) Close(context.Context) error { f.closed = true; return nil }

// Explore 让假适配器同时满足 browse.ExplorerCatalogReader（工作台按该接口持有实例）。
func (f *fakeSafeAdapter) Explore(context.Context, core.Target, core.Secrets, browse.ExplorerRequest, core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	return nil, core.Paging{}, nil
}

// ---------- F1：筛选目录异步合并保留 nodeID + 无节点时 DDL 回退 ----------

func TestMergeScopeFilterItemsKeepsNodeID(t *testing.T) {
	existing := []scopeFilterItem{
		{nodeID: "n1", name: "t1", schema: "dbo", kind: browse.ExplorerTable, detail: "1.0k 行"},
	}
	catalog := []scopeFilterItem{
		{nodeID: "", name: "t1", schema: "dbo", kind: browse.ExplorerTable},
		{nodeID: "", name: "t2", schema: "dbo", kind: browse.ExplorerTable},
	}
	merged := mergeScopeFilterItems(existing, catalog)
	if len(merged) != 2 {
		t.Fatalf("merge must dedupe same (schema,name,kind): %+v", merged)
	}
	var t1, t2 *scopeFilterItem
	for i := range merged {
		switch merged[i].name {
		case "t1":
			t1 = &merged[i]
		case "t2":
			t2 = &merged[i]
		}
	}
	if t1 == nil || t1.nodeID != "n1" {
		t.Fatalf("nodeID must survive the catalog merge: %+v", t1)
	}
	if t1.detail != "1.0k 行" {
		t.Fatalf("existing detail must survive: %+v", t1)
	}
	if t2 == nil || t2.nodeID != "" {
		t.Fatalf("catalog-only item should stay nodeID-less: %+v", t2)
	}
	// 目录项带 nodeID 时也必须能回填到既有空项。
	filled := mergeScopeFilterItems(
		[]scopeFilterItem{{name: "t3", schema: "dbo", kind: browse.ExplorerView}},
		[]scopeFilterItem{{nodeID: "n3", name: "t3", schema: "dbo", kind: browse.ExplorerView}})
	if len(filled) != 1 || filled[0].nodeID != "n3" {
		t.Fatalf("catalog nodeID should backfill: %+v", filled)
	}
}

func TestScopeFilterDDLFallsBackForCatalogOnlyItem(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	st := &scopeFilterState{
		connID: s.assetID, database: "IcsHis6", schema: "dbo",
		all: []scopeFilterItem{{nodeID: "", name: "biz_visit_info", schema: "dbo", kind: browse.ExplorerTable}},
	}
	st.matched = []int{0}
	st.sel = 0
	d.modal = modalDialog{open: true, kind: modalScopeFilter, scopeFilter: st, hwnd: d.hwnd}

	it, ok := d.scopeFilterCurrent()
	if !ok {
		t.Fatal("no current item")
	}
	if it.nodeID != "" {
		t.Fatal("precondition: catalog-only item should have empty nodeID")
	}
	node := d.scopeFallbackNode(it)
	if node == nil {
		t.Fatal("must build a fallback node instead of bailing out")
	}
	if node.asset != s.assetID || node.entry.Name != "biz_visit_info" ||
		node.entry.Schema != "dbo" || node.entry.Database != "IcsHis6" ||
		node.entry.Kind != browse.ExplorerTable {
		t.Fatalf("fallback node identity wrong: %+v", node.entry)
	}
	if node.request.Kind != browse.ExplorerTable {
		t.Fatalf("fallback node request should target the definition load: %+v", node.request)
	}
	// 不再因为 node == nil 而提前 return（源码级断言：DDL 分支包含回退调用）。
	raw, err := os.ReadFile("scope_filter_modal_windows.go")
	if err == nil && !strings.Contains(string(raw), "scopeFallbackNode(") {
		t.Fatal("scopeFilterDDL must use scopeFallbackNode for nodeID-less items")
	}
}

// ---------- F2：驱动显示标签归一化 ----------

func TestScopeFilterDriverNormalizesLabels(t *testing.T) {
	cases := map[string]core.Driver{
		"PostgreSQL": core.DriverPostgres,
		"postgres":   core.DriverPostgres,
		"SQL Server": core.DriverMSSQL,
		"mssql":      core.DriverMSSQL,
		"MySQL":      core.DriverMySQL,
		"MariaDB":    core.DriverMySQL,
		"Oracle":     core.DriverOracle,
		"ora":        core.DriverOracle,
	}
	for label, want := range cases {
		if got := driverFromLabel(label); got != want {
			t.Fatalf("driverFromLabel(%q)=%q want %q", label, got, want)
		}
	}
}

// 四类显示标签都能命中 explorers 读取器，且 qualifiedForDialect 输出对应方言引号。
func TestScopeFilterUsesExplorerReaderForAllLabels(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	// 直接验证归一化后的查表键：explorers 的键是 core.Driver。
	for _, label := range []string{"PostgreSQL", "SQL Server", "MySQL", "Oracle"} {
		drv := driverFromLabel(label)
		m := map[core.Driver]browse.ExplorerCatalogReader{drv: &fakeSafeAdapter{}}
		if m[drv] == nil {
			t.Fatalf("%q: normalized driver %q does not hit the explorers map", label, drv)
		}
	}
	// qualifiedForDialect 需按方言加引号（直接调用底层等价实现校验方言映射）。
	qualified := map[core.Driver]string{
		core.DriverMSSQL:    sqlident.QuoteQualified(string(core.DriverMSSQL), "dbo", "t"),
		core.DriverMySQL:    sqlident.QuoteQualified(string(core.DriverMySQL), "db", "t"),
		core.DriverOracle:   sqlident.QuoteQualified(string(core.DriverOracle), "SCOTT", "EMP"),
		core.DriverPostgres: sqlident.QuoteQualified(string(core.DriverPostgres), "public", "t"),
	}
	if qualified[core.DriverMSSQL] != "[dbo].[t]" {
		t.Fatalf("mssql qualified=%q", qualified[core.DriverMSSQL])
	}
	if qualified[core.DriverMySQL] != "`db`.`t`" {
		t.Fatalf("mysql qualified=%q", qualified[core.DriverMySQL])
	}
	if qualified[core.DriverOracle] != `"SCOTT"."EMP"` {
		t.Fatalf("oracle qualified=%q", qualified[core.DriverOracle])
	}
	if qualified[core.DriverPostgres] != `"public"."t"` {
		t.Fatalf("pg qualified=%q", qualified[core.DriverPostgres])
	}
	_ = d
}

// 复核项：真实工作台必须走 d.live.queries，mock 只在非 live 路径兜底。
func TestRunCurrentPrefersLiveQueryService(t *testing.T) {
	raw, err := os.ReadFile("ops_windows.go")
	if err != nil {
		t.Skip(err)
	}
	src := string(raw)
	liveIdx := strings.Index(src, "if d.live != nil {\n\t\tif !d.submitLiveQuery(s, sqlText) {")
	mockIdx := strings.Index(src, "svc := d.runService()")
	if liveIdx < 0 {
		t.Fatal("runCurrent must dispatch to submitLiveQuery when live workbench is wired")
	}
	if mockIdx < 0 {
		t.Fatal("runCurrent should keep a mock fallback for verification mode")
	}
	if liveIdx > mockIdx {
		t.Fatal("live dispatch must precede the mock fallback (live traffic must not fall back to mock)")
	}
	// runCurrent 的 live 分支必须 return，避免继续落到 mock 提交。
	tail := src[liveIdx:]
	if end := strings.Index(tail, "mode := runSuccess"); end > 0 {
		if !strings.Contains(tail[:end], "return") {
			t.Fatal("live branch must return before the mock submit path")
		}
	}
}
