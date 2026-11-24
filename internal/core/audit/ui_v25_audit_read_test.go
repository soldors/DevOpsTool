package audit

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"opstool/internal/core"
)

func TestAuditReadAllSkipsOversizedLinesAndRecoversKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	const first = `{"id":"first","module":"sftp","refId":"first"}`
	const next = `{"id":"next","module":"sftp","refId":"next"}`
	const archived = `{"id":"archived","module":"sftp","refId":"archived"}`
	longLine := strings.Repeat("x", 2*maxRecordLineBytes)
	atLimit := next + strings.Repeat(" ", maxRecordLineBytes-len(next))
	if err := os.WriteFile(path, []byte(first+"\n"+longLine+"\n"+atLimit+"\r\n"+longLine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".1", []byte(longLine+"\r\n"+archived), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	records, bad, err := store.ReadAll()
	if err != nil || bad != 2 || len(records) != 2 {
		t.Fatalf("ReadAll count=%d damaged=%d err=%v", len(records), bad, err)
	}
	if records[0].RefID != "first" || records[1].RefID != "next" {
		t.Fatalf("unexpected records %q and %q", records[0].RefID, records[1].RefID)
	}
	service := NewService(store)
	for _, ref := range []string{"next", "archived"} {
		inserted, err := service.RecordOnce(Record{Module: ModuleSFTP, RefID: ref})
		if err != nil || inserted {
			t.Fatalf("duplicate %q: inserted=%v err=%v", ref, inserted, err)
		}
	}
	inserted, err := service.RecordOnce(Record{Module: ModuleSFTP, RefID: "retry"})
	if err != nil || !inserted {
		t.Fatalf("retry: inserted=%v err=%v", inserted, err)
	}
	records, bad, err = store.ReadAll()
	if err != nil || bad != 2 || len(records) != 3 || records[2].RefID != "retry" {
		t.Fatalf("after append: count=%d damaged=%d err=%v", len(records), bad, err)
	}
}

func TestAuditReadReportsIOFailureWhileDiscardingLine(t *testing.T) {
	readErr := errors.New("injected disk read failure")
	input := io.MultiReader(
		strings.NewReader(`{"id":"before"}`+"\n"+strings.Repeat("x", 2*maxRecordLineBytes)),
		iotest.ErrReader(readErr),
	)
	records, bad, err := scanRecords(input)
	if !core.IsKind(err, core.ErrStorage) || !errors.Is(err, readErr) || bad != 1 ||
		len(records) != 1 || records[0].ID != "before" {
		t.Fatalf("scan count=%d damaged=%d err=%v", len(records), bad, err)
	}
}
