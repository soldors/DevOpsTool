package audit

import (
	"path/filepath"
	"testing"
)

func TestCodexPreflightAuditDedupeAfterRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	store.maxBytes = 1
	service := NewService(store)
	archived := Record{Module: ModuleAPI, RefID: "first", State: "succeeded"}
	current := Record{Module: ModuleAPI, RefID: "second", State: "succeeded"}
	for _, rec := range []Record{archived, current} {
		if appended, err := service.RecordOnce(rec); err != nil || !appended {
			t.Fatalf("fixture write: %v, %v", appended, err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if appended, err := NewService(reopened).RecordOnce(archived); err != nil || appended {
		t.Fatalf("replayed task from retained archive: appended=%t err=%v", appended, err)
	}
}
