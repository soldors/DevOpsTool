package main

// ct_m2_test.go · M2：索引/外键/触发器模型、页签绘制与选择面板、便捷录入回归。

import (
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// ① 索引：新增/唯一/复合列顺序进入 DDL。
func TestCTIndexesInPlan(t *testing.T) {
	dr := ctTestDraft(sqlident.Postgres)
	dr.TableName = "t_index"
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1},
		{Name: "a", Type: "INT"}, {Name: "b", Type: "INT"}}
	i := dr.ctAddIndex()
	dr.ctSetIndexColumns(i, []string{"b", "a"})
	dr.Indexes[i].Unique = true
	plan := ctBuildPlan(dr)
	sql := plan.ctPlanSQL()
	if !strings.Contains(sql, `CREATE UNIQUE INDEX "ix_t_index" ON "dbo"."t_index" ("b", "a")`) {
		t.Fatalf("composite unique index missing (issues=%+v):\n%s", plan.Issues, sql)
	}
	// 索引列顺序 = 用户选择顺序（不得被排序）
	if idx := strings.Index(sql, `("b", "a")`); idx < 0 {
		t.Fatal("index column order lost")
	}
}

// ② 外键：本地列/引用列按顺序映射，动作进入 DDL；数量不匹配要报错。
func TestCTForeignKeyOrdering(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.TableName = "t_fk"
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1},
		{Name: "t_id", Type: "BIGINT"}, {Name: "t_code", Type: "NVARCHAR", Length: "32"}}
	f := dr.ctAddForeignKey()
	dr.ctSetFKLocalColumns(f, []string{"t_id", "t_code"})
	dr.FKs[f].RefTable, dr.FKs[f].RefSchema = "parent", "dbo"
	dr.ctSetFKRefColumns(f, []string{"id", "code"})
	dr.FKs[f].OnDelete = "CASCADE"
	dr.FKs[f].OnUpdate = "NO ACTION"
	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 {
		t.Fatalf("unexpected issues: %+v", plan.Issues)
	}
	sql := plan.ctPlanSQL()
	for _, want := range []string{
		"FOREIGN KEY ([t_id], [t_code])",
		"REFERENCES [dbo].[parent] ([id], [code])",
		"ON DELETE CASCADE",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("fk plan missing %q:\n%s", want, sql)
		}
	}
	// 本地列多于引用列 → 校验报错
	dr.FKs[f].RefColumns = dr.FKs[f].RefColumns[:1]
	if issues := ctValidateDraft(dr); !ctHasIssue(issues, "数量必须一致") {
		t.Fatalf("mismatched columns must be reported: %+v", issues)
	}
}

// ③ 触发器：PostgreSQL 生成函数+触发器两条语句；草稿默认值按方言。
func TestCTTriggersInPlan(t *testing.T) {
	for _, dialect := range []string{sqlident.Postgres, sqlident.MSSQL, sqlident.MySQL, sqlident.Oracle} {
		dr := ctTestDraft(dialect)
		dr.TableName = "t_trg"
		dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
		idx := dr.ctAddTrigger()
		if idx != 0 || dr.Triggers[0].Name == "" || len(dr.Triggers[0].Events) == 0 {
			t.Fatalf("%s: trigger draft incomplete: %+v", dialect, dr.Triggers)
		}
		plan := ctBuildPlan(dr)
		sql := plan.ctPlanSQL()
		if !strings.Contains(strings.ToUpper(sql), "TRIGGER") {
			t.Fatalf("%s: plan must contain a trigger:", dialect)
		}
		if dialect == sqlident.Postgres && !strings.Contains(sql, "LANGUAGE plpgsql") {
			t.Fatalf("pg trigger must emit a function:\n%s", sql)
		}
	}
}

// ④ 预设字段：按方言生成类型，插入后名称唯一、不带主键顺序。
func TestCTPresets(t *testing.T) {
	for _, dialect := range []string{sqlident.MSSQL, sqlident.Postgres, sqlident.MySQL, sqlident.Oracle} {
		dr := ctTestDraft(dialect)
		dr.Fields = nil
		presets := ctPresetsFor(dialect)
		if len(presets) < 3 {
			t.Fatalf("%s: presets too few: %d", dialect, len(presets))
		}
		idx := dr.ctInsertPreset(presets[1]) // 审计列
		if len(idx) != 4 {
			t.Fatalf("%s: audit preset should add 4 fields, got %d", dialect, len(idx))
		}
		// 再次插入：名称必须去重
		idx2 := dr.ctInsertPreset(presets[1])
		if dr.Fields[idx2[0]].Name == dr.Fields[idx[0]].Name {
			t.Fatalf("%s: duplicate preset names not deduped", dialect)
		}
		for _, i := range idx {
			if dr.Fields[i].PKOrder != 0 || dr.Fields[i].Identity {
				t.Fatalf("%s: preset must not set PK/identity: %+v", dialect, dr.Fields[i])
			}
		}
	}
}

// ⑤ 字段改名：索引列与外键本地列同步，不留悬空引用。
func TestCTRenameFieldUpdatesReferences(t *testing.T) {
	dr := ctTestDraft(sqlident.Postgres)
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}, {Name: "old_name", Type: "TEXT"}}
	dr.Indexes = []ctIndex{{Name: "ix1", Columns: []string{"old_name"}}}
	dr.FKs = []ctForeignKey{{Name: "fk1", Columns: []string{"old_name", "id"},
		RefTable: "t2", RefColumns: []string{"a", "b"}}}
	dr.ctRenameField(1, "new_name")
	if dr.Fields[1].Name != "new_name" {
		t.Fatal("rename failed")
	}
	if dr.Indexes[0].Columns[0] != "new_name" {
		t.Fatalf("index column not updated: %+v", dr.Indexes[0])
	}
	if dr.FKs[0].Columns[0] != "new_name" || dr.FKs[0].Columns[1] != "id" {
		t.Fatalf("fk local columns not updated: %+v", dr.FKs[0])
	}
	// 改名不得影响引用列
	if dr.FKs[0].RefColumns[0] != "a" {
		t.Fatalf("ref columns must stay: %+v", dr.FKs[0])
	}
}

// ⑥ 复制字段定义：只复制定义（名称唯一、不带主键/标识）。
func TestCTCopyFieldDefs(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
	src := []ctField{{Name: "name", Type: "NVARCHAR", Length: "120", Comment: "名称"},
		{Name: "id", Type: "BIGINT", Identity: true, PKOrder: 2}}
	idx := dr.ctCopyFieldDefs(src)
	if len(idx) != 2 {
		t.Fatalf("copy count=%d", len(idx))
	}
	if dr.Fields[idx[0]].Type != "NVARCHAR" || dr.Fields[idx[0]].Length != "120" {
		t.Fatalf("type/len not copied: %+v", dr.Fields[idx[0]])
	}
	if dr.Fields[idx[1]].Name != "id_2" || dr.Fields[idx[1]].PKOrder != 0 || dr.Fields[idx[1]].Identity {
		t.Fatalf("copy must dedupe name and drop PK/identity: %+v", dr.Fields[idx[1]])
	}
}

// ⑦ 三个 M2 页签都能绘制并登记动作。
func TestCTM2TabsPaintHits(t *testing.T) {
	for tab, wants := range map[int][]string{
		ctTabIndexes:  {"ct-add-index", "ct-idx-cols", "ct-idx-unique", "ct-del-index"},
		ctTabFKs:      {"ct-add-fk", "ct-fk-local", "ct-fk-table", "ct-fk-ref", "ct-fk-ondelete", "ct-del-fk"},
		ctTabTriggers: {"ct-add-trigger", "ct-trigger-timing", "ct-trigger-events", "ct-edit-trigger-body", "ct-del-trigger"},
	} {
		d, s := ctPageHarness(t, 96, sqlident.MSSQL)
		draft := s.ct
		draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}, {Name: "a", Type: "INT"}}
		draft.ctAddIndex()
		draft.ctSetIndexColumns(0, []string{"a"})
		draft.ctAddForeignKey()
		draft.ctAddTrigger()
		draft.ActiveTab = tab
		ctPaintPageForTest(t, d, s)
		kinds := map[string]bool{}
		for _, r := range d.hits.regions {
			kinds[r.action.kind] = true
		}
		for _, want := range wants {
			if !kinds[want] {
				t.Fatalf("tab %d missing hit %q (have %v)", tab, want, kinds)
			}
		}
	}
}

// ⑧ 选择面板：多选按点击顺序、单选点选即生效、取消不改草稿。
func TestCTPickerSelection(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.Postgres)
	draft := s.ct
	draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1},
		{Name: "a", Type: "INT"}, {Name: "b", Type: "INT"}}
	draft.ctAddIndex()
	d.ctOpenPicker("idx-cols", "选择索引列", draft.ctColumnNames(), true, 0, nil)
	if !d.ctPicker.open || len(d.ctPicker.items) != 3 {
		t.Fatalf("picker not opened: %+v", d.ctPicker)
	}
	// 按 b → a 顺序勾选
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "2", s.id)})
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "1", s.id)})
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-confirm", "", s.id)})
	if got := strings.Join(draft.Indexes[0].Columns, ","); got != "b,a" {
		t.Fatalf("picker order=%q want b,a", got)
	}
	if d.ctPicker.open {
		t.Fatal("picker must close after confirm")
	}
	// 单选：点选即生效
	d.ctOpenPicker("preset", "预设", []string{"审计列", "软删除"}, false, -1, nil)
	before := len(draft.Fields)
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "0", s.id)})
	if len(draft.Fields) != before+4 {
		t.Fatalf("preset insert failed: %d", len(draft.Fields))
	}
	// 取消不改草稿
	d.ctOpenPicker("idx-cols", "选择索引列", draft.ctColumnNames(), true, 0, draft.Indexes[0].Columns)
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-cancel", "", s.id)})
	if got := strings.Join(draft.Indexes[0].Columns, ","); got != "b,a" {
		t.Fatalf("cancel must not change draft: %q", got)
	}
}

// ⑨ 从已加载的其它表复制字段：列表来自对象树，只复制定义。
func TestCTCopyFieldsFromCachedTable(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	s.explorer.nodes = map[string]*explorerNode{}
	draft := s.ct
	draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
	// 构造对象树里已加载的源表及其列
	tableID := "explorer:7:pg1:db:orders/schema:dbo/group:table/t_src"
	src := &explorerNode{id: tableID, parent: "group", asset: "pg1", label: "t_src",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "dbo", Name: "t_src"}}
	col1 := &explorerNode{id: tableID + "/c1", parent: tableID, asset: "pg1", label: "name",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: "orders", Schema: "dbo",
			Name: "name", Detail: "nvarchar(120)", Comment: "名称"}}
	col2 := &explorerNode{id: tableID + "/c2", parent: tableID, asset: "pg1", label: "amount",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: "orders", Schema: "dbo",
			Name: "amount", Detail: "decimal(18,2)"}}
	src.children = []string{col1.id, col2.id}
	s.explorer.nodes = map[string]*explorerNode{tableID: src, col1.id: col1, col2.id: col2}

	refs := d.ctTableRefs()
	if len(refs) != 1 || refs[0] != "dbo.t_src" {
		t.Fatalf("table refs=%v", refs)
	}
	// 打开复制流程：先选表，再选列
	d.ctPickerForTab(s, "ct-copy-fields", "")
	if !d.ctPicker.open || d.ctPicker.kind != "copy-table" {
		t.Fatalf("copy-table picker not opened: %+v", d.ctPicker)
	}
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "0", s.id)})
	if !d.ctPicker.open || d.ctPicker.kind != "copy-cols" {
		t.Fatalf("copy-cols picker not opened: %+v", d.ctPicker)
	}
	t.Logf("before pick: kind=%q open=%v items=%v src=%q", d.ctPicker.kind, d.ctPicker.open, d.ctPicker.items, d.ctCopySourceTable)
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "0", s.id)})
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "1", s.id)})
	t.Logf("after pick: checked=%v order=%v defs=%+v", d.ctPicker.checked, d.ctPicker.order,
		d.ctCachedTableFields(d.ctCopySourceTable, []string{"name", "amount"}))
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-confirm", "", s.id)})
	if len(draft.Fields) != 3 {
		t.Fatalf("copy fields count=%d refs=%v cached=%v", len(draft.Fields), d.ctTableRefs(), d.ctCachedTableColumns("dbo.t_src"))
	}
	got := draft.Fields[1]
	if got.Name != "name" || got.Type != "nvarchar" || got.Length != "120" || got.PKOrder != 0 {
		t.Fatalf("copied field wrong: %+v", got)
	}
}

// ⑩ 外键引用表/引用列来自已加载对象树，选择后进入 DDL。
func TestCTForeignKeyFromCachedTables(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	s.explorer.nodes = map[string]*explorerNode{}
	draft := s.ct
	draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}, {Name: "pid", Type: "BIGINT"}}
	f := draft.ctAddForeignKey()
	draft.ctSetFKLocalColumns(f, []string{"pid"})
	// 源表与列
	tableID := "explorer:7:pg1:db:orders/schema:dbo/group:table/t_parent"
	src := &explorerNode{id: tableID, parent: "g", asset: "pg1", label: "t_parent",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "dbo", Name: "t_parent"}}
	col := &explorerNode{id: tableID + "/c1", parent: tableID, asset: "pg1", label: "id",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: "orders", Schema: "dbo", Name: "id"}}
	src.children = []string{col.id}
	s.explorer.nodes[tableID] = src
	s.explorer.nodes[col.id] = col

	d.ctPickerForTab(s, "ct-fk-table", "0")
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "0", s.id)})
	if draft.FKs[0].RefTable != "t_parent" || draft.FKs[0].RefSchema != "dbo" {
		t.Fatalf("fk ref table=%+v", draft.FKs[0])
	}
	d.ctPickerForTab(s, "ct-fk-ref", "0")
	if !d.ctPicker.open {
		t.Fatal("fk ref picker not opened")
	}
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-item", "0", s.id)})
	d.ctHandleAction(s, hitRegion{action: act("ct-pick-confirm", "", s.id)})
	if strings.Join(draft.FKs[0].RefColumns, ",") != "id" {
		t.Fatalf("fk ref columns=%v", draft.FKs[0].RefColumns)
	}
	plan := ctBuildPlan(draft)
	if len(plan.Issues) != 0 || !strings.Contains(plan.ctPlanSQL(), "REFERENCES [dbo].[t_parent]") {
		t.Fatalf("fk plan issue: %+v\n%s", plan.Issues, plan.ctPlanSQL())
	}
}

// ⑪ 删除被索引/外键引用的字段：依赖同步清理（确认由 ctConfirmYesNo 控制）。
func TestCTDeleteReferencedFieldCleansDependencies(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.Postgres)
	draft := s.ct
	prev := ctConfirmYesNo
	ctConfirmYesNo = func(uintptr, string) bool { return true }
	t.Cleanup(func() { ctConfirmYesNo = prev })
	draft.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}, {Name: "x", Type: "INT"}}
	draft.Indexes = []ctIndex{{Name: "ix_x", Columns: []string{"x"}}}
	draft.FKs = []ctForeignKey{{Name: "fk_x", Columns: []string{"x"}, RefTable: "t", RefColumns: []string{"id"}}}
	d.ctHandleAction(s, hitRegion{action: act("ct-delete-field", "1", s.id)})
	if len(draft.Fields) != 1 {
		t.Fatalf("field not deleted: %+v", draft.Fields)
	}
	if len(draft.Indexes) != 0 || len(draft.FKs) != 0 {
		t.Fatalf("dependent index/fk not cleaned: %+v %+v", draft.Indexes, draft.FKs)
	}
}

// ⑫ 两个入口打开的设计页都带完整 M2 能力：索引/外键/触发器可生成 DDL。
func TestCTM2EndToEndPlan(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.app.module = moduleSQL
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "ms1", Name: "SQL Server_1sjz", Environment: core.EnvTesting,
		Driver: core.DriverMSSQL, Host: "localhost", Port: 1433, Database: "IcsHis6",
		CredentialRef: "fixture", ReadOnly: false}); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	d.app.assets = []asset{{id: "ms1", name: "SQL Server_1sjz", driver: "SQL Server", db: "IcsHis6", kind: moduleSQL}}
	node := &explorerNode{id: "n1", asset: "ms1", label: "dbo",
		entry: browse.ExplorerEntry{Database: "IcsHis6", Schema: "dbo"}}
	d.ctOpenDesigner(node)
	s := d.app.currentSession()
	if s == nil || s.ct == nil {
		t.Fatal("designer not opened")
	}
	dr := s.ct
	dr.TableName = "biz_visit"
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", Identity: true, PKOrder: 1},
		{Name: "pid", Type: "BIGINT"}, {Name: "name", Type: "NVARCHAR", Length: "64"}}
	idx := dr.ctAddIndex()
	dr.ctSetIndexColumns(idx, []string{"name"})
	fk := dr.ctAddForeignKey()
	dr.ctSetFKLocalColumns(fk, []string{"pid"})
	dr.FKs[fk].RefTable = "parent"
	dr.ctSetFKRefColumns(fk, []string{"id"})
	dr.ctAddTrigger()
	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 {
		t.Fatalf("issues: %+v", plan.Issues)
	}
	sql := plan.ctPlanSQL()
	for _, want := range []string{"CREATE TABLE", "CREATE INDEX", "ADD CONSTRAINT", "CREATE TRIGGER"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("plan missing %q:\n%s", want, sql)
		}
	}
	if plan.ApplyBlocked == "" {
		t.Fatal("multi-statement plan must be routed to SQL tab")
	}
}
