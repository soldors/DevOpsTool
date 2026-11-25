package browse

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
)

type v33IdentityReader struct {
	schemaRows   map[string][]core.SchemaInfo
	relationRows []core.RelationInfo
}

func (r *v33IdentityReader) Databases(context.Context, core.Target, core.Secrets, core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func (r *v33IdentityReader) Schemas(_ context.Context, _ core.Target, _ core.Secrets, database string, page core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	rows := r.schemaRows[database]
	page.Total = int64(len(rows))
	return append([]core.SchemaInfo(nil), rows...), page, nil
}

func (r *v33IdentityReader) Relations(_ context.Context, _ core.Target, _ core.Secrets, _, _ string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	rows := r.relationRows
	r.relationRows = nil
	page.Total = int64(len(rows))
	return append([]core.RelationInfo(nil), rows...), page, nil
}

func (r *v33IdentityReader) Columns(context.Context, core.Target, core.Secrets, string, string, string, core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func v33IdentityResult(t *testing.T, s *Service, events *core.Dispatcher, target core.Target, generation uint64, req BrowseRequest) *BrowseResult {
	t.Helper()
	snapshot := trackEvents(events)
	id, err := s.Start(context.Background(), target, "v33-identity", generation, req)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	if terminal.State != string(core.BrowseReady) {
		t.Fatalf("expected ready result: %+v", terminal)
	}
	result, ok := terminal.Payload.(*BrowseResult)
	if !ok {
		t.Fatalf("unexpected payload: %T", terminal.Payload)
	}
	return result
}

func TestV33C3351SchemaIdentityAcrossDatabases(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	defer s.Close()
	s.RegisterReader(core.DriverPostgres, &v33IdentityReader{schemaRows: map[string][]core.SchemaInfo{
		"db-a": {{Name: "shared"}},
		"db-b": {{Name: "shared"}},
	}})
	target := testTarget
	first := v33IdentityResult(t, s, events, target, 1, BrowseRequest{Kind: KindSchemas, Database: "db-a"})
	second := v33IdentityResult(t, s, events, target, 2, BrowseRequest{Kind: KindSchemas, Database: "db-b"})
	if len(first.Identities) != 1 || len(second.Identities) != 1 {
		t.Fatalf("missing schema identities: %+v / %+v", first.Identities, second.Identities)
	}
	if first.Identities[0].Key == second.Identities[0].Key {
		t.Fatal("same schema name in different databases must have different keys")
	}
	if first.Identities[0].Database != "db-a" || second.Identities[0].Database != "db-b" {
		t.Fatalf("database metadata mismatch: %+v / %+v", first.Identities, second.Identities)
	}
}

func TestV33C3352RelationIdentityIncludesKind(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	defer s.Close()
	reader := &v33IdentityReader{relationRows: []core.RelationInfo{{Schema: "public", Name: "same", Kind: core.RelationView}}}
	s.RegisterReader(core.DriverPostgres, reader)
	view := v33IdentityResult(t, s, events, testTarget, 1, BrowseRequest{Kind: KindRelations, Schema: "public"})
	reader.relationRows = []core.RelationInfo{{Schema: "public", Name: "same", Kind: core.RelationTable}}
	table := v33IdentityResult(t, s, events, testTarget, 2, BrowseRequest{Kind: KindRelations, Schema: "public"})
	if len(view.Identities) != 1 || len(table.Identities) != 1 {
		t.Fatalf("missing relation identities: %+v / %+v", view.Identities, table.Identities)
	}
	if view.Identities[0].Key == table.Identities[0].Key {
		t.Fatal("same display name with different relation kinds must have different keys")
	}
}

func TestV33C3353QuotedIdentityPreservesCase(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	defer s.Close()
	s.RegisterReader(core.DriverPostgres, &v33IdentityReader{relationRows: []core.RelationInfo{
		{Schema: "public", Name: "Case", Kind: core.RelationTable},
		{Schema: "public", Name: "case", Kind: core.RelationTable},
	}})
	result := v33IdentityResult(t, s, events, testTarget, 1, BrowseRequest{Kind: KindRelations, Schema: "public"})
	if len(result.Identities) != 2 || result.Identities[0].Key == result.Identities[1].Key {
		t.Fatalf("quoted identifiers must remain case-sensitive: %+v", result.Identities)
	}
	if result.Identities[0].Relation != "Case" || result.Identities[1].Relation != "case" {
		t.Fatalf("relation names were normalized unexpectedly: %+v", result.Identities)
	}
}

func TestV33C3354NonASCIIIdentityIsByteExact(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	defer s.Close()
	s.RegisterReader(core.DriverPostgres, &v33IdentityReader{relationRows: []core.RelationInfo{
		{Schema: "运维", Name: "患者清单", Kind: core.RelationTable},
		{Schema: "运维", Name: "患者清单😀", Kind: core.RelationTable},
	}})
	result := v33IdentityResult(t, s, events, testTarget, 1, BrowseRequest{Kind: KindRelations, Schema: "运维"})
	if len(result.Identities) != 2 || result.Identities[0].Key == result.Identities[1].Key {
		t.Fatalf("non-ASCII identities must remain distinct: %+v", result.Identities)
	}
	if result.Identities[0].Schema != "运维" || result.Identities[0].Relation != "患者清单" {
		t.Fatalf("non-ASCII metadata mismatch: %+v", result.Identities[0])
	}
}

func TestV33C3355IdentityIncludesAsset(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	defer s.Close()
	s.RegisterReader(core.DriverPostgres, &v33IdentityReader{schemaRows: map[string][]core.SchemaInfo{"demo": {{Name: "public"}}}})
	firstTarget := testTarget
	firstTarget.AssetID = "asset-a"
	secondTarget := testTarget
	secondTarget.AssetID = "asset-b"
	first := v33IdentityResult(t, s, events, firstTarget, 1, BrowseRequest{Kind: KindSchemas, Database: "demo"})
	second := v33IdentityResult(t, s, events, secondTarget, 2, BrowseRequest{Kind: KindSchemas, Database: "demo"})
	if len(first.Identities) != 1 || len(second.Identities) != 1 || first.Identities[0].Key == second.Identities[0].Key {
		t.Fatalf("same database through different assets must have distinct keys: %+v / %+v", first.Identities, second.Identities)
	}
}
