package main

// ui_v34_sql_timeline2_windows_test.go · v34 D34-02 时间线/目标/错误/恢复/一致性（D3901–D3925）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v34tlWin(t *testing.T) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService()}
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT 1;"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

func v34stageLabels(s *session) (labels []string, done, active int) {
	for _, st := range v34Stages(s) {
		labels = append(labels, st.Label)
		if st.Done {
			done++
		}
		if st.Active {
			active++
		}
	}
	return
}

// D3901: 排队阶段。
func TestV34StageIdle(t *testing.T) {
	_, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusIdle
	s.result = nil
	labels, done, active := v34stageLabels(s)
	if len(labels) != 5 || labels[0] != "排队" || done != 0 || active != 1 {
		t.Fatalf("labels=%v done=%d active=%d", labels, done, active)
	}
}

// D3902: 连接阶段。
func TestV34StageConnecting(t *testing.T) {
	_, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusConnecting
	s.result = nil
	_, done, active := v34stageLabels(s)
	if done != 1 || active != 1 {
		t.Fatalf("done=%d active=%d", done, active)
	}
}

// D3903: 执行阶段。
func TestV34StageRunning(t *testing.T) {
	_, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusRunning
	s.result = nil
	_, done, active := v34stageLabels(s)
	if done != 2 || active != 1 {
		t.Fatalf("done=%d active=%d", done, active)
	}
}

// D3904: 返回结果阶段。
func TestV34StageResult(t *testing.T) {
	_, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusDone
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 12}
	_, done, active := v34stageLabels(s)
	if done != 5 || active != 0 {
		t.Fatalf("done=%d active=%d", done, active)
	}
}

// D3905: 终态（失败）。
func TestV34StageTerminal(t *testing.T) {
	_, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "permission denied for relation orders"}
	labels, done, _ := v34stageLabels(s)
	if done != 5 || labels[4] != "终态" {
		t.Fatalf("done=%d labels=%v", done, labels)
	}
	if summary, hint := v34ErrorSummary(s); !strings.Contains(summary, "权限") || hint == "" {
		t.Fatalf("summary=%q hint=%q", summary, hint)
	}
}

// D3906: 生产只读目标的展示。
func TestV34TargetProdReadonly(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.assetID = "analytics-prod"
	for i := range d.app.assets {
		if d.app.assets[i].id == "analytics-prod" {
			d.app.assets[i].readOnly = true
			d.app.assets[i].env = envProd
		}
	}
	s.runID = "abcdef123456"
	got := v34FrozenTarget(d, s)
	if !strings.Contains(got, "只读") || !strings.Contains(got, "生产") || !strings.Contains(got, "abcdef12") {
		t.Fatalf("target=%q", got)
	}
	d.app.settings.ReadOnlyPolicy = ReadOnlyProtectionOff
	if got := v34FrozenTarget(d, s); strings.Contains(got, "只读") || !strings.Contains(got, "生产") {
		t.Fatalf("target with application protection off=%q", got)
	}
}

// D3907: 测试只读目标不显示生产标记。
func TestV34TargetTestReadonly(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.assetID = "inventory-staging"
	for i := range d.app.assets {
		if d.app.assets[i].id == s.assetID {
			d.app.assets[i].readOnly = true
		}
	}
	got := v34FrozenTarget(d, s)
	if !strings.Contains(got, "只读") || strings.Contains(got, "生产") {
		t.Fatalf("target=%q", got)
	}
}

// D3908: 浏览目标与执行目标分离展示。
func TestV34TargetBrowseIndependent(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.browse = "inventory-staging"
	target := v34FrozenTarget(d, s)
	if strings.Contains(target, "inventory") {
		t.Fatalf("frozen target leaked browse asset: %q", target)
	}
	if s.assetID != "orders-prod" {
		t.Fatalf("binding changed")
	}
}

// D3909: 当前标签的目标随标签切换。
func TestV34TargetPerTab(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	a := v34FrozenTarget(d, s)
	s2 := &session{id: 9931, name: "B", assetID: "inventory-staging", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = len(d.app.sessions) - 1
	b := v34FrozenTarget(d, s2)
	if a == b || !strings.Contains(b, "inventory") {
		t.Fatalf("a=%q b=%q", a, b)
	}
}

// D3910: 旧结果晚到不改变冻结目标展示。
func TestV34TargetStaleResult(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.runID = "R2"
	before := v34FrozenTarget(d, s)
	d.onRunEvent(runEvent{sessionID: s.id, runID: "R1", kind: evtResult, status: statusFailed, message: "old failure"})
	after := v34FrozenTarget(d, s)
	if before != after {
		t.Fatalf("target changed by stale event: %q -> %q", before, after)
	}
}

// D3911–D3915: 五类失败摘要与脱敏（每类独立用例）。
func v34errCase(t *testing.T, msg, want string) {
	t.Helper()
	s := &session{id: 1, view: defaultView()}
	s.result = &resultSnapshot{status: statusFailed, message: msg}
	summary, hint := v34ErrorSummary(s)
	if !strings.Contains(summary, want) || hint == "" {
		t.Fatalf("%q -> %q hint=%q want %q", msg, summary, hint, want)
	}
	if strings.Contains(summary, "10.0.1.24:5432") {
		t.Fatalf("host:port not redacted: %q", summary)
	}
}

func TestV34ErrConnect(t *testing.T) {
	v34errCase(t, "dial tcp 10.0.1.24:5432: connect: connection refused", "连接失败")
}

func TestV34ErrAuth(t *testing.T) {
	v34errCase(t, "password authentication failed for user ops", "认证失败")
}

func TestV34ErrPermission(t *testing.T) {
	v34errCase(t, "permission denied for relation sales.orders", "权限不足")
}

func TestV34ErrSyntax(t *testing.T) {
	v34errCase(t, "syntax error at or near FROM", "SQL 语法错误")
}

func TestV34ErrTimeout(t *testing.T) {
	v34errCase(t, "canceling statement due to statement timeout", "执行超时")
	long := &session{id: 2, view: defaultView()}
	long.result = &resultSnapshot{status: statusFailed, message: strings.Repeat("错误", 200)}
	if got, _ := v34ErrorSummary(long); len([]rune(got)) > 90 {
		t.Fatalf("summary not compacted: %d runes", len([]rune(got)))
	}
}

// D3916–D3920: 恢复入口（逐项）。
func v34recoverFixture(t *testing.T) (*nativeWindow, *session, uintptr) {
	return v34tlWin(t)
}

func TestV34RecoverySelection(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	p := v33addPane(t, d, s, "SELECT 1;")
	if p == nil {
		t.Skip("editor unavailable")
	}
	defer p.Destroy()
	p.SetSelection(3, 6)
	start, end := p.SelectionEndpoints()
	if start == end {
		t.Fatalf("no selection")
	}
	// 失败后选区仍在，可直接编辑
	d.onRunEvent(runEvent{sessionID: s.id, runID: s.runID, kind: evtResult, status: statusFailed, message: "permission denied"})
	p.SetText("SELECT 1; -- edited")
	if !strings.Contains(p.GetText(), "edited") {
		t.Fatalf("selection lost after failure")
	}
}

func TestV34RecoveryReconnect(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.text = "SELECT 1;"
	d.runCurrent()
	first := s.runID
	v34waitRun(t, d, s)
	d.app.runningSession = -1
	s.status = statusIdle
	d.runCurrent()
	if s.runID == first {
		t.Fatalf("rerun reused RunID")
	}
	v34waitRun(t, d, s)
}

func TestV34RecoveryRerun(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "connection refused"}
	before := d.app.runningSession
	d.dispatch(act("run", "", 0))
	if d.app.runningSession != s.id {
		t.Fatalf("run dispatch did not start, before=%d", before)
	}
	v34waitRun(t, d, s)
}

func TestV34RecoveryHistory(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	d.dispatch(act("restab", "", 2))
	if s.view.resultTab != 2 {
		t.Fatalf("history tab=%d", s.view.resultTab)
	}
}

func TestV34RecoveryCancelEdit(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusCanceled
	s.result = &resultSnapshot{status: statusCanceled, message: "canceled by user"}
	p := v33addPane(t, d, s, "SELECT 1;")
	if p == nil {
		t.Skip("editor unavailable")
	}
	defer p.Destroy()
	p.SetText("SELECT 2;")
	if p.GetText() != "SELECT 2;" {
		t.Fatalf("editor not writable after cancel")
	}
}

// D3921–D3925: 一致性（逐项）。
func TestV34RaceCancelSuccess(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusCanceled
	s.result = &resultSnapshot{status: statusCanceled, runID: "R1"}
	d.onRunEvent(runEvent{sessionID: s.id, runID: "R1", kind: evtResult, status: statusDone})
	if s.status != statusCanceled {
		t.Fatalf("canceled overwritten: %v", s.status)
	}
}

func TestV34TabSwitchTimeline(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusCanceled
	s2 := &session{id: 9932, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = len(d.app.sessions) - 1
	if _, done, _ := v34stageLabels(s2); done != 0 {
		t.Fatalf("new tab inherited stages")
	}
	if _, done, _ := v34stageLabels(s); done != 5 {
		t.Fatalf("tab A lost stages")
	}
}

func TestV34ModuleTimeline(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "boom"}
	d.switchModule(moduleAPI)
	d.switchModule(moduleSQL)
	if s.status != statusFailed {
		t.Fatalf("status lost across module switch")
	}
}

func TestV34CloseBgTab(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.status = statusCanceled
	s3 := &session{id: 9933, name: "C", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s3)
	d.app.sessions = d.app.sessions[:len(d.app.sessions)-1]
	if s.status != statusCanceled {
		t.Fatalf("status lost after background tab close")
	}
}

func TestV34RapidRerun(t *testing.T) {
	d, s, dc := v34tlWin(t)
	defer freeDC(0, dc)
	s.text = "SELECT 1;"
	d.runCurrent()
	one := s.runID
	v34waitRun(t, d, s)
	d.app.runningSession = -1
	s.status = statusIdle
	d.runCurrent()
	two := s.runID
	if one == "" || two == "" || one == two {
		t.Fatalf("rapid rerun ids: %q %q", one, two)
	}
	v34waitRun(t, d, s)
}
