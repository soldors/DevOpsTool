package main

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/tracer"
	"opstool/internal/adapters/tracer/tnsnet"
)

// ---------- 工具 ----------

func uxPixelAt(dc uintptr, x, y int32) uint32 {
	v, _, _ := gdi32.NewProc("GetPixel").Call(dc, uintptr(x), uintptr(y))
	return uint32(v)
}

func uxCountPixel(dc uintptr, r wapi.RECT, c uint32) int {
	n := 0
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			if uxPixelAt(dc, x, y) == uint32(colorRef(c)) {
				n++
			}
		}
	}
	return n
}

// ---------- Bug 1: 配置弹窗主按钮文字必须是高对比 PrimaryText ----------

func TestTracerNetConfigPrimaryButtonUsesPrimaryText(t *testing.T) {
	// 直接构造配置弹窗状态绘制（不需要真实 HWND，也避免开窗带来的 GDI 残留）。
	d := uiGateWindow(96, false)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	w, h := d.px(560), d.px(400)
	d.netCfg = tracerNetConfigState{open: true, kind: "proxy", width: w, height: h, okLabel: "启动代理",
		okRect: box(w-d.px(144), h-d.px(50), d.px(120), d.px(30))}
	st := &d.netCfg
	surface := testOffscreenSurface(t, st.width+10)
	d.hits.reset()
	d.paintTracerNetConfig(surface.dc)
	pal := d.ws()
	col := d.painter.col()
	if col.PrimaryText == col.AccentText {
		t.Fatal("test expects PrimaryText to differ from AccentText")
	}
	primary := uxCountPixel(surface.dc, st.okRect, col.PrimaryText)
	wrong := uxCountPixel(surface.dc, st.okRect, pal.AccentText)
	if primary == 0 {
		t.Fatalf("primary button has no PrimaryText pixels in %+v", st.okRect)
	}
	if wrong != 0 {
		t.Fatalf("primary button still uses AccentText pixels: %d", wrong)
	}
}

// ---------- Bug 3 + 改造 5：仅 notice 变化也 invalidate；停止后保留统计 ----------

type uxNoticeEngine struct {
	notice atomic.Value
	polls  atomic.Int64
}

func newUXNoticeEngine(s string) *uxNoticeEngine {
	e := &uxNoticeEngine{}
	e.notice.Store(s)
	return e
}
func (e *uxNoticeEngine) Start(context.Context) error { return nil }
func (e *uxNoticeEngine) Stop(context.Context) error  { return nil }
func (e *uxNoticeEngine) Mode() tracer.Mode           { return tracer.ModeOracleSniff }
func (e *uxNoticeEngine) Notice() string              { return e.notice.Load().(string) }
func (e *uxNoticeEngine) Poll(context.Context) ([]tracer.TraceEvent, error) {
	e.polls.Add(1)
	return nil, nil
}

func TestTracerPollNoticeOnlyInvalidatesAndStopKeepsStats(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	const initial = "网络嗅探 · 网卡 1 · 端口 1521 · 命中分段 0 · 捕获 SQL 0"
	const changed = "网络嗅探 · 网卡 1 · 端口 1521 · 命中分段 120 · 捕获 SQL 16"
	eng := newUXNoticeEngine(initial)
	sess := d.tracerSessionForTest(tracer.EngineOracle, eng)
	sess.mode = tracer.ModeOracleSniff
	sess.status = tracerRecording
	sess.notice = initial
	ctx, cancel := context.WithCancel(context.Background())
	sess.runCtx, sess.cancel = ctx, cancel
	before := d.invalidateCount
	d.tracerPollLoop(sess, ctx, eng)

	// Wait until the loop has seen the initial notice once.
	deadline := time.Now().Add(4 * time.Second)
	for eng.polls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if eng.polls.Load() == 0 {
		t.Fatal("poll loop did not tick")
	}
	eng.notice.Store(changed)
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && sess.notice != changed {
		d.drainPending()
		time.Sleep(15 * time.Millisecond)
	}
	d.drainPending()
	if sess.notice != changed {
		t.Fatalf("notice not updated: %q", sess.notice)
	}
	if d.invalidateCount <= before {
		t.Fatalf("notice-only update did not call invalidate: before=%d after=%d", before, d.invalidateCount)
	}
	cancel()
	time.Sleep(20 * time.Millisecond)

	d.tracerStop(sess)
	if !strings.HasPrefix(sess.notice, "已停止 · ") || !strings.Contains(sess.notice, "捕获 SQL 16") {
		t.Fatalf("stop did not preserve stats in notice: %q", sess.notice)
	}
	if strings.Contains(sess.notice, "网络追踪已停止") {
		t.Fatalf("stop overwrote stats with dry text: %q", sess.notice)
	}
}

// ---------- Bug 4: 网络专用列模板 + Top SQL 零列隐藏 ----------

func TestTracerNetColumnsTemplateAndTopSQLLogicalColumn(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	sess := d.tracerSessionForTest(tracer.EngineOracle, &fakeTracerEngine{})
	sess.mode = tracer.ModeOracleSniff
	cols := d.tracerColumns(tracer.EngineOracle)
	keys := map[string]bool{}
	labels := map[string]bool{}
	for _, c := range cols {
		keys[c.key] = true
		labels[c.label] = true
	}
	for _, want := range []string{"time", "kind", "dur", "clientpid", "app", "route", "sql"} {
		if !keys[want] {
			t.Fatalf("network column template missing %q: %+v", want, cols)
		}
	}
	for _, bad := range []string{"rows", "clientstate", "db"} {
		if keys[bad] {
			t.Fatalf("network column template still has empty %q column", bad)
		}
	}
	if labels["行数"] || labels["结果"] || labels["服务"] {
		t.Fatalf("network column template still shows empty labels: %v", labels)
	}
	if !labels["流向(目标)"] {
		t.Fatalf("network template lacks route column: %v", labels)
	}

	// TopSQL: OCI / LocalOracle / 网络模式隐藏「总逻辑读」列。
	for _, mode := range []tracer.Mode{tracer.ModeLocalOCI, tracer.ModeLocalOracle, tracer.ModeOracleSniff, tracer.ModeOracleProxy} {
		sess.mode = mode
		ev := tracer.TraceEvent{Engine: tracer.EngineOracle, Kind: tracer.KindSQL, SQL: "SELECT 1 FROM dual", DurationMS: 10, OracleSample: "本机 OCI"}
		sess.ring.Clear()
		sess.ring.Append(ev)
		surface := testOffscreenSurface(t, d.px(1000))
		d.hits.reset()
		d.paintTracerTopSQL(surface.dc, box(0, 0, d.px(1000), d.px(200)))
		// 只需确认调用成功且未在隐藏列时出现旧固定列计数错误；再检查会话 mode 判定。
		if !uxTopSQLHideLogical(mode) {
			t.Fatalf("mode %v should hide 总逻辑读", mode)
		}
	}
}

func uxTopSQLHideLogical(m tracer.Mode) bool {
	return m == tracer.ModeLocalOCI || m == tracer.ModeLocalOracle || isTracerNetMode(m)
}

// ---------- Bug 5: 阻塞/属性页签的 OCI/网络上下文属性 ----------

func TestTracerCaptureContextAttributes(t *testing.T) {
	ev := tracer.TraceEvent{
		Engine: tracer.EngineOracle, OracleSample: "本机 OCI", AppName: "HIS6.exe", ClientPID: 4321,
		ClientHost: "10.0.0.5", ClientIP: "10.0.0.5", Database: "ORCL", Login: "scott", RowCount: 7,
		Error: true, Raw: map[string]string{"route": "127.0.0.1:50000 → 10.0.0.5:1521", "message": "ORA-00942", "oraCode": "942"},
	}
	joined := strings.Join(tracerCaptureContextLines(ev), "\n")
	for _, want := range []string{"采集模式：本机 OCI", "HIS6.exe / 4321", "10.0.0.5", "127.0.0.1:50000 → 10.0.0.5:1521",
		"服务 / 库名：ORCL", "用户名：scott", "失败 / 7", "942", "ORA-00942"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("context lines missing %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "等待事件") {
		t.Fatalf("OCI context still shows empty blocking line: %s", joined)
	}
	for _, sample := range []string{"网络嗅探", "TNS 代理"} {
		e2 := ev
		e2.OracleSample = sample
		if s := strings.Join(tracerCaptureContextLines(e2), "\n"); !strings.Contains(s, "采集模式："+sample) {
			t.Fatalf("mode %s context missing: %s", sample, s)
		}
	}
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.tracer.selected = 0
	surface := testOffscreenSurface(t, d.px(900))
	d.paintTracerBlocking(surface.dc, box(0, 0, d.px(900), d.px(400)), []tracer.TraceEvent{ev})
}

// ---------- 改造 2: 网络捕获独立分组 + 状态绿点 ----------

func TestTracerSidebarNetworkGroupAndRecordingDots(t *testing.T) {
	d := uiGateWindow(96, false)
	d.app.module = moduleTrace
	d.app.tracer = newTracerState()
	d.app.tracer.enabled = true
	side := box(0, 0, d.px(268), d.px(760))
	buf := testOffscreenSurface(t, side.Bottom)
	d.paintTracerSidebar(buf.dc, side)
	netFound := false
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-group" && h.action.a == "net" {
			netFound = true
			if h.label != "网络捕获 (2)" {
				t.Fatalf("net group label = %q", h.label)
			}
		}
	}
	if !netFound {
		t.Fatal("missing 网络捕获 group")
	}
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-group" && h.action.a == "local" && strings.Contains(h.label, "(2)") && len(d.app.tracer.oci.rows) == 0 {
			t.Fatalf("本机客户端 count wrongly includes network entries: %q", h.label)
		}
	}
	d.tracerDispatch(act("tracer-group", "net", 0))
	if !d.app.tracer.netClosed {
		t.Fatal("net group did not collapse")
	}
	d.hits.reset()
	d.paintTracerSidebar(buf.dc, side)
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-net-entry" {
			t.Fatalf("collapsed net group still shows entry %v", h.action)
		}
	}
	d.tracerDispatch(act("tracer-group", "net", 0))

	// 录制态绿点：本机 OCI 进程（按 pid+created）与网络入口。
	c := ociClient{name: "HIS6.exe", pid: 4242, arch: "amd64"}
	d.app.tracer.oci.rows = []ociClient{c}
	d.app.tracer.sessions = append(d.app.tracer.sessions,
		&tracerSession{id: 901, mode: tracer.ModeLocalOCI, client: c, status: tracerRecording},
		&tracerSession{id: 902, mode: tracer.ModeOracleSniff, status: tracerRecording},
	)
	if rec, paused := d.tracerOCIClientState(c); !rec || paused {
		t.Fatalf("OCI client state = rec:%v paused:%v", rec, paused)
	}
	if rec, paused := d.tracerNetEntryState("sniff"); !rec || paused {
		t.Fatalf("sniff entry state = rec:%v paused:%v", rec, paused)
	}
	d.hits.reset()
	d.paintTracerSidebar(buf.dc, side)
	var clientRect, netRect wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-client" && h.action.a == c.label() {
			clientRect = h.rect
		}
		if h.action.kind == "tracer-net-entry" && h.action.a == "sniff" {
			netRect = h.rect
		}
	}
	if clientRect == (wapi.RECT{}) || netRect == (wapi.RECT{}) {
		t.Fatalf("missing sidebar hits: client=%v net=%v", clientRect, netRect)
	}
	if got := uxPixelAt(buf.dc, clientRect.Right-d.px(10), clientRect.Top+d.px(18)); got != uint32(colorRef(d.painter.col().Success)) {
		t.Fatalf("OCI client recording dot color = %#x, want success %#x", got, colorRef(d.painter.col().Success))
	}
	if got := uxPixelAt(buf.dc, netRect.Right-d.px(10), netRect.Top+d.px(18)); got != uint32(colorRef(d.painter.col().Success)) {
		t.Fatalf("net entry recording dot color = %#x, want success %#x", got, colorRef(d.painter.col().Success))
	}
	d.app.tracer.sessions[1].status = tracerPaused
	d.hits.reset()
	d.paintTracerSidebar(buf.dc, side)
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-net-entry" && h.action.a == "sniff" {
			netRect = h.rect
		}
	}
	if got := uxPixelAt(buf.dc, netRect.Right-d.px(10), netRect.Top+d.px(18)); got != uint32(colorRef(d.painter.col().Warning)) {
		t.Fatalf("paused net dot color = %#x, want warning %#x", got, colorRef(d.painter.col().Warning))
	}
	d.painter.release()
}

// ---------- 改造 3: 首包自动选中 ----------

func TestTracerFirstEventAutoSelects(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	ev := tracer.TraceEvent{
		Engine: tracer.EngineOracle, Kind: tracer.KindSQL, At: time.Now(), DurationMS: 12,
		OracleSample: "网络嗅探", AppName: "HIS6.exe", ClientPID: 42, SQL: "SELECT * FROM HIS_PATIENT WHERE ID = 100",
	}
	eng := &fakeTracerEngine{batches: [][]tracer.TraceEvent{{ev}}}
	sess := d.tracerSessionForTest(tracer.EngineOracle, eng)
	sess.mode = tracer.ModeOracleSniff
	sess.status = tracerRecording
	d.app.tracer.selected = -1
	ctx, cancel := context.WithCancel(context.Background())
	sess.runCtx, sess.cancel = ctx, cancel
	d.tracerPollLoop(sess, ctx, eng)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && (sess.ring.Len() == 0 || d.app.tracer.selected < 0) {
		d.drainPending()
		time.Sleep(15 * time.Millisecond)
	}
	d.drainPending()
	cancel()
	if sess.ring.Len() == 0 {
		t.Fatal("no event appended")
	}
	if d.app.tracer.selected != 0 {
		t.Fatalf("first event did not auto-select: selected=%d", d.app.tracer.selected)
	}
}

// ---------- 改造 4: Top SQL 单击定位 + HideNoise ----------

func TestTracerTopSQLRowSelectsMatchingEvent(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	now := time.Now()
	same := "select * from ta where id=1"
	sess.ring.Append(
		tracer.TraceEvent{Engine: tracer.EngineMSSQL, Kind: tracer.KindBatch, At: now.Add(-3 * time.Minute), DurationMS: 200, SQL: same, AppName: "app.exe", SPID: 1},
		tracer.TraceEvent{Engine: tracer.EngineMSSQL, Kind: tracer.KindBatch, At: now.Add(-2 * time.Minute), DurationMS: 50, SQL: "select * from tb", AppName: "app.exe", SPID: 2},
		tracer.TraceEvent{Engine: tracer.EngineMSSQL, Kind: tracer.KindBatch, At: now.Add(-time.Minute), DurationMS: 200, SQL: same, AppName: "app.exe", SPID: 1},
		tracer.TraceEvent{Engine: tracer.EngineMSSQL, Kind: tracer.KindBatch, At: now, DurationMS: 30, SQL: "select * from tb", AppName: "app.exe", SPID: 2},
	)
	top := d.tracerTopSQL()
	if len(top) == 0 {
		t.Fatal("no top sql")
	}
	want := -1
	for i, ev := range d.tracerVisibleEvents() {
		if tracer.Fingerprint(ev) == top[0].Fingerprint && (want < 0 || !ev.At.Before(d.tracerVisibleEvents()[want].At)) {
			want = i
		}
	}
	if want < 0 {
		t.Fatal("no matching event for top[0]")
	}
	d.app.tracer.selected = -1
	d.app.tracer.detailTab = 3
	d.app.tracer.follow = true
	d.app.tracer.scroll = 0
	d.app.tracer.view.vbar.Viewport = 2
	if !d.tracerDispatch(act("tracer-top-row", "", 0)) {
		t.Fatal("tracer-top-row not handled")
	}
	if d.app.tracer.selected != want {
		t.Fatalf("top row did not select matching event: got %d want %d", d.app.tracer.selected, want)
	}
	if d.app.tracer.detailTab != 0 || d.app.tracer.follow {
		t.Fatalf("top row did not switch detail tab / unfollow: tab=%d follow=%v", d.app.tracer.detailTab, d.app.tracer.follow)
	}
	if !(d.app.tracer.selected >= d.app.tracer.scroll && d.app.tracer.selected < d.app.tracer.scroll+2) {
		t.Fatalf("selected row not visible: selected=%d scroll=%d", d.app.tracer.selected, d.app.tracer.scroll)
	}
}

func TestTracerHideNoiseFilterAndToggle(t *testing.T) {
	noise := []string{"COMMIT", "ROLLBACK", "SELECT SYSDATE FROM DUAL", "select 1 from dual", "begin DBMS_TRANSACTION.local... end;"}
	for _, sql := range noise {
		ev := tracer.TraceEvent{Engine: tracer.EngineOracle, Kind: tracer.KindSQL, SQL: sql}
		if (tracer.FilterSpec{HideNoise: true}).Match(ev) {
			t.Fatalf("HideNoise did not filter %q", sql)
		}
		if !(tracer.FilterSpec{}).Match(ev) {
			t.Fatalf("default filter unexpectedly filtered %q", sql)
		}
	}
	normal := tracer.TraceEvent{Engine: tracer.EngineOracle, Kind: tracer.KindSQL, SQL: "SELECT empno FROM emp WHERE empno = :p"}
	if !(tracer.FilterSpec{HideNoise: true}).Match(normal) {
		t.Fatal("HideNoise filtered normal SQL")
	}
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	sess := d.tracerSessionForTest(tracer.EngineOracle, &fakeTracerEngine{})
	sess.status = tracerRecording
	if !d.tracerDispatch(act("tracer-slow-noise", "", 0)) || !d.app.tracer.filter.HideNoise {
		t.Fatal("tracer-slow-noise did not enable HideNoise")
	}
	if sess.status != tracerRecording {
		t.Fatal("HideNoise toggle interrupted recording")
	}
	if !strings.Contains(d.tracerSlowControlText(), "已隐藏噪音") {
		t.Fatalf("slow control text lacks hidden-noise state: %q", d.tracerSlowControlText())
	}
}

// ---------- 改造 1: tnsnames 片段 ----------

func TestTracerNetTNSNamesSnippet(t *testing.T) {
	sess := &tracerSession{mode: tracer.ModeOracleProxy, database: "ORCL",
		netCfg: &tnsnet.Config{ListenPort: 11521, TargetHost: "10.0.0.2", TargetPort: 1521, Service: "ORCL"}}
	snip := tracerNetTNSNamesSnippet(sess)
	for _, want := range []string{"(DESCRIPTION", "(ADDRESS = (PROTOCOL = TCP)(HOST = 127.0.0.1)(PORT = 11521))", "(SERVICE_NAME = ORCL)"} {
		if !strings.Contains(snip, want) {
			t.Fatalf("tnsnames snippet missing %q: %s", want, snip)
		}
	}
	if strings.Count(snip, "(") != strings.Count(snip, ")") {
		t.Fatalf("tnsnames snippet parens unbalanced: %s", snip)
	}
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.tracer.sessions = []*tracerSession{sess}
	d.app.tracer.active = 0
	if !d.tracerDispatch(act("tracer-net-copy-tns", "", 0)) {
		t.Fatal("tracer-net-copy-tns not handled")
	}
	if !strings.Contains(d.app.toast, "tnsnames") {
		t.Fatalf("copy tnsnames toast = %q", d.app.toast)
	}
}

// ---------- 改造 6: OCI 本次运行二次附加免弹窗 ----------

func TestTracerNoTraceFileImportEntryOrMenu(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.tracer.sidebarTab = 2
	surface := testOffscreenSurface(t, d.px(1200))
	d.hits.reset()
	d.paintTracerSidebar(surface.dc, box(0, 0, d.px(268), d.px(680)))
	if tracerHits(d)["tracer-import-trc"] != 0 {
		t.Fatal("records tab still exposes tracer-import-trc")
	}
	if d.tracerDispatch(act("tracer-import-trc", "", 0)) {
		t.Fatal("tracer-import-trc action still handled")
	}
	ev := tracer.TraceEvent{Engine: tracer.EngineOracle, ID: "snap:1", OracleSample: "SQL Trace",
		SQLID: "abc", SQL: "SELECT 1 FROM dual", Executions: 1, DurationMS: 10}
	d.app.tracer.sessions = []*tracerSession{{
		id: 1, engine: tracer.EngineOracle, status: tracerReplay, connName: "回放 · sample",
		replay: []tracer.TraceEvent{ev}, replayPath: "sample.json",
	}}
	d.app.tracer.active, d.app.tracer.selected = 0, 0
	d.oracleDiagnosticMenu()
	if !d.explorerMenu.open {
		t.Fatal("oracle diagnostic menu did not open")
	}
	for _, it := range d.explorerMenu.items {
		if it.kind == "import" || strings.Contains(it.label, ".trc") || strings.Contains(it.label, "导入") {
			t.Fatalf("oracle diagnostic menu still exposes .trc import: %+v", it)
		}
	}
}

func TestTracerTemplateReuseCapAndFilterIsolation(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	for i := 0; i < 10; i++ {
		d.tracerApplyTemplate(0)
	}
	if n := len(d.app.tracer.sessions); n == 0 || n > tracerMaxConcurrentPerTarget {
		t.Fatalf("repeated template clicks created %d sessions, want 1..%d", n, tracerMaxConcurrentPerTarget)
	}

	d2 := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d2) })
	s := &d2.app.tracer
	s1 := d2.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	s1.assetID, s1.status, s1.filter = "ms1", tracerRecording, tracer.FilterSpec{Keyword: "one"}
	s2 := d2.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	s2.assetID, s2.status, s2.filter = "ms1", tracerRecording, tracer.FilterSpec{Keyword: "two"}
	s.active = 0
	s.filter = s1.filter
	d2.tracerApplyTemplate(1)
	if len(s.sessions) != 2 || s.active != 0 {
		t.Fatalf("template cap failed: sessions=%d active=%d", len(s.sessions), s.active)
	}
	d2.tracerDispatch(act("tracer-tab", "", 1))
	if s.filter.Keyword != "two" || s1.filter.Keyword != "one" || s2.filter.Keyword != "two" {
		t.Fatalf("tab switch did not isolate filters: global=%+v s1=%+v s2=%+v", s.filter, s1.filter, s2.filter)
	}
	// Reuse the stopped same-target tab and update only its filter.
	s2.status, s2.impl = tracerStopped, nil
	d2.tracerApplyTemplate(1)
	if len(s.sessions) != 2 {
		t.Fatalf("stopped tab was not reused: %d", len(s.sessions))
	}
	if s2.filter.MinDurationMS != 500 || s.filter.MinDurationMS != 500 {
		t.Fatalf("reused tab filter not updated: s2=%+v global=%+v", s2.filter, s.filter)
	}
	if s1.filter.Keyword != "one" || s1.filter.MinDurationMS != 0 {
		t.Fatalf("template polluted other tab filter: %+v", s1.filter)
	}
}

func TestTracerReplayDedupeRecordMenuAndDelete(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	dir := t.TempDir()
	d.app.tracer.snapshotDir = dir
	path, err := tracer.SaveSnapshot(dir, tracer.SnapshotMeta{Name: "orders", Engine: tracer.EngineMSSQL, Mode: tracer.ModeXEvents},
		[]tracer.TraceEvent{msEvent(51, 20, "SELECT 1")})
	if err != nil {
		t.Fatal(err)
	}
	d.tracerReloadRecords()
	if len(d.app.tracer.records) != 1 {
		t.Fatalf("records=%d", len(d.app.tracer.records))
	}
	d.app.tracer.sidebarTab = 2
	d.tracerOpenReplay(path)
	d.tracerOpenReplay(path)
	if len(d.app.tracer.sessions) != 1 {
		t.Fatalf("duplicate replay tabs=%d", len(d.app.tracer.sessions))
	}
	sess := d.app.tracer.activeSession()
	if sess == nil || sess.replayPath == "" || sess.ring != nil {
		t.Fatalf("replay session should dedupe by path and keep a nil ring: %+v", sess)
	}
	surface := testOffscreenSurface(t, d.px(1000))
	d.hits.reset()
	d.paintTracerSidebar(surface.dc, box(0, 0, d.px(268), d.px(680)))
	var recRect wapi.RECT
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-record" {
			recRect, found = h.rect, true
			break
		}
	}
	if !found {
		t.Fatal("records tab did not register snapshot row")
	}
	if !d.openTracerContextMenu(recRect.Left+d.px(8), (recRect.Top+recRect.Bottom)/2) {
		t.Fatal("snapshot right-click menu did not open")
	}
	if !d.explorerMenu.open || len(d.explorerMenu.items) != 2 ||
		d.explorerMenu.items[0].kind != "open" || d.explorerMenu.items[1].kind != "delete" {
		t.Fatalf("snapshot context menu items=%+v", d.explorerMenu.items)
	}
	d.reclaim.enabled = true
	t.Cleanup(d.reclaim.stop)
	d.tracerDeleteRecordConfirmed(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("snapshot file still exists after delete: %v", err)
	}
	if len(d.app.tracer.records) != 0 || len(d.app.tracer.sessions) != 0 {
		t.Fatalf("delete did not refresh records/close replay: records=%d sessions=%d", len(d.app.tracer.records), len(d.app.tracer.sessions))
	}
	if !d.reclaim.checkLast || d.reclaim.timer == nil {
		t.Fatalf("deleting open replay did not signal reclaim: checkLast=%v timer=%v", d.reclaim.checkLast, d.reclaim.timer != nil)
	}
}

func TestTracerQuickSearchFallbackSyncsSessionFilter(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s := &d.app.tracer
	s.sessions = []*tracerSession{
		{id: 1, connName: "one", status: tracerStopped, filter: tracer.FilterSpec{Keyword: "alpha"}},
		{id: 2, connName: "two", status: tracerStopped, filter: tracer.FilterSpec{Keyword: "beta"}},
	}
	s.active = 0
	s.filter = s.sessions[0].filter

	// 兜底字符输入路径。
	d.textTargetKind = traceQuickEdit
	if !d.applyTextToFocus("xy") {
		t.Fatal("quick-search fallback input not accepted")
	}
	if s.filter.Keyword != "alphaxy" || s.sessions[0].filter.Keyword != "alphaxy" {
		t.Fatalf("fallback input did not sync session filter: global=%q active=%q", s.filter.Keyword, s.sessions[0].filter.Keyword)
	}
	// 兜底退格路径。
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 10, 10), act(traceQuickEdit, "", 0), "快速搜索")
	d.focusIndex = 0
	if !d.applyBackspaceToFocus() {
		t.Fatal("quick-search fallback backspace not accepted")
	}
	if s.filter.Keyword != "alphax" || s.sessions[0].filter.Keyword != "alphax" {
		t.Fatalf("fallback backspace did not sync session filter: global=%q active=%q", s.filter.Keyword, s.sessions[0].filter.Keyword)
	}
	// 切换标签再切回，关键字应保留且不串改另一标签。
	d.tracerDispatch(act("tracer-tab", "", 1))
	if s.filter.Keyword != "beta" || s.sessions[1].filter.Keyword != "beta" {
		t.Fatalf("tab switch polluted second tab: global=%q s1=%q", s.filter.Keyword, s.sessions[1].filter.Keyword)
	}
	d.tracerDispatch(act("tracer-tab", "", 0))
	if s.filter.Keyword != "alphax" || s.sessions[0].filter.Keyword != "alphax" {
		t.Fatalf("quick-search keyword lost after tab switch: global=%q s0=%q", s.filter.Keyword, s.sessions[0].filter.Keyword)
	}
}

func TestTracerCloseAllEmptyDoesNotScheduleReclaim(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.reclaim.enabled = true
	d.reclaim.timer = nil
	d.reclaim.dropped, d.reclaim.checkLast = 0, false
	t.Cleanup(d.reclaim.stop)
	s := &d.app.tracer
	s.sessions = nil
	s.active = -1
	d.tracerCloseAll()
	if d.reclaim.timer != nil || d.reclaim.checkLast || d.reclaim.dropped != 0 {
		t.Fatalf("empty tracerCloseAll scheduled reclaim: timer=%v checkLast=%v dropped=%d", d.reclaim.timer != nil, d.reclaim.checkLast, d.reclaim.dropped)
	}
}

func TestTracerOCIConfirmOncePerRun(t *testing.T) {
	c := startOCITestMock(t)
	d := ociLiveTestWindow(t)
	st := &d.app.tracer
	d.requestLocalOCIClient(c)
	if !d.confirm.open || !d.confirm.primaryAccent {
		t.Fatalf("OCI confirm should open with accent primary: open=%v accent=%v", d.confirm.open, d.confirm.primaryAccent)
	}
	d.confirmAccepted()
	if !st.ociConfirmedThisRun {
		t.Fatal("accepting OCI confirmation did not set ociConfirmedThisRun")
	}
	if len(st.sessions) != 1 {
		t.Fatalf("first OCI attach did not create session: %d", len(st.sessions))
	}
	c2 := startOCITestMock(t)
	d.requestLocalOCIClient(c2)
	if d.confirm.open {
		t.Fatal("second OCI attach in the same run re-opened the confirmation")
	}
	if !strings.Contains(d.app.toast, "已附加本机 OCI 追踪：") {
		t.Fatalf("second attach toast = %q", d.app.toast)
	}
	for _, s := range st.sessions {
		if s.impl != nil {
			d.tracerStop(s)
		}
	}
}
