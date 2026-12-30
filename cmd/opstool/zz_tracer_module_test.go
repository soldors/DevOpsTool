package main

// zz_tracer_module_test.go · 追踪模块 UI 与交互回归（几何 0px 跳动 / 多开切换 /
// 反踩坑 / 端到端联动 / GDI 零泄漏）。

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
)

// fakeTracerEngine 是 tracerSessionEngine 的测试替身（可按批次喂事件）。
type fakeTracerEngine struct {
	batches [][]tracer.TraceEvent
	idx     int
	mode    tracer.Mode
	notice  string
	started int
	stopped int
}

func (f *fakeTracerEngine) Start(ctx context.Context) error { f.started++; return nil }
func (f *fakeTracerEngine) Stop(ctx context.Context) error  { f.stopped++; return nil }
func (f *fakeTracerEngine) Mode() tracer.Mode               { return f.mode }
func (f *fakeTracerEngine) Notice() string                  { return f.notice }
func (f *fakeTracerEngine) Poll(ctx context.Context) ([]tracer.TraceEvent, error) {
	if f.idx >= len(f.batches) {
		return nil, nil
	}
	b := f.batches[f.idx]
	f.idx++
	return b, nil
}

func tracerTestWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleTrace
	d.app.tracer = newTracerState()
	d.app.tracer.enabled = true
	d.app.assets = []asset{
		{id: "ms1", name: "orders-ms", driver: "SQL Server", host: "10.0.0.1", port: "1433", db: "Orders", kind: moduleSQL},
		{id: "or1", name: "hr-ora", driver: "Oracle", host: "10.0.0.2", port: "1521", db: "ORCL", kind: moduleSQL},
		{id: "pg1", name: "pg", driver: "PostgreSQL", host: "10.0.0.3", port: "5432", db: "pg", kind: moduleSQL},
	}
	return d
}

func tracerHits(d *nativeWindow) map[string]int {
	out := map[string]int{}
	for _, h := range d.hits.regions {
		out[h.action.kind]++
	}
	return out
}

func msEvent(spid int64, dur float64, sql string) tracer.TraceEvent {
	return tracer.TraceEvent{
		ID: "e" + itoa64(spid), Engine: tracer.EngineMSSQL, Kind: tracer.KindBatch,
		At: time.Now(), DurationMS: dur, CPUMS: dur / 2, LogicalReads: 100,
		Database: "Orders", SPID: spid, SessionID: itoa64(spid), SQL: sql,
		AppName: "WardApp.exe", Login: "sa", Fingerprint: tracer.Normalize(sql),
	}
}

// TestTracerLayoutZeroJump 追踪模块贴边无外框，侧栏宽度与 SQL/API/SSH 完全一致。
func TestTracerLayoutZeroJump(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		for _, dark := range []bool{false, true} {
			d := tracerTestWindow(t)
			d.dpi = dpi
			d.app.theme = newTheme(dark)
			d.painter.release()
			d.painter = newNativePainter(d.dpi, d.app.theme)
			area := v5WorkArea(1200, 800)
			d.hits.reset()
			d.paintTracer(0, area)
			if got, want := d.unpx(d.sshSidebarWidth(area)), d.unpx(d.apiSidebarWidth(area, 0)); got != want {
				t.Fatalf("dpi=%d dark=%v 侧栏宽 %d != API %d", dpi, dark, got, want)
			}
			// 无标签时必须呈现欢迎页（不是旧列表）。
			hits := tracerHits(d)
			if hits["tracer-sidebar-tab"] != 3 {
				t.Fatalf("dpi=%d 底部三页签缺失: %v", dpi, hits)
			}
			if hits["tracer-target"] < 2 {
				t.Fatalf("dpi=%d 目标列表命中缺失: %v", dpi, hits)
			}
		}
	}
}

// TestTracerSingleClickNoTabDoubleClickStarts 单击只选中、双击新建并立即采集。
func TestTracerSingleClickNoTabDoubleClickStarts(t *testing.T) {
	d := tracerTestWindow(t)
	d.hits.reset()
	d.paintTracer(0, v5WorkArea(1200, 800))
	// 单击 3 次：不新建标签。
	for i := 0; i < 3; i++ {
		if !d.tracerDispatch(act("tracer-target", "ms1", 0)) {
			t.Fatal("单击未处理")
		}
	}
	if n := len(d.app.tracer.sessions); n != 0 {
		t.Fatalf("单击创建了 %d 个僵尸标签", n)
	}
	// 双击（tracer-target-open）：新建 1 个标签并尝试采集（演示模式会失败但标签存在）。
	d.tracerDispatch(act("tracer-target-open", "ms1", 0))
	if n := len(d.app.tracer.sessions); n != 1 {
		t.Fatalf("双击后标签数=%d want 1", n)
	}
}

// TestTracerSidebarTabsAndFilter 三页签 + 引擎快筛。
func TestTracerSidebarTabsAndFilter(t *testing.T) {
	d := tracerTestWindow(t)
	d.tracerDispatch(act("tracer-engine-filter", "ms", 0))
	if got := d.tracerFilteredTargets(); len(got) != 1 || got[0].engine != tracer.EngineMSSQL {
		t.Fatalf("MS 快筛结果=%v", got)
	}
	d.tracerDispatch(act("tracer-engine-filter", "or", 0))
	if got := d.tracerFilteredTargets(); len(got) != 1 || got[0].engine != tracer.EngineOracle {
		t.Fatalf("OR 快筛结果=%v", got)
	}
	d.tracerDispatch(act("tracer-engine-filter", "", 0))
	if got := d.tracerFilteredTargets(); len(got) != 3 {
		t.Fatalf("全部快筛结果=%d want 3（MySQL/PostgreSQL 已支持）", len(got))
	}
	// 页签切换不 panic 且占位词随页签变化。
	for i := 0; i < 3; i++ {
		d.tracerDispatch(act("tracer-sidebar-tab", "", i))
		d.hits.reset()
		d.paintTracer(0, v5WorkArea(1200, 800))
		if d.tracerSearchPlaceholder() == "" {
			t.Fatalf("页签 %d 占位词为空", i)
		}
	}
}

// TestTracerMultiEngineTabsAndColumns 双引擎并行：列头随引擎切换、后台标签仍累计。
func TestTracerMultiEngineTabsAndColumns(t *testing.T) {
	d := tracerTestWindow(t)
	msEng := &fakeTracerEngine{mode: tracer.ModeXEvents}
	orEng := &fakeTracerEngine{mode: tracer.ModeSQLV}
	msSess := d.tracerSessionForTest(tracer.EngineMSSQL, msEng)
	msSess.connName = "orders-ms"
	orSess := d.tracerSessionForTest(tracer.EngineOracle, orEng)
	orSess.connName = "hr-ora"

	msEng.batches = [][]tracer.TraceEvent{{msEvent(51, 120, "SELECT * FROM a WHERE id=1")}}
	orEng.batches = [][]tracer.TraceEvent{{
		{ID: "o1", Engine: tracer.EngineOracle, Kind: tracer.KindSQL, At: time.Now(),
			DurationMS: 300, BufferGets: 900, DiskReads: 4, SQLID: "abc", SessionID: "12",
			Schema: "HR", Module: "SQL Developer", SQL: "SELECT * FROM emp WHERE id=:1"},
	}}
	if n := d.tracerPollOnceForTest(msSess); n != 1 {
		t.Fatalf("MS 轮询事件=%d", n)
	}
	// 切到 Oracle 标签（后台 MS 标签保持数据）。
	d.app.tracer.active = 1
	if n := d.tracerPollOnceForTest(orSess); n != 1 {
		t.Fatalf("OR 轮询事件=%d", n)
	}
	if msSess.ring.Len() != 1 {
		t.Fatalf("切标签后 MS 事件丢失：%d", msSess.ring.Len())
	}
	// 列头随引擎切换：Oracle 有 SQL_ID / Module，MS 有 CPU / SPID。
	orCols := d.tracerColumns(tracer.EngineOracle)
	msCols := d.tracerColumns(tracer.EngineMSSQL)
	if !columnHas(orCols, "sqlid") || !columnHas(orCols, "module") {
		t.Fatal("Oracle 列头缺少 SQL_ID/Module")
	}
	if columnHas(orCols, "spid") || !columnHas(msCols, "spid") {
		t.Fatal("列头未按引擎切换")
	}
	d.hits.reset()
	d.paintTracer(0, v5WorkArea(1200, 800))
	hits := tracerHits(d)
	if hits["tracer-tab"] != 2 || hits["tracer-tab-close"] != 1 {
		t.Fatalf("标签栏命中异常: %v", hits)
	}
}

func columnHas(cols []tracerColumn, key string) bool {
	for _, c := range cols {
		if c.key == key {
			return true
		}
	}
	return false
}

// TestTracerTabCloseStopsEngine × 命中优先且调用底层停止。
func TestTracerTabCloseStopsEngine(t *testing.T) {
	d := tracerTestWindow(t)
	eng := &fakeTracerEngine{}
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, eng)
	_ = sess
	d.hits.reset()
	d.paintTracer(0, v5WorkArea(1200, 800))
	var closeRect wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-tab-close" && h.action.n == 0 {
			closeRect = h.rect
		}
	}
	if closeRect.Right <= closeRect.Left {
		t.Fatal("未渲染出标签 × 命中")
	}
	if hit, ok := d.hits.at((closeRect.Left+closeRect.Right)/2, (closeRect.Top+closeRect.Bottom)/2); ok &&
		hit.action.kind != "tracer-tab-close" {
		t.Fatalf("× 中心命中 %s（应优先 ×）", hit.action.kind)
	}
	if !d.tracerDispatch(act("tracer-tab-close", "", 0)) {
		t.Fatal("关闭动作未处理")
	}
	if len(d.app.tracer.sessions) != 0 {
		t.Fatalf("关闭后仍有 %d 个标签", len(d.app.tracer.sessions))
	}
	if eng.stopped == 0 {
		t.Fatal("关闭标签未调用底层 Stop（服务端会话会泄漏）")
	}
}

// TestTracerTopSQLAndOpenInSQLEditor 端到端：聚合排序 + 送入 SQL 编辑器。
func TestTracerTopSQLAndOpenInSQLEditor(t *testing.T) {
	d := tracerTestWindow(t)
	eng := &fakeTracerEngine{}
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, eng)
	sess.connName, sess.assetID = "orders-ms", "ms1"
	sess.ring.Append(
		msEvent(51, 100, "SELECT * FROM a WHERE id=1"),
		msEvent(52, 300, "SELECT * FROM a WHERE id=2"),
		msEvent(53, 50, "SELECT * FROM b WHERE id=3"),
	)
	top := d.tracerTopSQL()
	if len(top) != 2 {
		t.Fatalf("Top SQL 聚合=%d want 2", len(top))
	}
	if top[0].TotalMS != 400 || top[0].Calls != 2 {
		t.Fatalf("Top SQL 排序/统计异常: %+v", top[0])
	}
	// 选中第一条事件 → 在 SQL 编辑器打开。
	d.app.tracer.selected = 1
	if !d.tracerDispatch(act("tracer-open-sql", "", 0)) {
		t.Fatal("打开 SQL 编辑器未处理")
	}
	if d.app.module != moduleSQL {
		t.Fatalf("未切到 SQL 模块: %v", d.app.module)
	}
	cur := d.app.currentSession()
	if cur == nil || !strings.Contains(cur.text, "SELECT * FROM a") {
		t.Fatalf("SQL 编辑器未填入语句: %+v", cur)
	}
	if cur.assetID != "ms1" {
		t.Fatalf("未绑定追踪目标连接: %q", cur.assetID)
	}
}

// TestTracerSnapshotAndReplay 保存快照并离线回放。
func TestTracerSnapshotAndReplay(t *testing.T) {
	d := tracerTestWindow(t)
	d.app.tracer.snapshotDir = t.TempDir()
	eng := &fakeTracerEngine{}
	d.tracerSessionForTest(tracer.EngineMSSQL, eng).connName = "orders-ms"
	d.app.tracer.activeSession().ring.Append(msEvent(51, 120, "SELECT 1"))
	d.tracerSaveSnapshot()
	if len(d.app.tracer.records) != 1 {
		t.Fatalf("保存后快照列表=%d", len(d.app.tracer.records))
	}
	path := d.app.tracer.records[0].Path
	d.tracerOpenReplay(path)
	sess := d.app.tracer.activeSession()
	if sess == nil || sess.status != tracerReplay {
		t.Fatalf("回放标签状态异常: %+v", sess)
	}
	if len(d.tracerVisibleEvents()) != 1 {
		t.Fatalf("回放事件数=%d", len(d.tracerVisibleEvents()))
	}
}

// TestTracerQuickFilterAndThreshold 前端快筛（关键字/耗时/仅慢）。
func TestTracerQuickFilterAndThreshold(t *testing.T) {
	d := tracerTestWindow(t)
	eng := &fakeTracerEngine{}
	d.tracerSessionForTest(tracer.EngineMSSQL, eng)
	sess := d.app.tracer.activeSession()
	sess.ring.Append(
		msEvent(51, 100, "SELECT * FROM orders"),
		msEvent(52, 900, "DELETE FROM temp"),
	)
	d.app.tracer.filter.Keyword = "delete"
	if n := len(d.tracerVisibleEvents()); n != 1 {
		t.Fatalf("关键字快筛=%d want 1", n)
	}
	d.app.tracer.filter.Keyword = ""
	d.app.tracer.filter.MinDurationMS = 500
	if n := len(d.tracerVisibleEvents()); n != 1 {
		t.Fatalf("耗时快筛=%d want 1", n)
	}
	d.app.tracer.filter.MinDurationMS = 0
	d.app.tracer.filter.SlowOnly, d.app.tracer.filter.SlowMS = true, 500
	if n := len(d.tracerVisibleEvents()); n != 1 {
		t.Fatalf("仅慢快筛=%d want 1", n)
	}
}

// TestTracerGDINoLeak 10 轮多开/刷屏/切页签/切主题/关标签，GDI 净增长 <= 0。
func TestTracerGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := tracerTestWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1200, 800)
	round := func(i int) {
		d.app.theme.dark = i%2 == 0
		d.painter.release()
		d.painter = newNativePainter(d.dpi, d.app.theme)
		ms := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
		or := d.tracerSessionForTest(tracer.EngineOracle, &fakeTracerEngine{})
		ms.ring.Append(msEvent(51, 120, "SELECT 1"))
		or.ring.Append(tracer.TraceEvent{Engine: tracer.EngineOracle, Kind: tracer.KindSQL,
			At: time.Now(), DurationMS: 40, SQL: "SELECT * FROM dual", SQLID: "x"})
		for tab := 0; tab < 4; tab++ {
			d.app.tracer.detailTab = tab
			d.hits.reset()
			d.paintTracer(surface.dc, area)
		}
		d.app.tracer.active = 0
		d.hits.reset()
		d.paintTracer(surface.dc, area)
		d.app.tracer.active = 1
		d.hits.reset()
		d.paintTracer(surface.dc, area)
		d.tracerCloseAll()
	}
	round(0)
	round(1)
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round(i)
	}
	after := gdiHandleCount()
	t.Logf("追踪模块 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

// TestTracerModuleEntryEnablesWorkbench 真实入口回归：切到「追踪」模块必须启用新工作台。
//
// 这条断言对应此前真实缺陷：switchModule 漏接 enabled，导致点「追踪」仍显示旧视图。
func TestTracerModuleEntryEnablesWorkbench(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.assets = []asset{
		{id: "ms1", name: "orders-ms", driver: "SQL Server", host: "10.0.0.1", port: "1433", db: "Orders"},
		{id: "or1", name: "hr-ora", driver: "Oracle", host: "10.0.0.2", port: "1521", db: "ORCL"},
	}
	if d.app.tracer.enabled {
		t.Fatal("前置：追踪工作台不应默认启用")
	}
	d.switchModule(moduleTrace)
	if !d.app.tracer.enabled {
		t.Fatal("切到追踪模块未启用工作台（会显示旧「本地执行记录」视图）")
	}
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintTracer(0, area)
	hits := tracerHits(d)
	for _, want := range []string{"tracer-sidebar-tab", "tracer-target", "tracer-search"} {
		if hits[want] == 0 {
			t.Fatalf("新工作台缺命中 %s：%v", want, hits)
		}
	}
	// 欢迎页必须可见（0 标签），且不再出现旧视图的表格分页动作。
	if hits["tracer-page-next"] != 0 {
		t.Fatalf("仍在渲染旧追踪视图: %v", hits)
	}
}
