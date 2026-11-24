package audit

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

func TestG22AuditAppendAfterIncompleteWrite(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		name := "retry on same store"
		if reopen {
			name = "reopen after interrupted write"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.jsonl")
			store, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { store.Close() })
			service := NewService(store)
			existing := Record{Module: ModuleSQL, RefID: "existing", State: "succeeded"}
			next := Record{Module: ModuleSFTP, RefID: "retry", State: "failed"}
			if added, err := service.RecordOnce(existing); err != nil || !added {
				t.Fatalf("initial record: added=%t err=%v", added, err)
			}

			if reopen {
				if err := store.Close(); err != nil {
					t.Fatal(err)
				}
				f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := f.WriteString(`{"v":1,"module":"sftp","refId":"interrupted`)
				if closeErr := f.Close(); writeErr != nil || closeErr != nil {
					t.Fatalf("write residual tail: write=%v close=%v", writeErr, closeErr)
				}
				reopened, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				store = reopened
				service = NewService(store)
			} else {
				store.writeFn = func(data []byte) (int, error) {
					n, err := store.file.Write(data[:len(data)/2])
					if err != nil {
						return n, err
					}
					return n, errors.New("injected write interruption")
				}
				if added, err := service.RecordOnce(next); added || !core.IsKind(err, core.ErrStorage) {
					t.Fatalf("interrupted record: added=%t err=%v", added, err)
				}
				store.writeFn = nil
			}

			if added, err := service.RecordOnce(next); err != nil || !added {
				t.Fatalf("resume record: added=%t err=%v", added, err)
			}
			if added, err := service.RecordOnce(next); err != nil || added {
				t.Fatalf("duplicate record: added=%t err=%v", added, err)
			}
			records, corrupt, err := store.ReadAll()
			if err != nil || corrupt != 1 || len(records) != 2 || records[0].RefID != existing.RefID ||
				records[1].RefID != next.RefID {
				t.Fatalf("history after recovery: records=%+v corrupt=%d err=%v", records, corrupt, err)
			}
		})
	}
}
