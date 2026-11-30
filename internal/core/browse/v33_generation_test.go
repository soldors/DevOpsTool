package browse

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

type v33GenerationGate struct {
	done chan struct{}
	once sync.Once
}

func (g *v33GenerationGate) close() {
	g.once.Do(func() { close(g.done) })
}

type v33GenerationReader struct {
	mu      sync.Mutex
	gate    *v33GenerationGate
	gates   []*v33GenerationGate
	started chan string
}

func (r *v33GenerationReader) setGate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gate = &v33GenerationGate{done: make(chan struct{})}
	r.gates = append(r.gates, r.gate)
}

func (r *v33GenerationReader) release() {
	r.mu.Lock()
	gate := r.gate
	r.mu.Unlock()
	gate.close()
}

func (r *v33GenerationReader) closeAll() {
	r.mu.Lock()
	gates := append([]*v33GenerationGate(nil), r.gates...)
	r.mu.Unlock()
	for _, gate := range gates {
		gate.close()
	}
}

func (r *v33GenerationReader) wait(label string) {
	r.mu.Lock()
	gate := r.gate
	r.mu.Unlock()
	r.started <- label
	<-gate.done
}

func (r *v33GenerationReader) Databases(context.Context, core.Target, core.Secrets, core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func (r *v33GenerationReader) Schemas(context.Context, core.Target, core.Secrets, string, core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func (r *v33GenerationReader) Relations(_ context.Context, _ core.Target, _ core.Secrets, _, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	r.wait(fmt.Sprintf("relations:%s:%d", schema, page.Offset))
	page.Total = 1
	return []core.RelationInfo{{Schema: schema, Name: fmt.Sprintf("row-%d", page.Offset), Kind: core.RelationTable}}, page, nil
}

func (r *v33GenerationReader) Columns(_ context.Context, _ core.Target, _ core.Secrets, _, schema, relation string, page core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	r.wait(fmt.Sprintf("columns:%s:%s", schema, relation))
	page.Total = 1
	return []core.ColumnInfo{{Schema: schema, Table: relation, Name: "id", TypeName: "integer", Position: 1}}, page, nil
}

func (r *v33GenerationReader) Explore(_ context.Context, _ core.Target, _ core.Secrets, req ExplorerRequest, page core.Paging) ([]ExplorerEntry, core.Paging, error) {
	r.wait(fmt.Sprintf("explorer:%s:%d", req.Search, page.Offset))
	page.Total = 100
	return []ExplorerEntry{{Kind: req.Kind, Database: "demo", Schema: "dbo", Name: fmt.Sprintf("%s-%d", req.Search, page.Offset), OID: uint32(page.Offset + 1)}}, page, nil
}

func v33GenerationFixture(t *testing.T) (*core.Dispatcher, *Service, *v33GenerationReader) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	t.Cleanup(s.Close)
	reader := &v33GenerationReader{started: make(chan string, 8)}
	reader.setGate()
	t.Cleanup(reader.closeAll)
	s.RegisterReader(core.DriverPostgres, reader)
	return events, s, reader
}

func v33WaitStarted(t *testing.T, reader *v33GenerationReader, want string) {
	t.Helper()
	select {
	case got := <-reader.started:
		if got != want {
			t.Fatalf("started %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("reader did not start %q", want)
	}
}

func v33GenerationRequest(offset int) BrowseRequest {
	return BrowseRequest{Kind: KindRelations, Database: "demo", Schema: "public", Page: core.Paging{Offset: offset, Limit: 20}}
}

func v33ExplorerRequest(search string, offset int) BrowseRequest {
	return BrowseRequest{Kind: KindExplorer, Explorer: &ExplorerRequest{
		Kind: ExplorerSearch, Parent: ExplorerEntry{Database: "demo", Schema: "dbo"}, Search: search,
	}, Page: core.Paging{Offset: offset, Limit: 20}}
}

func TestV33C3361FirstQueryCancelDropsLatePage(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	id, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:0")
	s.Cancel(id)
	reader.release()
	terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	if terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil || terminal.Err == nil || terminal.Err.Kind != core.ErrCanceled {
		t.Fatalf("late first page must be canceled without payload: %+v", terminal)
	}
}

func TestV33C3362SecondPageCancelKeepsFirstPage(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	firstID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:0")
	reader.release()
	first := waitForTerminal(t, snapshot, string(firstID), 2*time.Second)
	if first.State != string(core.BrowseReady) || first.Payload == nil {
		t.Fatalf("first page should remain ready: %+v", first)
	}
	reader.setGate()
	secondID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(20))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:20")
	s.Cancel(secondID)
	reader.release()
	second := waitForTerminal(t, snapshot, string(secondID), 2*time.Second)
	if second.State != string(core.BrowseCanceled) || second.Payload != nil {
		t.Fatalf("late second page must be canceled: %+v", second)
	}
	if first.Payload.(*BrowseResult).Relations[0].Name != "row-0" {
		t.Fatalf("first page was mutated: %+v", first.Payload)
	}
}

func TestV33C3363RefreshDropsOldPage(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	oldID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:0")
	reader.mu.Lock()
	oldGate := reader.gate
	reader.mu.Unlock()
	reader.setGate()
	newID, err := s.Start(context.Background(), testTarget, "session-a", 2, v33GenerationRequest(20))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:20")
	reader.release()
	newTerminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second)
	if newTerminal.State != string(core.BrowseReady) || newTerminal.Payload == nil {
		t.Fatalf("refresh page should be ready: %+v", newTerminal)
	}
	oldGate.close()
	oldTerminal := waitForTerminal(t, snapshot, string(oldID), 2*time.Second)
	if oldTerminal.State != string(core.BrowseCanceled) || oldTerminal.Payload != nil || oldTerminal.Generation != 1 {
		t.Fatalf("old refresh page must be discarded: %+v", oldTerminal)
	}
}

func TestV33C3364ReopenedSessionRejectsOlderGeneration(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	currentID, err := s.Start(context.Background(), testTarget, "session-a", 2, v33GenerationRequest(0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:0")
	if _, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(20)); !core.IsKind(err, core.ErrState) {
		t.Fatalf("older generation must be rejected: %v", err)
	}
	reader.release()
	current := waitForTerminal(t, snapshot, string(currentID), 2*time.Second)
	if current.State != string(core.BrowseReady) || current.Payload == nil || current.Generation != 2 {
		t.Fatalf("current generation was displaced: %+v", current)
	}
}

func TestV33C3365SessionCancelPreservesOtherSession(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	firstID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:0")
	reader.mu.Lock()
	firstGate := reader.gate
	reader.mu.Unlock()
	reader.setGate()
	secondID, err := s.Start(context.Background(), testTarget, "session-b", 1, v33GenerationRequest(20))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:20")
	s.CancelSession("session-a")
	firstGate.close()
	first := waitForTerminal(t, snapshot, string(firstID), 2*time.Second)
	if first.State != string(core.BrowseCanceled) || first.Payload != nil {
		t.Fatalf("closed session must cancel its page: %+v", first)
	}
	reader.release()
	second := waitForTerminal(t, snapshot, string(secondID), 2*time.Second)
	if second.State != string(core.BrowseReady) || second.Payload == nil || second.SessionID != "session-b" {
		t.Fatalf("other session must remain ready: %+v", second)
	}
}

func TestV33CatalogLayersShareGeneration(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	relationID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "relations:public:0")
	reader.mu.Lock()
	relationGate := reader.gate
	reader.mu.Unlock()
	reader.setGate()
	columnID, err := s.Start(context.Background(), testTarget, "session-a", 1, BrowseRequest{Kind: KindColumns, Database: "demo", Schema: "public", Relation: "row-0"})
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "columns:public:row-0")
	reader.release()
	columns := waitForTerminal(t, snapshot, string(columnID), 2*time.Second)
	if columns.State != string(core.BrowseReady) || columns.Payload == nil {
		t.Fatalf("same-generation column layer must be ready: %+v", columns)
	}
	relationGate.close()
	relations := waitForTerminal(t, snapshot, string(relationID), 2*time.Second)
	if relations.State != string(core.BrowseReady) || relations.Payload == nil {
		t.Fatalf("same-generation relation layer must remain ready: %+v", relations)
	}
}

func TestV33ExplorerSameGenerationSiblingsRemainParallel(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	firstID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33ExplorerRequest("first", 0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "explorer:first:0")
	reader.mu.Lock()
	firstGate := reader.gate
	reader.mu.Unlock()
	reader.setGate()
	secondID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33ExplorerRequest("second", 20))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "explorer:second:20")
	reader.release()
	second := waitForTerminal(t, snapshot, string(secondID), 2*time.Second)
	if second.State != string(core.BrowseReady) || second.Payload == nil {
		t.Fatalf("same-generation sibling was canceled: %+v", second)
	}
	firstGate.close()
	first := waitForTerminal(t, snapshot, string(firstID), 2*time.Second)
	if first.State != string(core.BrowseReady) || first.Payload == nil {
		t.Fatalf("same-generation sibling was canceled: %+v", first)
	}
}

func TestV33ExplorerRefreshDropsLatePage(t *testing.T) {
	events, s, reader := v33GenerationFixture(t)
	snapshot := trackEvents(events)
	oldID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33ExplorerRequest("item", 0))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "explorer:item:0")
	reader.mu.Lock()
	oldGate := reader.gate
	reader.mu.Unlock()
	reader.setGate()
	newID, err := s.Start(context.Background(), testTarget, "session-a", 2, v33ExplorerRequest("item", 20))
	if err != nil {
		t.Fatal(err)
	}
	v33WaitStarted(t, reader, "explorer:item:20")
	reader.release()
	newTerminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second)
	if newTerminal.State != string(core.BrowseReady) || newTerminal.Payload == nil {
		t.Fatalf("refreshed explorer page should be ready: %+v", newTerminal)
	}
	oldGate.close()
	oldTerminal := waitForTerminal(t, snapshot, string(oldID), 2*time.Second)
	if oldTerminal.State != string(core.BrowseCanceled) || oldTerminal.Payload != nil || oldTerminal.Generation != 1 {
		t.Fatalf("late pre-refresh explorer page must be discarded: %+v", oldTerminal)
	}
}
