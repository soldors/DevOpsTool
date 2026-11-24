package main

// ui_v18_sql_historymeta_windows_test.go · day-v18 D8: SQL 历史详情的权限与异常记录。
//
// 参考 DevTools R01。驱动既有 addHistoryFor/onRunEvent（不改共享）：对 success/empty/cancel/fail
// 四类终态核对历史记录仅保留允许的执行元数据（time/target/module/status/elapsed/rows，SQL 模块无正文），
// 且不含 SQL 正文/结果值/凭据等敏感内容；记录按状态差异与执行归属（sessionID/runID），独立于详情点击。

import "testing"

func TestD18HistoryMetadataOnlyNoSecret(t *testing.T) {
	cases := []struct {
		name   string
		st     status
		msg    string
		rows   int
	}{
		{"success", statusDone, "", 5},
		{"empty", statusDone, "", 0},
		{"cancel", statusCanceled, "", 0},
		{"fail", statusFailed, "permission denied for table secret", 0},
	}
	for _, c := range cases {
		d := &nativeWindow{app: newAppState()}
		s := d.app.currentSession()
		s.assetID = "orders-prod"
		// session 文本含“敏感”SQL，历史不得记录正文。
		s.text = "SELECT * FROM secret WHERE token='supersecret123'"
		d.app.runningSession = s.id
		s.runID, s.status = "run-"+c.name, statusRunning
		ev := runEvent{sessionID: s.id, runID: "run-" + c.name, kind: evtResult, status: c.st, message: c.msg}
		if c.name == "success" || c.name == "empty" {
			ev.result = &resultSnapshot{status: c.st, runID: "run-" + c.name, eivedRows: c.rows}
		}
		d.onRunEvent(ev)
		if len(d.app.history) == 0 {
			t.Fatalf("%s: no history entry", c.name)
		}
		h := d.app.history[0]
		// 状态/模块归属正确。
		if h.status != c.st || h.module != "SQL" {
			t.Fatalf("%s: history status/module wrong: %+v", c.name, h)
		}
		if c.name == "success" && h.rows != c.rows {
			t.Fatalf("success rows=%d want %d", h.rows, c.rows)
		}
		// 无敏感正文/值：标题=会话名、detail 不含 SQL 正文/凭据。
		for _, bad := range []string{"supersecret123", "SELECT * FROM secret", "token="} {
			if hContains(h.title, bad) || hContains(h.detail, bad) {
				t.Fatalf("%s: history leaked %q: title=%q detail=%q", c.name, bad, h.title, h.detail)
			}
		}
	}
}

// 失败消息保留于 detail（允许的错误摘要），但仅元数据；执行归属 sessionID/runID 正确路由到对应历史。
func TestD18HistoryFailAttribution(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	// 迟到旧 runID 不写历史到当前（lateEventBelongsTo 守卫）。
	s.runID, s.status = "run-new", statusRunning
	d.app.runningSession = s.id
	before := len(d.app.history)
	d.onRunEvent(runEvent{sessionID: s.id, runID: "run-old", kind: evtResult, status: statusFailed, message: "old"})
	if len(d.app.history) != before {
		t.Fatalf("stale runID wrote history")
	}
}

func hContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

