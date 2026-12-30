//go:build windows

package main

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
)

func TestAuditDurationUnits(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{0, "0 ms"}, {17 * time.Millisecond, "17 ms"}, {999 * time.Millisecond, "999 ms"},
		{time.Second, "1.00 s"}, {1240 * time.Millisecond, "1.24 s"},
		{time.Minute, "1m 0s"}, {9*time.Minute + 27*time.Second, "9m 27s"},
		{time.Hour, "1h 0m"}, {2*time.Hour + 14*time.Minute + 59*time.Second, "2h 14m"},
	} {
		if got := formatAuditDuration(tc.d); got != tc.want {
			t.Errorf("duration %v = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestAuditActionLabels(t *testing.T) {
	for action, want := range map[string]string{
		"run-query": "SQL 查询", "export": "结果导出", "test-connection": "连接测试",
		"http-request": "HTTP 请求", "ssh-session": "SSH 会话", "sftp-download": "文件下载",
		"sftp-upload": "文件上传", "sftp-chmod": "修改权限", "sftp-mkdir": "新建目录",
		"sftp-rename": "重命名", "sftp-remove": "删除文件", "custom-Action": "custom-Action",
	} {
		if got := auditActionLabel(action); got != want {
			t.Errorf("action %q = %q, want %q", action, got, want)
		}
	}
}

func TestAuditProjectionMetadata(t *testing.T) {
	start := time.Date(2026, 12, 19, 9, 48, 12, 0, time.UTC)
	rec := audit.Record{ID: "audit-1", RefID: "run-2", CorrID: "chain-3", AssetID: "db-4",
		Environment: core.EnvProduction, Source: "local", ErrorKind: "invalid", SQLPreview: "SELECT 1",
		StartedAt: start, FinishedAt: start.Add(17 * time.Millisecond), Duration: 17 * time.Millisecond,
		Module: audit.ModuleSQL, Action: "run-query", State: "failed", Target: "db/master", Message: "denied",
		Counts: map[string]int64{"rows": 42, "attempt": 2, "bytes": 87, "truncated": 0}}
	h := auditHistoryEntry(rec)
	if h.id != rec.ID || h.refID != rec.RefID || h.corrID != rec.CorrID || h.assetID != string(rec.AssetID) || h.env != rec.Environment || h.source != rec.Source || h.errorKind != rec.ErrorKind || h.sqlPreview != rec.SQLPreview || !h.startedAt.Equal(rec.StartedAt) || !h.finishedAt.Equal(rec.FinishedAt) {
		t.Fatalf("lost audit metadata: %+v", h)
	}
	if h.module != "SQL" || h.title != rec.Action || h.target != rec.Target || h.status != statusFailed || h.elapsed != rec.Duration || h.detail != rec.Message || h.rows != 42 {
		t.Errorf("legacy history projection changed: %+v", h)
	}
	last := -1
	for _, value := range []string{"attempt=2", "bytes=87", "rows=42", "truncated=0"} {
		i := strings.Index(h.countsSummary, value)
		if i <= last {
			t.Fatalf("missing or unsorted %q in %q", value, h.countsSummary)
		}
		last = i
	}
	if again := auditHistoryEntry(rec); again != h {
		t.Errorf("projection is not stable: %+v vs %+v", again, h)
	}
}

func TestAuditRowsCombinedFilters(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	now := time.Now()
	match := audit.Record{ID: "hit", RefID: "Run42", CorrID: "Trace17", Target: "DbWest/master", Module: audit.ModuleSQL,
		Action: "run-query", Environment: core.EnvProduction, State: "failed", Duration: 500 * time.Millisecond,
		StartedAt: now.Add(-time.Second), FinishedAt: now.Add(-500 * time.Millisecond), SQLPreview: "SELECT UserName", Message: "Denied"}
	filter := auditState{view: "production", moduleFilter: "SQL", statusFilter: "failed", period: "7d", minDuration: 500 * time.Millisecond, targetFilter: "dbwest", search: "username", corrFilter: "Trace17"}
	for _, tc := range []struct {
		name   string
		change func(*audit.Record)
	}{
		{"environment", func(r *audit.Record) { r.Environment = core.EnvTesting }},
		{"module", func(r *audit.Record) { r.Module = audit.ModuleAPI }},
		{"state", func(r *audit.Record) { r.State = "succeeded" }},
		{"period", func(r *audit.Record) { r.StartedAt = now.AddDate(0, 0, -9); r.FinishedAt = r.StartedAt.Add(r.Duration) }},
		{"duration", func(r *audit.Record) { r.Duration = 499 * time.Millisecond }},
		{"target", func(r *audit.Record) { r.Target = "db-east/master" }},
		{"search", func(r *audit.Record) { r.SQLPreview = "SELECT 1" }},
		{"correlation", func(r *audit.Record) { r.CorrID = "Trace170" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			miss := match
			miss.ID = "miss"
			tc.change(&miss)
			d.app.history = []historyEntry{auditHistoryEntry(miss), auditHistoryEntry(match)}
			d.app.audit = filter
			if rows := d.auditRows(); len(rows) != 1 || rows[0].id != "hit" {
				t.Errorf("combined filters returned %+v", rows)
			}
		})
	}
	d.app.history = []historyEntry{auditHistoryEntry(match)}
	for _, query := range []string{"RUN-QUERY", "DBWEST", "USERNAME", "DENIED", "run42", "trace17", "sql", "SQL 查询"} {
		d.app.audit = auditState{moduleFilter: "全部", search: query}
		if rows := d.auditRows(); len(rows) != 1 {
			t.Errorf("search %q missed matching entry", query)
		}
	}
	for state, want := range map[string]int{"failed": 1, "timed-out": 1, "canceled": 0, "succeeded": 0} {
		rec := match
		rec.State = state
		d.app.history = []historyEntry{auditHistoryEntry(rec)}
		d.app.audit = auditState{view: "errors", moduleFilter: "全部"}
		if got := len(d.auditRows()); got != want {
			t.Errorf("errors view for %s: got %d, want %d", state, got, want)
		}
	}
}

func TestAuditEnvironmentDisplayAndSSHAttribution(t *testing.T) {
	for _, tc := range []struct {
		env  environment
		want core.Environment
	}{
		{envProd, core.EnvProduction}, {envTest, core.EnvTesting}, {envDev, core.EnvDevelopment}, {envCustom, core.EnvCustom},
	} {
		host := sshHost{id: "host", env: tc.env}
		if got := auditSSHEnv(host); got != tc.want {
			t.Fatalf("SSH %v => %q", tc.env, got)
		}
		rec := auditRecordForSFTPManage(host, "chmod", "/tmp", time.Now(), nil)
		if rec.Environment != tc.want {
			t.Fatalf("SFTP got %s", rec.Environment)
		}
		if e, ok := auditDetailEnv(auditHistoryEntry(rec)); !ok || e != tc.env {
			t.Fatalf("detail %v %v", e, ok)
		}
	}
	for _, h := range []historyEntry{{module: "SQL", env: core.EnvTesting}, {module: "API"}, {module: "SSH", env: "unknown"}} {
		if _, ok := auditDetailEnv(h); ok {
			t.Fatal("unexpected environment", h)
		}
	}
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	if _, _, env := d.sshAuditParts(nil); env != "" {
		t.Fatal("missing session got default environment")
	}
	paintFollowupAudit(d, v5WorkArea(1280, 800))
	for _, hit := range d.hits.regions {
		if hit.action.kind == "audit-view" && hit.action.a == "production" {
			t.Fatal("production shortcut still visible")
		}
	}
}
