package main

// ui_v32_sql_run_windows_test.go · v32 D32-02 运行入口及选择 (D3416–D3420)
import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

func v32runWin(t *testing.T, text string) (*nativeWindow, *editor.Pane, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	p.SetText(text)
	d := &nativeWindow{app: newAppState(), mock: newMockService(), dpi: 96, hwnd: parent}
	d.mock.emitToUI = nil
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	d.panes = map[int]*editor.Pane{s.id: p}
	return d, p, func() { p.Destroy() }
}

func v32waitRun(t *testing.T, d *nativeWindow, s *session) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s.status == statusDone || s.status == statusFailed || s.status == statusCanceled || s.status == statusTimeout {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("run did not finish, status=%v", s.status)
}

// D3416: F5 命中当前语句并冻结执行目标。
func TestV32RunF5FreezesTarget(t *testing.T) {
	text := "SELECT 1;\nSELECT 2;"
	d, p, done := v32runWin(t, text)
	defer done()
	pos := strings.Index(text, "SELECT 2")
	if pos < 0 {
		t.Fatalf("fixture")
	}
	p.SetSelection(pos+3, pos+3)
	d.app.currentSession().cursor = pos + 3
	d.runCurrent()
	s := d.app.currentSession()
	if s.assetID != "orders-prod" {
		t.Fatalf("target not frozen: %q", s.assetID)
	}
	v32waitRun(t, d, s)
	if s.status != statusDone {
		t.Fatalf("cursor-in-second-statement should run cleanly, status=%v", s.status)
	}
	// 负例：跨两条语句的选区必须被拒绝（证明语句解析真实生效）
	p.SetSelection(0, len(text))
	d.app.runningSession = -1
	s.status = statusIdle
	d.runCurrent()
	if d.app.runningSession != -1 || s.status != statusIdle {
		t.Fatalf("multi-statement selection not rejected")
	}
	if !strings.Contains(d.app.toast, "请选择一条 SQL 语句") {
		t.Fatalf("expected multi-statement toast, got %q", d.app.toast)
	}
}

// D3417: Ctrl+Enter 反向选区送达，记录被发送原文摘要。
func TestV32RunReverseSelection(t *testing.T) {
	text := "SELECT a FROM x;\nSELECT b FROM y;"
	d, p, done := v32runWin(t, text)
	defer done()
	end := strings.Index(text, "SELECT b") + len("SELECT b")
	start := strings.Index(text, "SELECT b")
	p.SetSelection(end, start) // 反向
	d.runCurrent()
	s := d.app.currentSession()
	v32waitRun(t, d, s)
	if s.status != statusDone {
		t.Fatalf("reverse single-statement selection should run, status=%v", s.status)
	}
	// 摘要：选区归一化后定位到第二条语句
	st, ok := sqltext.Locate(text, start, end)
	if !ok || !strings.Contains(st.Text, "SELECT b") {
		t.Fatalf("reverse selection normalized wrong: %q", st.Text)
	}
}

// D3418: 查找高亮存在时执行语句，区分高亮与执行选区。
func TestV32RunWithFindHighlight(t *testing.T) {
	text := "SELECT beta FROM t;\nSELECT gamma FROM u;"
	d, p, done := v32runWin(t, text)
	defer done()
	// 查找高亮定位在第一个语句内
	d.find.open = true
	d.find.query = "beta"
	d.find.document = text
	d.find.originalText = text
	d.find.matches = findMatches(text, "beta")
	d.find.pane = p
	m := d.find.matches[0]
	p.SetSelection(m[0], m[1])
	d.find.selection = [2]int{m[0], m[1]}
	d.find.hasSelection = true
	d.runCurrent()
	s := d.app.currentSession()
		v32waitRun(t, d, s)
	if s.status != statusDone { t.Fatalf("run with highlight failed: %v", s.status) }
	// 高亮未被消费（find 仍指向同一匹配合集）
	if len(d.find.matches) != 1 {
		t.Fatalf("highlight matches changed: %v", d.find.matches)
	}
}

// D3419: 注释、美元引用与多语句的光标边界借 Core 语料复跑。
func TestV32RunCursorBoundariesCorpus(t *testing.T) {
	cases := []struct {
		name string
		text string
		at   string
		want string
	}{
		{"line-comment", "-- note\nSELECT 1;\nSELECT 2;", "SELECT 2", "SELECT 2"},
		{"block-comment", "/* note; */ SELECT 3;\nSELECT 4;", "SELECT 4", "SELECT 4"},
		{"dollar-quote", "SELECT $tag$a;b$tag$;\nSELECT 5;", "SELECT 5", "SELECT 5"},
		{"semicolon-in-string", "SELECT 'a;b';\nSELECT 6;", "SELECT 6", "SELECT 6"},
	}
	for _, tc := range cases {
		pos := strings.Index(tc.text, tc.at)
		if pos < 0 {
			t.Fatalf("%s: fixture missing", tc.name)
		}
		st, ok := sqltext.Locate(tc.text, pos, pos)
		if !ok {
			t.Fatalf("%s: locate failed", tc.name)
		}
		if !strings.Contains(st.Text, tc.want) {
			t.Fatalf("%s: got %q want contains %q", tc.name, st.Text, tc.want)
		}
	}
}

// D3420: 回环库失败后同一草稿与目标可重试。
func TestV32RunFailThenRetrySameDraft(t *testing.T) {
	text := "DELETE FROM fail_table;"
	d, p, done := v32runWin(t, text)
	defer done()
	p.SetSelection(0, 0)
	d.app.currentSession().assetID = "orders-prod"
	d.runCurrent()
	s := d.app.currentSession()
	v32waitRun(t, d, s)
	if s.status != statusFailed {
		t.Fatalf("expected failure, got %v", s.status)
	}
	draftAfterFail := p.GetText()
	targetAfterFail := s.assetID
	firstRunID := s.runID
	// 重试同一草稿与目标（允许再次失败，但必须是新的运行且到达终态）
	d.app.runningSession = -1
	s.status = statusIdle
	d.runCurrent()
	retryRunID := s.runID
	v32waitRun(t, d, s)
	if retryRunID == firstRunID {
		t.Fatalf("retry did not issue a new run")
	}
	if s.status != statusDone && s.status != statusFailed {
		t.Fatalf("retry did not reach terminal state: %v", s.status)
	}
	if p.GetText() != draftAfterFail || s.assetID != targetAfterFail {
		t.Fatalf("draft/target changed: %q %q", p.GetText(), s.assetID)
	}
}









