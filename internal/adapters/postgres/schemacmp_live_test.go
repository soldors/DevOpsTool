//go:build live

package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"opstool/internal/core"
	"opstool/internal/core/schemacmp"
)

// V35 是结构快照 provider 的独立真库夹具：自建实例、唯一命名、合成数据，
// 并用低权限账号验收「只读目录 + 如实声明范围」。
const (
	v35AdminUser = "postgres"
	// 自建实例的超级用户口令由 v34 夹具的 initdb pwfile 决定，此处必须沿用。
	v35AdminPW = v34AdminPW
	v35ROUser  = "v35_ro"
	v35ROPW    = "v35-synthetic-ro-pw"
)

type v35Schema struct {
	pg        *v34PG
	database  string
	schema    string
	hiddenTbl string
	lockedOut string
}

func newV35Schema(t *testing.T, major int) *v35Schema {
	t.Helper()
	fx := newV34PG(t, major)
	database := fmt.Sprintf("v35_test_%d", os.Getpid())
	ctx := context.Background()
	if _, err := fx.conn.Exec(ctx, "CREATE DATABASE "+v35Ident(database)); err != nil {
		t.Fatalf("v35 create database: %v", err)
	}
	// t.Cleanup 先注册者后执行：先删库，再停实例。
	t.Cleanup(func() { _ = dropV35Database(fx, database) })
	admin, err := connectV35(fx.dsn(database, v35AdminUser, v35AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("v35_s%d", os.Getpid())
	fixture := &v35Schema{pg: fx, database: database, schema: schema,
		hiddenTbl: fmt.Sprintf("v35_hidden_%d", os.Getpid()), lockedOut: fmt.Sprintf("v35_locked_%d", os.Getpid())}
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(v35SeedSQL, schema, fixture.hiddenTbl, v35ROUser, v35ROPW, database, fixture.lockedOut)); err != nil {
		t.Fatalf("v35 seed: %v", err)
	}
	return fixture
}

func connectV35(dsn string) (*sql.DB, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func dropV35Database(fx *v34PG, database string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := fx.conn.Exec(ctx, "DROP DATABASE IF EXISTS "+v35Ident(database)+" WITH (FORCE)"); err != nil {
		_, err = fx.conn.Exec(ctx, "DROP DATABASE IF EXISTS "+v35Ident(database))
		return err
	}
	return nil
}

func v35Ident(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// v35SeedSQL 参数：schema、不可读表、只读角色、只读口令、数据库、无 USAGE 的架构。
const v35SeedSQL = `
CREATE ROLE %[3]s LOGIN PASSWORD '%[4]s';
GRANT CONNECT ON DATABASE %[5]s TO %[3]s;
CREATE SCHEMA %[1]s;
GRANT USAGE ON SCHEMA %[1]s TO %[3]s;
CREATE SEQUENCE %[1]s.tick_seq;
CREATE TABLE %[1]s.orders (
    id bigint GENERATED ALWAYS AS IDENTITY,
    code character varying(32) COLLATE "C" NOT NULL,
    label text,
    amount numeric(12,2) NOT NULL DEFAULT 0,
    weight double precision,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    tags text[],
    payload jsonb,
    tick integer NOT NULL DEFAULT nextval('%[1]s.tick_seq'::regclass),
    updated integer GENERATED ALWAYS AS (id * 3) STORED,
    CONSTRAINT orders_pkey PRIMARY KEY (id),
    CONSTRAINT orders_code_uk UNIQUE (code, label),
    CONSTRAINT orders_amount_ck CHECK (amount >= (0)::numeric),
    CONSTRAINT orders_code_ck CHECK ((code <> ''::text))
);
COMMENT ON COLUMN %[1]s.orders.label IS '人类可读名称';
CREATE TABLE %[1]s.items (
    item_id serial,
    order_ref bigint NOT NULL,
    sku character(8),
    note text DEFAULT 'none'::text,
    flag boolean DEFAULT true,
    CONSTRAINT items_pk PRIMARY KEY (item_id),
    CONSTRAINT items_order_fk FOREIGN KEY (order_ref) REFERENCES %[1]s.orders (id) ON DELETE CASCADE ON UPDATE SET NULL
);
CREATE TABLE %[1]s.nokey (blob bytea, raw text);
CREATE TABLE %[1]s.%[2]s (secret_col text);
CREATE TABLE %[1]s."odd 表" ("中文 列" text, "MixedCase" integer, "quote""col" numeric(4,1));
CREATE TABLE %[1]s.parted (id integer NOT NULL, region text NOT NULL, PRIMARY KEY (id, region)) PARTITION BY RANGE (id);
CREATE TABLE %[1]s.parted_low PARTITION OF %[1]s.parted FOR VALUES FROM (1) TO (100);
CREATE TABLE %[1]s.excl (rng int4range, CONSTRAINT excl_excl EXCLUDE USING gist (rng WITH &&));
CREATE INDEX orders_label_idx ON %[1]s.orders (label DESC NULLS FIRST);
CREATE INDEX orders_code_created_idx ON %[1]s.orders (code, created_at DESC) INCLUDE (label) WHERE label IS NOT NULL;
CREATE UNIQUE INDEX orders_amount_uidx ON %[1]s.orders (amount, code);
CREATE VIEW %[1]s.orders_v AS SELECT id, label FROM %[1]s.orders;
CREATE MATERIALIZED VIEW %[1]s.orders_mv AS SELECT id FROM %[1]s.orders;
CREATE SCHEMA %[6]s;
CREATE TABLE %[6]s.invisible (id integer);
GRANT SELECT ON %[1]s.orders, %[1]s.items, %[1]s.nokey, %[1]s.parted, %[1]s.parted_low, %[1]s.excl,
    %[1]s."odd 表", %[1]s.orders_v, %[1]s.orders_mv TO %[3]s;
GRANT SELECT ON SEQUENCE %[1]s.tick_seq TO %[3]s;
`

func (fx *v35Schema) target() core.Target {
	return core.Target{
		AssetID: core.AssetID("asset-v35"), Driver: core.DriverPostgres,
		Host: "127.0.0.1", Port: fx.pg.port, Database: fx.database,
		TLSMode: core.TLSDisable, ReadOnly: true,
	}
}

func (fx *v35Schema) secrets() core.Secrets {
	return core.Secrets{"username": v35ROUser, "password": v35ROPW}
}

func (fx *v35Schema) request() schemacmp.CaptureRequest {
	return schemacmp.CaptureRequest{Target: fx.target(), Secrets: fx.secrets(), Schema: fx.schema, IncludeViews: true,
		Budget: schemacmp.Budget{MaxSeconds: 60, MaxObjects: 200, MaxBytes: 8 << 20}}
}

func v35Relation(t *testing.T, snap *schemacmp.Snapshot, name string) schemacmp.Relation {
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

func v35Column(t *testing.T, rel schemacmp.Relation, name string) schemacmp.Column {
	t.Helper()
	for _, c := range rel.Columns {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("column %q missing in %s: %+v", name, rel.Name, rel.Columns)
	return schemacmp.Column{}
}

func v35Index(t *testing.T, rel schemacmp.Relation, name string) schemacmp.Index {
	t.Helper()
	for _, i := range rel.Indexes {
		if i.Name == name {
			return i
		}
	}
	t.Fatalf("index %q missing in %s: %+v", name, rel.Name, rel.Indexes)
	return schemacmp.Index{}
}

func v35Aspect(list []schemacmp.Coverage, aspect string) (schemacmp.Coverage, bool) {
	for _, c := range list {
		if c.Aspect == aspect {
			return c, true
		}
	}
	return schemacmp.Coverage{}, false
}

func TestV35CaptureFacts(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	snap, err := New().CaptureSchemaSnapshot(ctx, fx.request())
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if err := snap.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if snap.FormatVersion != schemacmp.FormatVersion || snap.SnapshotID == "" || snap.ContentDigest == "" || snap.StructureDigest == "" {
		t.Fatalf("envelope: %+v", snap)
	}
	if snap.Source.Database != fx.database || snap.Source.Driver != core.DriverPostgres {
		t.Fatalf("source identity: %+v", snap.Source)
	}
	if snap.Source.EngineVersion == "" || !strings.Contains(snap.Source.Consistency, "repeatable-read") {
		t.Fatalf("provenance: %+v", snap.Source)
	}
	if snap.Source.IdentifierRule != schemacmp.RuleExact {
		t.Fatalf("identifier rule: %s", snap.Source.IdentifierRule)
	}
	if snap.Stats.CatalogQueries != 5 {
		t.Fatalf("catalog round trips: %d", snap.Stats.CatalogQueries)
	}
	if snap.Scope.Mode != "explicit-schema" || snap.Scope.Schema != fx.schema {
		t.Fatalf("scope: %+v", snap.Scope)
	}
	// 低权限账号：清单按可访问性过滤，必须声明 limited 而不是完整清单。
	if snap.Scope.Relations != schemacmp.CoverageLimited {
		t.Fatalf("scope under low privilege: %s", snap.Scope.Relations)
	}
	if snap.Scope.RelationTotal <= snap.Scope.RelationVisible || snap.Scope.RelationVisible < 1 {
		t.Fatalf("scope counts not honest: %+v", snap.Scope)
	}
	if snap.Complete() {
		t.Fatal("permission-limited inventory must not be treated as complete")
	}
	if c, ok := v35Aspect(snap.Coverage, schemacmp.AspectEnumeration); !ok || !strings.Contains(c.Reason, "未观测不等于") {
		t.Fatalf("missing honesty statement: %+v", snap.Coverage)
	}
	if c, ok := v35Aspect(snap.Coverage, schemacmp.AspectConsistency); !ok || c.Status != schemacmp.CoverageComplete {
		t.Fatalf("missing consistency statement: %+v", snap.Coverage)
	}

	orders := v35Relation(t, snap, "orders")
	if orders.Kind != "table" || orders.RelKind != "r" || !orders.Readable {
		t.Fatalf("orders header: %+v", orders)
	}
	if len(orders.Columns) != 10 {
		t.Fatalf("orders column count: %d", len(orders.Columns))
	}
	for i, c := range orders.Columns {
		if c.Position != i+1 {
			t.Fatalf("column order not catalog order: %+v", orders.Columns)
		}
	}
	if got := v35Column(t, orders, "id"); got.DataType != "bigint" || got.Nullable ||
		!strings.Contains(got.Identity, "sequence:") || got.DefaultKind != "identity" {
		t.Fatalf("identity column: %+v", got)
	}
	if got := v35Column(t, orders, "code"); got.DataType != "character varying(32)" || got.Collation != "C" || got.Nullable {
		t.Fatalf("varchar column: %+v", got)
	}
	if got := v35Column(t, orders, "amount"); got.DataType != "numeric(12,2)" ||
		!strings.HasPrefix(got.DefaultNorm, "0") || got.DefaultKind != "expression" {
		t.Fatalf("numeric column: %+v", got)
	}
	if got := v35Column(t, orders, "weight"); got.DataType != "double precision" || !got.Nullable {
		t.Fatalf("float column: %+v", got)
	}
	if got := v35Column(t, orders, "created_at"); got.DataType != "timestamp with time zone" || got.DefaultNorm != "now()" {
		t.Fatalf("timestamptz column: %+v", got)
	}
	if got := v35Column(t, orders, "tags"); got.DataType != "text[]" {
		t.Fatalf("array column: %+v", got)
	}
	if got := v35Column(t, orders, "payload"); got.DataType != "jsonb" {
		t.Fatalf("jsonb column: %+v", got)
	}
	if got := v35Column(t, orders, "updated"); got.Generated != "s" || !strings.Contains(got.DefaultRaw, "(id * 3)") {
		t.Fatalf("generated column: %+v", got)
	}
	if got := v35Column(t, orders, "label"); got.Comment != "人类可读名称" {
		t.Fatalf("column comment: %+v", got)
	}
	if got := v35Column(t, orders, "tick"); got.Identity != "" || !strings.Contains(got.DefaultNorm, "nextval") {
		t.Fatalf("plain nextval default misread as identity: %+v", got)
	}
	if orders.PrimaryKey == nil || orders.PrimaryKey.Name != "orders_pkey" ||
		len(orders.PrimaryKey.Columns) != 1 || orders.PrimaryKey.Columns[0].Name != "id" {
		t.Fatalf("primary key: %+v", orders.PrimaryKey)
	}
	if len(orders.UniqueKeys) != 1 || orders.UniqueKeys[0].Name != "orders_code_uk" ||
		len(orders.UniqueKeys[0].Columns) != 2 || orders.UniqueKeys[0].Columns[0].Name != "code" ||
		orders.UniqueKeys[0].Columns[1].Name != "label" {
		t.Fatalf("unique keys: %+v", orders.UniqueKeys)
	}
	if len(orders.Checks) != 2 {
		t.Fatalf("checks: %+v", orders.Checks)
	}
	for _, c := range orders.Checks {
		if !strings.Contains(c.ExprNorm, "CHECK") || c.Expr == "" {
			t.Fatalf("check not normalized: %+v", c)
		}
	}
	labelIdx := v35Index(t, orders, "orders_label_idx")
	if len(labelIdx.Columns) != 1 || !labelIdx.Columns[0].Descending {
		t.Fatalf("label index: %+v", labelIdx)
	}
	if labelIdx.Columns[0].NullsFirst == nil || !*labelIdx.Columns[0].NullsFirst {
		t.Fatalf("NULLS FIRST not captured: %+v", labelIdx.Columns[0])
	}
	if labelIdx.Method != "btree" || labelIdx.Unique {
		t.Fatalf("label index header: %+v", labelIdx)
	}
	composite := v35Index(t, orders, "orders_code_created_idx")
	if len(composite.Columns) != 3 || composite.Columns[0].Name != "code" ||
		!composite.Columns[1].Descending || !composite.Columns[2].Included || composite.Columns[2].Position != 3 {
		t.Fatalf("composite index: %+v", composite)
	}
	if !strings.Contains(strings.ToLower(composite.Predicate), "label is not null") || composite.PredicateNorm == "" {
		t.Fatalf("partial index predicate: %+v", composite)
	}
	if composite.Primary {
		t.Fatalf("primary flag on plain index: %+v", composite)
	}
	if !v35Index(t, orders, "orders_amount_uidx").Unique {
		t.Fatal("unique index flag")
	}
	if _, covered := v35Aspect(orders.Coverage, "partition"); covered {
		t.Fatalf("plain table carries partition coverage: %+v", orders.Coverage)
	}

	items := v35Relation(t, snap, "items")
	if len(items.ForeignKeys) != 1 {
		t.Fatalf("items foreign keys: %+v", items.ForeignKeys)
	}
	fk := items.ForeignKeys[0]
	if fk.Name != "items_order_fk" || fk.RefTable != "orders" || fk.RefSchema != fx.schema ||
		fk.OnDelete != "CASCADE" || fk.OnUpdate != "SET NULL" || fk.MatchType != "SIMPLE" ||
		len(fk.Columns) != 1 || fk.Columns[0].Name != "order_ref" ||
		len(fk.RefColumns) != 1 || fk.RefColumns[0] != "id" {
		t.Fatalf("foreign key mapping: %+v", fk)
	}
	if got := v35Column(t, items, "sku"); !strings.HasPrefix(got.DataType, "character(") {
		t.Fatalf("char column: %+v", got)
	}
	if got := v35Column(t, items, "note"); got.DefaultNorm != "'none'::text" {
		t.Fatalf("text default: %+v", got)
	}
	if got := v35Column(t, items, "flag"); got.DataType != "boolean" || got.DefaultNorm != "true" {
		t.Fatalf("boolean default: %+v", got)
	}
	if got := v35Column(t, items, "item_id"); !strings.Contains(got.Identity, "sequence:") {
		t.Fatalf("serial sequence not recorded: %+v", got)
	}

	odd := v35Relation(t, snap, "odd 表")
	for _, want := range []string{"中文 列", "MixedCase", `quote"col`} {
		if v35Column(t, odd, want).Name != want {
			t.Fatalf("quoted column %q missing", want)
		}
	}
	if got := v35Column(t, odd, "quote\"col"); got.DataType != "numeric(4,1)" {
		t.Fatalf("quoted numeric column: %+v", got)
	}

	parted := v35Relation(t, snap, "parted")
	if parted.PrimaryKey == nil || len(parted.PrimaryKey.Columns) != 2 ||
		parted.PrimaryKey.Columns[0].Name != "id" || parted.PrimaryKey.Columns[1].Name != "region" {
		t.Fatalf("composite primary key: %+v", parted.PrimaryKey)
	}
	if c, covered := v35Aspect(parted.Coverage, "partition"); !covered || c.Status != schemacmp.CoveragePartial {
		t.Fatalf("partition parent coverage missing: %+v", parted.Coverage)
	}
	child := v35Relation(t, snap, "parted_low")
	if c, covered := v35Aspect(child.Coverage, "partition"); !covered || c.Status != schemacmp.CoverageComplete {
		t.Fatalf("partition child coverage missing: %+v", child.Coverage)
	}

	excl := v35Relation(t, snap, "excl")
	if c, covered := v35Aspect(excl.Coverage, "exclusion"); !covered || c.Status != schemacmp.CoveragePartial {
		t.Fatalf("exclusion coverage missing: %+v", excl.Coverage)
	}

	nokey := v35Relation(t, snap, "nokey")
	if nokey.PrimaryKey != nil || len(nokey.Indexes) != 0 {
		t.Fatalf("nokey should have no keys: %+v", nokey)
	}
	if c, ok := v35Aspect(nokey.Coverage, schemacmp.AspectIndexes); !ok || c.Status != schemacmp.CoverageComplete {
		t.Fatalf("absent indexes must be declared as observed-empty: %+v", nokey.Coverage)
	}

	hidden := v35Relation(t, snap, fx.hiddenTbl)
	if hidden.Readable {
		t.Fatal("hidden table reported readable")
	}
	if len(hidden.Columns) != 0 {
		t.Fatalf("hidden table must not expose columns: %+v", hidden.Columns)
	}
	for _, aspect := range []string{schemacmp.AspectColumns, schemacmp.AspectIndexes, schemacmp.AspectPrimaryKeys} {
		if c, ok := v35Aspect(hidden.Coverage, aspect); !ok || c.Status != schemacmp.CoverageUnavailable {
			t.Fatalf("hidden table aspect %s: %+v", aspect, hidden.Coverage)
		}
	}
	if len(hidden.RelationIssues()) != 3 {
		t.Fatalf("hidden table issues: %+v", hidden.RelationIssues())
	}

	view := v35Relation(t, snap, "orders_v")
	if view.Kind != "view" {
		t.Fatalf("view kind: %+v", view)
	}
	if v35Relation(t, snap, "orders_mv").Kind != "materialized-view" {
		t.Fatal("materialized view kind")
	}

	admin, err := connectV35(fx.pg.dsn(fx.database, v35AdminUser, v35AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	// 与独立系统目录查询对账（管理员视角）。
	var wantRels, wantCols, wantIdx, wantCon int
	queries := []struct {
		sql  string
		into *int
	}{
		{`SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
		  WHERE n.nspname=$1 AND c.relkind IN ('r','p','v','m','f')`, &wantRels},
		{`SELECT count(*) FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid=a.attrelid
		  JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
		  WHERE n.nspname=$1 AND a.attnum>0 AND NOT a.attisdropped AND c.relkind IN ('r','p','v','m','f')`, &wantCols},
		{`SELECT count(*) FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class c ON c.oid=i.indrelid
		  JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=$1`, &wantIdx},
		{`SELECT count(*) FROM pg_catalog.pg_constraint x JOIN pg_catalog.pg_class c ON c.oid=x.conrelid
		  JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
		  WHERE n.nspname=$1 AND x.contype IN ('p','u','f','c','x')`, &wantCon},
	}
	for _, q := range queries {
		if err := admin.QueryRowContext(ctx, q.sql, fx.schema).Scan(q.into); err != nil {
			t.Fatal(err)
		}
	}
	if snap.Scope.RelationTotal != wantRels {
		t.Fatalf("relation total %d != catalog %d", snap.Scope.RelationTotal, wantRels)
	}
	// 只读账号看不到隐藏表与 locked 架构，因此列/索引/约束对账以可见集合为基准。
	visibleCols, visibleIdx, visibleCon := 0, 0, 0
	for _, rel := range snap.Relations {
		visibleCols += len(rel.Columns)
		visibleIdx += len(rel.Indexes)
		visibleCon += len(rel.UniqueKeys) + len(rel.ForeignKeys) + len(rel.Checks)
		if rel.PrimaryKey != nil {
			visibleCon++
		}
	}
	if snap.Stats.Columns != visibleCols || snap.Stats.Indexes != visibleIdx || snap.Stats.Constraints != visibleCon {
		t.Fatalf("stats do not match relations: %+v vs %d/%d/%d", snap.Stats, visibleCols, visibleIdx, visibleCon)
	}
	if snap.Stats.Relations != wantRels {
		t.Fatalf("relations captured %d != catalog %d", snap.Stats.Relations, wantRels)
	}
	if visibleCols > wantCols || visibleIdx > wantIdx || visibleCon > wantCon {
		t.Fatalf("snapshot exceeds catalog facts: %d/%d %d/%d %d/%d", visibleCols, wantCols, visibleIdx, wantIdx, visibleCon, wantCon)
	}
}

func TestV35CaptureIsDeterministic(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	first, err := New().CaptureSchemaSnapshot(context.Background(), fx.request())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	second, err := New().CaptureSchemaSnapshot(context.Background(), fx.request())
	if err != nil {
		t.Fatal(err)
	}
	if first.StructureDigest != second.StructureDigest {
		t.Fatalf("structure digest unstable across captures: %s vs %s", first.StructureDigest, second.StructureDigest)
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
		t.Fatalf("structure digest not reproducible from canonical bytes: %s vs %s", got, first.StructureDigest)
	}
}

func TestV35CaptureTablesOnly(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	req := fx.request()
	req.IncludeViews = false
	snap, err := New().CaptureSchemaSnapshot(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, rel := range snap.Relations {
		kinds[rel.Kind]++
	}
	if kinds["view"] != 0 || kinds["materialized-view"] != 0 {
		t.Fatalf("views leaked into tables-only snapshot: %v", kinds)
	}
	if kinds["table"] == 0 {
		t.Fatalf("no tables: %v", kinds)
	}
	if c, ok := v35Aspect(snap.Coverage, "relation-kinds"); !ok || c.Status != schemacmp.CoveragePartial {
		t.Fatalf("relation-kinds coverage missing: %+v", snap.Coverage)
	}
}

func TestV35CaptureBudgets(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	req := fx.request()
	req.Budget.MaxObjects = 2
	snap, err := New().CaptureSchemaSnapshot(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Relations) != 2 {
		t.Fatalf("object budget ignored: %d relations", len(snap.Relations))
	}
	if c, ok := v35Aspect(snap.Coverage, schemacmp.AspectBudget); !ok || !strings.Contains(c.Reason, "对象预算") {
		t.Fatalf("object budget truncation not declared: %+v", snap.Coverage)
	}
	if snap.Complete() || snap.Scope.Relations != schemacmp.CoveragePartial {
		t.Fatalf("truncated snapshot claims completeness: %+v", snap.Scope)
	}

	req = fx.request()
	req.Budget.MaxBytes = 400
	snap, err = New().CaptureSchemaSnapshot(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := v35Aspect(snap.Coverage, schemacmp.AspectBudget); !ok || !strings.Contains(c.Reason, "字节预算") {
		t.Fatalf("byte budget truncation not declared: %+v", snap.Coverage)
	}
	if snap.Complete() {
		t.Fatal("byte-truncated snapshot claims completeness")
	}

	// 预算耗尽后连接与会话必须可继续复用。
	if _, err := New().CaptureSchemaSnapshot(context.Background(), fx.request()); err != nil {
		t.Fatalf("capture after truncation must still work: %v", err)
	}
}

func TestV35CaptureCancelReleasesConnection(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	admin, err := connectV35(fx.pg.dsn(fx.database, v35AdminUser, v35AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	backends := func() int {
		var n int
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := admin.QueryRowContext(ctx,
			`SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname=$1 AND usename=$2`,
			fx.database, v35ROUser).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := backends()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New().CaptureSchemaSnapshot(ctx, fx.request()); !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("cancelled capture error: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if backends() <= before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("cancelled capture leaked backends: before=%d now=%d", before, backends())
		}
		time.Sleep(200 * time.Millisecond)
	}
	if _, err := New().CaptureSchemaSnapshot(context.Background(), fx.request()); err != nil {
		t.Fatalf("capture after cancellation must still work: %v", err)
	}
}

func TestV35CaptureExpiredContext(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(20 * time.Millisecond)
	if _, err := New().CaptureSchemaSnapshot(ctx, fx.request()); err == nil {
		t.Fatal("expired context accepted")
	} else if !core.IsKind(err, core.ErrCanceled) && !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("expired context error: %v", err)
	}
}

func TestV35CaptureTargetGuards(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	adapter := New()

	// 数据库归属：快照只能绑定自己连接到的库。
	other := fx.request()
	other.Target.Database = "postgres"
	other.Schema = "public"
	snap, err := adapter.CaptureSchemaSnapshot(context.Background(), other)
	if err != nil {
		t.Fatalf("capture against second database: %v", err)
	}
	if snap.Source.Database != "postgres" {
		t.Fatalf("snapshot bound to wrong database: %s", snap.Source.Database)
	}
	for _, rel := range snap.Relations {
		if rel.Name == "orders" {
			t.Fatal("objects from another database leaked into this snapshot")
		}
	}

	// 缺少 USAGE：明确失败而不是给出「空即不存在」的假象。
	nousage := fx.request()
	nousage.Schema = fx.lockedOut
	if _, err := adapter.CaptureSchemaSnapshot(context.Background(), nousage); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("schema without USAGE: %v", err)
	}

	// 架构不存在：与「看不到」区分开，明确报 not found 而不是空快照。
	missing := fx.request()
	missing.Schema = "v35_no_such_schema"
	if _, err := adapter.CaptureSchemaSnapshot(context.Background(), missing); !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("missing schema: %v", err)
	}

	badauth := fx.request()
	badauth.Secrets = core.Secrets{"username": v35ROUser, "password": "wrong-" + v35ROPW}
	if _, err := adapter.CaptureSchemaSnapshot(context.Background(), badauth); !core.IsKind(err, core.ErrAuth) {
		t.Fatalf("bad credentials: %v", err)
	}
}

func TestV35CaptureFileRoundTrip(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	snap, err := New().CaptureSchemaSnapshot(context.Background(), fx.request())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "live.snapshot.json")
	info, err := schemacmp.Save(context.Background(), path, snap, schemacmp.SaveOptions{})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := schemacmp.Load(path, schemacmp.Limits{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.ContentDigest != snap.ContentDigest || loaded.StructureDigest != snap.StructureDigest {
		t.Fatalf("digest drifted through file: %s/%s vs %s/%s", loaded.ContentDigest, loaded.StructureDigest, snap.ContentDigest, snap.StructureDigest)
	}
	if !loaded.CapturedAt.Equal(snap.CapturedAt) {
		t.Fatalf("timestamp drift: %v vs %v", loaded.CapturedAt, snap.CapturedAt)
	}
	if info.Bytes <= 0 {
		t.Fatalf("save reported no bytes: %+v", info)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) != info.Bytes {
		t.Fatalf("readback size %d != published %d", len(data), info.Bytes)
	}
	text := string(data)
	for _, forbidden := range []string{v35ROPW, v35AdminPW, "127.0.0.1", fx.pg.dataDir, "host="} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("snapshot file exposes %q", forbidden)
		}
	}
}

// TestV35CaptureScaleMetrics 在多对象规模上记录耗时、峰值内存、目录往返次数、
// 取消后的会话数与临时文件残留，供 M4 交付在同一测量口径下对账。
func TestV35CaptureScaleMetrics(t *testing.T) {
	fx := newV35Schema(t, 15)
	defer fx.pg.close(t)
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	const tables = 200
	const bulkSchema = "v35_bulk"
	admin, err := connectV35(fx.pg.dsn(fx.database, v35AdminUser, v35AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	seed := strings.ReplaceAll(strings.ReplaceAll(v35BulkSeedSQL, "@SCHEMA@", bulkSchema), "@RO@", v35ROUser)
	seed = strings.ReplaceAll(seed, "@COUNT@", fmt.Sprintf("%d", tables))
	started := time.Now()
	if _, err := admin.ExecContext(ctx, seed); err != nil {
		t.Fatalf("v35 bulk seed: %v", err)
	}
	seedElapsed := time.Since(started)

	req := fx.request()
	req.Schema = bulkSchema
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
	if snap.Stats.Relations != tables*2 {
		t.Fatalf("bulk relations: %d", snap.Stats.Relations)
	}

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

	// 取消后连接数：以夹具角色统计，避免把管理员自身会话算进来。
	backends := func() int {
		var n int
		probeCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := admin.QueryRowContext(probeCtx,
			`SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname=$1 AND usename=$2`,
			fx.database, v35ROUser).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	base := backends()
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := New().CaptureSchemaSnapshot(cancelled, req); !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("cancelled bulk capture: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for backends() > base {
		if time.Now().After(deadline) {
			t.Fatalf("cancelled bulk capture leaked backends: base=%d now=%d", base, backends())
		}
		time.Sleep(200 * time.Millisecond)
	}

	t.Logf("V35-METRICS environment=%q goversion=%q os=%q arch=%q", "isolated-initdb-instance", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	t.Logf("V35-METRICS scale relations=%d columns=%d indexes=%d constraints=%d",
		snap.Stats.Relations, snap.Stats.Columns, snap.Stats.Indexes, snap.Stats.Constraints)
	t.Logf("V35-METRICS seed_elapsed_ms=%d", seedElapsed.Milliseconds())
	t.Logf("V35-METRICS capture_elapsed_ms=%d catalog_queries=%d", captureElapsed.Milliseconds(), snap.Stats.CatalogQueries)
	t.Logf("V35-METRICS memory_heap_alloc_before=%d after=%d delta_bytes=%d sys_bytes=%d total_alloc=%d",
		before.HeapAlloc, after.HeapAlloc, int64(after.HeapAlloc)-int64(before.HeapAlloc), after.Sys, after.TotalAlloc)
	t.Logf("V35-METRICS save_elapsed_ms=%d file_bytes=%d stats_bytes_estimate=%d", saveElapsed.Milliseconds(), info.Bytes, snap.Stats.BytesEstimate)
	t.Logf("V35-METRICS compare_elapsed_ms=%d diff_relations=%d", compareElapsed.Milliseconds(), len(diff.Relations))
	t.Logf("V35-METRICS temp_residue=%d backends_after_cancel=%d", residue, backends())
	if diff.HasChanges() {
		t.Fatalf("bulk self-compare produced changes: %+v", diff.Summary)
	}
	if residue != 0 {
		t.Fatalf("temp files left in output dir: %d", residue)
	}
}

// v35BulkSeedSQL 生成多对象夹具（纯合成元数据，不含业务数据）。
// 占位符由 strings.ReplaceAll 替换，% 序列留给 PostgreSQL 的 format() 解释。
const v35BulkSeedSQL = `
CREATE SCHEMA @SCHEMA@;
GRANT USAGE ON SCHEMA @SCHEMA@ TO @RO@;
DO $bulk$
DECLARE
    i   int;
    tag text;
BEGIN
    FOR i IN 1..@COUNT@ LOOP
        tag := 't' || lpad(i::text, 4, '0');
        EXECUTE format('CREATE TABLE @SCHEMA@.%I (
            id bigint GENERATED ALWAYS AS IDENTITY,
            code character varying(64) NOT NULL,
            label text,
            amount numeric(18,4) NOT NULL DEFAULT 0,
            qty integer NOT NULL,
            state smallint NOT NULL,
            note text,
            created_at timestamp with time zone NOT NULL DEFAULT now(),
            tags text[],
            flag boolean NOT NULL DEFAULT false,
            CONSTRAINT pk_%s PRIMARY KEY (id),
            CONSTRAINT uk_%s UNIQUE (code, state),
            CONSTRAINT ck_%s CHECK (qty >= 0))', tag, tag, tag, tag);
        EXECUTE format('CREATE TABLE @SCHEMA@.%I (
            child_id integer GENERATED ALWAYS AS IDENTITY,
            parent_id bigint NOT NULL,
            seq integer NOT NULL,
            payload text,
            CONSTRAINT pk_%s_child PRIMARY KEY (child_id),
            CONSTRAINT fk_%s_child FOREIGN KEY (parent_id) REFERENCES @SCHEMA@.%I (id) ON DELETE CASCADE)',
            tag || '_child', tag, tag, tag);
        EXECUTE format('CREATE INDEX ix_%s_label ON @SCHEMA@.%I (label DESC NULLS LAST, qty) INCLUDE (amount) WHERE label IS NOT NULL', tag, tag);
        EXECUTE format('GRANT SELECT ON @SCHEMA@.%I, @SCHEMA@.%I TO @RO@', tag, tag || '_child');
    END LOOP;
END
$bulk$;
`
