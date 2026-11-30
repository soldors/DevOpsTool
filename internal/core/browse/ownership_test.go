package browse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

type measuredExplorerReader struct {
	fakeReader
	started chan string
	release <-chan struct{}
	mu      sync.Mutex
	active  int
	peak    int
	calls   int
}

func (r *measuredExplorerReader) Explore(ctx context.Context, _ core.Target, _ core.Secrets, req ExplorerRequest, page core.Paging) ([]ExplorerEntry, core.Paging, error) {
	r.mu.Lock()
	r.calls++
	r.active++
	if r.active > r.peak {
		r.peak = r.active
	}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active--
		r.mu.Unlock()
	}()
	r.started <- req.Search
	select {
	case <-r.release:
	case <-ctx.Done():
		return nil, core.Paging{}, ctx.Err()
	}
	page.Total = 1
	return []ExplorerEntry{{Kind: req.Kind, Database: "demo", Schema: "dbo", Name: req.Search, OID: 1}}, page, nil
}

func (r *measuredExplorerReader) snapshot() (calls, active, peak int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls, r.active, r.peak
}

func startMeasuredExplorer(t *testing.T, service *Service, sessionID core.SessionID, generation uint64, search string) core.BrowseID {
	t.Helper()
	id, err := service.Start(context.Background(), testTarget, sessionID, generation, v33ExplorerRequest(search, 0))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBrowseConcurrencyBoundAndCancellationReclamation(t *testing.T) {
	release := make(chan struct{})
	reader := &measuredExplorerReader{started: make(chan string, 16), release: release}
	events := core.NewDispatcher()
	service := NewServiceWithLimit(events, okResolver{}, 2)
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	ids := make([]core.BrowseID, 0, 4)
	for i := 0; i < 4; i++ {
		ids = append(ids, startMeasuredExplorer(t, service, "session", 1, fmt.Sprintf("scope-%d", i)))
	}
	active := make(map[core.BrowseID]bool)
	for i := 0; i < 2; i++ {
		select {
		case search := <-reader.started:
			var index int
			if _, err := fmt.Sscanf(search, "scope-%d", &index); err != nil {
				t.Fatal(err)
			}
			active[ids[index]] = true
		case <-time.After(2 * time.Second):
			t.Fatal("browse worker did not enter the reader")
		}
	}
	select {
	case search := <-reader.started:
		t.Fatalf("reader exceeded the in-flight bound with %q", search)
	case <-time.After(30 * time.Millisecond):
	}
	var queued core.BrowseID
	for _, id := range ids {
		if !active[id] {
			queued = id
			break
		}
	}
	service.Cancel(queued)
	if terminal := waitForTerminal(t, snapshot, string(queued), 2*time.Second); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
		t.Fatalf("queued cancellation terminal: %+v", terminal)
	}
	if calls, _, _ := reader.snapshot(); calls != 2 {
		t.Fatalf("canceled queued request reached the database reader: calls=%d", calls)
	}
	close(release)
	for _, id := range ids {
		terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
		if id == queued {
			continue
		}
		if terminal.State != string(core.BrowseReady) || terminal.Payload == nil {
			t.Fatalf("unexpected terminal for %s: %+v", id, terminal)
		}
	}
	calls, inFlight, peak := reader.snapshot()
	if calls != 3 || inFlight != 0 || peak != 2 {
		t.Fatalf("resource accounting calls=%d inFlight=%d peak=%d", calls, inFlight, peak)
	}
	postCancel := startMeasuredExplorer(t, service, "session", 1, "post-cancel")
	if terminal := waitForTerminal(t, snapshot, string(postCancel), 2*time.Second); terminal.State != string(core.BrowseReady) {
		t.Fatalf("slot was not reclaimed after cancellation: %+v", terminal)
	}
	for _, id := range append(ids, postCancel) {
		terminals := 0
		for _, event := range snapshot() {
			if event.ID == string(id) && core.BrowseState(event.State).Terminal() {
				terminals++
			}
		}
		if terminals != 1 {
			t.Fatalf("BrowseID %s terminal count=%d", id, terminals)
		}
	}
}

func TestCloseCancelsActiveAndQueuedLoads(t *testing.T) {
	reader := &measuredExplorerReader{started: make(chan string, 8), release: make(chan struct{})}
	events := core.NewDispatcher()
	service := NewServiceWithLimit(events, okResolver{}, 1)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	activeID := startMeasuredExplorer(t, service, "session", 1, "active")
	select {
	case <-reader.started:
	case <-time.After(2 * time.Second):
		t.Fatal("active reader did not start")
	}
	queuedID := startMeasuredExplorer(t, service, "session", 1, "queued")
	done := make(chan struct{})
	go func() {
		service.Close()
		close(done)
	}()
	for _, id := range []core.BrowseID{activeID, queuedID} {
		if terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
			t.Fatalf("close terminal for %s: %+v", id, terminal)
		}
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not wait for active and queued loads")
	}
	if calls, inFlight, peak := reader.snapshot(); calls != 1 || inFlight != 0 || peak != 1 {
		t.Fatalf("close accounting calls=%d inFlight=%d peak=%d", calls, inFlight, peak)
	}
	if _, err := service.Start(context.Background(), testTarget, "session", 2, v33ExplorerRequest("after-close", 0)); !core.IsKind(err, core.ErrState) {
		t.Fatalf("Start after Close: %v", err)
	}
}

func TestFastPrefixCancellationMeasuresCallsAndReclaimsSlots(t *testing.T) {
	var calls atomic.Int32
	var active atomic.Int32
	var peak atomic.Int32
	entered := make(chan string, 16)
	allowSuccess := atomic.Bool{}
	reader := &completionReader{complete: func(ctx context.Context, _ core.Target, _ core.Secrets, req CompletionRequest) ([]sqltext.CompletionItem, error) {
		calls.Add(1)
		current := active.Add(1)
		defer active.Add(-1)
		for {
			previous := peak.Load()
			if current <= previous || peak.CompareAndSwap(previous, current) {
				break
			}
		}
		entered <- req.Prefix
		if allowSuccess.Load() {
			return []sqltext.CompletionItem{{Name: "orders", Key: "object-42"}}, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	events := core.NewDispatcher()
	service := NewServiceWithLimit(events, okResolver{}, 1)
	defer service.Close()
	service.RegisterReader(core.DriverMSSQL, reader)
	snapshot := trackEvents(events)
	target := completionTarget("asset-1")
	ids := make([]core.BrowseID, 0, 12)
	for i := 0; i < 12; i++ {
		prefix := fmt.Sprintf("ord-%d", i)
		id, err := service.Start(context.Background(), target, "session", 1, BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations, Prefix: prefix}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		select {
		case got := <-entered:
			if got != prefix {
				t.Fatalf("entered prefix %q, want %q", got, prefix)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("completion reader did not start")
		}
		service.Cancel(id)
		if terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
			t.Fatalf("prefix cancellation terminal: %+v", terminal)
		}
	}
	allowSuccess.Store(true)
	finalID, err := service.Start(context.Background(), target, "session", 1, BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations, Prefix: "orders"}})
	if err != nil {
		t.Fatal(err)
	}
	if terminal := waitForTerminal(t, snapshot, string(finalID), 2*time.Second); terminal.State != string(core.BrowseReady) {
		t.Fatalf("post-cancel completion did not reclaim its slot: %+v", terminal)
	}
	if calls.Load() != 13 || peak.Load() != 1 || active.Load() != 0 {
		t.Fatalf("fast-prefix accounting calls=%d peak=%d active=%d", calls.Load(), peak.Load(), active.Load())
	}
	for _, id := range append(ids, finalID) {
		terminals := 0
		for _, event := range snapshot() {
			if event.ID == string(id) && core.BrowseState(event.State).Terminal() {
				terminals++
			}
		}
		if terminals != 1 {
			t.Fatalf("BrowseID %s terminal count=%d", id, terminals)
		}
	}
}

func TestMultiTabCancellationKeepsOtherSession(t *testing.T) {
	release := make(chan struct{})
	reader := &measuredExplorerReader{started: make(chan string, 8), release: release}
	events := core.NewDispatcher()
	service := NewServiceWithLimit(events, okResolver{}, 2)
	defer service.Close()
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	firstID := startMeasuredExplorer(t, service, "tab-a", 1, "tab-a")
	secondID := startMeasuredExplorer(t, service, "tab-b", 1, "tab-b")
	seen := make(map[string]bool)
	for i := 0; i < 2; i++ {
		select {
		case search := <-reader.started:
			seen[search] = true
		case <-time.After(2 * time.Second):
			t.Fatal("multi-tab reader did not start")
		}
	}
	if !seen["tab-a"] || !seen["tab-b"] {
		t.Fatalf("parallel tab scopes: %+v", seen)
	}
	service.Cancel(firstID)
	if terminal := waitForTerminal(t, snapshot, string(firstID), 2*time.Second); terminal.State != string(core.BrowseCanceled) {
		t.Fatalf("canceled tab terminal: %+v", terminal)
	}
	close(release)
	if terminal := waitForTerminal(t, snapshot, string(secondID), 2*time.Second); terminal.State != string(core.BrowseReady) {
		t.Fatalf("other tab was canceled: %+v", terminal)
	}
	if calls, inFlight, peak := reader.snapshot(); calls != 2 || inFlight != 0 || peak != 2 {
		t.Fatalf("multi-tab accounting calls=%d inFlight=%d peak=%d", calls, inFlight, peak)
	}
}

func TestBrowseDoesNotCacheCompletionResults(t *testing.T) {
	var calls atomic.Int32
	reader := &completionReader{complete: func(context.Context, core.Target, core.Secrets, CompletionRequest) ([]sqltext.CompletionItem, error) {
		calls.Add(1)
		return []sqltext.CompletionItem{{Name: "orders", Key: "object-42"}}, nil
	}}
	events, service := completionService(t, reader)
	defer service.Close()
	snapshot := trackEvents(events)
	request := BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations, Prefix: "ord"}}
	for i := 0; i < 2; i++ {
		id, err := service.Start(context.Background(), completionTarget("asset-1"), "session", 1, request)
		if err != nil {
			t.Fatal(err)
		}
		if terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second); terminal.State != string(core.BrowseReady) {
			t.Fatalf("completion terminal: %+v", terminal)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("Core cached completion results: reader calls=%d", calls.Load())
	}
}

type gatedExplorerCall struct {
	search   string
	release  chan struct{}
	lateOkay bool
}

type gatedExplorerReader struct {
	fakeReader
	calls chan gatedExplorerCall
}

func (r *gatedExplorerReader) Explore(ctx context.Context, _ core.Target, _ core.Secrets, req ExplorerRequest, page core.Paging) ([]ExplorerEntry, core.Paging, error) {
	call := gatedExplorerCall{search: req.Search, release: make(chan struct{}), lateOkay: req.Search == "late"}
	r.calls <- call
	if call.lateOkay {
		<-call.release
	} else {
		select {
		case <-call.release:
		case <-ctx.Done():
			return nil, core.Paging{}, ctx.Err()
		}
	}
	page.Total = 1
	return []ExplorerEntry{{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema, Name: req.Search, OID: 1}}, page, nil
}

func nextGatedExplorerCall(t *testing.T, reader *gatedExplorerReader) gatedExplorerCall {
	t.Helper()
	select {
	case call := <-reader.calls:
		return call
	case <-time.After(2 * time.Second):
		t.Fatal("explorer reader did not start")
		return gatedExplorerCall{}
	}
}

func TestInvalidateDatabaseScopeDropsLateSuccess(t *testing.T) {
	reader := &gatedExplorerReader{calls: make(chan gatedExplorerCall, 8)}
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	oldRequest := v33ExplorerRequest("late", 0)
	oldRequest.Explorer.Parent.Database = "db-old"
	oldID, err := service.Start(context.Background(), testTarget, "session", 1, oldRequest)
	if err != nil {
		t.Fatal(err)
	}
	oldCall := nextGatedExplorerCall(t, reader)
	siblingRequest := v33ExplorerRequest("sibling", 20)
	siblingRequest.Explorer.Parent.Database = "db-sibling"
	siblingID, err := service.Start(context.Background(), testTarget, "session", 1, siblingRequest)
	if err != nil {
		t.Fatal(err)
	}
	siblingCall := nextGatedExplorerCall(t, reader)
	if canceled := service.Invalidate("session", testTarget, "db-old"); canceled != 1 {
		t.Fatalf("database invalidation canceled %d loads", canceled)
	}
	close(oldCall.release)
	oldTerminal := waitForTerminal(t, snapshot, string(oldID), 2*time.Second)
	if oldTerminal.State != string(core.BrowseCanceled) || oldTerminal.Payload != nil || oldTerminal.Target == nil || oldTerminal.Target.AssetID != testTarget.AssetID {
		t.Fatalf("late success survived invalidation: %+v", oldTerminal)
	}
	close(siblingCall.release)
	if sibling := waitForTerminal(t, snapshot, string(siblingID), 2*time.Second); sibling.State != string(core.BrowseReady) {
		t.Fatalf("database invalidation crossed its scope: %+v", sibling)
	}
	newRequest := v33ExplorerRequest("new", 0)
	newRequest.Explorer.Parent.Database = "db-old"
	newID, err := service.Start(context.Background(), testTarget, "session", 2, newRequest)
	if err != nil {
		t.Fatal(err)
	}
	newCall := nextGatedExplorerCall(t, reader)
	close(newCall.release)
	newTerminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second)
	result, ok := newTerminal.Payload.(*BrowseResult)
	if newTerminal.State != string(core.BrowseReady) || !ok || result.BrowseID != newID || result.SessionID != "session" || result.Generation != 2 || result.Target != testTarget {
		t.Fatalf("new generation ownership mismatch: %+v / %+v", newTerminal, result)
	}
}

func TestBrowseScopeUsesExplorerQueryDatabase(t *testing.T) {
	target := testTarget
	target.Database = "master"
	for _, tc := range []struct {
		name, requestDatabase, parentDatabase string
		kind                                  ExplorerKind
		wantDatabase                          string
		wantAllDatabases                      bool
	}{
		{name: "explicit object database", requestDatabase: "ignored", parentDatabase: "sales", kind: ExplorerTable, wantDatabase: "sales"},
		{name: "connection fallback", requestDatabase: "ignored", kind: ExplorerTable, wantDatabase: "master"},
		{name: "cross-database search", requestDatabase: "ignored", kind: ExplorerSearch, wantAllDatabases: true},
		{name: "database list", requestDatabase: "ignored", kind: ExplorerDatabase},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope := browseScopeFor(target, "session", BrowseRequest{
				Kind: KindExplorer, Database: tc.requestDatabase,
				Explorer: &ExplorerRequest{Kind: tc.kind, Parent: ExplorerEntry{Database: tc.parentDatabase}},
			})
			if scope.database != tc.wantDatabase || scope.allDatabases != tc.wantAllDatabases {
				t.Fatalf("scope database=%q allDatabases=%v, want %q/%v", scope.database, scope.allDatabases, tc.wantDatabase, tc.wantAllDatabases)
			}
		})
	}
}

func TestInvalidateExplorerDatabaseAndCrossDatabaseSearch(t *testing.T) {
	reader := &gatedExplorerReader{calls: make(chan gatedExplorerCall, 8)}
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	target := testTarget
	target.Database = "master"
	request := func(database string, kind ExplorerKind, search string) BrowseRequest {
		return BrowseRequest{Kind: KindExplorer, Explorer: &ExplorerRequest{
			Kind: kind, Parent: ExplorerEntry{Database: database, Schema: "dbo"}, Search: search,
		}}
	}
	start := func(sessionID core.SessionID, generation uint64, req BrowseRequest) core.BrowseID {
		t.Helper()
		id, err := service.Start(context.Background(), target, sessionID, generation, req)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	salesID := start("session-a", 1, request("sales", ExplorerTable, "late"))
	otherID := start("session-a", 1, request("other", ExplorerTable, "sibling"))
	otherSessionID := start("session-b", 1, request("sales", ExplorerTable, "other-session"))
	crossID := start("session-a", 1, request("", ExplorerSearch, "cross"))
	calls := make(map[string]gatedExplorerCall)
	for i := 0; i < 4; i++ {
		call := nextGatedExplorerCall(t, reader)
		calls[call.search] = call
	}
	canceled := service.Invalidate("session-a", target, "sales")
	close(calls["late"].release)
	close(calls["sibling"].release)
	close(calls["other-session"].release)
	if canceled != 2 {
		t.Fatalf("database invalidation canceled %d loads, want sales and cross-database search", canceled)
	}
	for _, id := range []core.BrowseID{salesID, crossID} {
		terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
		if terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
			t.Fatalf("invalidated explorer terminal: %+v", terminal)
		}
	}
	for _, id := range []core.BrowseID{otherID, otherSessionID} {
		if terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second); terminal.State != string(core.BrowseReady) {
			t.Fatalf("unrelated explorer was canceled: %+v", terminal)
		}
	}
	newID := start("session-a", 2, request("sales", ExplorerTable, "new"))
	newCall := nextGatedExplorerCall(t, reader)
	close(newCall.release)
	if terminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second); terminal.State != string(core.BrowseReady) {
		t.Fatalf("refreshed explorer did not recover: %+v", terminal)
	}
	for _, id := range []core.BrowseID{salesID, otherID, otherSessionID, crossID, newID} {
		terminals := 0
		for _, event := range snapshot() {
			if event.ID == string(id) && core.BrowseState(event.State).Terminal() {
				terminals++
			}
		}
		if terminals != 1 {
			t.Fatalf("browse %s published %d terminals", id, terminals)
		}
	}
}

func TestInvalidateExplorerFallsBackToConnectionDatabase(t *testing.T) {
	reader := &gatedExplorerReader{calls: make(chan gatedExplorerCall, 4)}
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	target := testTarget
	target.Database = "master"
	id, err := service.Start(context.Background(), target, "session", 1, BrowseRequest{
		Kind: KindExplorer, Explorer: &ExplorerRequest{Kind: ExplorerTable, Parent: ExplorerEntry{Schema: "dbo"}, Search: "default"},
	})
	if err != nil {
		t.Fatal(err)
	}
	nextGatedExplorerCall(t, reader)
	if canceled := service.Invalidate("session", target, "master"); canceled != 1 {
		t.Fatalf("default database invalidation canceled %d loads", canceled)
	}
	if terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
		t.Fatalf("default database terminal: %+v", terminal)
	}
}

func TestInvalidateAssetCoversEndpointAndCredentialChanges(t *testing.T) {
	reader := &gatedExplorerReader{calls: make(chan gatedExplorerCall, 8)}
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	oldTarget := testTarget
	oldTarget.Host, oldTarget.CredentialRef = "old-host", "cred-old"
	oldID, err := service.Start(context.Background(), oldTarget, "session", 1, v33ExplorerRequest("late", 0))
	if err != nil {
		t.Fatal(err)
	}
	oldCall := nextGatedExplorerCall(t, reader)
	newTarget := oldTarget
	newTarget.Host, newTarget.Port, newTarget.CredentialRef = "new-host", 6432, "cred-new"
	if canceled := service.Invalidate("session", newTarget, ""); canceled != 1 {
		t.Fatalf("asset invalidation canceled %d loads", canceled)
	}
	close(oldCall.release)
	if terminal := waitForTerminal(t, snapshot, string(oldID), 2*time.Second); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
		t.Fatalf("old endpoint published after rotation: %+v", terminal)
	}
	newID, err := service.Start(context.Background(), newTarget, "session", 2, v33ExplorerRequest("new", 0))
	if err != nil {
		t.Fatal(err)
	}
	newCall := nextGatedExplorerCall(t, reader)
	close(newCall.release)
	terminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second)
	result := terminal.Payload.(*BrowseResult)
	if terminal.State != string(core.BrowseReady) || terminal.Target == nil || *terminal.Target != newTarget || result.Target != newTarget {
		t.Fatalf("new endpoint ownership mismatch: %+v / %+v", terminal, result)
	}
}

func TestSameAssetOwnershipSwitchCancelsOldLoad(t *testing.T) {
	reader := &gatedExplorerReader{calls: make(chan gatedExplorerCall, 8)}
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	oldTarget := testTarget
	oldTarget.Host, oldTarget.CredentialRef = "old-host", "cred-old"
	oldID, err := service.Start(context.Background(), oldTarget, "session", 1, v33ExplorerRequest("late", 0))
	if err != nil {
		t.Fatal(err)
	}
	oldCall := nextGatedExplorerCall(t, reader)
	newTarget := oldTarget
	newTarget.Host, newTarget.CredentialRef = "new-host", "cred-new"
	newID, err := service.Start(context.Background(), newTarget, "session", 1, v33ExplorerRequest("new", 0))
	if err != nil {
		t.Fatal(err)
	}
	newCall := nextGatedExplorerCall(t, reader)
	close(oldCall.release)
	if terminal := waitForTerminal(t, snapshot, string(oldID), 2*time.Second); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
		t.Fatalf("old ownership published after switch: %+v", terminal)
	}
	close(newCall.release)
	if terminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second); terminal.State != string(core.BrowseReady) || terminal.Target == nil || *terminal.Target != newTarget {
		t.Fatalf("new ownership terminal: %+v", terminal)
	}
}

func TestInvalidateSessionIsolation(t *testing.T) {
	reader := &gatedExplorerReader{calls: make(chan gatedExplorerCall, 8)}
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverPostgres, reader)
	snapshot := trackEvents(events)
	firstID := startMeasuredExplorer(t, service, "session-a", 1, "late")
	firstCall := nextGatedExplorerCall(t, reader)
	secondID := startMeasuredExplorer(t, service, "session-b", 1, "sibling")
	secondCall := nextGatedExplorerCall(t, reader)
	if canceled := service.Invalidate("session-a", testTarget, ""); canceled != 1 {
		t.Fatalf("session invalidation canceled %d loads", canceled)
	}
	close(firstCall.release)
	if terminal := waitForTerminal(t, snapshot, string(firstID), 2*time.Second); terminal.State != string(core.BrowseCanceled) {
		t.Fatalf("invalidated session load: %+v", terminal)
	}
	close(secondCall.release)
	if terminal := waitForTerminal(t, snapshot, string(secondID), 2*time.Second); terminal.State != string(core.BrowseReady) {
		t.Fatalf("other session was invalidated: %+v", terminal)
	}
}

func TestInvalidateThenPermissionRevocation(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var denied atomic.Bool
	reader := &completionReader{complete: func(ctx context.Context, _ core.Target, _ core.Secrets, _ CompletionRequest) ([]sqltext.CompletionItem, error) {
		if denied.Load() {
			return nil, core.NewError(core.ErrPermission, "test.completion", "metadata permission revoked", nil)
		}
		close(entered)
		select {
		case <-release:
			return []sqltext.CompletionItem{{Name: "orders", Key: "object-42"}}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	events, service := completionService(t, reader)
	defer service.Close()
	snapshot := trackEvents(events)
	target := completionTarget("asset-1")
	request := BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations, Prefix: "ord"}}
	oldID, err := service.Start(context.Background(), target, "session", 1, request)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("completion reader did not start")
	}
	if canceled := service.Invalidate("session", target, ""); canceled != 1 {
		t.Fatalf("completion invalidation canceled %d loads", canceled)
	}
	close(release)
	if terminal := waitForTerminal(t, snapshot, string(oldID), 2*time.Second); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
		t.Fatalf("invalidated completion survived: %+v", terminal)
	}
	denied.Store(true)
	newID, err := service.Start(context.Background(), target, "session", 2, request)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second)
	if terminal.State != string(core.BrowseFailed) || terminal.Payload != nil || terminal.Err == nil || terminal.Err.Kind != core.ErrPermission {
		t.Fatalf("permission revocation terminal: %+v", terminal)
	}
}

func TestBrowseFinishPublishesOneTerminal(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	defer service.Close()
	snapshot := trackEvents(events)
	request := BrowseRequest{Kind: KindRelations, Schema: "public"}
	scope := browseScopeFor(testTarget, "session", request)
	load := &browseLoad{id: "browse-once", sessionID: "session", generation: 1, scope: scope, target: testTarget}
	service.latest[scope] = load.id
	service.generations[load.sessionID] = load.generation
	service.finish(load, load.id, &BrowseResult{Kind: KindRelations}, nil, nil)
	service.finish(load, load.id, &BrowseResult{Kind: KindRelations}, errors.New("late second finish"), nil)
	terminals := 0
	for _, event := range snapshot() {
		if event.ID == string(load.id) && core.BrowseState(event.State).Terminal() {
			terminals++
		}
	}
	if terminals != 1 || !load.terminal {
		t.Fatalf("terminal count=%d loadTerminal=%v", terminals, load.terminal)
	}
}

type ownershipResolver struct{ secrets core.Secrets }

func (r ownershipResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return r.secrets, nil
}

func TestBrowseOwnershipAndErrorsDoNotExposeSecrets(t *testing.T) {
	secret := "topsecret-password"
	reader := &completionReader{complete: func(context.Context, core.Target, core.Secrets, CompletionRequest) ([]sqltext.CompletionItem, error) {
		return nil, errors.New("driver failed password=" + secret)
	}}
	events := core.NewDispatcher()
	service := NewService(events, ownershipResolver{secrets: core.Secrets{"password": secret}})
	defer service.Close()
	service.RegisterReader(core.DriverMSSQL, reader)
	snapshot := trackEvents(events)
	target := completionTarget("asset-1")
	id, err := service.Start(context.Background(), target, "session", 1, BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations}})
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	if terminal.State != string(core.BrowseFailed) || terminal.Err == nil || strings.Contains(terminal.Err.Message, secret) {
		t.Fatalf("unsafe browse error: %+v", terminal)
	}
	encoded, err := json.Marshal(terminal)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secret) || terminal.Target == nil || *terminal.Target != target {
		t.Fatalf("unsafe event ownership: %s", encoded)
	}
}

func TestColumnScopeIncludesObjectIdentity(t *testing.T) {
	ref := ObjectRef{AssetID: testTarget.AssetID, Driver: testTarget.Driver, Database: "demo", Schema: "public", Relation: "same", Kind: ObjectTable, OID: 1}
	otherKind := ref
	otherKind.Kind, otherKind.OID = ObjectView, 2
	if columnBrowseScope(testTarget, "session", ref) == columnBrowseScope(testTarget, "session", otherKind) {
		t.Fatal("column scope conflated object kind or OID")
	}
}
