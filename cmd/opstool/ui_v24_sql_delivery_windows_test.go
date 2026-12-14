package main

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	coreexec "opstool/internal/core/exec"
	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
	"opstool/internal/sqlstore"
)

type d24RecordingQueryAdapter struct{ sql chan string }

func (a d24RecordingQueryAdapter) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return nil, nil
}

func (a d24RecordingQueryAdapter) RunQuery(_ context.Context, target core.Target, _ core.Secrets, sql string, _ int) (*core.ResultSnapshot, error) {
	a.sql <- sql
	if target.ReadOnly {
		if err := sqltext.ValidateReadOnly(sql); err != nil {
			return nil, core.NewError(core.ErrPermission, "test.query", err.Error(), err)
		}
	}
	return &core.ResultSnapshot{}, nil
}

func TestD24EditorShortcutDeliversLongDraftToQueryAdapter(t *testing.T) {
	d := d24EditorWindow(t)
	// 该用例验证执行链路交付，不针对只读策略，显式声明可写策略。
	d.app.settings.ReadOnlyPolicy = ReadOnlyDefaultWritable
	a, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	asset := assets.Record{
		ID: "editor-test", Name: "Editor test", Environment: core.EnvTesting,
		Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433, CredentialRef: "fixture", ReadOnly: true,
	}
	if err := a.Save(asset); err != nil {
		t.Fatal(err)
	}
	adapter := d24RecordingQueryAdapter{sql: make(chan string, 8)}
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 8)
	t.Cleanup(events.Subscribe(func(e core.Event) {
		if e.Kind == core.EventRun && core.RunState(e.State).Terminal() {
			terminal <- e
		}
	}))
	queries := coreexec.NewService(events, adapter)
	queries.RegisterRunner(core.DriverMSSQL, adapter)
	t.Cleanup(queries.Close)
	d.live = &liveWorkbench{ctx: context.Background(), assets: a, queries: queries}

	first, second := d.app.sessions[0], d.app.sessions[1]
	first.assetID, second.assetID = string(asset.ID), string(asset.ID)
	const firstSQL = "SELECT '中文😀;订单' AS 结果"
	const secondSQL = "SELECT '第二会话' AS 结果"
	const unselected = "\n\nUPDATE example SET value = 1"
	prefix := "SELECT 1;\n" + strings.Repeat("-- 长草稿及带分号的注释;\n", 85)
	first.text, second.text = prefix+firstSQL+unselected, secondSQL+";"

	checkRun := func(s *session, want, previous string) string {
		t.Helper()
		id := s.runID
		if id == "" || id == previous || d.app.runningSession != s.id {
			t.Fatalf("run id=%q previous=%q runningSession=%d message=%q", id, previous, d.app.runningSession, d.app.toast)
		}
		select {
		case event := <-terminal:
			if event.ID != id || event.SessionID != core.SessionID(strconv.Itoa(s.id)) ||
				event.State != string(core.RunSucceeded) || event.Target == nil || !event.Target.ReadOnly {
				t.Fatalf("unexpected terminal event: %+v", event)
			}
			if sent := <-adapter.sql; sent != want {
				t.Errorf("adapter SQL = %q, want %q", sent, want)
			}
			d.onLiveEvent(event)
			if s.result == nil || s.result.runID != id || d.app.runningSession != -1 {
				t.Fatal("terminal result not routed to the originating session")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("query did not deliver a terminal event")
		}
		return id
	}

	d.activateSession(0)
	pane := d.panes[first.id]
	wantDraft := first.text
	if got := pane.GetText(); len(got) < 2048 || got != wantDraft {
		t.Fatalf("read-back has %d bytes, want %d", len(got), len(wantDraft))
	}
	pane.SetSelection(len(prefix)+len(firstSQL), len(prefix))
	wapi.SendMessageW(pane.Hwnd(), wmKeyDown, vkF5Key, 0)
	firstID := checkRun(first, firstSQL, "")
	if first.text != wantDraft {
		t.Fatal("execution replaced the editor draft with the selected statement")
	}
	pane.SetSelection(len(prefix)+len(firstSQL), len(wantDraft))
	d.runCurrent()
	if first.runID != "" || !strings.Contains(d.app.toast, "已拦截写入") {
		t.Fatal("a selected UPDATE was not blocked by read-only policy")
	}
	pane.SetSelection(len(prefix)+len(firstSQL), len(prefix)+len(firstSQL)+2)
	d.runCurrent()
	if first.runID != "" || !strings.Contains(d.app.toast, "SQL 为空") {
		t.Fatal("selecting only whitespace ran SQL outside the selection")
	}

	d.activateSession(1)
	secondPane := d.panes[second.id]
	secondPane.SetSelection(6, 0)
	d.sqlFindOpen()
	d.sqlFindAppend("第二会话")
	if !d.shortcut(editor.RunQuery) {
		t.Fatal("Ctrl+Enter's editor action was not handled")
	}
	checkRun(second, secondSQL, firstID)
	d.sqlFindClose()
	if anchor, caret := secondPane.SelectionEndpoints(); anchor != 6 || caret != 0 {
		t.Fatalf("find view after execution lost the original anchor/caret: %d/%d", anchor, caret)
	}
	if first.result == nil || first.result.runID != firstID {
		t.Fatal("running the second session overwrote the first result")
	}

	d.historyStore = sqlstore.OpenHistory(filepath.Join(t.TempDir(), "sql_history.jsonl"))
	const batchSQL = "SELECT 24;"
	d.startScriptBatch(second, []string{batchSQL}, batchSQL, true, "SQL script")
	checkRun(second, batchSQL, "")
	history := d.historyStore.Entries()
	if len(history) != 1 || history[0].SQL != batchSQL || history[0].Status != sqlstore.HistorySuccess {
		t.Fatalf("executed script batch missing from history: %+v", history)
	}

	const selected = "SELECT 51;\nSELECT 52"
	const draft = selected + unselected
	secondPane.SetText(draft)
	secondPane.SetSelection(0, len(selected))
	d.runCurrent()
	for _, want := range []string{"SELECT 51", "SELECT 52"} {
		if second.runID == "" {
			t.Fatalf("selected batch did not submit %q", want)
		}
		select {
		case event := <-terminal:
			if sent := <-adapter.sql; sent != want || event.ID != second.runID || event.State != string(core.RunSucceeded) {
				t.Fatalf("batch sent %q with state %q, want %q succeeded", sent, event.State, want)
			}
			d.onLiveEvent(event)
		case <-time.After(3 * time.Second):
			t.Fatalf("selected batch did not complete %q", want)
		}
	}
	if second.runID != "" || second.batchRun != nil || second.text != draft || secondPane.GetText() != draft {
		t.Fatal("selected batch did not finish cleanly or modified the document")
	}
}
