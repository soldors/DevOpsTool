package main

// ct_model_sql_test.go · 新建表设计器：草稿模型与 DDL 计划（M1/M2 结构层）。

import (
	"strings"
	"testing"

	"opstool/internal/core/sqlident"
)

func ctTestDraft(dialect string) *ctDraft {
	return ctNewDraft(&ctTarget{AssetID: "a1", AssetName: "orders-prod", Database: "orders",
		Schema: "dbo", Dialect: dialect, Driver: "SQL Server"})
}

// ① 字段编辑原语：新增/复制/上移/删除，且删除会同步清理索引、外键与主键顺序。
func TestCTFieldEditingPrimitives(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.Fields = nil
	id := dr.ctAddField(ctField{Name: "id", Type: "BIGINT", PKOrder: 1})
	nameIdx := dr.ctAddField(ctField{Name: "name", Type: "NVARCHAR", Length: "200"})
	if id != 0 || nameIdx != 1 || len(dr.Fields) != 2 {
		t.Fatalf("add field failed: %+v", dr.Fields)
	}
	// 复制：名称唯一、不带主键顺序、不继承标识列。
	dr.Fields[id].Identity = true
	dup := dr.ctDuplicateField(id)
	if dup != 1 || dr.Fields[dup].Name != "id_copy" {
		t.Fatalf("duplicate field: %+v", dr.Fields)
	}
	if dr.Fields[dup].PKOrder != 0 || dr.Fields[dup].Identity {
		t.Fatalf("duplicate must not clone PK order/identity: %+v", dr.Fields[dup])
	}
	// 排序。
	moved := dr.ctMoveField(dup, -1)
	if moved != 0 || dr.Fields[0].Name != "id_copy" {
		t.Fatalf("move up failed: %+v", dr.Fields)
	}
	if dr.ctMoveField(0, -1) != 0 || dr.ctMoveField(len(dr.Fields)-1, 1) != len(dr.Fields)-1 {
		t.Fatal("out-of-range move must be a no-op")
	}

	// 依赖清理：name 上建索引，id 上建外键，然后删除 name。
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}, {Name: "name", Type: "NVARCHAR", Length: "200"},
		{Name: "ref", Type: "BIGINT"}}
	dr.Indexes = []ctIndex{{Name: "ix_name", Columns: []string{"name"}},
		{Name: "ix_multi", Columns: []string{"name", "id"}}}
	dr.FKs = []ctForeignKey{{Name: "fk_ref", Columns: []string{"ref"}, RefTable: "t2", RefColumns: []string{"id"}}}
	dr.ctDeleteField(1) // name
	if len(dr.Indexes) != 1 || dr.Indexes[0].Name != "ix_multi" ||
		len(dr.Indexes[0].Columns) != 1 || dr.Indexes[0].Columns[0] != "id" {
		t.Fatalf("index columns not cleaned: %+v", dr.Indexes)
	}
	if len(dr.FKs) != 1 {
		t.Fatalf("unrelated FK must survive: %+v", dr.FKs)
	}
	// 删除被外键引用的本地列 → 整个外键移除。
	dr.ctDeleteField(1) // ref
	if len(dr.FKs) != 0 {
		t.Fatalf("FK on deleted column must be dropped: %+v", dr.FKs)
	}
}

// ② 主键顺序：复合主键按序号排序并压实。
func TestCTCompositePrimaryKeyOrder(t *testing.T) {
	dr := ctTestDraft(sqlident.Postgres)
	dr.Fields = []ctField{
		{Name: "tenant", Type: "BIGINT", PKOrder: 2},
		{Name: "id", Type: "BIGINT", PKOrder: 1},
		{Name: "note", Type: "TEXT"},
	}
	if got := strings.Join(dr.ctPrimaryKeyFields(), ","); got != "id,tenant" {
		t.Fatalf("pk order=%q want id,tenant", got)
	}
	dr.ctDeleteField(1) // 删除 id 后，tenant 应压实为 1
	if dr.Fields[1].PKOrder != 0 || dr.Fields[0].PKOrder != 1 {
		t.Fatalf("pk renumber failed: %+v", dr.Fields)
	}
}

// ③ 校验：空表名/空字段/重复字段/主键可空/不存在引用都会报问题。
func TestCTValidationReportsIssues(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.TableName = ""
	dr.Fields = nil
	issues := ctValidateDraft(dr)
	if !ctHasIssue(issues, "请输入表名") || !ctHasIssue(issues, "至少需要一个字段") {
		t.Fatalf("expected table/field issues: %+v", issues)
	}
	dr.TableName = "t"
	dr.Fields = []ctField{{Name: "id", Type: "INT", PKOrder: 1, Nullable: true},
		{Name: "id", Type: "", Nullable: true}}
	issues = ctValidateDraft(dr)
	if !ctHasIssue(issues, "主键列必须为 NOT NULL") || !ctHasIssue(issues, "字段名重复") ||
		!ctHasIssue(issues, "请选择类型") {
		t.Fatalf("expected per-field issues: %+v", issues)
	}
	dr.Indexes = []ctIndex{{Name: "ix_bad", Columns: []string{"missing"}}}
	if issues = ctValidateDraft(dr); !ctHasIssue(issues, "引用了不存在的字段 missing") {
		t.Fatalf("expected index issue: %+v", issues)
	}
	if issues = ctValidateDraft(nil); len(issues) == 0 {
		t.Fatal("nil draft must report an issue")
	}
}

func ctHasIssue(issues []ctIssue, substr string) bool {
	for _, i := range issues {
		if strings.Contains(i.String(), substr) || strings.Contains(i.Msg, substr) {
			return true
		}
	}
	return false
}

// ④ SQL Server 计划：引用/标识列/主键/注释/索引/外键齐全，且语义正确。
func TestCTPlanSQLServer(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.TableName = "biz_visit"
	dr.Comment = "业务访问"
	dr.Fields = []ctField{
		{Name: "id", Type: "BIGINT", Identity: true, PKOrder: 1},
		{Name: "name", Type: "NVARCHAR", Length: "200", Nullable: true, Comment: "名称"},
		{Name: "amount", Type: "DECIMAL", Length: "18", Scale: "2", Default: "0"},
	}
	dr.Indexes = []ctIndex{{Name: "ix_visit_name", Columns: []string{"name"}}}
	dr.FKs = []ctForeignKey{{Name: "fk_visit_ref", Columns: []string{"amount"}, RefTable: "t2",
		RefColumns: []string{"id"}, OnDelete: "CASCADE"}}

	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 {
		t.Fatalf("unexpected issues: %+v", plan.Issues)
	}
	sql := plan.ctPlanSQL()
	for _, want := range []string{
		"CREATE TABLE [dbo].[biz_visit]",
		"[id] BIGINT IDENTITY(1,1) NOT NULL",
		"[name] NVARCHAR(200) NULL",
		"[amount] DECIMAL(18,2) NOT NULL DEFAULT 0",
		"PRIMARY KEY ([id])",
		"sp_addextendedproperty",
		"MS_Description",
		"CREATE INDEX [ix_visit_name] ON [dbo].[biz_visit] ([name])",
		"ALTER TABLE [dbo].[biz_visit] ADD CONSTRAINT [fk_visit_ref] FOREIGN KEY ([amount]) REFERENCES [dbo].[t2] ([id]) ON DELETE CASCADE",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("plan missing %q\n---\n%s", want, sql)
		}
	}
	// 外键动作与注释语句共 5 条以上：多语句需引导到 SQL 标签。
	if plan.SingleStatement {
		t.Fatal("multi-statement plan must not be marked single")
	}
	if plan.ApplyBlocked == "" {
		t.Fatal("multi-statement plan must explain why direct apply is blocked")
	}
}

// ⑤ PostgreSQL 计划：引用、COMMENT ON、触发器函数+触发器两条语句。
func TestCTPlanPostgres(t *testing.T) {
	dr := ctTestDraft(sqlident.Postgres)
	dr.Target.Schema = "public"
	dr.TableName = "订单"
	dr.Fields = []ctField{{Name: "编号", Type: "BIGINT", PKOrder: 1},
		{Name: "name", Type: "VARCHAR", Length: "120", Nullable: true, Comment: "名称"}}
	dr.Indexes = []ctIndex{{Name: "ix_order_name", Unique: true, Columns: []string{"name"}}}
	dr.Triggers = []ctTrigger{{Name: "trg_audit", Timing: "AFTER", Events: []string{"INSERT"},
		Body: "-- audit\nINSERT INTO audit_log(op) VALUES ('ins');"}}

	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 {
		t.Fatalf("unexpected issues: %+v", plan.Issues)
	}
	sql := plan.ctPlanSQL()
	for _, want := range []string{
		`CREATE TABLE "public"."订单"`,
		`"编号" BIGINT NOT NULL`,
		`PRIMARY KEY ("编号")`,
		`COMMENT ON COLUMN "public"."订单"."name" IS '名称'`,
		`CREATE UNIQUE INDEX "ix_order_name"`,
		`CREATE OR REPLACE FUNCTION "public"."fn_trg_audit"() RETURNS trigger AS $$`,
		`CREATE TRIGGER "trg_audit" AFTER INSERT ON "public"."订单"`,
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("pg plan missing %q\n---\n%s", want, sql)
		}
	}
}

// ⑥ 单语句计划（仅建表）可直接应用。
func TestCTPlanSingleStatementAppliesDirectly(t *testing.T) {
	dr := ctTestDraft(sqlident.Postgres)
	dr.TableName = "simple"
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
	plan := ctBuildPlan(dr)
	if len(plan.Statements) != 1 || !plan.SingleStatement || plan.ApplyBlocked != "" {
		t.Fatalf("simple table should be directly applicable: %+v", plan)
	}
	if !strings.HasSuffix(plan.Statements[0].SQL, ";") {
		t.Fatalf("statement must end with semicolon: %q", plan.Statements[0].SQL)
	}
}

// ⑦ 方言能力：MySQL/Oracle 的多语句计划不能一键应用，但仍能生成草稿。
func TestCTDialectCapabilities(t *testing.T) {
	for _, dialect := range []string{sqlident.MySQL, sqlident.Oracle} {
		// 单语句（仅建表）在这些方言上可直接应用。
		dr := ctTestDraft(dialect)
		dr.TableName = "cap"
		dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
		plan := ctBuildPlan(dr)
		if len(plan.Issues) != 0 {
			t.Fatalf("%s unexpected issues: %+v", dialect, plan.Issues)
		}
		if !plan.SingleStatement || plan.ApplyBlocked != "" {
			t.Fatalf("%s: single CREATE TABLE should be directly applicable: %+v", dialect, plan)
		}
		if !strings.Contains(plan.ctPlanSQL(), "CREATE TABLE") {
			t.Fatalf("%s: plan must still generate SQL", dialect)
		}
		// 多语句（注释 + 索引）必须引导到 SQL 标签审阅执行。
		dr.Comment = "备注"
		dr.Indexes = []ctIndex{{Name: "ix_cap_id", Columns: []string{"id"}}}
		plan = ctBuildPlan(dr)
		if plan.ApplyBlocked == "" || plan.SingleStatement {
			t.Fatalf("%s: multi-statement plan must be routed to SQL tab: %+v", dialect, plan)
		}
	}
	caps := ctCapsFor(sqlident.MSSQL)
	if !caps.Identity || !caps.TableComment || !caps.Triggers || !caps.MultiStatementOK {
		t.Fatalf("mssql caps incomplete: %+v", caps)
	}
}

// ⑧ 指纹：编辑后变脏；标记基线后恢复干净。
func TestCTDraftFingerprintAndDirty(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	if ctDraftDirty(dr) {
		t.Fatal("fresh draft must not be dirty")
	}
	dr.Fields[0].Comment = "主键"
	if !ctDraftDirty(dr) {
		t.Fatal("edited draft must be dirty")
	}
	ctMarkBaseline(dr)
	if ctDraftDirty(dr) {
		t.Fatal("baseline must clear dirty")
	}
	dr.TableName = "changed"
	if !ctDraftDirty(dr) {
		t.Fatal("rename must be dirty")
	}
	if ctDraftFingerprint(nil) != ([32]byte{}) {
		t.Fatal("nil draft fingerprint must be zero")
	}
}

// ⑨ 保留字与中文标识符：引用后仍可建表。
func TestCTReservedAndChineseIdentifiers(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.TableName = "order"
	dr.Fields = []ctField{{Name: "select", Type: "INT", PKOrder: 1}, {Name: "用户编号", Type: "NVARCHAR", Length: "40"}}
	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 {
		t.Fatalf("reserved words must be allowed via quoting: %+v", plan.Issues)
	}
	sql := plan.ctPlanSQL()
	if !strings.Contains(sql, "[order]") || !strings.Contains(sql, "[select]") || !strings.Contains(sql, "[用户编号]") {
		t.Fatalf("reserved/chinese identifiers must be quoted:\n%s", sql)
	}
	if !ctIsReservedWord("SELECT") || ctIsReservedWord("biz_visit") {
		t.Fatal("reserved word detection wrong")
	}
}

// ⑩ 类型参数：只有需要长度的类型才拼接括号。
func TestCTColumnTypeRendering(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	cases := []struct {
		f    ctField
		want string
	}{
		{ctField{Type: "NVARCHAR", Length: "200"}, "NVARCHAR(200)"},
		{ctField{Type: "DECIMAL", Length: "18", Scale: "2"}, "DECIMAL(18,2)"},
		{ctField{Type: "BIGINT", Length: "99"}, "BIGINT"},
		{ctField{Type: "INT"}, "INT"},
	}
	for _, c := range cases {
		if got := ctColumnType(dr.Target.Dialect, c.f); got != c.want {
			t.Fatalf("ctColumnType(%+v)=%q want %q", c.f, got, c.want)
		}
	}
}
