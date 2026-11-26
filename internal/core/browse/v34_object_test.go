package browse

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

type fakeColumnReader struct {
	*fakeReader
	mu     sync.Mutex
	delays map[ObjectRef]time.Duration
	errs   map[ObjectRef]error
}

func (f *fakeColumnReader) ColumnsForRef(ctx context.Context, _ core.Target, _ core.Secrets, ref ObjectRef, page core.Paging) (ColumnPage, error) {
	f.mu.Lock()
	delay, err := f.delays[ref], f.errs[ref]
	f.mu.Unlock()
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return ColumnPage{}, ctx.Err()
		}
	}
	if err != nil {
		return ColumnPage{}, err
	}
	return ColumnPage{Object: ref, Columns: []ColumnDetail{{ColumnInfo: core.ColumnInfo{Name: "id", TypeName: "integer", Position: 1}, Object: ref}}, Page: core.Paging{Total: 1, Limit: page.Limit, Offset: page.Offset}}, nil
}

func columnFixture(t *testing.T) (*core.Dispatcher, *Service, *fakeColumnReader) {
	t.Helper()
	events := core.NewDispatcher()
	reader := &fakeColumnReader{fakeReader: &fakeReader{}, delays: make(map[ObjectRef]time.Duration), errs: make(map[ObjectRef]error)}
	s := NewService(events, okResolver{})
	s.RegisterReader(core.DriverPostgres, reader)
	return events, s, reader
}

func objectRef(asset core.AssetID, database, schema, relation string) ObjectRef {
	return ObjectRef{AssetID: asset, Driver: core.DriverPostgres, Database: database, Schema: schema, Relation: relation, Kind: ObjectTable}
}

func startAndWaitColumns(t *testing.T, s *Service, events *core.Dispatcher, target core.Target, session core.SessionID, generation uint64, ref ObjectRef) core.Event {
	t.Helper()
	snapshot := trackEvents(events)
	id, err := s.StartColumns(context.Background(), target, session, generation, ref, core.Paging{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	return waitForTerminal(t, snapshot, string(id), 2*time.Second)
}

func assertColumnEventRef(t *testing.T, ev core.Event, ref ObjectRef) *ColumnPage {
	t.Helper()
	page, ok := ev.Payload.(*ColumnPage)
	if !ok || page.Object != ref {
		t.Fatalf("事件对象引用 = %+v, want %+v", ev.Payload, ref)
	}
	for _, column := range page.Columns {
		if column.Object != ref {
			t.Fatalf("列对象引用 = %+v, want %+v", column.Object, ref)
		}
	}
	return page
}

func TestC3601SameNameAcrossDatabases(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	a := objectRef(testTarget.AssetID, "db_a", "public", "servers")
	b := objectRef(testTarget.AssetID, "db_b", "public", "servers")
	if a.Key() == b.Key() {
		t.Fatal("跨库对象键不得相同")
	}
	reader.errs[b] = core.NewError(core.ErrNotFound, "postgres.columns", "对象不存在", nil)
	evA := startAndWaitColumns(t, s, events, testTarget, "c3601", 1, a)
	evB := startAndWaitColumns(t, s, events, testTarget, "c3601", 1, b)
	if evA.State != string(core.BrowseReady) || evB.State != string(core.BrowseFailed) || evB.Err == nil || evB.Err.Kind != core.ErrNotFound {
		t.Fatalf("跨库状态不符: %+v %+v", evA, evB)
	}
	assertColumnEventRef(t, evA, a)
	assertColumnEventRef(t, evB, b)
	t.Logf("database refs: %s | %s", a.Key(), b.Key())
}

func TestC3602SameNameAcrossSchemas(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	a := objectRef(testTarget.AssetID, "demo", "public", "servers")
	b := objectRef(testTarget.AssetID, "demo", "archive", "servers")
	reader.errs[b] = core.NewError(core.ErrPermission, "postgres.columns", "权限不足", nil)
	evA := startAndWaitColumns(t, s, events, testTarget, "c3602", 1, a)
	evB := startAndWaitColumns(t, s, events, testTarget, "c3602", 1, b)
	if evA.State != string(core.BrowseReady) || evB.State != string(core.BrowseFailed) || evB.Err.Kind != core.ErrPermission {
		t.Fatalf("跨 schema 状态不符: %+v %+v", evA, evB)
	}
	assertColumnEventRef(t, evA, a)
	assertColumnEventRef(t, evB, b)
}

func TestC3603SameNameAcrossConnections(t *testing.T) {
	events, s, _ := columnFixture(t)
	defer s.Close()
	other := testTarget
	other.AssetID = core.NewAssetID()
	a := objectRef(testTarget.AssetID, "demo", "public", "servers")
	b := objectRef(other.AssetID, "demo", "public", "servers")
	if a.Key() == b.Key() {
		t.Fatal("跨连接对象键不得相同")
	}
	evA := startAndWaitColumns(t, s, events, testTarget, "c3603", 1, a)
	evB := startAndWaitColumns(t, s, events, other, "c3603", 1, b)
	if evA.State != string(core.BrowseReady) || evB.State != string(core.BrowseReady) {
		t.Fatalf("跨连接读取失败: %+v %+v", evA, evB)
	}
	assertColumnEventRef(t, evA, a)
	assertColumnEventRef(t, evB, b)
}

func TestC3604OldObjectAfterPageSwitch(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	oldRef := objectRef(testTarget.AssetID, "demo", "public", "old_table")
	newRef := objectRef(testTarget.AssetID, "demo", "public", "new_table")
	reader.delays[oldRef] = 300 * time.Millisecond
	oldSnapshot, newSnapshot := trackEvents(events), trackEvents(events)
	oldID, err := s.StartColumns(context.Background(), testTarget, "c3604", 1, oldRef, core.Paging{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	newID, err := s.StartColumns(context.Background(), testTarget, "c3604", 2, newRef, core.Paging{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	oldEv := waitForTerminal(t, oldSnapshot, string(oldID), 2*time.Second)
	newEv := waitForTerminal(t, newSnapshot, string(newID), 2*time.Second)
	if oldEv.State != string(core.BrowseCanceled) || oldEv.Payload != nil && oldEv.Payload.(*ColumnPage).Columns != nil || newEv.State != string(core.BrowseReady) {
		t.Fatalf("旧页切换状态不符: %+v %+v", oldEv, newEv)
	}
	assertColumnEventRef(t, oldEv, oldRef)
	assertColumnEventRef(t, newEv, newRef)
}

func TestC3605DeletedObjectKeepsReference(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	ref := objectRef(testTarget.AssetID, "demo", "public", "deleted_table")
	reader.errs[ref] = core.NewError(core.ErrNotFound, "postgres.columns", "对象不存在或当前账号不可见", nil)
	ev := startAndWaitColumns(t, s, events, testTarget, "c3605", 1, ref)
	if ev.State != string(core.BrowseFailed) || ev.Err == nil || ev.Err.Kind != core.ErrNotFound {
		t.Fatalf("删除对象应明确失败: %+v", ev)
	}
	page := assertColumnEventRef(t, ev, ref)
	if len(page.Columns) != 0 {
		t.Fatalf("失败不得携带旧列: %+v", page.Columns)
	}
}
