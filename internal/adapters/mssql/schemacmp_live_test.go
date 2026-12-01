//go:build live

package mssql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/schemacmp"
)

// V36 是 SQL Server 结构快照 provider 的真库验收夹具：
// 独占的 LocalDB 实例、唯一命名的临时库、全合成 DDL，并用低权限登录验收
// 「只读目录 + 如实声明可观测范围」。
type v36Fixture struct {
	server   localDBFixture
	database string // 开启 ALLOW_SNAPSHOT_ISOLATION 的主夹具
	liteDB   string // 未开启快照隔离的对照库
	schema   string
	roLogin  string
	roPW     string
}

const v36Schema = "v36"

func newV36Fixture(t *testing.T) *v36Fixture {
	t.Helper()
	server := startLocalDBFixture(t)
	// 时间戳与自增序号共同保证同一次运行内的命名唯一（Windows 时钟粒度较粗，易撞值）。
	uniq := fmt.Sprintf("%d_%d_%d", os.Getpid(), time.Now().UnixNano(), localDBFixtureSeq.Add(1))
	fx := &v36Fixture{server: server, schema: v36Schema,
		// 库名逐夹具唯一：LocalDB 把数据文件落在用户目录，同名库在实例删除后仍留
		// 下 .mdf，下一次 CREATE DATABASE 会以 5170 失败。
		database: fmt.Sprintf("opstool_v36_%s", uniq),
		liteDB:   fmt.Sprintf("opstool_v36_lite_%s", uniq),
		roLogin:  fmt.Sprintf("opstool_v36_ro_%s", uniq),
		roPW:     fixturePassword()}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	script := strings.NewReplacer("@DB@", quoteIdent(fx.database), "@LITE@", quoteIdent(fx.liteDB),
		"@RO@", quoteIdent(fx.roLogin), "@PW@", fixtureSQLString(fx.roPW)).Replace(v36SeedSQL)
	if err := fx.runScript(t, ctx, script); err != nil {
		t.Fatalf("v36 seed: %v", err)
	}
	t.Cleanup(func() { fx.drop(t) })
	return fx
}

// runScript 以 UTF-8 文件输入执行夹具 DDL。sqlcmd 的 stdin 路径按控制台代码页解析，
// 中文与引号标识符会被拆坏，因此必须落盘并用 -f 65001（脚本含夹具口令，权限 0600，
// 随 t.TempDir() 自动清除）。sqlcmd 会话默认 QUOTED_IDENTIFIER OFF，夹具表带持久化
// 计算列与过滤索引，任何 DDL 都必须显式打开该选项，故在此统一前置。
func (fx *v36Fixture) runScript(t *testing.T, ctx context.Context, script string) error {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v36-fixture.sql")
	if err := os.WriteFile(path, []byte("SET QUOTED_IDENTIFIER ON;\nSET ANSI_NULLS ON;\nGO\n"+script), 0o600); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, fx.server.sqlcmd, "-S", fx.server.target.Host, "-E", "-C",
		"-b", "-h", "-1", "-f", "65001", "-i", path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("sqlcmd: %w: %s", err, out)
	}
	return nil
}

func (fx *v36Fixture) drop(t *testing.T) {
	t.Helper()
	dropCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// SQL Server 2019 不支持 `DROP LOGIN IF EXISTS`（2021/Azure 起才可用），需自行判存在。
	script := "DROP DATABASE IF EXISTS " + quoteIdent(fx.database) + ";\nGO\n" +
		"DROP DATABASE IF EXISTS " + quoteIdent(fx.liteDB) + ";\nGO\n" +
		"IF EXISTS (SELECT 1 FROM sys.server_principals WHERE name = " + fixtureSQLString(fx.roLogin) + ") DROP LOGIN " + quoteIdent(fx.roLogin) + ";\nGO\n"
	if err := fx.runScript(t, dropCtx, script); err != nil {
		t.Logf("v36 cleanup (best effort): %v", err)
	}
}

// v36SeedSQL 用命名占位符（@DB@/@LITE@/@RO@/@PW@）替换，避免 DDL 文本与 printf 动词纠缠。
//
// 显式声明 SET 选项：sqlcmd 默认 QUOTED_IDENTIFIER OFF，持久化计算列与过滤索引
// 会以 1934 失败，夹具不能依赖客户端默认值。
const v36SeedSQL = `
CREATE DATABASE @DB@;
GO
ALTER DATABASE @DB@ SET ALLOW_SNAPSHOT_ISOLATION ON;
GO
CREATE DATABASE @LITE@;
GO
CREATE LOGIN @RO@ WITH PASSWORD = @PW@, CHECK_POLICY = OFF;
GO
USE @DB@;
GO
CREATE SCHEMA v36;
GO
CREATE SCHEMA v36_locked;
GO
CREATE USER @RO@ FOR LOGIN @RO@;
GO
CREATE TABLE v36.orders (
    id bigint IDENTITY(1,1) NOT NULL,
    code nvarchar(32) NOT NULL,
    label nvarchar(64) NULL,
    amount decimal(12,2) NOT NULL CONSTRAINT DF_orders_amount DEFAULT (0),
    weight float NULL,
    created_at datetime2(3) NOT NULL CONSTRAINT DF_orders_created DEFAULT (sysutcdatetime()),
    payload varbinary(max) NULL,
    flag bit NOT NULL CONSTRAINT DF_orders_flag DEFAULT ((1)),
    calc AS (id * 3) PERSISTED,
    CONSTRAINT PK_orders PRIMARY KEY (id),
    CONSTRAINT UQ_orders_code UNIQUE (code, label),
    CONSTRAINT CK_orders_amount CHECK (amount >= 0),
    CONSTRAINT CK_orders_label CHECK (label <> '' COLLATE database_default)
);
GO
CREATE TABLE v36.items (
    item_id int IDENTITY(5,2) NOT NULL,
    order_ref bigint NULL,
    sku char(8) NULL,
    note nvarchar(10) NULL CONSTRAINT DF_items_note DEFAULT ('none'),
    CONSTRAINT PK_items PRIMARY KEY (item_id),
    CONSTRAINT FK_items_order FOREIGN KEY (order_ref) REFERENCES v36.orders (id)
        ON DELETE CASCADE ON UPDATE SET NULL,
    CONSTRAINT CK_items_ref CHECK (order_ref > 0)
);
GO
CREATE TABLE v36.nokey (raw nvarchar(max) NULL, num int NULL);
GO
CREATE TABLE v36.[odd 表] ([中文 列] nvarchar(20) NULL, [MixedCase] int NULL, [quote"col] decimal(4,1) NULL);
GO
CREATE TABLE v36.partial_perm (col_a int NOT NULL, col_b int NOT NULL, CONSTRAINT PK_partial PRIMARY KEY (col_a));
GO
CREATE TABLE v36.hidden_probe (secret_col nvarchar(10) NULL);
GO
CREATE TABLE v36_locked.invisible (id int NULL);
GO
CREATE VIEW v36.orders_v AS SELECT id, label FROM v36.orders;
GO
CREATE NONCLUSTERED INDEX IX_orders_label ON v36.orders (label DESC) INCLUDE (amount, created_at)
    WHERE label IS NOT NULL;
GO
CREATE UNIQUE NONCLUSTERED INDEX UX_orders_amount_code ON v36.orders (amount, code);
GO
CREATE NONCLUSTERED INDEX IX_items_sku ON v36.items (sku) INCLUDE (note);
GO
CREATE NONCLUSTERED INDEX IX_items_disabled ON v36.items (order_ref);
GO
ALTER INDEX IX_items_disabled ON v36.items DISABLE;
GO
GRANT SELECT ON v36.orders TO @RO@;
GRANT SELECT ON v36.items TO @RO@;
GRANT SELECT ON v36.nokey TO @RO@;
GRANT SELECT ON v36.[odd 表] TO @RO@;
GRANT SELECT ON v36.orders_v TO @RO@;
GO
GRANT SELECT (col_a) ON v36.partial_perm TO @RO@;
GO
GRANT VIEW DEFINITION ON SCHEMA::v36 TO @RO@;
GO
USE @LITE@;
GO
CREATE SCHEMA v36;
GO
CREATE TABLE v36.plain (id int NOT NULL, label nvarchar(20) NULL);
GO
CREATE USER @RO@ FOR LOGIN @RO@;
GO
GRANT SELECT ON SCHEMA::v36 TO @RO@;
GO
`

func (fx *v36Fixture) target(database string, ro bool) core.Target {
	target := fx.server.target
	target.Database = database
	if ro {
		return core.Target{AssetID: "localdb-v36-ro", Driver: core.DriverMSSQL, Host: target.Host,
			Port: target.Port, Database: database, TLSMode: core.TLSDisable, ReadOnly: true, ConnectUser: fx.roLogin}
	}
	target.AssetID = "localdb-v36-admin"
	target.ConnectUser = fx.server.adminLogin
	return target
}

func (fx *v36Fixture) secrets(ro bool) core.Secrets {
	if ro {
		return core.Secrets{"username": fx.roLogin, "password": fx.roPW}
	}
	// 与仓库内其它 LocalDB 真库夹具一致：用夹具自建的 sysadmin SQL 登录，
	// 集成认证在命名管道上会撞 SEC_E_NO_CREDENTIALS。
	return core.Secrets{"username": fx.server.adminLogin, "password": fx.server.adminPassword}
}

func (fx *v36Fixture) request(ro bool) schemacmp.CaptureRequest {
	return schemacmp.CaptureRequest{Target: fx.target(fx.database, ro), Secrets: fx.secrets(ro),
		Schema: fx.schema, IncludeViews: true,
		Budget: schemacmp.Budget{MaxSeconds: 120, MaxObjects: 400, MaxBytes: 32 << 20}}
}

func (fx *v36Fixture) adminDB(t *testing.T, database string) *sql.DB {
	t.Helper()
	dsn, err := ConnString(fx.target(database, false), fx.secrets(false))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func v36Aspect(list []schemacmp.Coverage, aspect string) (schemacmp.Coverage, bool) {
	for _, c := range list {
		if c.Aspect == aspect {
			return c, true
		}
	}
	return schemacmp.Coverage{}, false
}

func v36Relation(t *testing.T, snap *schemacmp.Snapshot, name string) schemacmp.Relation {
	t.Helper()
	for _, rel := range snap.Relations {
		if rel.Name == name {
			return rel
		}
	}
	names := make([]string, 0, len(snap.Relations))
	for _, rel := range snap.Relations {
		names = append(names, rel.Name)
	}
	t.Fatalf("relation %q missing from snapshot: %v", name, names)
	return schemacmp.Relation{}
}

func v36Column(t *testing.T, rel schemacmp.Relation, name string) schemacmp.Column {
	t.Helper()
	for _, c := range rel.Columns {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("column %q missing in %s: %+v", name, rel.Name, rel.Columns)
	return schemacmp.Column{}
}

func v36Index(t *testing.T, rel schemacmp.Relation, name string) schemacmp.Index {
	t.Helper()
	for _, i := range rel.Indexes {
		if i.Name == name {
			return i
		}
	}
	names := make([]string, 0, len(rel.Indexes))
	for _, i := range rel.Indexes {
		names = append(names, i.Name)
	}
	t.Fatalf("index %q missing in %s: %v", name, rel.Name, names)
	return schemacmp.Index{}
}

func TestV36CaptureFacts(t *testing.T) {
	fx := newV36Fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	snap, err := New().CaptureSchemaSnapshot(ctx, fx.request(false))
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if err := snap.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if snap.FormatVersion != schemacmp.FormatVersion || snap.SnapshotID == "" ||
		snap.ContentDigest == "" || snap.StructureDigest == "" {
		t.Fatalf("envelope: %+v", snap)
	}
	if snap.Source.Driver != core.DriverMSSQL || snap.Source.Database != fx.database {
		t.Fatalf("source identity: %+v", snap.Source)
	}
	if snap.Source.EngineVersion == "" || !strings.Contains(snap.Source.Consistency, "snapshot-transaction") {
		t.Fatalf("provenance: %+v", snap.Source)
	}
	if snap.Stats.CatalogQueries != 5 {
		t.Fatalf("catalog round trips: %d", snap.Stats.CatalogQueries)
	}
	if snap.Scope.Mode != "explicit-schema" || snap.Scope.Schema != fx.schema {
		t.Fatalf("scope: %+v", snap.Scope)
	}
	// 标识符规则必须由排序规则证明，而不是写死。
	admin := fx.adminDB(t, fx.database)
	var collation string
	if err := admin.QueryRowContext(ctx, "SELECT CAST(DATABASEPROPERTYEX(DB_NAME(), 'Collation') AS nvarchar(128))").Scan(&collation); err != nil {
		t.Fatal(err)
	}
	if want, _ := identifierRule(collation); snap.Source.IdentifierRule != want {
		t.Fatalf("identifier rule %s != collation-derived %s (%s)", snap.Source.IdentifierRule, want, collation)
	}
	if snap.Source.Collation != collation {
		t.Fatalf("collation not recorded: %q vs %q", snap.Source.Collation, collation)
	}
	if c, ok := v36Aspect(snap.Coverage, schemacmp.AspectConsistency); !ok || c.Status != schemacmp.CoverageComplete {
		t.Fatalf("consistency declaration: %+v", snap.Coverage)
	}
	if c, ok := v36Aspect(snap.Coverage, schemacmp.AspectEnumeration); !ok || c.Status != schemacmp.CoverageComplete {
		t.Fatalf("enumeration declaration as db owner: %+v", snap.Coverage)
	}
	if !snap.Complete() {
		t.Fatalf("privileged snapshot must be complete: %+v", snap.Scope)
	}

	orders := v36Relation(t, snap, "orders")
	if orders.Kind != "table" || orders.RelKind != "U" || !orders.Readable {
		t.Fatalf("orders header: %+v", orders)
	}
	if len(orders.Columns) != 9 {
		t.Fatalf("orders column count: %d", len(orders.Columns))
	}
	for i, c := range orders.Columns {
		if c.Position != i+1 {
			t.Fatalf("column order not catalog order: %+v", orders.Columns)
		}
	}
	if got := v36Column(t, orders, "id"); got.DataType != "bigint" || got.Nullable ||
		got.Identity != "IDENTITY(1,1)" || got.DefaultKind != "identity" {
		t.Fatalf("identity column: %+v", got)
	}
	if got := v36Column(t, orders, "code"); got.DataType != "nvarchar(32)" || got.Nullable {
		t.Fatalf("nvarchar column: %+v", got)
	}
	if got := v36Column(t, orders, "amount"); got.DataType != "decimal(12,2)" ||
		!strings.Contains(got.DefaultRaw, "0") || got.DefaultKind != "expression" {
		t.Fatalf("decimal column: %+v", got)
	}
	if got := v36Column(t, orders, "weight"); got.DataType != "float" || !got.Nullable {
		t.Fatalf("float column: %+v", got)
	}
	if got := v36Column(t, orders, "created_at"); got.DataType != "datetime2(3)" {
		t.Fatalf("datetime2 column: %+v", got)
	}
	if got := v36Column(t, orders, "payload"); got.DataType != "varbinary(max)" {
		t.Fatalf("varbinary(max) column: %+v", got)
	}
	if got := v36Column(t, orders, "label"); got.Collation == "" {
		t.Fatalf("text column collation missing: %+v", got)
	}
	if got := v36Column(t, orders, "calc"); got.Generated != "computed persisted" ||
		!strings.Contains(got.Computed, "[id]") || !strings.Contains(got.Computed, "(3)") || got.DefaultKind != "generated" {
		t.Fatalf("computed column: %+v", got)
	}
	if got := v36Column(t, orders, "flag"); got.DataType != "bit" || !strings.Contains(got.DefaultRaw, "1") {
		t.Fatalf("bit column: %+v", got)
	}
	if orders.PrimaryKey == nil || orders.PrimaryKey.Name != "PK_orders" ||
		len(orders.PrimaryKey.Columns) != 1 || orders.PrimaryKey.Columns[0].Name != "id" {
		t.Fatalf("primary key: %+v", orders.PrimaryKey)
	}
	if len(orders.UniqueKeys) != 1 || orders.UniqueKeys[0].Name != "UQ_orders_code" ||
		len(orders.UniqueKeys[0].Columns) != 2 || orders.UniqueKeys[0].Columns[0].Name != "code" ||
		orders.UniqueKeys[0].Columns[1].Name != "label" {
		t.Fatalf("unique keys: %+v", orders.UniqueKeys)
	}
	if len(orders.Checks) != 2 {
		t.Fatalf("checks: %+v", orders.Checks)
	}
	for _, c := range orders.Checks {
		if c.Expr == "" || !strings.EqualFold(c.Enforced, "ENFORCED") {
			t.Fatalf("check not captured: %+v", c)
		}
	}
	labelIdx := v36Index(t, orders, "IX_orders_label")
	if labelIdx.Unique || labelIdx.Primary || !strings.EqualFold(labelIdx.Method, "NONCLUSTERED") {
		t.Fatalf("label index header: %+v", labelIdx)
	}
	if labelIdx.Clustered == nil || *labelIdx.Clustered {
		t.Fatalf("clustered flag: %+v", labelIdx)
	}
	if len(labelIdx.Columns) != 3 || labelIdx.Columns[0].Name != "label" || !labelIdx.Columns[0].Descending {
		t.Fatalf("label index keys: %+v", labelIdx.Columns)
	}
	if !labelIdx.Columns[1].Included || !labelIdx.Columns[2].Included {
		t.Fatalf("INCLUDE columns lost: %+v", labelIdx.Columns)
	}
	if labelIdx.Predicate == "" || !strings.Contains(strings.ToUpper(labelIdx.Predicate), "IS NOT NULL") {
		t.Fatalf("filtered index predicate: %q", labelIdx.Predicate)
	}
	uidx := v36Index(t, orders, "UX_orders_amount_code")
	if !uidx.Unique || len(uidx.Columns) != 2 || uidx.Columns[0].Name != "amount" || uidx.Columns[1].Name != "code" {
		t.Fatalf("unique index: %+v", uidx)
	}
	if v36Index(t, orders, "PK_orders").Primary != true {
		t.Fatal("primary key index flag")
	}

	items := v36Relation(t, snap, "items")
	if len(items.ForeignKeys) != 1 {
		t.Fatalf("foreign keys: %+v", items.ForeignKeys)
	}
	fk := items.ForeignKeys[0]
	if fk.Name != "FK_items_order" || fk.RefTable != "orders" || fk.RefSchema != fx.schema ||
		fk.OnDelete != "CASCADE" || fk.OnUpdate != "SET NULL" ||
		len(fk.Columns) != 1 || fk.Columns[0].Name != "order_ref" ||
		len(fk.RefColumns) != 1 || fk.RefColumns[0] != "id" {
		t.Fatalf("foreign key facts: %+v", fk)
	}
	if got := v36Column(t, items, "item_id"); got.Identity != "IDENTITY(5,2)" {
		t.Fatalf("identity seed/increment: %+v", got)
	}
	disabledNote := false
	for _, ix := range items.Indexes {
		if ix.Name != "IX_items_disabled" {
			continue
		}
		for _, c := range ix.Coverage {
			if c.Aspect == schemacmp.AspectIndexes && strings.Contains(c.Reason, "disabled") {
				disabledNote = true
			}
		}
	}
	if !disabledNote {
		t.Fatalf("disabled index not declared: %+v", items.Indexes)
	}

	nokey := v36Relation(t, snap, "nokey")
	if len(nokey.Indexes) != 0 {
		t.Fatalf("heap table indexes: %+v", nokey.Indexes)
	}
	if c, ok := v36Aspect(nokey.Coverage, schemacmp.AspectIndexes); !ok || c.Status != schemacmp.CoverageComplete {
		t.Fatalf("heap table must declare 'no user index' explicitly: %+v", nokey.Coverage)
	}
	odd := v36Relation(t, snap, "odd 表")
	if len(odd.Columns) != 3 {
		t.Fatalf("unicode table columns: %+v", odd.Columns)
	}
	if got := v36Column(t, odd, "中文 列"); got.DataType != "nvarchar(20)" {
		t.Fatalf("unicode column: %+v", got)
	}
	if got := v36Column(t, odd, "quote\"col"); got.DataType != "decimal(4,1)" {
		t.Fatalf("quoted column with embedded quote: %+v", got)
	}
	if got := v36Column(t, odd, "MixedCase"); got.Name != "MixedCase" {
		t.Fatalf("case preserved in catalog text: %+v", got)
	}
	view := v36Relation(t, snap, "orders_v")
	if view.Kind != "view" || view.RelKind != "V" {
		t.Fatalf("view kind: %+v", view)
	}

	// 与独立系统目录查询对账。
	var wantRels, wantCols, wantIdx int
	if err := admin.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.objects o JOIN sys.schemas s ON s.schema_id=o.schema_id
	    WHERE s.name=@schema AND o.type IN ('U','V')`, sql.Named("schema", fx.schema)).Scan(&wantRels); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.columns c JOIN sys.objects o ON o.object_id=c.object_id
	    JOIN sys.schemas s ON s.schema_id=o.schema_id WHERE s.name=@schema AND o.type IN ('U','V')`,
		sql.Named("schema", fx.schema)).Scan(&wantCols); err != nil {
		t.Fatal(err)
	}
	// object_id 在现代 SQL Server 上是高位整数，直接乘会溢出 int，必须转 bigint。
	if err := admin.QueryRowContext(ctx, `SELECT COUNT(DISTINCT CAST(i.object_id AS bigint)*100000+i.index_id) FROM sys.indexes i
	    JOIN sys.objects o ON o.object_id=i.object_id JOIN sys.schemas s ON s.schema_id=o.schema_id
	    WHERE s.name=@schema AND o.type IN ('U','V') AND i.name IS NOT NULL`, sql.Named("schema", fx.schema)).Scan(&wantIdx); err != nil {
		t.Fatal(err)
	}
	if snap.Scope.RelationTotal != wantRels || snap.Stats.Relations != wantRels {
		t.Fatalf("relations snapshot %d/%d != catalog %d", snap.Scope.RelationTotal, snap.Stats.Relations, wantRels)
	}
	if snap.Stats.Columns != wantCols {
		t.Fatalf("columns snapshot %d != catalog %d", snap.Stats.Columns, wantCols)
	}
	if snap.Stats.Indexes != wantIdx {
		t.Fatalf("indexes snapshot %d != catalog %d", snap.Stats.Indexes, wantIdx)
	}
}

func TestV36CaptureLowPrivilegeScope(t *testing.T) {
	fx := newV36Fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	snap, err := New().CaptureSchemaSnapshot(ctx, fx.request(true))
	if err != nil {
		t.Fatalf("capture as low privilege: %v", err)
	}
	if snap.Complete() {
		t.Fatal("permission-limited inventory must not be treated as complete")
	}
	if snap.Scope.Relations != schemacmp.CoverageLimited {
		t.Fatalf("scope status under low privilege: %s", snap.Scope.Relations)
	}
	if c, ok := v36Aspect(snap.Coverage, schemacmp.AspectEnumeration); !ok || !strings.Contains(c.Reason, "未观测不等于不存在") {
		t.Fatalf("missing honesty statement: %+v", snap.Coverage)
	}
	if c, ok := v36Aspect(snap.Coverage, schemacmp.AspectCatalogAccess); !ok || c.Status != schemacmp.CoverageLimited {
		t.Fatalf("missing catalog-access limitation: %+v", snap.Coverage)
	}
	if c, ok := v36Aspect(snap.Coverage, "object-permissions"); !ok || c.Status != schemacmp.CoverageLimited || c.Total <= c.Visible {
		t.Fatalf("visible-but-inaccessible objects not declared: %+v", snap.Coverage)
	}
	for _, rel := range snap.Relations {
		if rel.Name == "invisible" {
			t.Fatal("object in a schema without permissions leaked into the snapshot")
		}
	}
	hidden := v36Relation(t, snap, "hidden_probe")
	if hidden.Readable {
		t.Fatal("object without SELECT reported as readable")
	}
	for _, aspect := range []string{schemacmp.AspectColumns, schemacmp.AspectIndexes, schemacmp.AspectPrimaryKeys} {
		if c, ok := v36Aspect(hidden.Coverage, aspect); !ok || c.Status != schemacmp.CoverageUnavailable {
			t.Fatalf("hidden relation aspect %s: %+v", aspect, hidden.Coverage)
		}
	}
	if len(hidden.Columns) != 0 || len(hidden.Indexes) != 0 {
		t.Fatalf("inaccessible object must not carry structure: %+v", hidden)
	}
	partial := v36Relation(t, snap, "partial_perm")
	if partial.Readable {
		t.Fatal("column-level-only permission reported as readable")
	}
	if c, ok := v36Aspect(partial.Coverage, schemacmp.AspectColumns); !ok || !strings.Contains(c.Reason, "列级") {
		t.Fatalf("column-level access not distinguished: %+v", partial.Coverage)
	}

	// 完整清单的一侧与受限的一侧对照：受限侧的缺席不得判为删除。
	full, err := New().CaptureSchemaSnapshot(ctx, fx.request(false))
	if err != nil {
		t.Fatal(err)
	}
	diff, err := schemacmp.Compare(full, snap)
	if err != nil {
		t.Fatal(err)
	}
	if diff.Summary.Removed != 0 {
		t.Fatalf("absence against an incomplete inventory must not be reported as removed: %+v", diff.Summary)
	}
	if rd, ok := diff.Find("hidden_probe"); !ok || rd.Kind != schemacmp.ChangeIndeterminate {
		t.Fatalf("hidden_probe kind: %+v", rd)
	} else if !strings.Contains(strings.Join(rd.Reasons, "|"), "权限") {
		t.Fatalf("indeterminate reason: %v", rd.Reasons)
	}
	// 反向同理：受限侧看不到该对象，就不能仅凭「完整侧看得见」判为新增。
	reverse, err := schemacmp.Compare(snap, full)
	if err != nil {
		t.Fatal(err)
	}
	if reverse.Summary.Added != 0 {
		t.Fatalf("incomplete side must not support an addition claim: %+v", reverse.Summary)
	}
	if rd, ok := reverse.Find("hidden_probe"); !ok || rd.Kind != schemacmp.ChangeIndeterminate || rd.ProvenChanges() != 0 {
		t.Fatalf("hidden_probe against limited left side: %+v", rd)
	}
}

func TestV36CaptureSchemaWithoutPermissions(t *testing.T) {
	fx := newV36Fixture(t)
	req := fx.request(true)
	req.Target.Database = fx.database
	req.Schema = "v36_locked"
	_, err := New().CaptureSchemaSnapshot(context.Background(), req)
	if err == nil {
		t.Fatal("schema invisible to the login produced a snapshot")
	}
	if !core.IsKind(err, core.ErrNotFound) && !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("unexpected classification: %v", err)
	}
	if !strings.Contains(err.Error(), "可见") && !strings.Contains(err.Error(), "权限") {
		t.Fatalf("message must state observability, not non-existence: %v", err)
	}
}

func TestV36CaptureConsistencyDegradation(t *testing.T) {
	fx := newV36Fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin := fx.adminDB(t, fx.liteDB)
	// 独立系统目录对照：sys.databases.snapshot_isolation_state 是本地实例上唯一可靠口径
	// （DATABASEPROPERTYEX 的 'AllowSnapshotIsolation' 仅 Azure 支持，本地返回 NULL）。
	var allowSnapshot int
	if err := admin.QueryRowContext(ctx, "SELECT CASE WHEN EXISTS (SELECT 1 FROM sys.databases WHERE name = DB_NAME() AND snapshot_isolation_state = 1) THEN 1 ELSE 0 END").Scan(&allowSnapshot); err != nil {
		t.Fatal(err)
	}
	if allowSnapshot != 0 {
		t.Fatal("control database unexpectedly allows snapshot isolation")
	}
	req := fx.request(false)
	req.Target.Database = fx.liteDB
	snap, err := New().CaptureSchemaSnapshot(ctx, req)
	if err != nil {
		t.Fatalf("capture without snapshot isolation: %v", err)
	}
	if !strings.Contains(snap.Source.Consistency, "repeatable-read") {
		t.Fatalf("consistency label: %s", snap.Source.Consistency)
	}
	if c, ok := v36Aspect(snap.Coverage, schemacmp.AspectConsistency); !ok || c.Status != schemacmp.CoveragePartial ||
		!strings.Contains(c.Reason, "ALLOW_SNAPSHOT_ISOLATION") {
		t.Fatalf("degraded consistency not declared: %+v", snap.Coverage)
	}
	if snap.Complete() {
		t.Fatal("a snapshot that cannot prove consistency must not be complete")
	}
	if len(snap.Relations) == 0 {
		t.Fatal("lite fixture produced no relations")
	}
}

func TestV36CaptureIsDeterministic(t *testing.T) {
	fx := newV36Fixture(t)
	first, err := New().CaptureSchemaSnapshot(context.Background(), fx.request(false))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	second, err := New().CaptureSchemaSnapshot(context.Background(), fx.request(false))
	if err != nil {
		t.Fatal(err)
	}
	if first.StructureDigest != second.StructureDigest {
		t.Fatalf("structure digest unstable: %s vs %s", first.StructureDigest, second.StructureDigest)
	}
	if first.ContentDigest == second.ContentDigest {
		t.Fatal("content digest must bind capture time and snapshot id")
	}
	if !first.CapturedAt.Before(second.CapturedAt) {
		t.Fatalf("capturedAt not monotonic: %v %v", first.CapturedAt, second.CapturedAt)
	}
	data, err := schemacmp.CanonicalStructureBytes(first)
	if err != nil {
		t.Fatal(err)
	}
	if got := schemacmp.DigestOfBytes(data); got != first.StructureDigest {
		t.Fatalf("structure digest not reproducible: %s vs %s", got, first.StructureDigest)
	}
	diff, err := schemacmp.Compare(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if diff.HasChanges() || diff.Summary.Modified != 0 {
		t.Fatalf("identical live schema produced changes: %+v", diff.Summary)
	}
}

func TestV36CaptureBudgets(t *testing.T) {
	fx := newV36Fixture(t)
	req := fx.request(false)
	req.Budget.MaxObjects = 2
	snap, err := New().CaptureSchemaSnapshot(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Relations) != 2 {
		t.Fatalf("object budget ignored: %d relations", len(snap.Relations))
	}
	if c, ok := v36Aspect(snap.Coverage, schemacmp.AspectBudget); !ok || !strings.Contains(c.Reason, "对象预算") {
		t.Fatalf("object truncation not declared: %+v", snap.Coverage)
	}
	if snap.Complete() || snap.Scope.Relations != schemacmp.CoveragePartial {
		t.Fatalf("truncated snapshot claims completeness: %+v", snap.Scope)
	}

	req = fx.request(false)
	req.Budget.MaxBytes = 900
	snap, err = New().CaptureSchemaSnapshot(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := v36Aspect(snap.Coverage, schemacmp.AspectBudget); !ok || !strings.Contains(c.Reason, "字节预算") {
		t.Fatalf("byte truncation not declared: %+v", snap.Coverage)
	}
	if snap.Complete() {
		t.Fatal("byte-truncated snapshot claims completeness")
	}
	full, err := New().CaptureSchemaSnapshot(context.Background(), fx.request(false))
	if err != nil {
		t.Fatalf("capture after truncation must still work: %v", err)
	}
	if !full.Complete() {
		t.Fatal("follow-up capture lost completeness")
	}
}

func TestV36CaptureCancelReleasesSession(t *testing.T) {
	fx := newV36Fixture(t)
	admin := fx.adminDB(t, fx.database)
	// 以低权限登录计数，避免把管理员自身的会话算进来。
	roSessions := func() int {
		var n int
		probeCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if err := admin.QueryRowContext(probeCtx, `SELECT COUNT(*) FROM sys.dm_exec_sessions s
		    JOIN sys.server_principals p ON p.sid = s.security_id WHERE p.name = @login`,
			sql.Named("login", fx.roLogin)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := roSessions()
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := New().CaptureSchemaSnapshot(cancelled, fx.request(true)); !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("cancelled capture error: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if roSessions() <= before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("cancelled capture leaked sessions: before=%d now=%d", before, roSessions())
		}
		time.Sleep(250 * time.Millisecond)
	}
	if _, err := New().CaptureSchemaSnapshot(context.Background(), fx.request(true)); err != nil {
		t.Fatalf("capture after cancellation must still work: %v", err)
	}
}

func TestV36CaptureExpiredContext(t *testing.T) {
	fx := newV36Fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(30 * time.Millisecond)
	_, err := New().CaptureSchemaSnapshot(ctx, fx.request(false))
	if err == nil {
		t.Fatal("expired context accepted")
	}
	if !core.IsKind(err, core.ErrCanceled) && !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("expired context error: %v", err)
	}
}

func TestV36CaptureTargetGuards(t *testing.T) {
	fx := newV36Fixture(t)
	adapter := New()

	badDriver := fx.request(false)
	badDriver.Target.Driver = core.DriverPostgres
	if _, err := adapter.CaptureSchemaSnapshot(context.Background(), badDriver); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("driver guard: %v", err)
	}

	missing := fx.request(false)
	missing.Schema = "v36_no_such_schema"
	if _, err := adapter.CaptureSchemaSnapshot(context.Background(), missing); !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("missing schema: %v", err)
	}

	// 数据库归属：快照必须绑定实际连接到的库，且不得混入其它库的对象。
	other := fx.request(false)
	other.Target.Database = fx.liteDB
	other.Schema = fx.schema
	snap, err := adapter.CaptureSchemaSnapshot(context.Background(), other)
	if err != nil {
		t.Fatalf("capture against second database: %v", err)
	}
	if snap.Source.Database != fx.liteDB {
		t.Fatalf("snapshot bound to wrong database: %s", snap.Source.Database)
	}
	for _, rel := range snap.Relations {
		if rel.Name == "orders" {
			t.Fatal("objects from another database leaked into this snapshot")
		}
	}

	badauth := fx.request(true)
	badauth.Secrets = core.Secrets{"username": fx.roLogin, "password": "wrong-" + fx.roPW}
	_, err = adapter.CaptureSchemaSnapshot(context.Background(), badauth)
	if err == nil {
		t.Fatal("bad credentials accepted")
	}
	// 口令错误的归类在单元层已被证明（mssql_test.go:124 用假驱动断言 ErrAuth）。
	// LocalDB 命名管道会在登录错误送达前先拆管道（真库实测 "No process is on the other end
	// of the pipe"），因此这里只断言可证部分：必须失败、必须停留在连接类错误、不得回显口令；
	// 一旦传输层送达 "Login failed" 就必须是 ErrAuth。
	if core.IsKind(err, core.ErrNotFound) || core.IsKind(err, core.ErrPermission) || core.IsKind(err, core.ErrState) {
		t.Fatalf("bad credentials misclassified as a domain error: %v", err)
	}
	if strings.Contains(err.Error(), "Login failed") && !core.IsKind(err, core.ErrAuth) {
		t.Fatalf("login failure surfaced but not classified as auth: %v", err)
	}
	for inner := err; inner != nil; inner = errors.Unwrap(inner) {
		if strings.Contains(inner.Error(), fx.roPW) {
			t.Fatal("error text leaks the fixture password")
		}
	}
}

func TestV36OfflineCompareAfterDDL(t *testing.T) {
	fx := newV36Fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	before, err := New().CaptureSchemaSnapshot(ctx, fx.request(false))
	if err != nil {
		t.Fatal(err)
	}
	// 仅在独占夹具库上做 DDL：改类型、加列、删约束、加索引、删对象。
	// label 被唯一约束与索引引用，ALTER COLUMN 会被服务器拒绝，因此改未索引的 payload。
	alter := "USE " + quoteIdent(fx.database) + ";\nGO\n" +
		"ALTER TABLE v36.orders ALTER COLUMN payload nvarchar(64) NULL;\nGO\n" +
		"ALTER TABLE v36.orders ADD tracked_at datetime2(0) NULL;\nGO\n" +
		"ALTER TABLE v36.orders DROP CONSTRAINT CK_orders_amount;\nGO\n" +
		"CREATE NONCLUSTERED INDEX IX_items_note ON v36.items (note);\nGO\n" +
		"DROP TABLE v36.nokey;\nGO\n"
	if err := fx.runScript(t, ctx, alter); err != nil {
		t.Fatalf("v36 alter: %v", err)
	}
	after, err := New().CaptureSchemaSnapshot(ctx, fx.request(false))
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	leftPath := filepath.Join(dir, "before.snapshot.json")
	rightPath := filepath.Join(dir, "after.snapshot.json")
	leftInfo, err := schemacmp.Save(ctx, leftPath, before, schemacmp.SaveOptions{Pretty: true})
	if err != nil {
		t.Fatalf("save before: %v", err)
	}
	rightInfo, err := schemacmp.Save(ctx, rightPath, after, schemacmp.SaveOptions{})
	if err != nil {
		t.Fatalf("save after: %v", err)
	}
	for _, item := range []struct {
		path string
		info *schemacmp.SaveInfo
		snap *schemacmp.Snapshot
	}{{leftPath, leftInfo, before}, {rightPath, rightInfo, after}} {
		raw, err := os.ReadFile(item.path)
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(raw)) != item.info.Bytes || item.info.ReadBackBytes != item.info.Bytes {
			t.Fatalf("readback mismatch: file=%d published=%d confirmed=%d", len(raw), item.info.Bytes, item.info.ReadBackBytes)
		}
		loaded, err := schemacmp.Load(item.path, schemacmp.Limits{})
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if loaded.ContentDigest != item.snap.ContentDigest || loaded.StructureDigest != item.snap.StructureDigest {
			t.Fatalf("digest drifted through file for %s", item.path)
		}
		if !loaded.CapturedAt.Equal(item.snap.CapturedAt) {
			t.Fatalf("timestamp drift for %s", item.path)
		}
		summary, err := schemacmp.Inspect(item.path)
		if err != nil {
			t.Fatalf("inspect: %v", err)
		}
		if summary.Relations != len(item.snap.Relations) || summary.Schema != fx.schema || summary.Driver != core.DriverMSSQL {
			t.Fatalf("header summary: %+v", summary)
		}
		for _, forbidden := range []string{fx.roPW, fx.server.adminPassword, "@PW@", "np:\\\\", ".\\", "password"} {
			if strings.Contains(string(raw), forbidden) {
				t.Fatalf("snapshot file exposes %q", forbidden)
			}
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".opstool-snapshot-") {
			t.Fatalf("temp snapshot file left behind: %s", e.Name())
		}
	}

	left, err := schemacmp.Load(leftPath, schemacmp.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	right, err := schemacmp.Load(rightPath, schemacmp.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := schemacmp.Compare(left, right)
	if err != nil {
		t.Fatal(err)
	}
	if diff.Summary.Added != 0 || diff.Summary.Removed != 1 || diff.Summary.Modified != 2 {
		t.Fatalf("summary: %+v", diff.Summary)
	}
	if rd, ok := diff.Find("nokey"); !ok || rd.Kind != schemacmp.ChangeRemoved || rd.ProvenChanges() == 0 {
		t.Fatalf("nokey must be provably removed: %+v", rd)
	}
	orders, ok := diff.Find("orders")
	if !ok {
		t.Fatal("orders missing from diff")
	}
	if orders.Kind != schemacmp.ChangeModified {
		t.Fatalf("orders kind: %s", orders.Kind)
	}
	var typeChange, addedColumn, droppedCheck bool
	for _, c := range orders.Changes {
		switch {
		case c.Aspect == schemacmp.SideColumns && c.Target == "payload" && c.Field == "type":
			typeChange = c.Proven && strings.Contains(c.Left, "varbinary(max)") && strings.Contains(c.Right, "nvarchar(64)")
		case c.Aspect == schemacmp.SideColumns && c.Target == "tracked_at" && c.Field == "presence":
			addedColumn = c.Proven
		case c.Aspect == schemacmp.SideChecks && c.Target == "CK_orders_amount":
			droppedCheck = c.Proven
		}
	}
	if !typeChange || !addedColumn || !droppedCheck {
		t.Fatalf("orders changes: type=%v addedColumn=%v droppedCheck=%v changes=%+v", typeChange, addedColumn, droppedCheck, orders.Changes)
	}
	items, ok := diff.Find("items")
	if !ok || items.Kind != schemacmp.ChangeModified {
		t.Fatalf("items kind: %+v", items)
	}
	var indexAdded bool
	for _, c := range items.Changes {
		if c.Aspect == schemacmp.SideIndexes && c.Target == "IX_items_note" && c.Field == "presence" && c.Proven {
			indexAdded = true
		}
	}
	if !indexAdded {
		t.Fatalf("new index not reported: %+v", items.Changes)
	}
	payload, err := json.Marshal(diff)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"ALTER ", "CREATE ", "DROP ", "UPDATE ", "INSERT ", "EXEC "} {
		if strings.Contains(string(payload), forbidden) {
			t.Fatalf("diff payload contains migration statement fragment %q", forbidden)
		}
	}
}

// TestV36CaptureScaleMetrics 在多对象规模上记录耗时、峰值内存、目录往返与文件体积，
// 用于 M4 交付的性能对账（同一测量口径下与修前/修后比较）。
func TestV36CaptureScaleMetrics(t *testing.T) {
	fx := newV36Fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	var build strings.Builder
	build.WriteString("USE " + quoteIdent(fx.database) + ";\nGO\nCREATE SCHEMA v36_bulk;\nGO\n")
	const tables = 200
	for i := 0; i < tables; i++ {
		name := fmt.Sprintf("t%04d", i)
		build.WriteString("CREATE TABLE v36_bulk." + name + " (\n" +
			"  id bigint IDENTITY(1,1) NOT NULL,\n" +
			"  code nvarchar(64) NOT NULL,\n" +
			"  label nvarchar(128) NULL,\n" +
			"  amount decimal(18,4) NOT NULL CONSTRAINT [DF_" + name + "_amount] DEFAULT (0),\n" +
			"  qty int NOT NULL,\n" +
			"  state tinyint NOT NULL,\n" +
			"  note nvarchar(max) NULL,\n" +
			"  created_at datetime2(3) NOT NULL,\n" +
			"  guid uniqueidentifier NOT NULL CONSTRAINT [DF_" + name + "_guid] DEFAULT (newid()),\n" +
			"  flag bit NOT NULL CONSTRAINT [DF_" + name + "_flag] DEFAULT ((0)),\n" +
			"  CONSTRAINT [PK_" + name + "] PRIMARY KEY (id),\n" +
			"  CONSTRAINT [UQ_" + name + "_code] UNIQUE (code, state),\n" +
			"  CONSTRAINT [CK_" + name + "_qty] CHECK (qty >= 0)\n);\nGO\n")
		build.WriteString("CREATE TABLE v36_bulk." + name + "_child (\n" +
			"  child_id int IDENTITY(1,1) NOT NULL,\n" +
			"  parent_id bigint NOT NULL,\n" +
			"  seq int NOT NULL,\n" +
			"  payload nvarchar(256) NULL,\n" +
			"  CONSTRAINT [PK_" + name + "_child] PRIMARY KEY (child_id),\n" +
			"  CONSTRAINT [FK_" + name + "_child] FOREIGN KEY (parent_id) REFERENCES v36_bulk." + name + " (id) ON DELETE CASCADE\n);\nGO\n")
		build.WriteString("CREATE NONCLUSTERED INDEX [IX_" + name + "_label] ON v36_bulk." + name + " (label DESC, qty) INCLUDE (amount) WHERE label IS NOT NULL;\nGO\n")
	}
	started := time.Now()
	if err := fx.runScript(t, ctx, build.String()); err != nil {
		t.Fatalf("v36 bulk seed: %v", err)
	}
	seedElapsed := time.Since(started)

	req := fx.request(false)
	req.Schema = "v36_bulk"
	req.Budget = schemacmp.Budget{MaxSeconds: 300, MaxObjects: 1000, MaxBytes: 64 << 20}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	started = time.Now()
	snap, err := New().CaptureSchemaSnapshot(ctx, req)
	if err != nil {
		t.Fatalf("bulk capture: %v", err)
	}
	captureElapsed := time.Since(started)
	var after runtime.MemStats
	runtime.ReadMemStats(&after)

	dir := t.TempDir()
	path := filepath.Join(dir, "bulk.snapshot.json")
	started = time.Now()
	info, err := schemacmp.Save(ctx, path, snap, schemacmp.SaveOptions{})
	if err != nil {
		t.Fatalf("bulk save: %v", err)
	}
	saveElapsed := time.Since(started)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	residue := 0
	for _, e := range entries {
		if e.Name() != filepath.Base(path) {
			residue++
		}
	}
	second, err := New().CaptureSchemaSnapshot(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	started = time.Now()
	diff, err := schemacmp.Compare(snap, second)
	if err != nil {
		t.Fatal(err)
	}
	compareElapsed := time.Since(started)

	t.Logf("V36-METRICS environment=%q goversion=%q os=%q arch=%q", "localdb-isolated-instance", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	t.Logf("V36-METRICS scale relations=%d columns=%d indexes=%d constraints=%d", snap.Stats.Relations, snap.Stats.Columns, snap.Stats.Indexes, snap.Stats.Constraints)
	t.Logf("V36-METRICS seed_elapsed_ms=%d", seedElapsed.Milliseconds())
	t.Logf("V36-METRICS capture_elapsed_ms=%d catalog_queries=%d", captureElapsed.Milliseconds(), snap.Stats.CatalogQueries)
	t.Logf("V36-METRICS memory_heap_alloc_before=%d after=%d delta_bytes=%d sys_bytes=%d total_alloc=%d",
		before.HeapAlloc, after.HeapAlloc, int64(after.HeapAlloc)-int64(before.HeapAlloc), after.Sys, after.TotalAlloc)
	t.Logf("V36-METRICS save_elapsed_ms=%d file_bytes=%d stats_bytes_estimate=%d", saveElapsed.Milliseconds(), info.Bytes, snap.Stats.BytesEstimate)
	t.Logf("V36-METRICS compare_elapsed_ms=%d diff_relations=%d", compareElapsed.Milliseconds(), len(diff.Relations))
	t.Logf("V36-METRICS temp_residue=%d", residue)
	if snap.Stats.Relations != tables*2 {
		t.Fatalf("bulk relations: %d", snap.Stats.Relations)
	}
	if diff.HasChanges() {
		t.Fatalf("bulk self-compare produced changes: %+v", diff.Summary)
	}
	if residue != 0 {
		t.Fatalf("temp files left in output dir: %d", residue)
	}
}
