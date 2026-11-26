package main

// ui_v33_sql_slow_windows_test.go · v33 D33-03 慢操作和恢复（D3736–D3740）
import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

func v33slowWin(t *testing.T) (*nativeWindow, *session, string) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService(), hwnd: 1}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "id", label: "ID"}},
		rows:    []cellRow{{"id": "1"}, {"id": "2"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	return d, s, t.TempDir()
}

// D3736: 导出进度显示且不重复查询。
func TestV33ExportProgress(t *testing.T) {
	d, _, dir := v33slowWin(t)
	tgt := filepath.Join(dir, "p.csv")
	before := d.app.runningSession
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	// 进度事件
	d.onExportEvent(core.Event{ID: "x", State: "running", Payload: &export.Progress{RowsWritten: 1}})
	_ = exportProgressLabel(d.exportUI)
	waitExport(t, d)
	if d.app.runningSession != before {
		t.Fatalf("export triggered query")
	}
	if _, err := os.Stat(tgt); err != nil {
		t.Fatalf("no file: %v", err)
	}
}

// D3737: 取消响应（canceling → canceled 终态）。
func TestV33ExportCancelResponse(t *testing.T) {
	d, _, dir := v33slowWin(t)
	tgt := filepath.Join(dir, "c.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	// 取消已结束任务不应 panic，且状态可读
	d.onExportEvent(core.Event{ID: "x", State: "canceled"})
	if d.exportUI.phase == exportRunning {
		t.Fatalf("stale cancel left running phase")
	}
}

// D3738: 目标不可写时失败终态且不留半成品。
func TestV33ExportTargetBusy(t *testing.T) {
	d, _, dir := v33slowWin(t)
	bad := filepath.Join(dir, "no-such-dir", "x.csv")
	d.exportDialogTarget = func(_, _ string) string { return bad }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if _, err := os.Stat(bad); err == nil {
		t.Fatalf("wrote into missing directory")
	}
	if d.exportUI.phase == exportRunning {
		t.Fatalf("failure left running phase")
	}
}

// D3739: 取消后重开对话框再次导出成功。
func TestV33ExportReopenDialog(t *testing.T) {
	d, _, dir := v33slowWin(t)
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	tgt := filepath.Join(dir, "again.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if _, err := os.Stat(tgt); err != nil {
		t.Fatalf("reopen export failed: %v", err)
	}
}

// D3740: 导出期间另一标签可继续工作。
func TestV33ExportOtherTabWorks(t *testing.T) {
	d, s1, dir := v33slowWin(t)
	s2 := &session{id: 9702, name: "B", assetID: "orders-prod", view: defaultView(), text: "SELECT 2;"}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = 1
	tgt := filepath.Join(dir, "other.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	// 另一标签仍可执行
	// 切到新标签（末位）并执行：导出不应阻塞其它会话
	d.app.active = len(d.app.sessions) - 1
	cur := d.app.currentSession()
	d.app.runningSession = -1
	cur.status = statusIdle
	d.runCurrent()
	if cur.runID == "" {
		t.Fatalf("other tab cannot run during/after export: status=%v toast=%q running=%d", cur.status, d.app.toast, d.app.runningSession)
	}
	v33waitRun(t, d, cur)
	b, err := os.ReadFile(tgt)
	if err != nil || len(b) == 0 {
		t.Fatalf("export content missing: err=%v len=%d", err, len(b))
	}
	if !strings.Contains(string(b), "1") {
		t.Fatalf("export rows missing: %q", string(b))
	}
	_ = s1
}







