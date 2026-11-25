package main

// ui_v32_sql_events_windows_test.go · v32 D32-02 执行及过期事件 (D3436–D3440)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v32evWin(t *testing.T) (*nativeWindow, func()) {
	t.Helper()
	d := &nativeWindow{app: newAppState(), mock: newMockService(), dpi: 96}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT 1;"
	return d, func() {}
}


// D3436: 运行中切会话并取消，原 runID 单次终态。
func TestV32CancelAfterSwitchSingleTerminal(t *testing.T) {
	d, done := v32evWin(t)
	defer done()
	s1 := d.app.currentSession()
	d.runCurrent()
	rid := s1.runID
	if rid == "" {
		t.Fatalf("no runID")
	}
	// 新建会话并切换
	s2 := &session{id: 900, name: "b", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = len(d.app.sessions) - 1
	// 取消原运行
	d.mock.Cancel(rid)
	// 原会话终态：取消或失败，且只一次（重复投递不改变结果）
	d.onRunEvent(runEvent{sessionID: s1.id, runID: rid, kind: evtResult, status: statusCanceled})
	first := s1.status
	d.onRunEvent(runEvent{sessionID: s1.id, runID: rid, kind: evtResult, status: statusDone})
	if s1.status != first {
		t.Fatalf("duplicate terminal event changed status: %v -> %v", first, s1.status)
	}
	if s2.status == statusCanceled {
		t.Fatalf("cancel leaked to other session")
	}
}

// D3437: 旧查询回投不得替换当前状态（新 runID 启动后）。
func TestV32StaleEventDoesNotReplaceCurrent(t *testing.T) {
	d, done := v32evWin(t)
	defer done()
	s := d.app.currentSession()
	d.runCurrent()
	oldRun := s.runID
	v32waitRun(t, d, s)
	// 第二次查询
	d.app.runningSession = -1
	s.status = statusIdle
	s.text = "SELECT 2;"
	d.runCurrent()
	newRun := s.runID
	if oldRun == newRun {
		t.Fatalf("fixture: same runID")
	}
	// 旧回投
	d.onRunEvent(runEvent{sessionID: s.id, runID: oldRun, kind: evtResult, status: statusFailed})
	if s.runID != newRun {
		t.Fatalf("stale event replaced runID: %q", s.runID)
	}
	if s.status == statusFailed {
		t.Fatalf("stale failure applied to current run")
	}
}

// D3438: 生产只读目标与浏览连接视图隔离。
func TestV32ReadonlyTargetVsBrowseView(t *testing.T) {
	d, done := v32evWin(t)
	defer done()
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	// 浏览另一个连接（生产只读）
	d.browseAsset("analytics-prod")
	if s.assetID != "orders-prod" {
		t.Fatalf("browse changed execution target: %q", s.assetID)
	}
	if s.browse == "" {
		t.Fatalf("browse context not recorded")
	}
	// 生产目标标记只读
	if a := d.app.assetFor("analytics-prod"); a != nil && !a.readOnly {
		t.Fatalf("production asset not read-only")
	}
	// 执行仍走原目标
	d.runCurrent()
	if s.assetID != "orders-prod" {
		t.Fatalf("run changed target")
	}
}

// D3439: 空结果/失败/取消后编辑器仍可操作。
func TestV32EditorUsableAfterTerminalStates(t *testing.T) {
	for _, st := range []status{statusDone, statusFailed, statusCanceled} {
		lib, err := editor.Load()
		if err != nil {
			t.Skipf("editor: %v", err)
		}
		parent := v22CreateParent(t)
		p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
		app := newAppState()
		d := &nativeWindow{app: app, dpi: 96, hwnd: parent, mock: newMockService()}
		d.app.module = moduleSQL
		s := d.app.currentSession()
		s.assetID = "orders-prod"
		d.panes = map[int]*editor.Pane{s.id: p}
		p.SetText("SELECT 1;")
		// 终态
		s.status = st
		if st == statusDone {
			s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}}
		}
		// 编辑器仍可写
		n := len(p.GetText())-1
		p.SetSelection(n, n)
		p.SetText("SELECT 1;X")
		if p.GetText() != "SELECT 1;X" {
			p.Destroy()
			t.Fatalf("status=%v editor not operable", st)
		}
		d.runCurrent()
		if d.app.runningSession != s.id {
			p.Destroy()
			t.Fatalf("status=%v cannot run again", st)
		}
		p.Destroy()
	}
}

// D3440: 关闭运行中的标签后立即重开，旧事件不影响新会话。
func TestV32CloseRunningTabThenReopen(t *testing.T) {
	d, done := v32evWin(t)
	defer done()
	s := d.app.currentSession()
	d.runCurrent()
	oldID, oldRun := s.id, s.runID
	// 关闭（移除会话）
	d.app.sessions = d.app.sessions[1:]
	if d.app.active >= len(d.app.sessions) {
		d.app.active = 0
	}
	// 立即重开
	fresh := &session{id: 901, name: "reopened", assetID: "orders-prod", view: defaultView(), text: "SELECT 9;"}
	d.app.sessions = append(d.app.sessions, fresh)
	d.app.active = len(d.app.sessions) - 1
	// 旧事件投递
	d.onRunEvent(runEvent{sessionID: oldID, runID: oldRun, kind: evtResult, status: statusFailed})
	if fresh.status == statusFailed {
		t.Fatalf("old event leaked into reopened session")
	}
	if fresh.text != "SELECT 9;" {
		t.Fatalf("reopened draft changed: %q", fresh.text)
	}
	_ = wapi.RECT{}
}



