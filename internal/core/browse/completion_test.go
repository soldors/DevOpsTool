package browse

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

type completionReader struct {
	fakeReader
	complete func(context.Context, core.Target, core.Secrets, CompletionRequest) ([]sqltext.CompletionItem, error)
}

func (r *completionReader) Complete(ctx context.Context, target core.Target, secrets core.Secrets, req CompletionRequest) ([]sqltext.CompletionItem, error) {
	return r.complete(ctx, target, secrets, req)
}

func completionService(t *testing.T, reader *completionReader) (*core.Dispatcher, *Service) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	s.RegisterReader(core.DriverMSSQL, reader)
	return events, s
}

func completionTarget(asset string) core.Target {
	return core.Target{AssetID: core.AssetID(asset), Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433,
		Database: "demo", CredentialRef: "cred"}
}

func TestCompletionBrowseRequestAndRetry(t *testing.T) {
	var calls atomic.Int32
	reader := &completionReader{complete: func(_ context.Context, target core.Target, _ core.Secrets, req CompletionRequest) ([]sqltext.CompletionItem, error) {
		if target.AssetID != "asset-1" || req.List != CompletionRelations || req.Schema != "sales" || req.Prefix != "ord" {
			t.Fatalf("request scope changed: %+v %+v", target, req)
		}
		if calls.Add(1) == 1 {
			return nil, core.NewError(core.ErrPermission, "mssql.completion", "metadata denied", nil)
		}
		return []sqltext.CompletionItem{{Name: "orders", Kind: sqltext.CompletionTable, Key: "object-42"}}, nil
	}}
	events, s := completionService(t, reader)
	defer s.Close()
	snapshot := trackEvents(events)
	req := BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations, Schema: "sales", Prefix: "ord"}}
	id, err := s.Start(context.Background(), completionTarget("asset-1"), "session", 1, req)
	if err != nil {
		t.Fatal(err)
	}
	*req.Completion = CompletionRequest{List: CompletionColumns, Table: "changed"}
	failed := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	if failed.State != string(core.BrowseFailed) || failed.Err == nil || failed.Err.Kind != core.ErrPermission || failed.Payload != nil {
		t.Fatalf("first load should fail without payload: %+v", failed)
	}
	retry, err := s.Start(context.Background(), completionTarget("asset-1"), "session", 1, BrowseRequest{
		Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations, Schema: "sales", Prefix: "ord"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ready := waitForTerminal(t, snapshot, string(retry), 2*time.Second)
	result, ok := ready.Payload.(*BrowseResult)
	if ready.State != string(core.BrowseReady) || !ok || len(result.Suggestions) != 1 || result.Suggestions[0].Key != "object-42" {
		t.Fatalf("retry result: %+v", ready)
	}
}

func TestCompletionCancellation(t *testing.T) {
	entered := make(chan struct{})
	reader := &completionReader{complete: func(ctx context.Context, _ core.Target, _ core.Secrets, _ CompletionRequest) ([]sqltext.CompletionItem, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	events, s := completionService(t, reader)
	defer s.Close()
	snapshot := trackEvents(events)
	id, err := s.Start(context.Background(), completionTarget("asset-1"), "session", 1,
		BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("completion reader did not start")
	}
	s.Cancel(id)
	terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	if terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil || terminal.Err == nil || terminal.Err.Kind != core.ErrCanceled {
		t.Fatalf("cancellation terminal: %+v", terminal)
	}
}

func TestCompletionConnectionChangeDropsOldResponse(t *testing.T) {
	entered := make(chan struct{})
	reader := &completionReader{complete: func(ctx context.Context, target core.Target, _ core.Secrets, _ CompletionRequest) ([]sqltext.CompletionItem, error) {
		if target.AssetID == "asset-old" {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []sqltext.CompletionItem{{Name: "new_orders", Kind: sqltext.CompletionTable, Key: "new-object"}}, nil
	}}
	events, s := completionService(t, reader)
	defer s.Close()
	snapshot := trackEvents(events)
	req := BrowseRequest{Kind: KindCompletion, Completion: &CompletionRequest{List: CompletionRelations}}
	oldID, err := s.Start(context.Background(), completionTarget("asset-old"), "session", 0, req)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("old completion did not start")
	}
	newID, err := s.Start(context.Background(), completionTarget("asset-new"), "session", 0, req)
	if err != nil {
		t.Fatal(err)
	}
	oldTerminal := waitForTerminal(t, snapshot, string(oldID), 2*time.Second)
	if oldTerminal.State != string(core.BrowseCanceled) || oldTerminal.Payload != nil {
		t.Fatalf("old target response was not disposed: %+v", oldTerminal)
	}
	newTerminal := waitForTerminal(t, snapshot, string(newID), 2*time.Second)
	if newTerminal.State != string(core.BrowseReady) {
		t.Fatalf("new target completion failed: %+v", newTerminal)
	}
}
