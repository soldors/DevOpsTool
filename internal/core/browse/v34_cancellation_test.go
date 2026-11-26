package browse

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestC3631SlowColumnCatalogCancellation(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	ref := objectRef(testTarget.AssetID, "demo", "public", "slow_table")
	reader.delays[ref] = 300 * time.Millisecond
	snapshot := trackEvents(events)
	id, err := s.StartColumns(context.Background(), testTarget, "c3631", 1, ref, core.Paging{})
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel(id)
	terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	if terminal.State != string(core.BrowseCanceled) || terminal.Err == nil || terminal.Err.Kind != core.ErrCanceled {
		t.Fatalf("terminal=%+v", terminal)
	}
	page := assertColumnEventRef(t, terminal, ref)
	if len(page.Columns) != 0 {
		t.Fatalf("canceled page must not contain columns: %+v", page)
	}
}

func TestC3632SwitchObjectCancelsOldColumns(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	oldRef := objectRef(testTarget.AssetID, "demo", "public", "old_object")
	newRef := objectRef(testTarget.AssetID, "demo", "public", "new_object")
	reader.delays[oldRef] = 250 * time.Millisecond
	oldSnapshot, newSnapshot := trackEvents(events), trackEvents(events)
	oldID, _ := s.StartColumns(context.Background(), testTarget, "c3632", 1, oldRef, core.Paging{})
	newID, err := s.StartColumns(context.Background(), testTarget, "c3632", 2, newRef, core.Paging{})
	if err != nil {
		t.Fatal(err)
	}
	oldEv := waitForTerminal(t, oldSnapshot, string(oldID), 2*time.Second)
	newEv := waitForTerminal(t, newSnapshot, string(newID), 2*time.Second)
	if oldEv.State != string(core.BrowseCanceled) || newEv.State != string(core.BrowseReady) {
		t.Fatalf("old=%+v new=%+v", oldEv, newEv)
	}
	assertColumnEventRef(t, oldEv, oldRef)
	assertColumnEventRef(t, newEv, newRef)
}

func TestC3633SwitchDatabaseCancelsOldColumns(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	oldRef := objectRef(testTarget.AssetID, "db_old", "public", "servers")
	newRef := objectRef(testTarget.AssetID, "db_new", "public", "servers")
	reader.delays[oldRef] = 250 * time.Millisecond
	oldSnapshot, newSnapshot := trackEvents(events), trackEvents(events)
	oldID, _ := s.StartColumns(context.Background(), testTarget, "c3633", 1, oldRef, core.Paging{})
	newID, err := s.StartColumns(context.Background(), testTarget, "c3633", 2, newRef, core.Paging{})
	if err != nil {
		t.Fatal(err)
	}
	oldEv := waitForTerminal(t, oldSnapshot, string(oldID), 2*time.Second)
	newEv := waitForTerminal(t, newSnapshot, string(newID), 2*time.Second)
	if oldEv.State != string(core.BrowseCanceled) || newEv.State != string(core.BrowseReady) {
		t.Fatalf("old=%+v new=%+v", oldEv, newEv)
	}
	assertColumnEventRef(t, oldEv, oldRef)
	assertColumnEventRef(t, newEv, newRef)
}

func TestC3634RefreshStructureSupersedesSameScope(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	ref := objectRef(testTarget.AssetID, "demo", "public", "servers")
	reader.delays[ref] = 250 * time.Millisecond
	snapshot := trackEvents(events)
	oldID, _ := s.StartColumns(context.Background(), testTarget, "c3634", 1, ref, core.Paging{})
	newID, err := s.StartColumns(context.Background(), testTarget, "c3634", 1, ref, core.Paging{})
	if err != nil {
		t.Fatal(err)
	}
	oldEv := waitForTerminal(t, snapshot, string(oldID), 2*time.Second)
	newEv := waitForTerminal(t, snapshot, string(newID), 2*time.Second)
	if oldEv.State != string(core.BrowseCanceled) || newEv.State != string(core.BrowseReady) {
		t.Fatalf("old=%+v new=%+v", oldEv, newEv)
	}
	assertColumnEventRef(t, oldEv, ref)
	assertColumnEventRef(t, newEv, ref)
}

func TestC3635ContinuousColumnRetries(t *testing.T) {
	events, s, reader := columnFixture(t)
	defer s.Close()
	ref := objectRef(testTarget.AssetID, "demo", "public", "servers")
	reader.delays[ref] = 120 * time.Millisecond
	snapshot := trackEvents(events)
	ids := make([]core.BrowseID, 0, 5)
	for generation := uint64(1); generation <= 5; generation++ {
		id, err := s.StartColumns(context.Background(), testTarget, "c3635", generation, ref, core.Paging{})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for i, id := range ids {
		terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
		want := core.BrowseCanceled
		if i == len(ids)-1 {
			want = core.BrowseReady
		}
		if terminal.State != string(want) {
			t.Fatalf("retry %d terminal=%+v", i, terminal)
		}
		assertColumnEventRef(t, terminal, ref)
	}
	for _, id := range ids {
		terminals := 0
		for _, ev := range snapshot() {
			if ev.ID == string(id) && core.BrowseState(ev.State).Terminal() {
				terminals++
			}
		}
		if terminals != 1 {
			t.Fatalf("BrowseID %s terminal count=%d", id, terminals)
		}
	}
}
