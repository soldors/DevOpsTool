// G77 · 跨模块审计写入、归属与旧历史兼容（外部测试包）。

package core_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/exec"
)

// 旧 JSONL 历史（含 G21 前格式）可读取。
func TestLegacyJSONLReadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	legacy := strings.Join([]string{
		`{"v":1,"id":"h1","module":"sql","action":"run-query","refId":"run-1","target":"reader@db:5432/demo","state":"succeeded","startedAt":"2025-07-01T00:00:00Z","finishedAt":"2025-07-01T00:00:01Z","durationNanos":1000000000}`,
		`{"v":1,"id":"h2","module":"sql","action":"export","refId":"xfers-1","target":"reader@db:5432/demo","state":"succeeded","startedAt":"2025-07-02T00:00:00Z","finishedAt":"2025-07-02T00:00:00Z","durationNanos":1000,"counts":{"rows":10}}`,
		"", // 空行跳过
	}, "\n")
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := audit.Open(path)
	if err != nil {
		t.Fatalf("旧 JSONL 应可读: %v", err)
	}
	defer store.Close()
	recs, corrupt, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if corrupt != 0 || len(recs) != 2 {
		t.Fatalf("旧记录数: %d (损坏 %d)", len(recs), corrupt)
	}
	// 旧记录上继续追加。
	if err := store.Append(audit.Record{Module: audit.ModuleSQL, Action: "run-query", RefID: "run-new", State: "failed", Target: "t"}); err != nil {
		t.Fatal(err)
	}
	recs2, _, _ := store.ReadAll()
	if len(recs2) != 3 {
		t.Fatalf("追加后记录数: %d", len(recs2))
	}
}

// 三模块事件与 SQL 唯一归属；搜索能筛选终态。
func TestCrossModuleOwnershipAndSearch(t *testing.T) {
	store, err := audit.Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := audit.NewService(store)
	started := time.Now().Add(-time.Minute)

	// 同 RefID "run-77" 出现在 SQL（终态）+ 导出 + HTTP + SSH + SFTP。
	entries := []audit.Record{
		{Module: audit.ModuleSQL, Action: "run-query", RefID: "run-77", State: "succeeded", Target: "reader@db/demo", Counts: map[string]int64{"rows": 5}},
		{Module: audit.ModuleSFTP, Action: "export", RefID: "xfers-export-77", State: "succeeded", Target: "reader@db/demo"},
		{Module: audit.ModuleAPI, Action: "http-request", RefID: "run-77", State: "failed", Target: "https://h/api", ErrorKind: core.ErrTimeout},
		{Module: audit.ModuleSSH, Action: "ssh-session", RefID: "run-77", State: "closed", Target: "ops@h:22"},
		{Module: audit.ModuleSFTP, Action: "sftp-download", RefID: "xfers-download-77", State: "canceled", Target: "ops@h:22/f.bin"},
	}
	for _, rec := range entries {
		rec.Source = audit.SourceLocal
		rec.StartedAt = started
		rec.FinishedAt = started.Add(time.Second)
		if _, err := svc.RecordOnce(rec); err != nil {
			t.Fatal(err)
		}
		// 重复投递（模拟 UI 重放）。
		if _, err := svc.RecordOnce(rec); err != nil {
			t.Fatal(err)
		}
	}
	// 各模块独立一条。
	for _, m := range []audit.Module{audit.ModuleSQL, audit.ModuleSFTP, audit.ModuleAPI, audit.ModuleSSH} {
		_, total, err := store.Query(audit.Filter{Modules: []audit.Module{m}}, audit.QueryPage{})
		if err != nil {
			t.Fatal(err)
		}
		if m == audit.ModuleSFTP && total != 2 {
			t.Fatalf("SFTP 应 2 条: %d", total)
		}
		if m != audit.ModuleSFTP && total != 1 {
			t.Fatalf("模块 %s 应 1 条: %d", m, total)
		}
	}
	sftpAll, sftpTotal, _ := store.Query(audit.Filter{Modules: []audit.Module{audit.ModuleSFTP}}, audit.QueryPage{})
	_ = sftpAll
	if sftpTotal != 2 {
		t.Fatalf("SFTP 应 2 条: %d", sftpTotal)
	}
	// 终态筛选。
	_, failedTotal, _ := store.Query(audit.Filter{States: []string{"failed"}, ErrorKinds: []core.ErrorKind{core.ErrTimeout}}, audit.QueryPage{})
	if failedTotal != 1 {
		t.Fatalf("终态筛选: %d", failedTotal)
	}
	_, canceledTotal, _ := store.Query(audit.Filter{States: []string{"canceled"}}, audit.QueryPage{})
	if canceledTotal != 1 {
		t.Fatalf("取消筛选: %d", canceledTotal)
	}
}

// SQL 终态记录：来源目标保留原始（历史），行数入 Counts。
func TestSQLTerminalOwnership(t *testing.T) {
	store, err := audit.Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := audit.NewService(store)
	started := time.Now()

	ev := core.Event{
		Kind: core.EventRun, ID: "run-owner-1", SessionID: "sess-9", Generation: 2,
		State:   string(core.RunSucceeded),
		Payload: &exec.Result{RunID: "run-owner-1", Snapshot: &core.ResultSnapshot{Target: core.Target{AssetID: core.NewAssetID(), Database: "原始库"}, ReadRows: 7, Truncated: false, CompletedAt: time.Now()}},
	}
	rec, ok := audit.RecordForRun(ev, "reader@db:5432/原始库", "SELECT …", started)
	if !ok {
		t.Fatal("应映射")
	}
	if rec.Counts["rows"] != 7 {
		t.Fatalf("行数: %+v", rec.Counts)
	}
	if rec.SessionID != "sess-9" {
		t.Fatalf("会话归属: %+v", rec)
	}
	if _, err := svc.RecordOnce(rec); err != nil {
		t.Fatal(err)
	}
	got, total, _ := store.Query(audit.Filter{Modules: []audit.Module{audit.ModuleSQL}}, audit.QueryPage{})
	_ = got
	if total != 1 {
		t.Fatalf("SQL 唯一归属: %d", total)
	}
}
