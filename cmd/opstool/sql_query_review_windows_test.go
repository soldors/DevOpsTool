package main

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	coreexec "opstool/internal/core/exec"
)

type sqlQueryReviewRunner struct {
	d24RecordingQueryAdapter
	failSQL string
}

func (a sqlQueryReviewRunner) RunQuery(ctx context.Context, target core.Target, secrets core.Secrets, sql string, limit int) (*core.ResultSnapshot, error) {
	if sql == a.failSQL {
		a.sql <- sql
		return nil, core.NewError(core.ErrInvalid, "review.query", "fixture query failed", nil)
	}
	return a.d24RecordingQueryAdapter.RunQuery(ctx, target, secrets, sql, limit)
}

func newSQLQueryReviewWindow(t *testing.T, driver core.Driver, failSQL string) (*nativeWindow, *session, <-chan string, <-chan core.Event) {
	t.Helper()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	a, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	asset := assets.Record{
		ID: "review-sql", Name: "SQL review", Environment: core.EnvTesting,
		Driver: driver, Host: "127.0.0.1", Port: 5432, CredentialRef: "fixture",
	}
	if err := a.Save(asset); err != nil {
		t.Fatal(err)
	}
	s.assetID = string(asset.ID)
	adapter := sqlQueryReviewRunner{d24RecordingQueryAdapter{sql: make(chan string, 8)}, failSQL}
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 8)
	t.Cleanup(events.Subscribe(func(e core.Event) {
		if e.Kind == core.EventRun && core.RunState(e.State).Terminal() {
			terminal <- e
		}
	}))
	queries := coreexec.NewService(events, adapter)
	queries.RegisterRunner(driver, adapter)
	t.Cleanup(queries.Close)
	d.live = &liveWorkbench{ctx: context.Background(), assets: a, queries: queries}
	return d, s, adapter.sql, terminal
}

func TestSQLQueryReviewBatchExecutesEveryStatement(t *testing.T) {
	for _, tc := range []struct {
		name, failSQL string
		stopOnError   bool
	}{
		{name: "all-succeed", stopOnError: true},
		{name: "continue-after-error", failSQL: "SELECT 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, s, sent, terminal := newSQLQueryReviewWindow(t, core.DriverPostgres, tc.failSQL)
			batches := []string{"SELECT 1", "SELECT 2", "SELECT 3"}
			d.startScriptBatch(s, batches, strings.Join(batches, ";"), tc.stopOnError, "review")
			// An old terminal event for this tab must not advance the current batch.
			firstID := s.runID
			d.onLiveEvent(core.Event{Kind: core.EventRun, ID: "older-run", SessionID: core.SessionID(strconv.Itoa(s.id)), State: string(core.RunSucceeded)})
			if s.runID != firstID || s.batchRun == nil || s.batchRun.idx != 1 {
				t.Fatalf("old terminal event changed the current batch: %v", s.batchLog)
			}
			for i, want := range batches {
				if s.batchRun == nil {
					t.Fatalf("stopped before batch %d: %v", i+1, s.batchLog)
				}
				select {
				case e := <-terminal:
					if e.ID != s.runID {
						t.Fatalf("unexpected terminal event: %+v", e)
					}
					if got := <-sent; got != want {
						t.Fatalf("batch %d: submitted %q, wanted %q", i+1, got, want)
					}
					d.onLiveEvent(e)
				case <-time.After(3 * time.Second):
					t.Fatalf("batch %d did not terminate: %v", i+1, s.batchLog)
				}
			}
			if s.batchRun != nil || !strings.Contains(strings.Join(s.batchLog, "\n"), "[完成]") {
				t.Fatalf("batch chain did not finish: %v", s.batchLog)
			}
		})
	}
}

func TestSQLQueryReviewBatchStopsOnSubmissionRejection(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.startScriptBatch(s, []string{"SELECT 1", "SELECT 2"}, "SELECT 1; SELECT 2", false, "review")
	if s.batchRun != nil || s.runID != "" {
		t.Fatalf("rejected batch left a running chain: %v", s.batchLog)
	}
	log := strings.Join(s.batchLog, "\n")
	if !strings.Contains(log, "第 1 批提交失败") || strings.Contains(log, "[完成]") {
		t.Fatalf("unexpected batch log: %q", log)
	}
}

func TestSQLQueryReviewOnlyPlanRunCanSetPlanView(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  status
	}{
		{name: "success", end: statusDone},
		{name: "failure", end: statusFailed},
		{name: "canceled", end: statusCanceled},
		{name: "timeout", end: statusTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, s := v4TestSession()
			defer p17ReleaseWindowGDI(d, d.painter)
			s.runID, s.planRunID = "explain", "explain"
			d.onRunEvent(runEvent{sessionID: s.id, runID: "old", kind: evtResult, status: statusFailed})
			if s.planRunID != "explain" {
				t.Fatal("an old event cleared the current plan run")
			}
			plan := &resultSnapshot{columns: []column{{key: "v"}}, rows: []cellRow{{"v": "actual plan"}}}
			d.onRunEvent(runEvent{sessionID: s.id, runID: s.runID, kind: evtResult, status: tc.end, result: plan})
			if s.planRunID != "" {
				t.Fatal("the terminal event did not clear the plan run")
			}
			if tc.end == statusDone && (s.view.resultTab != 2 || s.planText != "actual plan\n") {
				t.Fatalf("plan missing: tab=%d text=%q", s.view.resultTab, s.planText)
			}
			lastPlan := s.planText
			s.runID, s.view.resultTab = "plain", 0
			result := &resultSnapshot{columns: []column{{key: "v"}}, rows: []cellRow{{"v": "ordinary result"}}}
			d.onRunEvent(runEvent{sessionID: s.id, runID: s.runID, kind: evtResult, status: statusDone, result: result})
			if s.view.resultTab != 0 || s.planText != lastPlan || s.result != result {
				t.Fatalf("ordinary result was treated as a plan: tab=%d text=%q", s.view.resultTab, s.planText)
			}
		})
	}
}

func TestSQLQueryReviewEditorRunsTSQLBracketIdentifier(t *testing.T) {
	d, s, sent, terminal := newSQLQueryReviewWindow(t, core.DriverMSSQL, "")
	const query = "SELECT 1 AS [left;right]"
	s.text = query + "; SELECT 2;"
	s.cursor = strings.Index(s.text, "right")
	d.runCurrent()
	select {
	case e := <-terminal:
		if got := <-sent; got != query {
			t.Fatalf("submitted %q, wanted %q", got, query)
		}
		d.onLiveEvent(e)
	case <-time.After(3 * time.Second):
		t.Fatalf("no query was submitted: %q", d.app.toast)
	}
}
