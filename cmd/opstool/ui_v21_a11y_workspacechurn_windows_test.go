package main

import "testing"

func TestD21WorkspaceChurn(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	baseSessions := len(d.app.sessions)
	baseHistory := len(d.app.history)
	for round := 0; round < 15; round++ {
		d.newSession()
		s := d.app.currentSession()
		if s == nil || len(d.app.sessions) != baseSessions+1 {
			t.Fatalf("round %d: new session was not activated", round)
		}
		s.runID, s.status = "run-f", statusRunning
		d.app.runningSession = s.id
		d.onRunEvent(runEvent{sessionID: s.id, runID: s.runID, kind: evtResult, status: statusFailed, message: "synthetic failure"})
		if d.app.runningSession != -1 || s.status != statusFailed || s.runID != "" {
			t.Fatalf("round %d: failed query did not leave the running state", round)
		}
		if len(d.app.history) != baseHistory+round+1 || d.app.history[0].title != s.name {
			t.Fatalf("round %d: failed query history missing or belongs to another session", round)
		}

		s.view.resultTab = resultTabHistory
		d.sqlHistory.paintedRows = d.app.history[:1]
		row := act("sql-histrow", "", 0)
		d.dispatch(row)
		if !d.sqlHistory.detailOpen || d.sqlHistory.detail != d.app.history[0] {
			t.Fatalf("round %d: history detail did not open", round)
		}
		d.dispatch(act("hist-detail-close", "", 0))
		d.hits.reset()
		d.hits.addFocus(box(0, 0, 100, 20), row, "History row")
		d.focusIndex = -1
		d.restoreSQLHistoryFocus()
		hit, ok := d.hits.focusRect(d.focusIndex)
		if d.sqlHistory.detailOpen || d.sqlHistory.restoreFocus || !ok || hit.action != row {
			t.Fatalf("round %d: focus did not return to the history row", round)
		}

		d.setNativeTheme(true)
		if !d.app.theme.dark || !d.painter.theme.dark {
			t.Fatalf("round %d: dark theme did not reach the painter", round)
		}
		d.setNativeTheme(false)
		if d.app.theme.dark || d.painter.theme.dark {
			t.Fatalf("round %d: light theme did not reach the painter", round)
		}

		d.closeQuerySession(d.app.active, func() bool {
			t.Fatal("a settled session should close without a confirmation")
			return false
		})
		if len(d.app.sessions) != baseSessions || d.app.currentSession() == s {
			t.Fatalf("round %d: session was not removed", round)
		}
	}
}
