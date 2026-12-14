package main

// ct_m3_test.go · M3：SQL 预览/复制/打开到 SQL 标签、应用前复核与同名表保护、目录刷新范围。

import (
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// ① 预览与复制同一份计划：ctPlanSQL 稳定且和 ctBuildPlan 一致。
func TestCTPreviewMatchesPlan(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.TableName = "t_prev"
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1},
		{Name: "name", Type: "NVARCHAR", Length: "64", Comment: "名称"}}
	plan := ctBuildPlan(dr)
	first := plan.ctPlanSQL()
	second := ctBuildPlan(dr).ctPlanSQL()
	if first != second {
		t.Fatal("preview must be deterministic (same plan source)")
	}
	if len(plan.Statements) != 2 { // 建表 + 列注释
		t.Fatalf("statements=%d", len(plan.Statements))
	}
	if !strings.Contains(first, "CREATE TABLE") || !strings.Contains(first, "sp_addextendedproperty") {
		t.Fatalf("preview missing statements:\n%s", first)
	}
}

// ② 同名表保护：对象树里已有同名表 → 决策为 conflict，且预览不会被当成可应用。
func TestCTConflictWithExistingTable(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	s.explorer.nodes = map[string]*explorerNode{
		"t1": {id: "t1", asset: "pg1", label: "biz_visit",
			entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders",
				Schema: "public", Name: "biz_visit"}},
	}
	draft := s.ct
	draft.TableName = "biz_visit"
	draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
	draft.Conflict = d.ctNameConflict(s, draft)
	if !draft.Conflict {
		t.Fatal("existing table must be detected as a conflict")
	}
	plan := ctBuildPlan(draft)
	if !plan.HasConflict {
		t.Fatal("plan must carry the conflict flag")
	}
	if got := ctDecideApply(draft, nil); got.Kind != "conflict" {
		t.Fatalf("apply route=%q want conflict", got.Kind)
	}
	// 不同名 / 不同 schema 都不算冲突
	draft.TableName = "biz_visit_new"
	draft.Conflict = d.ctNameConflict(s, draft)
	if draft.Conflict {
		t.Fatal("different name must not conflict")
	}
	draft.TableName = "biz_visit"
	draft.Target.Schema = "other"
	draft.Conflict = d.ctNameConflict(s, draft)
	if draft.Conflict {
		t.Fatal("different schema must not conflict")
	}
}

// ③ 成功后的目录刷新只针对目标库/Schema 的「表」分类节点。
func TestCTRefreshTargetsTableCategory(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	dbID := "explorer:7:pg1:db:orders"
	groupID := dbID + "/group:table"
	db := &explorerNode{id: dbID, asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "orders"}, children: []string{groupID}}
	group := &explorerNode{id: groupID, parent: dbID, asset: "pg1", label: "表",
		request: browse.ExplorerRequest{Kind: browse.ExplorerTable},
		entry:   browse.ExplorerEntry{Database: "orders", Schema: "public"}}
	s.explorer.nodes = map[string]*explorerNode{dbID: db, groupID: group}

	s.ct.Target.NodeID = dbID
	if got := d.ctTableCategoryRefreshID(s, s.ct); got != groupID {
		t.Fatalf("refresh id=%q want table category %q", got, groupID)
	}
	// 直接从"表"分类打开时，刷新自己
	s.ct.Target.NodeID = groupID
	if got := d.ctTableCategoryRefreshID(s, s.ct); got != groupID {
		t.Fatalf("refresh id=%q want %q", got, groupID)
	}
}

// ④ 只读 + 多语句 + 单语句三条路由与确认前置条件。
func TestCTApplyRoutingMatrix(t *testing.T) {
	base := func() *ctDraft {
		dr := ctTestDraft(sqlident.Postgres)
		dr.TableName = "route_t"
		dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
		return dr
	}
	// 单语句 → confirm
	if got := ctDecideApply(base(), nil); got.Kind != "confirm" {
		t.Fatalf("simple → %q", got.Kind)
	}
	// 只读 → sql-tab
	ro := base()
	ro.Target.ReadOnly = true
	if got := ctDecideApply(ro, nil); got.Kind != "sql-tab" {
		t.Fatalf("readonly → %q", got.Kind)
	}
	// 多语句 → sql-tab
	multi := base()
	multi.Indexes = []ctIndex{{Name: "ix", Columns: []string{"id"}}}
	if got := ctDecideApply(multi, nil); got.Kind != "sql-tab" {
		t.Fatalf("multi → %q", got.Kind)
	}
	// 冲突优先于 multi（先告知不能覆盖）
	conflict := base()
	conflict.Conflict = true
	if got := ctDecideApply(conflict, nil); got.Kind != "conflict" {
		t.Fatalf("conflict → %q", got.Kind)
	}
	// 目标失效 → target
	if got := ctDecideApply(base(), errString("missing")); got.Kind != "target" {
		t.Fatalf("stale target → %q", got.Kind)
	}
}

// ⑤ 打开到 SQL 标签：同名表与多语句都会写入审阅注释（不直接执行）。
func TestCTOpenPlanInSQLTabAddsReviewNotes(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	draft := s.ct
	draft.TableName = "t_open"
	draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
	draft.Indexes = []ctIndex{{Name: "ix_t_open", Columns: []string{"id"}}}
	draft.Conflict = true
	before := len(d.app.sessions)
	d.ctOpenPlanInSQLTab(s, true)
	if len(d.app.sessions) != before+1 {
		t.Fatalf("SQL tab not opened: %d", len(d.app.sessions))
	}
	out := d.app.sessions[len(d.app.sessions)-1]
	if !strings.Contains(out.text, "CREATE TABLE") || !strings.Contains(out.text, "CREATE INDEX") {
		t.Fatalf("plan not carried to SQL tab:\n%s", out.text)
	}
	if !strings.Contains(out.text, "同名表") {
		t.Fatalf("conflict note missing:\n%s", out.text)
	}
	if out.runID != "" {
		t.Fatal("opening to SQL tab must not execute")
	}
}

// ⑥ 只读会话即使点击应用也只打开草稿（不得执行）。
func TestCTApplyOnReadOnlyNeverRuns(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	// 目标复核需要连接记录存在，否则会先按"目标失效"处理。
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "pg1", Name: "orders-prod", Environment: core.EnvTesting,
		Driver: core.DriverMSSQL, Host: "localhost", Port: 1433, Database: "orders",
		CredentialRef: "fixture", ReadOnly: false}); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	draft := s.ct
	rec, ok := store.Get("pg1")
	if !ok {
		t.Fatal("missing fixture")
	}
	draft.Target.connection = rec.Target()
	draft.Target.connection.Host = "changed.invalid"
	if d.ctTargetStillValid(draft) == nil {
		t.Fatal("changed host accepted")
	}
	draft.Target.connection = rec.Target()
	draft.TableName = "ro_apply"
	draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
	draft.Target.ReadOnly = true
	before := len(d.app.sessions)
	d.ctApplyPlan(s)
	if len(d.app.sessions) != before+1 {
		t.Fatalf("read-only apply should open a review tab, sessions=%d", len(d.app.sessions))
	}
	for _, sess := range d.app.sessions {
		if sess.runID != "" {
			t.Fatal("read-only target must never execute")
		}
	}
}
