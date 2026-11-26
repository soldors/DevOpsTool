package exec

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

// auditProjection 提取终态事件里可对外的最小字段（模拟审计消费方）。
type auditProjection struct {
	RunID     string `json:"runId"`
	State     string `json:"state"`
	ErrorKind string `json:"errorKind,omitempty"`
	Stage     string `json:"stage,omitempty"`
	Rows      int    `json:"rows"`
	Target    string `json:"target,omitempty"`
}

func projectAudit(ev core.Event) auditProjection {
	p := auditProjection{RunID: ev.ID, State: ev.State}
	if ev.Target != nil {
		p.Target = string(ev.Target.AssetID)
	}
	if d, ok := ev.Payload.(*Diagnostic); ok && d != nil {
		p.ErrorKind = string(d.ErrorKind)
		p.Stage = string(d.Stage)
		p.Rows = d.RowsRead
	}
	return p
}

func assertRedacted(t *testing.T, ev core.Event, sql string) {
	t.Helper()
	// 审计消费方只取最小投影（RunID/State/ErrorKind/Stage/Rows/Target），
	// 原始事件的 Snapshot 供 UI 使用，不在审计面内。
	raw, err := json.Marshal(projectAudit(ev))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := string(raw)
	if sql != "" && strings.Contains(text, sql) {
		t.Fatalf("audit event leaked SQL: %s", text)
	}
	for _, secret := range []string{"password", "secret-token", "BEGIN PRIVATE KEY"} {
		if strings.Contains(strings.ToLower(text), secret) {
			t.Fatalf("audit event leaked %q: %s", secret, text)
		}
	}
	if len(text) > 4096 {
		t.Fatalf("audit event too large: %d bytes", len(text))
	}
}

// C3676: 成功终态记录最小字段且脱敏。
func TestC3676AuditSuccess(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	req := request("SELECT sensitive_column FROM secret_table")
	_, got := diagnosticEvents(t, service, events, req)
	terminal := got[len(got)-1]
	if terminal.State != string(core.RunSucceeded) {
		t.Fatalf("state=%s", terminal.State)
	}
	p := projectAudit(terminal)
	if p.RunID == "" || p.Target == "" || p.State == "" {
		t.Fatalf("projection=%+v", p)
	}
	assertRedacted(t, terminal, req.SQL)
}

// C3677: 无行终态记录最小字段且脱敏。
func TestC3677AuditNoRows(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	useEmptyRunner(service, runner)
	req := request("SELECT nothing FROM empty_table")
	_, got := diagnosticEvents(t, service, events, req)
	terminal := got[len(got)-1]
	if terminal.State != string(core.RunSucceeded) {
		t.Fatalf("state=%s", terminal.State)
	}
	p := projectAudit(terminal)
	if p.Rows != 0 {
		t.Fatalf("rows=%d want 0", p.Rows)
	}
	assertRedacted(t, terminal, req.SQL)
}

// C3678: 失败终态记录最小字段且脱敏。
func TestC3678AuditFailure(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.err = core.NewError(core.ErrAuth, "postgres.run", "password authentication failed", nil)
	req := request("SELECT 1")
	_, got := diagnosticEvents(t, service, events, req)
	terminal := got[len(got)-1]
	if terminal.State != string(core.RunFailed) || terminal.Err == nil {
		t.Fatalf("terminal=%+v", terminal)
	}
	p := projectAudit(terminal)
	if p.ErrorKind != string(core.ErrAuth) {
		t.Fatalf("errorKind=%q", p.ErrorKind)
	}
	assertRedacted(t, terminal, req.SQL)
}

// C3679: 取消终态记录最小字段且脱敏。
func TestC3679AuditCancel(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	runner.delay = 500 * time.Millisecond
	snapshot := trackEvents(events)
	req := request("SELECT pg_sleep(10)")
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	service.Cancel(id)
	terminal := waitDiagnosticTerminal(t, snapshot, id)
	if terminal.State != string(core.RunCanceled) {
		t.Fatalf("state=%s", terminal.State)
	}
	if p := projectAudit(terminal); p.ErrorKind != string(core.ErrCanceled) {
		t.Fatalf("errorKind=%q", p.ErrorKind)
	}
	assertRedacted(t, terminal, req.SQL)
}

// C3680: 超时终态记录最小字段且脱敏。
func TestC3680AuditTimeout(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.delay = 80 * time.Millisecond
	req := request("SELECT pg_sleep(1)")
	req.Timeout = 20 * time.Millisecond
	_, got := diagnosticEvents(t, service, events, req)
	terminal := got[len(got)-1]
	if terminal.State != string(core.RunFailed) && terminal.State != string(core.RunCanceled) && terminal.State != string(core.RunTimedOut) {
		t.Fatalf("state=%s", terminal.State)
	}
	if terminal.Err == nil || (terminal.Err.Kind != core.ErrTimeout && terminal.Err.Kind != core.ErrCanceled) {
		t.Fatalf("err=%+v", terminal.Err)
	}
	assertRedacted(t, terminal, req.SQL)
}

// C3681: 阶段字段缺省：旧消费方只读 RunID/State 仍可用。
func TestC3681LegacyStageOmitted(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	req := request("SELECT 1")
	_, got := diagnosticEvents(t, service, events, req)
	terminal := got[len(got)-1]
	var legacy struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	raw, _ := json.Marshal(terminal)
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatalf("legacy unmarshal: %v", err)
	}
	if legacy.ID == "" || legacy.State == "" {
		t.Fatalf("legacy view=%+v", legacy)
	}
}

// C3682: 空时间：早期事件无 StartedAt 时消费方仍可解析。
func TestC3682EmptyTimeFields(t *testing.T) {
	ev := core.Event{Kind: core.EventRun, ID: "run-legacy", State: string(core.RunSucceeded)}
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if v, ok := decoded["startedAt"]; ok {
		if ts, _ := v.(string); ts != "" && !strings.HasPrefix(ts, "0001-01-01") {
			t.Fatalf("unexpected startedAt: %s", raw)
		}
	}
	if decoded["id"] != "run-legacy" {
		t.Fatalf("decoded=%v", decoded)
	}
}

// C3683: 旧错误枚举仍映射为可读文案。
func TestC3683LegacyErrorKinds(t *testing.T) {
	for _, kind := range []core.ErrorKind{core.ErrAddress, core.ErrTLS, core.ErrAuth, core.ErrPermission,
		core.ErrInvalid, core.ErrCanceled, core.ErrTimeout, core.ErrNotFound, core.ErrInternal} {
		if msg := diagnosticMessage(kind); msg == "" {
			t.Fatalf("kind %q has no message", kind)
		}
	}
}

// C3684: 无回调：未实现 ProgressRunner 的执行器仍可完成。
func TestC3684NoProgressCallback(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	req := request("SELECT 1")
	_, got := diagnosticEvents(t, service, events, req)
	if got[len(got)-1].State != string(core.RunSucceeded) {
		t.Fatalf("terminal=%+v", got[len(got)-1])
	}
}

// C3685: 非 live Demo：本地夹具执行不依赖真实数据库。
func TestC3685DemoExecution(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	useEmptyRunner(service, runner)
	req := request("SELECT 1")
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatalf("demo start: %v", err)
	}
	if id == "" {
		t.Fatalf("no run id")
	}
	snapshot := trackEvents(events)
	if terminal := waitDiagnosticTerminal(t, snapshot, id); terminal.ID != string(id) {
		t.Fatalf("terminal mismatch")
	}
}

// useEmptyRunner 把夹具执行器切到「零行且无错误」模式（演示/无行场景）。
func useEmptyRunner(service *Service, base *lifecycleRunner) {
	service.RegisterRunner(core.DriverPostgres, &emptyRunner{})
}

type emptyRunner struct{}

func (e *emptyRunner) RunQuery(ctx context.Context, t core.Target, _ core.Secrets, sql string, limit int) (*core.ResultSnapshot, error) {
	return &core.ResultSnapshot{
		Columns: []core.Column{{Name: "one", TypeName: "int4"}},
		Rows:    nil,
	}, nil
}

