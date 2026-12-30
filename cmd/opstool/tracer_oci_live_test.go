package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/adapters/tracer"
)

type ociTestEngine struct {
	mu           sync.Mutex
	mode         tracer.Mode
	notice       string
	finished     bool
	stopCalls    int
	pollEvents   []tracer.TraceEvent
	polls        int
	finishOnPoll bool
}

func (e *ociTestEngine) Start(context.Context) error { return nil }
func (e *ociTestEngine) Stop(context.Context) error {
	e.mu.Lock()
	e.stopCalls++
	e.mu.Unlock()
	return nil
}
func (e *ociTestEngine) Poll(context.Context) ([]tracer.TraceEvent, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.polls++
	evs := e.pollEvents
	e.pollEvents = nil
	if e.finishOnPoll {
		e.finished = true
	}
	return evs, nil
}
func (e *ociTestEngine) Mode() tracer.Mode {
	if e.mode == "" {
		return tracer.ModeLocalOCI
	}
	return e.mode
}
func (e *ociTestEngine) Notice() string { e.mu.Lock(); defer e.mu.Unlock(); return e.notice }
func (e *ociTestEngine) Finished() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.finished }

func TestOCILocalFinishedEngineTransitionsToStopped(t *testing.T) {
	d := xshellWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.tracer = newTracerState()
	eng := &ociTestEngine{notice: "目标进程已退出，追踪已停止", finished: true}
	sess := &tracerSession{id: 1, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		status: tracerRecording, ring: tracer.NewRing(8)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess.runCtx = ctx
	d.tracerPollLoop(sess, ctx, eng)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		d.eventMu.Lock()
		fns := d.pending
		d.pending = nil
		d.eventMu.Unlock()
		for _, fn := range fns {
			fn()
		}
		if sess.status == tracerStopped {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sess.status != tracerStopped || !strings.Contains(sess.notice, "目标进程已退出") {
		t.Fatalf("finished OCI engine should smoothly stop: status=%v notice=%q", sess.status, sess.notice)
	}
}

func TestOCILocalPolicyChangeStopsSession(t *testing.T) {
	d := xshellWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleAssets
	st := &d.app.tracer
	eng := &ociTestEngine{}
	sess := &tracerSession{id: 1, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		status: tracerRecording, ring: tracer.NewRing(8), impl: eng,
		client: ociClient{name: "demo.exe", pid: 123}, runCtx: context.Background()}
	st.sessions = []*tracerSession{sess}
	st.active = 0
	policy := localOraclePolicy{Disabled: true}.normalized()
	if policy.permitsSession(sess) {
		t.Fatal("disabled policy must not permit ModeLocalOCI")
	}
	d.applyLocalOraclePolicy(policy)
	if eng.stopCalls == 0 || sess.status == tracerRecording {
		t.Fatalf("policy change must call impl.Stop (CMD_STOP): calls=%d status=%v", eng.stopCalls, sess.status)
	}
	exclude := localOraclePolicy{Mode: "exclude", Programs: "demo.exe"}.normalized()
	if exclude.permitsSession(&tracerSession{mode: tracer.ModeLocalOCI, client: ociClient{name: "demo.exe", pid: 1}}) {
		t.Fatal("exclude-list policy must reject ModeLocalOCI")
	}
	if !exclude.permitsSession(&tracerSession{mode: tracer.ModeLocalOCI, client: ociClient{name: "other.exe", pid: 1}}) {
		t.Fatal("exclude-list policy must permit unrelated process")
	}
}

func TestOCILocalFinalBatchBeforeTargetExit(t *testing.T) {
	d := xshellWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.tracer = newTracerState()
	eng := &ociTestEngine{
		notice: "目标进程已退出，追踪已停止", finishOnPoll: true,
		pollEvents: []tracer.TraceEvent{{ID: "oci:1", Engine: tracer.EngineOracle, Kind: tracer.KindSQL,
			OracleSample: "本机 OCI", SQL: "select 1 from dual", RowCount: 1}},
	}
	sess := &tracerSession{id: 1, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		status: tracerRecording, ring: tracer.NewRing(8), started: time.Now()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess.runCtx = ctx
	d.tracerPollLoop(sess, ctx, eng)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		d.eventMu.Lock()
		fns := d.pending
		d.pending = nil
		d.eventMu.Unlock()
		for _, fn := range fns {
			fn()
		}
		if sess.status == tracerStopped {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sess.status != tracerStopped {
		t.Fatalf("target exit did not stop session: %v", sess.status)
	}
	if sess.ring.Len() != 1 {
		t.Fatalf("final event batch before target exit was lost: len=%d", sess.ring.Len())
	}
	evs := sess.ring.Snapshot()
	if want := itoa64(sess.started.UnixNano()) + "/oci:1"; evs[0].ID != want {
		t.Fatalf("final event ID=%q want %q", evs[0].ID, want)
	}
}

func TestOCILocalConfirmIgnoresTrailingBackdropMouseUp(t *testing.T) {
	d := ociLiveTestWindow(t)
	accepted := false
	d.showConfirmWith("本机 OCI 实时追踪", "挂载本机 OCI 追踪模块", "开始追踪", func() { accepted = true })
	if !d.confirm.open || d.confirm.backdrop == 0 {
		t.Fatal("confirm dialog did not open with a backdrop")
	}
	// After WM_LBUTTONDBLCLK opens the modal, the trailing WM_LBUTTONUP of the
	// double-click lands on the backdrop (the main window is disabled).
	wapi.SendMessageW(d.confirm.backdrop, wapi.WM_LBUTTONUP, 0, 0)
	if !d.confirm.open {
		t.Fatal("trailing mouse-up dismissed the freshly opened confirm dialog")
	}
	if accepted {
		t.Fatal("dismissed confirmation must not accept")
	}
	// Backdrop clicks never dismiss a modal confirmation, even much later.
	d.confirm.openedAt = time.Now().Add(-time.Second)
	wapi.SendMessageW(d.confirm.backdrop, wapi.WM_LBUTTONUP, 0, 0)
	wapi.SendMessageW(d.confirm.backdrop, wapi.WM_LBUTTONDOWN, 0, 0)
	if !d.confirm.open || accepted {
		t.Fatal("backdrop click dismissed the confirm dialog")
	}
	// Explicit Esc still closes it.
	wapi.SendMessageW(d.confirm.hwnd, wapi.WM_KEYDOWN, vkEscape, 0)
	if d.confirm.open {
		t.Fatal("Esc did not close the confirm dialog")
	}
}

func TestOCILocalParamsPaintHasNoServerBindButton(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := &tracerSession{id: 1, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		status: tracerStopped, ring: tracer.NewRing(8)}
	ev := tracer.TraceEvent{ID: "oci:1", Engine: tracer.EngineOracle, Kind: tracer.KindSQL,
		OracleSample: "本机 OCI", ClientPID: 1234, AppName: "app.exe", Login: "scott", Database: "ORCL",
		SQL: "select :a from dual", DurationMS: 2, RowCount: 3,
		Params: []tracer.Param{{Name: ":a", Type: "NUMBER", Value: "123"}}}
	sess.ring.Append(ev)
	d.app.tracer = newTracerState()
	d.app.tracer.sessions = []*tracerSession{sess}
	d.app.tracer.active = 0
	d.app.tracer.selected = 0
	surface := testOffscreenSurface(t, 1200)
	defer surface.release()
	d.hits.reset()
	d.paintTracerParams(surface.dc, box(0, 0, d.px(1000), d.px(500)), d.tracerVisibleEvents())
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-oracle-binds" {
			t.Fatal("ModeLocalOCI must not show the server-side binding capture button")
		}
	}
}

func TestOCILocalOverviewColumnsAndEngineFactory(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := &tracerSession{id: 1, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		status: tracerStopped, ring: tracer.NewRing(8), client: ociClient{name: "demo.exe", pid: 4321}}
	d.app.tracer = newTracerState()
	d.app.tracer.sessions = []*tracerSession{sess}
	d.app.tracer.active = 0
	labels := map[string]bool{}
	for _, c := range d.tracerColumns(tracer.EngineOracle) {
		labels[c.label] = true
	}
	for _, want := range []string{"PID", "程序", "服务", "行数", "结果"} {
		if !labels[want] {
			t.Fatalf("ModeLocalOCI overview missing %q column: %+v", want, labels)
		}
	}
	eng, _, _, err := d.tracerEngineFor("", tracer.EngineOracle, tracer.ModeLocalOCI, tracer.FilterSpec{}, false)
	if err != nil || eng == nil || eng.Mode() != tracer.ModeLocalOCI {
		t.Fatalf("ModeLocalOCI engine factory failed without live DB: eng=%v err=%v", eng, err)
	}
}

func ociLiveTestWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := xshellWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleTrace
	d.app.tracer = newTracerState()
	d.app.tracer.enabled = true
	d.hwnd = newFilterHostWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.ready = true
	prev := nativeUI
	nativeUI = d
	t.Cleanup(func() {
		if sess := d.app.tracer.activeSession(); sess != nil && sess.impl != nil {
			d.tracerStop(sess)
		}
		d.closeConfirm()
		d.closeMenuPopup()
		nativeUI = prev
	})
	return d
}

func startOCITestMock(t *testing.T, extra ...string) ociClient {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"oci.dll", "mock_client.exe"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "internal", "adapters", "tracer", "ocihook", "testdata", runtime.GOARCH, name))
		if err != nil {
			t.Fatalf("ocihook mock testdata/%s missing (run scripts/build-ocihook.ps1): %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--seconds", "12", "--workers", "2"}
	if len(extra) > 0 {
		args = extra
	}
	cmd := exec.Command(filepath.Join(dir, "mock_client.exe"), args...)
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := uint32(cmd.Process.Pid)
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	time.Sleep(150 * time.Millisecond) // let the mock load oci.dll and settle
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var created, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exit, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	return ociClient{name: "mock_client.exe", pid: pid, created: created, arch: runtime.GOARCH}
}

func TestOCILocalConfirmReuseMenuAndLiveTracking(t *testing.T) {
	c := startOCITestMock(t)
	d := ociLiveTestWindow(t)
	st := &d.app.tracer
	st.oci.rows = []ociClient{c}
	st.oci.selected = c
	// Right-click menu offers both OCI Hook and the no-injection session view.
	st.sidebarTab = 0
	d.hits.reset()
	d.paintTracerTargets(0, box(0, 0, d.px(268), d.px(500)))
	foundClient := false
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-client" {
			foundClient = d.openTracerContextMenu(h.rect.Left+2, h.rect.Top+2)
			break
		}
	}
	if !foundClient || !d.explorerMenu.open {
		t.Fatal("right click on a local client did not open the tracking menu")
	}
	var liveItem, sessionItem bool
	for _, it := range d.explorerMenu.items {
		if it.kind == "oci-live" && strings.Contains(it.label, "本机 OCI 实时追踪") {
			liveItem = true
		}
		if it.kind == "oci-session" && strings.Contains(it.label, "Oracle 会话视图") {
			sessionItem = true
		}
	}
	if !liveItem || !sessionItem {
		t.Fatalf("tracking menu missing entries: %+v", d.explorerMenu.items)
	}
	d.closeMenuPopup()
	// Confirmation explains injection, sensitive text and no-unload, with cancel default.
	d.requestLocalOCIClient(c)
	if !d.confirm.open || d.confirm.title != "本机 OCI 实时追踪" || d.confirm.okLabel != "开始追踪" {
		t.Fatalf("missing OCI Hook confirmation: %+v", d.confirm)
	}
	if !strings.Contains(d.confirm.message, "绑定变量原文") || !strings.Contains(d.confirm.message, "不卸载") {
		t.Fatalf("confirmation message lacks key safety information: %q", d.confirm.message)
	}
	if d.confirm.kind != confirmDefaultCancel || d.confirm.keyboardOK {
		t.Fatal("OCI Hook confirmation must default to cancel")
	}
	if len(st.sessions) != 0 {
		t.Fatal("confirmation must be accepted before any session is created")
	}
	d.confirmAccepted()
	if len(st.sessions) != 1 || st.sessions[0].mode != tracer.ModeLocalOCI || st.sessions[0].client.pid != c.pid {
		t.Fatalf("accepted OCI Hook confirmation did not open ModeLocalOCI tab: %+v", st.sessions)
	}
	sess := st.sessions[0]
	if !drainUntil(t, d, func() bool { return sess.status == tracerRecording }, 10*time.Second) {
		t.Fatalf("ModeLocalOCI engine did not start: status=%v err=%q notice=%q", sess.status, sess.lastErr, sess.notice)
	}
	if !drainUntil(t, d, func() bool { return sess.ring.Len() > 0 }, 6*time.Second) {
		t.Fatal("ModeLocalOCI did not capture any event")
	}
	evs := sess.ring.Snapshot()
	if len(evs) == 0 || evs[0].OracleSample != "本机 OCI" || evs[0].ClientPID != int(c.pid) {
		t.Fatalf("unexpected captured event: %+v", evs)
	}
	// Re-request (double-click again) focuses the running tab and does not re-inject.
	d.requestLocalOCIClient(c)
	if len(st.sessions) != 1 || d.confirm.open || st.active != 0 {
		t.Fatalf("running OCI tab was duplicated: sessions=%d active=%d confirm=%v", len(st.sessions), st.active, d.confirm.open)
	}
	// Disabling the local Oracle policy must stop the running ModeLocalOCI session.
	p := localOraclePolicy{Disabled: true}.normalized()
	d.applyLocalOraclePolicy(p)
	if sess.status != tracerStopped {
		t.Fatalf("policy change did not stop ModeLocalOCI: %v", sess.status)
	}
	// The stopped/failed state exposes the graceful session-view fallback button.
	sess.status, sess.lastErr = tracerFailed, "注入失败：权限不足"
	d.hits.reset()
	d.paintOracleDiagnosticBar(0, box(0, 0, d.px(1100), d.px(34)), sess)
	fallbackFound := false
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-oci-fallback" {
			fallbackFound = true
			d.tracerDispatch(h.action)
			break
		}
	}
	if !fallbackFound {
		t.Fatal("failed OCI Hook session has no session-view fallback action")
	}
	if !strings.Contains(d.app.toast, "Oracle") {
		t.Fatalf("fallback should guide to an Oracle database connection: toast=%q", d.app.toast)
	}
	sess.impl = nil // already stopped; keep cleanup from issuing another stop
	_ = st
}

func ociTestEventHasParamValue(ev tracer.TraceEvent, value string) bool {
	for _, p := range ev.Params {
		if p.Value == value {
			return true
		}
	}
	return false
}

// TestOCILocalIdleStaysRecordingPastPollTimeout is the UI-level regression
// for the reported "OCI Hook 失败：context deadline exceeded": one mock worker
// emits two SQL iterations, sleeps 22s with no SQL, then emits the next batch.
// The real Engine and real tracerPollLoop must stay in recording state and the
// second batch must arrive intact.
func TestOCILocalIdleStaysRecordingPastPollTimeout(t *testing.T) {
	c := startOCITestMock(t, "--seconds", "40", "--workers", "1",
		"--pre-login-wait-ms", "3000", "--idle-after", "2", "--idle-ms", "22000")
	d := ociLiveTestWindow(t)
	st := &d.app.tracer
	sess := &tracerSession{
		id: 1, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		connName: c.label() + " · OCI Hook", client: c, status: tracerIdle,
		ring: tracer.NewRing(2048), host: currentOracleMachine().host,
	}
	st.sessions, st.active, st.enabled = []*tracerSession{sess}, 0, true
	st.machine = currentOracleMachine()
	d.startLocalOCIClientTrace(sess)
	if !drainUntil(t, d, func() bool { return sess.status == tracerRecording }, 12*time.Second) {
		t.Fatalf("ModeLocalOCI did not start: status=%v err=%q notice=%q", sess.status, sess.lastErr, sess.notice)
	}
	has := func(value string) bool {
		for _, ev := range sess.ring.Snapshot() {
			if ev.Kind == tracer.KindSQL && strings.HasPrefix(strings.TrimSpace(ev.SQL), "SELECT empno") &&
				ociTestEventHasParamValue(ev, value) {
				return true
			}
		}
		return false
	}
	if !drainUntil(t, d, func() bool { return has("7001") }, 12*time.Second) {
		t.Fatalf("first idle-test batch missing: status=%v err=%q notice=%q events=%d",
			sess.status, sess.lastErr, sess.notice, sess.ring.Len())
	}
	idleStart := time.Now()
	for time.Since(idleStart) < 21*time.Second {
		d.drainPending()
		if sess.status != tracerRecording {
			t.Fatalf("idle target left recording after %v: status=%v err=%q notice=%q",
				time.Since(idleStart), sess.status, sess.lastErr, sess.notice)
		}
		if strings.Contains(strings.ToLower(sess.lastErr), "deadline") || strings.Contains(sess.lastErr, "失败") {
			t.Fatalf("idle target was marked failed: %q", sess.lastErr)
		}
		if has("7002") {
			t.Fatalf("second batch arrived after only %v", time.Since(idleStart))
		}
		time.Sleep(120 * time.Millisecond)
	}
	if time.Since(idleStart) < 20*time.Second {
		t.Fatal("idle observation was shorter than 20 seconds")
	}
	if !drainUntil(t, d, func() bool { return has("7002") }, 10*time.Second) {
		t.Fatalf("second batch after idle missing: status=%v err=%q notice=%q events=%d",
			sess.status, sess.lastErr, sess.notice, sess.ring.Len())
	}
	if sess.status != tracerRecording || strings.Contains(strings.ToLower(sess.lastErr), "deadline") {
		t.Fatalf("session failed after idle: status=%v err=%q", sess.status, sess.lastErr)
	}
	var second tracer.TraceEvent
	for _, ev := range sess.ring.Snapshot() {
		if ev.Kind == tracer.KindSQL && strings.HasPrefix(strings.TrimSpace(ev.SQL), "SELECT empno") &&
			ociTestEventHasParamValue(ev, "7002") {
			second = ev
			break
		}
	}
	if second.RowCount != 12 || len(second.Params) < 3 {
		t.Fatalf("second batch not complete: rows=%d params=%d", second.RowCount, len(second.Params))
	}
}

func TestOCILocalSQLDetailShowsParamsAndPreview(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := &tracerSession{id: 1, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		status: tracerStopped, ring: tracer.NewRing(8)}
	ev := tracer.TraceEvent{
		ID: "oci:1", Engine: tracer.EngineOracle, Kind: tracer.KindSQL, OracleSample: "本机 OCI",
		SQL: "SELECT empno FROM emp WHERE empno = :empno AND ename = :ename", DurationMS: 1.5, RowCount: 1,
		Params: []tracer.Param{
			{Name: ":empno", Type: "INT", Value: "7369"},
			{Name: ":ename", Type: "STRING", Value: "O'Brien"},
		},
	}
	sess.ring.Append(ev)
	d.app.tracer = newTracerState()
	d.app.tracer.sessions = []*tracerSession{sess}
	d.app.tracer.active = 0
	d.app.tracer.selected = 0
	surface := testOffscreenSurface(t, 900)
	defer surface.release()
	rect := box(0, 0, d.px(700), d.px(100))
	d.app.tracer.view.detail = rect
	d.paintTracerSQLDetail(surface.dc, rect, d.tracerVisibleEvents())
	bar := &d.app.tracer.view.sql
	if !bar.Visible || bar.Content < 5 {
		t.Fatalf("SQL detail did not append scrollable bind block: visible=%v content=%d viewport=%d",
			bar.Visible, bar.Content, bar.Viewport)
	}
	// The new header actions expose both copy-with-params and preview toggle.
	d.hits.reset()
	head := box(0, 0, d.px(1400), d.px(34))
	d.paintTracerDetailHeader(surface.dc, head)
	var copyParams, toggle bool
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "tracer-copy-sql-params":
			copyParams = true
		case "tracer-sql-preview-toggle":
			toggle = true
		}
	}
	if !copyParams || !toggle {
		t.Fatalf("SQL detail header missing parameter actions: copy=%v toggle=%v", copyParams, toggle)
	}
	d.tracerToggleSQLPreview()
	if !d.app.tracer.sqlPreview {
		t.Fatal("preview toggle did not enable parameterized SQL preview")
	}
	d.app.tracer.view.sql.Pos = 0
	d.paintTracerSQLDetail(surface.dc, rect, d.tracerVisibleEvents())
	if content := d.app.tracer.view.sql.Content; content < 5 {
		t.Fatalf("parameterized preview lost bind block: content=%d", content)
	}
	d.scrollTracer(rect.Left+20, rect.Top+20, -120, false)
	if d.app.tracer.view.sql.Pos <= 0 {
		t.Fatal("mouse wheel did not scroll parameterized SQL detail")
	}
}
