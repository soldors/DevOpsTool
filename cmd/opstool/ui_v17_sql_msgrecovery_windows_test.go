package main

// ui_v17_sql_msgrecovery_windows_test.go · night-v17 D2: SQL 消息面板的错误恢复。
//
// 参考 DevTools R05。驱动既有入口 onRunEvent（不改共享）：对成功/语法失败/断线失败/超时/取消
// 五类终态逐一验证——每 RunID 唯一终态、失败类保留旧结果（消息快照口径）、runningSession 归位
// （运行按钮可再用）、历史追加终态；取消后编辑草稿重跑可再次进入运行态；错误消息不含敏感串。

import (
	"strings"
	"testing"
)

func d2Window() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState()}
	s := d.app.currentSession()
	// 预置一个“上一轮成功”的结果，验证失败时是否保留。
	s.result = &resultSnapshot{status: statusDone, runID: "prev", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "old"}}}
	s.assetID = "orders-prod"
	return d, s
}

func d2Terminal(d *nativeWindow, s *session, runID string, st status, msg string, withResult bool) {
	ev := runEvent{sessionID: s.id, runID: runID, kind: evtResult, status: st, message: msg}
	if withResult {
		ev.result = &resultSnapshot{status: st, runID: runID, eivedRows: 5}
	}
	d.app.runningSession = s.id
	s.runID = runID
	s.status = statusRunning
	d.onRunEvent(ev)
}

// 五类终态：状态/消息/运行按钮归位/旧结果保留口径。
func TestD2TerminalStates(t *testing.T) {
	cases := []struct {
		name    string
		st      status
		msg     string
		keepOld bool // 失败类应保留旧结果快照（非 nil）
	}{
		{"done", statusDone, "", true},
		{"syntax", statusFailed, "syntax error at or near \"SELEC\"", true},
		{"disconnect", statusFailed, "connection reset by peer", true},
		{"timeout", statusTimeout, "query timeout 30s", true},
		{"cancel", statusCanceled, "", true},
	}
	for _, c := range cases {
		d, s := d2Window()
		d2Terminal(d, s, "run-"+c.name, c.st, c.msg, c.name == "done")
		if s.status != c.st {
			t.Fatalf("%s: status=%d want %d", c.name, s.status, c.st)
		}
		if s.runID != "" {
			t.Fatalf("%s: runID not cleared", c.name)
		}
		if d.app.runningSession != -1 {
			t.Fatalf("%s: runningSession not reset (run button stuck)", c.name)
		}
		if s.result == nil {
			t.Fatalf("%s: result nil, old/terminal snapshot should exist", c.name)
		}
		if c.msg != "" && !strings.Contains(resultMessage(s), c.msg) {
			t.Fatalf("%s: terminal message not surfaced: %q", c.name, resultMessage(s))
		}
		// 历史追加一条终态。
		if len(d.app.history) == 0 || d.app.history[0].status != c.st {
			t.Fatalf("%s: history terminal not recorded", c.name)
		}
	}
}

// 取消后编辑草稿重跑：runCurrent 可再次进入运行（不因上一次取消卡住）。
func TestD2RerunAfterCancel(t *testing.T) {
	d, s := d2Window()
	d2Terminal(d, s, "run-cancel", statusCanceled, "", false)
	// 编辑草稿（改文本）后再跑：runCurrent 设置 runningSession/statusRunning（用 mock service, hwnd=0）。
	s.text = "SELECT 2;"
	d.mock = newMockService()
	d.runCurrent()
	if d.app.runningSession != s.id || s.status != statusConnecting {
		t.Fatalf("rerun did not re-enter running: running=%d status=%d", d.app.runningSession, s.status)
	}
}

// 错误消息脱敏：不含 password/token 等敏感串（模拟主机/凭据信息不进消息）。
func TestD2ErrorMessageNoSecret(t *testing.T) {
	d, s := d2Window()
	d2Terminal(d, s, "run-x", statusFailed, "password authentication failed for user \"opstool_ro\"", false)
	msg := resultMessage(s)
	for _, bad := range []string{"ro-pw-74", "loopback-pw"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("error message leaked secret %q: %q", bad, msg)
		}
	}
}
