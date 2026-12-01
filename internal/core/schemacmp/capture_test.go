package schemacmp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func baseTarget(driver core.Driver) core.Target {
	return core.Target{AssetID: "asset-1", Driver: driver, Host: "localhost", Port: 5432, Database: "sales", TLSMode: core.TLSDisable, ReadOnly: true}
}

func relation(name string, columns ...Column) Relation {
	return Relation{Schema: "public", Name: name, Kind: "table", Readable: true, Columns: columns}
}

func column(name string, position int, dataType string, nullable bool, def string) Column {
	return Column{Name: name, Position: position, DataType: dataType, Nullable: nullable, DefaultRaw: def}
}

// fakeProvider 回放固定的目录内容，用于离线验证预算、取消与范围声明。
type fakeProvider struct {
	source  SourceUpdate
	scope   *ScopeObservation
	notes   []Coverage
	rels    []Relation
	err     error
	queries int
	before  func(ctx context.Context, col *Collector) error
}

func (f *fakeProvider) Capture(ctx context.Context, req CaptureRequest, col *Collector) error {
	if f.before != nil {
		if err := f.before(ctx, col); err != nil {
			return err
		}
	}
	col.SetSource(f.source)
	if f.scope != nil {
		col.Scope(*f.scope)
	}
	for _, n := range f.notes {
		col.Note(n)
	}
	for _, rel := range f.rels {
		if !col.Relation(rel) {
			break
		}
	}
	col.QueryCount(f.queries)
	return f.err
}

func postgresSource() SourceUpdate {
	return SourceUpdate{EngineVersion: "16.2", Database: "sales", IdentifierRule: RuleExact, Consistency: "read-only-repeatable-read-transaction"}
}

func TestCaptureOrdersAndSealsSnapshot(t *testing.T) {
	provider := &fakeProvider{
		source:  postgresSource(),
		scope:   &ScopeObservation{Enumeration: CoverageComplete, Total: 2, Visible: 2, Reason: "完整枚举"},
		queries: 5,
		rels: []Relation{
			relation("zebra", column("id", 1, "integer", false, ""), column("label", 2, "text", true, "")),
			relation("alpha", column("id", 1, "integer", false, ""),
				column("seq", 2, "bigint", false, ""),
				column("note", 3, "character varying(50)", true, "'x'::text")),
		},
	}
	snap, err := Capture(context.Background(), provider, CaptureRequest{
		Target: baseTarget(core.DriverPostgres), Schema: "public", Budget: Budget{MaxObjects: 10},
		Now: func() time.Time { return time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Relations) != 2 || snap.Relations[0].Name != "alpha" || snap.Relations[1].Name != "zebra" {
		t.Fatalf("relations not ordered: %+v", snap.Relations)
	}
	if snap.Stats.Relations != 2 || snap.Stats.Columns != 5 || snap.Stats.CatalogQueries != 5 {
		t.Fatalf("stats: %+v", snap.Stats)
	}
	if snap.ContentDigest == "" || snap.StructureDigest == "" || snap.ContentDigest == snap.StructureDigest {
		t.Fatalf("digests not separated: %+v", snap)
	}
	if !snap.Complete() {
		t.Fatalf("complete snapshot reported incomplete: %+v", snap.Coverage)
	}
	if snap.Relations[0].Columns[2].DefaultNorm != "'x'::text" {
		t.Fatalf("default not normalized: %+v", snap.Relations[0].Columns[2])
	}
	clone := snap.Clone()
	clone.Relations[0].Columns[0].Name = "mutated"
	if snap.Relations[0].Columns[0].Name != "id" {
		t.Fatal("Clone shares mutable state with the sealed snapshot")
	}
}

func TestCaptureStructureDigestIgnoresTimestampAndVersion(t *testing.T) {
	build := func(at time.Time, engine string) *Snapshot {
		provider := &fakeProvider{
			source: SourceUpdate{EngineVersion: engine, Database: "sales", IdentifierRule: RuleExact, Consistency: "read-only-repeatable-read-transaction"},
			scope:  &ScopeObservation{Enumeration: CoverageComplete, Total: 1, Visible: 1, Reason: "完整枚举"},
			rels:   []Relation{relation("t", column("id", 1, "integer", false, ""))},
		}
		snap, err := Capture(context.Background(), provider, CaptureRequest{
			Target: baseTarget(core.DriverPostgres), Schema: "public", Now: func() time.Time { return at },
		})
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	first := build(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "16.2")
	second := build(time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC), "16.4")
	if first.StructureDigest != second.StructureDigest {
		t.Fatalf("structure digest polluted by capture date or engine version: %s vs %s", first.StructureDigest, second.StructureDigest)
	}
	if first.ContentDigest == second.ContentDigest {
		t.Fatal("content digest must bind the capture timestamp and provenance")
	}
}

func TestCaptureObjectBudget(t *testing.T) {
	rels := make([]Relation, 0, 5)
	for i := 0; i < 5; i++ {
		rels = append(rels, relation("t"+string(rune('a'+i)), column("id", 1, "integer", false, "")))
	}
	provider := &fakeProvider{
		source: postgresSource(),
		scope:  &ScopeObservation{Enumeration: CoverageComplete, Total: 5, Visible: 5, Reason: "完整枚举"},
		rels:   rels,
	}
	snap, err := Capture(context.Background(), provider, CaptureRequest{
		Target: baseTarget(core.DriverPostgres), Schema: "public", Budget: Budget{MaxObjects: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Relations) != 2 {
		t.Fatalf("object budget ignored: %d relations", len(snap.Relations))
	}
	if snap.Complete() {
		t.Fatal("truncated snapshot must not claim completeness")
	}
	if snap.Scope.Relations != CoveragePartial {
		t.Fatalf("scope after truncation: %s", snap.Scope.Relations)
	}
	var found bool
	for _, c := range snap.Coverage {
		if c.Aspect == AspectBudget && c.Status == CoveragePartial && strings.Contains(c.Reason, "对象预算") {
			found = true
		}
	}
	if !found {
		t.Fatalf("budget coverage missing: %+v", snap.Coverage)
	}
}

func TestCaptureByteBudget(t *testing.T) {
	rels := make([]Relation, 0, 4)
	for i := 0; i < 4; i++ {
		rels = append(rels, relation("wide"+string(rune('a'+i)),
			column("c1", 1, "character varying(4000)", true, strings.Repeat("d", 200)),
			column("c2", 2, "character varying(4000)", true, strings.Repeat("e", 200))))
	}
	provider := &fakeProvider{
		source: postgresSource(),
		scope:  &ScopeObservation{Enumeration: CoverageComplete, Total: 4, Visible: 4, Reason: "完整枚举"},
		rels:   rels,
	}
	snap, err := Capture(context.Background(), provider, CaptureRequest{
		Target: baseTarget(core.DriverPostgres), Schema: "public", Budget: Budget{MaxObjects: 100, MaxBytes: 900},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Relations) >= 4 {
		t.Fatalf("byte budget not enforced: %d relations, %d bytes", len(snap.Relations), snap.Stats.BytesEstimate)
	}
	if snap.Complete() {
		t.Fatal("byte-truncated snapshot must not claim completeness")
	}
	var sawBytes bool
	for _, c := range snap.Coverage {
		if c.Aspect == AspectBudget && strings.Contains(c.Reason, "字节预算") {
			sawBytes = true
		}
	}
	if !sawBytes {
		t.Fatalf("byte coverage missing: %+v", snap.Coverage)
	}
}

func TestCaptureCancelAndTimeoutLeaveNoSnapshot(t *testing.T) {
	stall := func(ctx context.Context, col *Collector) error {
		<-ctx.Done()
		return ctx.Err()
	}
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(20 * time.Millisecond)
			cancel()
		}()
		snap, err := Capture(ctx, &fakeProvider{before: stall, source: postgresSource()}, CaptureRequest{
			Target: baseTarget(core.DriverPostgres), Schema: "public", Budget: Budget{MaxSeconds: 5},
		})
		if snap != nil {
			t.Fatal("cancelled capture must not return a snapshot")
		}
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("cancel kind: %v", err)
		}
	})
	t.Run("budget-timeout", func(t *testing.T) {
		snap, err := Capture(context.Background(), &fakeProvider{before: stall, source: postgresSource()}, CaptureRequest{
			Target: baseTarget(core.DriverPostgres), Schema: "public", Budget: Budget{MaxSeconds: 1},
		})
		if snap != nil {
			t.Fatal("timed out capture must not return a snapshot")
		}
		if !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("timeout kind: %v", err)
		}
	})
	t.Run("caller-deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		if _, err := Capture(ctx, &fakeProvider{before: stall, source: postgresSource()}, CaptureRequest{
			Target: baseTarget(core.DriverPostgres), Schema: "public", Budget: Budget{MaxSeconds: 30},
		}); !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("caller deadline kind: %v", err)
		}
	})
}

func TestCapturePermissionLimitedScopeStaysVisible(t *testing.T) {
	provider := &fakeProvider{
		source: postgresSource(),
		// 低权限：可见关系少于目录真实关系，必须显式声明为 limited。
		scope: &ScopeObservation{Enumeration: CoverageLimited, Total: 7, Visible: 1, Reason: "仅 1/7 关系可读"},
		rels:  []Relation{relation("visible_table", column("id", 1, "integer", false, ""))},
	}
	snap, err := Capture(context.Background(), provider, CaptureRequest{
		Target: baseTarget(core.DriverPostgres), Schema: "public",
	})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Scope.Relations != CoverageLimited || snap.Scope.RelationTotal != 7 || snap.Scope.RelationVisible != 1 {
		t.Fatalf("scope not recorded: %+v", snap.Scope)
	}
	if snap.Complete() {
		t.Fatal("permission-limited scope must not be treated as a full inventory")
	}
}

func TestCaptureRejectsInvalidProviders(t *testing.T) {
	ctx := context.Background()
	target := baseTarget(core.DriverPostgres)
	if _, err := Capture(ctx, nil, CaptureRequest{Target: target, Schema: "public"}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("missing provider: %v", err)
	}
	if _, err := Capture(ctx, &fakeProvider{}, CaptureRequest{Target: target, Schema: " "}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatal("blank schema accepted")
	}
	if _, err := Capture(ctx, &fakeProvider{}, CaptureRequest{Target: target, Schema: "public\x00x"}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatal("NUL in schema accepted")
	}
	other := baseTarget(core.DriverSSH)
	if _, err := Capture(ctx, &fakeProvider{}, CaptureRequest{Target: other, Schema: "public"}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatal("unsupported driver accepted")
	}
	noDatabase := baseTarget(core.DriverPostgres)
	noDatabase.Database = ""
	if _, err := Capture(ctx, &fakeProvider{}, CaptureRequest{Target: noDatabase, Schema: "public"}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatal("empty database accepted")
	}
	// provider 越界返回其他架构的对象
	err := &fakeProvider{source: postgresSource(), rels: []Relation{{Schema: "other", Name: "t", Kind: "table"}}}
	if _, got := Capture(ctx, err, CaptureRequest{Target: target, Schema: "public"}); !core.IsKind(got, core.ErrInvalid) {
		t.Fatalf("out-of-scope relation: %v", got)
	}
	// 数据库身份不一致
	mismatch := &fakeProvider{source: SourceUpdate{Database: "other_db", IdentifierRule: RuleExact}, rels: []Relation{relation("t", column("id", 1, "integer", false, ""))}}
	if _, got := Capture(ctx, mismatch, CaptureRequest{Target: target, Schema: "public"}); !core.IsKind(got, core.ErrState) {
		t.Fatalf("database identity mismatch: %v", got)
	}
	// provider 自身报错
	failing := &fakeProvider{err: core.NewError(core.ErrPermission, "x.schemacmp", "permission denied", nil)}
	if _, got := Capture(ctx, failing, CaptureRequest{Target: target, Schema: "public"}); !core.IsKind(got, core.ErrPermission) {
		t.Fatalf("provider error classification: %v", got)
	}
}

func TestCaptureDuplicateRelationUnderCaseFold(t *testing.T) {
	target := baseTarget(core.DriverMSSQL)
	target.Database = "sales"
	provider := &fakeProvider{
		source: SourceUpdate{Database: "sales", IdentifierRule: RuleFoldCI, Collation: "SQL_Latin1_General_CP1_CI_AS", Consistency: "snapshot-transaction"},
		scope:  &ScopeObservation{Enumeration: CoverageComplete, Total: 2, Visible: 2, Reason: "完整枚举"},
		rels: []Relation{
			{Schema: "dbo", Name: "Orders", Kind: "table", Readable: true, Columns: []Column{column("id", 1, "int", false, "")}},
			{Schema: "dbo", Name: "orders", Kind: "table", Readable: true, Columns: []Column{column("id", 1, "int", false, "")}},
		},
	}
	_, err := Capture(context.Background(), provider, CaptureRequest{Target: target, Schema: "dbo"})
	if !core.IsKind(err, core.ErrInvalid) || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("case-fold duplicate must be rejected: %v", err)
	}
}

func TestCaptureScrubsSecretsFromErrors(t *testing.T) {
	target := baseTarget(core.DriverPostgres)
	secret := core.Secrets{"password": "Sup3rS3cret"}
	provider := &fakeProvider{err: errors.New("dial failed with password Sup3rS3cret for host")}
	_, err := Capture(context.Background(), provider, CaptureRequest{Target: target, Schema: "public", Secrets: secret})
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "Sup3rS3cret") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestNormalizeHelpers(t *testing.T) {
	if got := NormalizeType(" character   varying ( 50 ) "); got != "character varying(50)" {
		t.Fatalf("type normalize: %q", got)
	}
	cases := []struct{ in, want string }{
		{"((1))", "1"},
		{"(N'x')", "N'x'"},
		{"(1) + (2)", "(1) + (2)"},
		{"  getdate()  ", "getdate()"},
		{"nextval('s'::regclass);", "nextval('s'::regclass)"},
		{"()", "()"},
	}
	for _, c := range cases {
		if got := NormalizeExpression(c.in); got != c.want {
			t.Fatalf("NormalizeExpression(%q)=%q want %q", c.in, got, c.want)
		}
	}
	if got := DefaultKind("", ""); got != "none" {
		t.Fatalf("default kind: %q", got)
	}
	if got := DefaultKind("", "ALWAYS"); got != "identity" {
		t.Fatalf("identity kind: %q", got)
	}
	if NormalizeIdentifier(RuleFoldCI, "MixedCase") != "mixedcase" {
		t.Fatal("case fold not applied")
	}
	if NormalizeIdentifier(RuleExact, "MixedCase") != "MixedCase" {
		t.Fatal("exact rule must preserve case")
	}
}

func TestBudgetValidation(t *testing.T) {
	target := baseTarget(core.DriverPostgres)
	if _, err := Capture(context.Background(), &fakeProvider{}, CaptureRequest{Target: target, Schema: "public", Budget: Budget{MaxObjects: -1}}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("negative object budget: %v", err)
	}
	if _, err := Capture(context.Background(), &fakeProvider{}, CaptureRequest{Target: target, Schema: "public", Budget: Budget{MaxObjects: maxRelationsPerSchema + 1}}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("oversized object budget: %v", err)
	}
	if _, err := Capture(context.Background(), &fakeProvider{}, CaptureRequest{Target: target, Schema: "public", Budget: Budget{MaxSeconds: int(maxTimeBudget/time.Second) + 1}}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("oversized time budget: %v", err)
	}
}
