package audit

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

func seed(t *testing.T) (*Store, []Record) {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	base := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	recs := []Record{
		{ID: "q1", Module: ModuleSQL, Action: "run-query", RefID: "run-1",
			AssetID: "asset-a", Environment: core.EnvProduction,
			Target: "reader@db1:5432/prod", State: "succeeded",
			StartedAt: base, FinishedAt: base.Add(time.Second), Duration: time.Second,
			Counts: map[string]int64{"rows": 100}, Source: SourceLocal,
			SQLPreview: "SELECT * FROM 生产服务器清单"},
		{ID: "q2", Module: ModuleSQL, Action: "run-query", RefID: "run-2",
			AssetID: "asset-b", Environment: core.EnvTesting,
			Target: "reader@db2:5432/test", State: "failed",
			ErrorKind: core.ErrTimeout, Message: "查询超时",
			StartedAt: base.Add(time.Minute), FinishedAt: base.Add(time.Minute).Add(30 * time.Second),
			Duration: 30 * time.Second, Counts: map[string]int64{"rows": 0}, Source: SourceLocal,
			SQLPreview: "SELECT pg_sleep(60)"},
		{ID: "q3", Module: ModuleAPI, Action: "http-request", RefID: "req-1",
			Target: "https://api.example.com/health", State: "succeeded",
			StartedAt: base.Add(2 * time.Minute), Duration: 200 * time.Millisecond,
			Counts: map[string]int64{"bytes": 512}, Source: SourceLocal},
		{ID: "q4", Module: ModuleSQL, Action: "run-query", RefID: "run-3",
			AssetID: "asset-a", Environment: core.EnvProduction,
			Target: "reader@db1:5432/prod", State: "canceled",
			ErrorKind: core.ErrCanceled, Message: "用户取消",
			StartedAt: base.Add(3 * time.Minute), Duration: 5 * time.Second, Source: SourceLocal},
	}
	for _, rec := range recs {
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	return store, recs
}

func TestQueryFilters(t *testing.T) {
	store, _ := seed(t)
	cases := []struct {
		name  string
		f     Filter
		want  int
		first string // 首条 ID（升序）
	}{
		{"全部", Filter{}, 4, "q1"},
		{"仅 SQL", Filter{Modules: []Module{ModuleSQL}}, 3, "q1"},
		{"仅成功", Filter{States: []string{"succeeded"}}, 2, "q1"},
		{"超时错误", Filter{ErrorKinds: []core.ErrorKind{core.ErrTimeout}}, 1, "q2"},
		{"生产资产", Filter{AssetIDs: []core.AssetID{"asset-a"}}, 2, "q1"},
		{"测试环境", Filter{Environments: []core.Environment{core.EnvTesting}}, 1, "q2"},
		{"时间窗", Filter{TimeFrom: time.Date(2026, 1, 10, 9, 1, 0, 0, time.UTC), TimeTo: time.Date(2026, 1, 10, 9, 2, 0, 0, time.UTC)}, 2, "q2"}, // 含端点
		{"最短耗时", Filter{MinDuration: 29 * time.Second}, 1, "q2"},
		{"最长耗时", Filter{MaxDuration: time.Second}, 2, "q1"},
		{"自由文本", Filter{FreeText: "生产服务器清单"}, 1, "q1"},
		{"本地来源", Filter{Sources: []string{SourceLocal}}, 4, "q1"},
		{"组合", Filter{Modules: []Module{ModuleSQL}, States: []string{"failed"}}, 1, "q2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			page, total, err := store.Query(c.f, QueryPage{})
			if err != nil {
				t.Fatal(err)
			}
			if total != c.want {
				t.Fatalf("总数 %d ≠ %d", total, c.want)
			}
			_ = page
			// 分页取第一条验证顺序。
			first, _, err := store.Query(c.f, QueryPage{Limit: 1})
			if err != nil {
				t.Fatal(err)
			}
			if len(first) == 1 && first[0].ID != c.first {
				t.Fatalf("首条 %s ≠ %s", first[0].ID, c.first)
			}
		})
	}
}

func TestQueryNewestFirstAndPaging(t *testing.T) {
	store, _ := seed(t)
	f := Filter{NewestFirst: true}
	page, total, err := store.Query(f, QueryPage{Offset: 0, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || len(page) != 2 || page[0].ID != "q4" || page[1].ID != "q3" {
		t.Fatalf("最新在前分页错误: %+v", page)
	}
	page2, _, _ := store.Query(f, QueryPage{Offset: 2, Limit: 2})
	if len(page2) != 2 || page2[0].ID != "q2" || page2[1].ID != "q1" {
		t.Fatalf("第二页错误: %+v", page2)
	}
	page3, _, _ := store.Query(f, QueryPage{Offset: 4, Limit: 2})
	if len(page3) != 0 {
		t.Fatalf("越界页应为空: %d", len(page3))
	}
}

// 时间窗按记录归属时间判定：缺少开始时间时回退完成时间（与桌面 UI 同口径）。
func TestQueryTimeWindowFallsBackToFinishedAt(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	for _, rec := range []Record{
		{ID: "w1", Module: ModuleSQL, Action: "run-query", RefID: "run-w1", State: "succeeded", FinishedAt: base.Add(time.Minute)},
		{ID: "w2", Module: ModuleSQL, Action: "run-query", RefID: "run-w2", State: "succeeded", FinishedAt: base.Add(-time.Minute)},
		{ID: "w3", Module: ModuleSQL, Action: "run-query", RefID: "run-w3", State: "succeeded", FinishedAt: base.Add(3 * time.Minute)},
		{ID: "w4", Module: ModuleSQL, Action: "run-query", RefID: "run-w4", State: "succeeded", StartedAt: base.Add(time.Minute), FinishedAt: base.Add(90 * time.Second)},
	} {
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name string
		f    Filter
		want []string
	}{
		{"下限", Filter{TimeFrom: base}, []string{"w1", "w3", "w4"}},
		{"上限", Filter{TimeTo: base.Add(2 * time.Minute)}, []string{"w1", "w2", "w4"}},
		{"时间窗", Filter{TimeFrom: base, TimeTo: base.Add(2 * time.Minute)}, []string{"w1", "w4"}},
	} {
		page, total, err := store.Query(c.f, QueryPage{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range page {
			got = append(got, r.ID)
		}
		if total != len(c.want) || !slices.Equal(got, c.want) {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestGetDetail(t *testing.T) {
	store, _ := seed(t)
	rec, ok, err := store.Get("q2")
	if err != nil || !ok {
		t.Fatalf("详情查询失败: %v %v", ok, err)
	}
	if rec.ErrorKind != core.ErrTimeout || rec.Counts["rows"] != 0 {
		t.Fatalf("详情字段错误: %+v", rec)
	}
	if _, ok, _ := store.Get("missing"); ok {
		t.Fatal("缺失 ID 应返回 false")
	}
}

// 审计计数与真实执行结果核对：跑 3 条模拟执行并接线审计。
func TestAuditCountMatchesExecution(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)

	events := core.NewDispatcher()
	resolver := okResolverAudit{}
	runSvc := exec.NewService(events, resolver)
	runSvc.RegisterRunner(core.DriverPostgres, &auditRunner{})

	started := time.Now()
	// 订阅执行事件 → RecordOnce（幂等）。
	target := DescribeTarget("reader", "db", 5432, "demo")
	events.Subscribe(func(ev core.Event) {
		rec, ok := RecordForRun(ev, target, "SELECT 1", started)
		if !ok {
			return
		}
		if _, err := svc.RecordOnce(rec); err != nil {
			t.Errorf("审计写入失败: %v", err)
		}
	})
	// 成功（50 行）。
	runner := &auditRunner{rows: 50}
	runSvc.RegisterRunner(core.DriverPostgres, runner)
	id1, err := runSvc.Start(context.Background(), exec.Request{
		SessionID: "s1", Target: roTargetAudit(), SQL: "SELECT 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitRunTerminal(t, runSvc, id1)
	// 失败。
	runner.err = core.NewError(core.ErrInternal, "pg", "语法错误", nil)
	id2, _ := runSvc.Start(context.Background(), exec.Request{SessionID: "s1", Target: roTargetAudit(), SQL: "SELECT 2"})
	waitRunTerminal(t, runSvc, id2)
	runner.err = nil
	// 取消。
	runner.delay = 300 * time.Millisecond
	id3, _ := runSvc.Start(context.Background(), exec.Request{SessionID: "s1", Target: roTargetAudit(), SQL: "SELECT 3"})
	time.Sleep(50 * time.Millisecond)
	runSvc.Cancel(id3)
	waitRunTerminal(t, runSvc, id3)
	runSvc.Close()

	// 核对：3 条记录，状态与计数与真实执行一致。
	recs, total, err := store.Query(Filter{Modules: []Module{ModuleSQL}}, QueryPage{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(recs) != 3 {
		t.Fatalf("应有 3 条审计: total=%d page=%d", total, len(recs))
	}
	byRef := map[string]Record{}
	for _, rec := range recs {
		byRef[rec.RefID] = rec
	}
	if recs1, ok := byRef[string(id1)]; !ok || recs1.State != "succeeded" || recs1.Counts["rows"] != 50 {
		t.Fatalf("成功记录计数错误: %+v", recs1)
	}
	if recs2, ok := byRef[string(id2)]; !ok || recs2.State != "failed" || recs2.ErrorKind != core.ErrInternal {
		t.Fatalf("失败记录错误: %+v", recs2)
	}
	if recs3, ok := byRef[string(id3)]; !ok || recs3.State != "canceled" {
		t.Fatalf("取消记录错误: %+v", recs3)
	}
	// 本地来源标记 UI 可直接使用。
	for _, rec := range recs {
		if rec.Source != SourceLocal {
			t.Fatalf("来源标记错误: %+v", rec)
		}
		if rec.SessionID != "s1" {
			t.Fatalf("会话归属错误: %+v", rec)
		}
	}
}

func waitRunTerminal(t *testing.T, svc *exec.Service, id core.RunID) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, state, ok := svc.ActiveRun(); !ok || state.Terminal() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("执行未在期限内到达终态")
}

type okResolverAudit struct{}

func (okResolverAudit) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{"password": "x"}, nil
}

func roTargetAudit() core.Target {
	return core.Target{
		AssetID: core.NewAssetID(), Driver: core.DriverPostgres,
		Host: "127.0.0.1", Port: 5432, Database: "demo",
		CredentialRef: "cred-1", ReadOnly: true,
	}
}

type auditRunner struct {
	rows  int
	delay time.Duration
	err   *core.Error
}

func (a *auditRunner) RunQuery(ctx context.Context, _ core.Target, _ core.Secrets, _ string, limit int) (*core.ResultSnapshot, error) {
	if a.delay > 0 {
		select {
		case <-time.After(a.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if a.err != nil {
		return nil, a.err
	}
	rows := make([]core.Row, a.rows)
	for i := range rows {
		rows[i] = core.Row{{Value: int64(i), Text: "1"}}
	}
	return &core.ResultSnapshot{
		Columns:     []core.Column{{Name: "n", TypeName: "int4"}},
		Rows:        rows,
		ReadRows:    a.rows,
		Elapsed:     10 * time.Millisecond,
		CompletedAt: time.Now(),
	}, nil
}
