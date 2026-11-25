package browse

import (
	"context"
	"reflect"
	"testing"

	"opstool/internal/core"
)

type v33HierarchyReader struct {
	schemas   map[string][]core.SchemaInfo
	relations map[string][]core.RelationInfo
}

func (r *v33HierarchyReader) Databases(context.Context, core.Target, core.Secrets, core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func (r *v33HierarchyReader) Schemas(_ context.Context, _ core.Target, _ core.Secrets, database string, page core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	rows := r.schemas[database]
	page.Total = int64(len(rows))
	return append([]core.SchemaInfo(nil), rows...), page, nil
}

func (r *v33HierarchyReader) Relations(_ context.Context, _ core.Target, _ core.Secrets, _, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	all := r.relations[schema]
	page.Total = int64(len(all))
	start := page.Offset
	if start > len(all) {
		start = len(all)
	}
	end := len(all)
	if page.Limit > 0 && start+page.Limit < end {
		end = start + page.Limit
	}
	rows := append([]core.RelationInfo(nil), all[start:end]...)
	for i := range rows {
		rows[i].Schema = schema
	}
	return rows, page, nil
}

func (r *v33HierarchyReader) Columns(_ context.Context, _ core.Target, _ core.Secrets, _, schema, relation string, page core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	page.Total = 1
	return []core.ColumnInfo{{Schema: schema, Table: relation, Name: "id", TypeName: "integer", Position: 1}}, page, nil
}

func v33HierarchyService(t *testing.T, reader *v33HierarchyReader) (*core.Dispatcher, *Service) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	t.Cleanup(s.Close)
	s.RegisterReader(core.DriverPostgres, reader)
	return events, s
}

func TestV33C3371LocalRefresh(t *testing.T) {
	t.Run("C3371", func(t *testing.T) {
		reader := &v33HierarchyReader{relations: map[string][]core.RelationInfo{
			"parent": v33Relations("a", "b", "c", "d"),
		}}
		events, s := v33HierarchyService(t, reader)
		req := BrowseRequest{Kind: KindRelations, Database: "demo", Schema: "parent", Page: core.Paging{Offset: 2, Limit: 2}}
		first := v33IdentityResult(t, s, events, testTarget, 1, req)
		second := v33IdentityResult(t, s, events, testTarget, 2, req)
		if !reflect.DeepEqual(v33RelationNames(first.Relations), []string{"c", "d"}) ||
			!reflect.DeepEqual(first.Identities, second.Identities) || second.Request != req {
			t.Fatalf("valid page changed across refresh: first=%+v second=%+v", first, second)
		}
	})
	t.Run("C3373", func(t *testing.T) {
		reader := &v33HierarchyReader{relations: map[string][]core.RelationInfo{
			"parent": {{Schema: "parent", Name: "same", Kind: core.RelationTable}},
		}}
		events, s := v33HierarchyService(t, reader)
		req := BrowseRequest{Kind: KindRelations, Database: "demo", Schema: "parent"}
		before := v33IdentityResult(t, s, events, testTarget, 1, req)
		reader.relations["parent"] = []core.RelationInfo{{Schema: "parent", Name: "same", Kind: core.RelationView}}
		after := v33IdentityResult(t, s, events, testTarget, 2, req)
		if len(before.Identities) != 1 || len(after.Identities) != 1 || before.Identities[0].Key == after.Identities[0].Key ||
			before.Identities[0].Database != after.Identities[0].Database || before.Identities[0].Schema != after.Identities[0].Schema {
			t.Fatalf("same-name replacement lost parent identity: before=%+v after=%+v", before.Identities, after.Identities)
		}
	})
	t.Run("C3374", func(t *testing.T) {
		reader := &v33HierarchyReader{
			schemas:   map[string][]core.SchemaInfo{"demo": {{Name: "parent"}}},
			relations: map[string][]core.RelationInfo{"parent": {{Schema: "parent", Name: "child", Kind: core.RelationTable}}},
		}
		events, s := v33HierarchyService(t, reader)
		schemaReq := BrowseRequest{Kind: KindSchemas, Database: "demo"}
		relationReq := BrowseRequest{Kind: KindRelations, Database: "demo", Schema: "parent"}
		beforeSchemas := v33IdentityResult(t, s, events, testTarget, 1, schemaReq)
		beforeRelations := v33IdentityResult(t, s, events, testTarget, 1, relationReq)
		reader.schemas["demo"] = nil
		reader.relations["parent"] = nil
		afterSchemas := v33IdentityResult(t, s, events, testTarget, 2, schemaReq)
		afterRelations := v33IdentityResult(t, s, events, testTarget, 2, relationReq)
		if len(beforeSchemas.Identities) != 1 || len(beforeRelations.Identities) != 1 || len(afterSchemas.Identities) != 0 || len(afterRelations.Identities) != 0 {
			t.Fatalf("removed parent left stale identities: before=%+v/%+v after=%+v/%+v", beforeSchemas.Identities, beforeRelations.Identities, afterSchemas.Identities, afterRelations.Identities)
		}
	})
	t.Run("C3375", func(t *testing.T) {
		reader := &v33HierarchyReader{
			schemas:   map[string][]core.SchemaInfo{"demo": {{Name: "parent"}}},
			relations: map[string][]core.RelationInfo{"parent": {{Schema: "parent", Name: "child", Kind: core.RelationTable}}},
		}
		events, s := v33HierarchyService(t, reader)
		schemaReq := BrowseRequest{Kind: KindSchemas, Database: "demo"}
		before := v33IdentityResult(t, s, events, testTarget, 1, schemaReq)
		columns := v33IdentityResult(t, s, events, testTarget, 1, BrowseRequest{Kind: KindColumns, Database: "demo", Schema: "parent", Relation: "child"})
		after := v33IdentityResult(t, s, events, testTarget, 1, schemaReq)
		if len(columns.Identities) != 1 || !reflect.DeepEqual(before.Identities, after.Identities) || after.Request.Database != "demo" {
			t.Fatalf("returning to parent changed identity: before=%+v columns=%+v after=%+v", before.Identities, columns.Identities, after.Identities)
		}
	})
}
