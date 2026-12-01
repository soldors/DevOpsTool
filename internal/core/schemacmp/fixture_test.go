package schemacmp

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
)

func timeNowForTest() time.Time {
	return time.Date(2026, 12, 1, 9, 15, 0, 0, time.UTC)
}

// sideConfig 描述一份夹具快照的来源、范围与对象清单。
type sideConfig struct {
	driver   core.Driver
	database string
	schema   string
	rule     IdentifierRule
	engine   string
	scope    CoverageStatus
	notes    []Coverage
	rels     []Relation
	at       time.Time
}

// sideSnapshot 用夹具目录构造一份已封存快照，语义与真实捕获一致（归一、排序、摘要）。
func sideSnapshot(t *testing.T, cfg sideConfig) *Snapshot {
	t.Helper()
	if cfg.driver == "" {
		cfg.driver = core.DriverPostgres
	}
	if cfg.database == "" {
		cfg.database = "sales"
	}
	if cfg.schema == "" {
		cfg.schema = "public"
	}
	if cfg.rule == "" {
		cfg.rule = RuleExact
	}
	if cfg.engine == "" {
		cfg.engine = "16.2"
	}
	if cfg.scope == "" {
		cfg.scope = CoverageComplete
	}
	if cfg.at.IsZero() {
		cfg.at = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	}
	target := baseTarget(cfg.driver)
	target.Database = cfg.database
	provider := &fakeProvider{
		source:  SourceUpdate{EngineVersion: cfg.engine, Database: cfg.database, IdentifierRule: cfg.rule, Consistency: "fixture-transaction"},
		scope:   &ScopeObservation{Enumeration: cfg.scope, Total: len(cfg.rels), Visible: len(cfg.rels), Reason: "夹具声明的枚举范围"},
		notes:   cfg.notes,
		rels:    cfg.rels,
		queries: 5,
	}
	snap, err := Capture(context.Background(), provider, CaptureRequest{Target: target, Schema: cfg.schema,
		Now: func() time.Time { return cfg.at }})
	if err != nil {
		t.Fatalf("capture fixture: %v", err)
	}
	return snap
}

func fixtureRelations(t *testing.T) []Relation {
	t.Helper()
	rel := relation("orders",
		column("id", 1, "integer", false, ""),
		column("code", 2, "character varying(50)", false, "'ab'::character varying"),
		column("note", 3, "text", true, ""))
	rel.PrimaryKey = &Key{Name: "orders_pkey", Columns: []KeyColumn{{Name: "id", Position: 1}}}
	rel.UniqueKeys = []Key{{Name: "orders_code_key", Columns: []KeyColumn{{Name: "code", Position: 1}}}}
	rel.Indexes = []Index{{Name: "orders_code_key", Unique: true, Columns: []KeyColumn{{Name: "code", Position: 1}}}}
	view := relation("orders_view", column("id", 1, "integer", false, ""))
	view.Kind = "view"
	return []Relation{rel, view}
}

func fixtureSnapshot(t *testing.T) *Snapshot {
	t.Helper()
	return sideSnapshot(t, sideConfig{rels: fixtureRelations(t)})
}

func reverseRelations(rels []Relation) []Relation {
	out := make([]Relation, len(rels))
	for i, r := range rels {
		out[len(rels)-1-i] = r
	}
	return out
}
