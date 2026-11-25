package browse

import (
	"context"
	"reflect"
	"testing"

	"opstool/internal/core"
)

type v33PageReader struct {
	rows []core.RelationInfo
}

func (r *v33PageReader) Databases(context.Context, core.Target, core.Secrets, core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func (r *v33PageReader) Schemas(context.Context, core.Target, core.Secrets, string, core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func (r *v33PageReader) Relations(_ context.Context, _ core.Target, _ core.Secrets, _, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	page.Total = int64(len(r.rows))
	start := page.Offset
	if start > len(r.rows) {
		start = len(r.rows)
	}
	end := start + page.Limit
	if end > len(r.rows) {
		end = len(r.rows)
	}
	rows := append([]core.RelationInfo(nil), r.rows[start:end]...)
	for i := range rows {
		rows[i].Schema = schema
	}
	return rows, page, nil
}

func (r *v33PageReader) Columns(context.Context, core.Target, core.Secrets, string, string, string, core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func v33PageService(t *testing.T, rows []core.RelationInfo) (*core.Dispatcher, *Service, *v33PageReader) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	t.Cleanup(s.Close)
	reader := &v33PageReader{rows: rows}
	s.RegisterReader(core.DriverPostgres, reader)
	return events, s, reader
}

func v33PageResult(t *testing.T, s *Service, events *core.Dispatcher, generation uint64, offset, limit int) *BrowseResult {
	t.Helper()
	return v33IdentityResult(t, s, events, testTarget, generation, BrowseRequest{
		Kind: KindRelations, Database: "demo", Schema: "public",
		Page: core.Paging{Offset: offset, Limit: limit},
	})
}

func v33RelationNames(rows []core.RelationInfo) []string {
	names := make([]string, len(rows))
	for i := range rows {
		names[i] = rows[i].Name
	}
	return names
}

func v33Relations(names ...string) []core.RelationInfo {
	rows := make([]core.RelationInfo, len(names))
	for i, name := range names {
		rows[i] = core.RelationInfo{Schema: "public", Name: name, Kind: core.RelationTable}
	}
	return rows
}

func TestV33C3356EmptyPageMatchesTotal(t *testing.T) {
	events, s, _ := v33PageService(t, nil)
	for _, offset := range []int{0, 50} {
		result := v33PageResult(t, s, events, uint64(offset+1), offset, 20)
		if len(result.Relations) != 0 || len(result.Identities) != 0 || result.Page.Total != 0 || result.Page.Offset != offset {
			t.Fatalf("empty page mismatch at %d: %+v", offset, result)
		}
	}
}

func TestV33C3357ExactPageBoundary(t *testing.T) {
	events, s, _ := v33PageService(t, v33Relations("a", "b", "c", "d"))
	first := v33PageResult(t, s, events, 1, 0, 4)
	second := v33PageResult(t, s, events, 2, 4, 4)
	if got := v33RelationNames(first.Relations); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("exact page = %v", got)
	}
	if first.Page.Total != 4 || len(second.Relations) != 0 || second.Page.Total != 4 {
		t.Fatalf("exact boundary metadata mismatch: %+v / %+v", first.Page, second.Page)
	}
}

func TestV33C3358OneExtraRowNeedsSecondPage(t *testing.T) {
	events, s, _ := v33PageService(t, v33Relations("a", "b", "c", "d", "e"))
	first := v33PageResult(t, s, events, 1, 0, 4)
	second := v33PageResult(t, s, events, 2, 4, 4)
	joined := append(append([]string(nil), v33RelationNames(first.Relations)...), v33RelationNames(second.Relations)...)
	if !reflect.DeepEqual(joined, []string{"a", "b", "c", "d", "e"}) || first.Page.Total != 5 || second.Page.Total != 5 {
		t.Fatalf("one-extra-row pages mismatch: joined=%v first=%+v second=%+v", joined, first.Page, second.Page)
	}
}

func TestV33C3359DuplicateDisplayNamesAcrossPages(t *testing.T) {
	rows := []core.RelationInfo{
		{Name: "dup", Kind: core.RelationTable},
		{Name: "dup", Kind: core.RelationView},
		{Name: "middle", Kind: core.RelationTable},
		{Name: "other", Kind: core.RelationTable},
		{Name: "tail", Kind: core.RelationTable},
	}
	events, s, _ := v33PageService(t, rows)
	var identities []ObjectIdentity
	var names []string
	for page, offset := 0, 0; ; page++ {
		result := v33PageResult(t, s, events, uint64(page+1), offset, 2)
		names = append(names, v33RelationNames(result.Relations)...)
		identities = append(identities, result.Identities...)
		if int64(result.Page.Offset+len(result.Relations)) >= result.Page.Total {
			break
		}
		offset = result.Page.Offset + len(result.Relations)
	}
	seen := make(map[string]bool)
	for _, identity := range identities {
		if seen[identity.Key] {
			t.Fatalf("duplicate identity across pages: %+v", identities)
		}
		seen[identity.Key] = true
	}
	if len(names) != 5 || names[0] != "dup" || names[1] != "dup" {
		t.Fatalf("duplicate display names were lost: %v", names)
	}
}

func TestV33C3360TailDeletionRequiresCurrentPageSnapshot(t *testing.T) {
	events, s, reader := v33PageService(t, v33Relations("a", "b", "c", "d", "e"))
	oldFirst := v33PageResult(t, s, events, 1, 0, 2)
	if !reflect.DeepEqual(v33RelationNames(oldFirst.Relations), []string{"a", "b"}) {
		t.Fatalf("unexpected first page: %+v", oldFirst.Relations)
	}
	reader.rows = v33Relations("a", "c", "d", "e")
	currentFirst := v33PageResult(t, s, events, 2, 0, 2)
	currentSecond := v33PageResult(t, s, events, 3, 2, 2)
	joined := append(append([]string(nil), v33RelationNames(currentFirst.Relations)...), v33RelationNames(currentSecond.Relations)...)
	if !reflect.DeepEqual(joined, v33RelationNames(reader.rows)) || currentFirst.Page.Total != 4 || currentSecond.Page.Total != 4 {
		t.Fatalf("post-delete pages mismatch: joined=%v current=%v", joined, v33RelationNames(reader.rows))
	}
	for _, identity := range currentFirst.Identities {
		if identity.Relation == "b" {
			t.Fatalf("deleted tail object survived refresh: %+v", currentFirst.Identities)
		}
	}
}
