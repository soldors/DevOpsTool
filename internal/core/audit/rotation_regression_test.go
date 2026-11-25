package audit

import (
	"bytes"
	"errors"
	"os"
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

func TestAuditRotationFailureKeepsBothFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	store.maxBytes = 1
	service := NewService(store)
	for _, id := range []string{"archived", "active"} {
		if appended, err := service.RecordOnce(Record{Module: ModuleAPI, RefID: id}); err != nil || !appended {
			t.Fatalf("seed %s: appended=%v err=%v", id, appended, err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	archiveBefore, activeBefore := read(path+".1"), read(path)
	renameErr := errors.New("injected rename failure")
	store.replaceFile = func(_, _ string) error { return renameErr }
	next := Record{Module: ModuleAPI, RefID: "next"}
	if appended, err := service.RecordOnce(next); appended || !errors.Is(err, renameErr) {
		t.Fatalf("failed rotation: appended=%v err=%v", appended, err)
	}
	if !bytes.Equal(read(path+".1"), archiveBefore) || !bytes.Equal(read(path), activeBefore) {
		t.Fatal("failed rotation changed retained audit bytes")
	}
	if appended, err := service.RecordOnce(Record{Module: ModuleAPI, RefID: "archived"}); err != nil || appended {
		t.Fatalf("retain dedupe after failure: appended=%v err=%v", appended, err)
	}

	store.replaceFile = os.Rename
	if appended, err := service.RecordOnce(next); err != nil || !appended {
		t.Fatalf("retry: appended=%v err=%v", appended, err)
	}
	if !bytes.Equal(read(path+".1"), activeBefore) {
		t.Fatal("rotation retry must replace the archive with the previous active file")
	}
}
