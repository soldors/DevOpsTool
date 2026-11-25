package audit

import (
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"opstool/internal/core"
)

func TestAuditReopensAfterExclusiveFileHandle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	seed, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer seed.Close()
	event := Record{Module: ModuleSFTP, RefID: "before-lock"}
	if appended, err := NewService(seed).RecordOnce(event); err != nil || !appended {
		t.Fatalf("seed: appended=%v err=%v", appended, err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}

	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	release := func() {
		if handle != windows.InvalidHandle {
			err := windows.CloseHandle(handle)
			handle = windows.InvalidHandle
			if err != nil {
				t.Error(err)
			}
		}
	}
	defer release()
	if locked, err := Open(path); !core.IsKind(err, core.ErrStorage) || !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		if locked != nil {
			locked.Close()
		}
		t.Fatalf("locked open must report sharing violation, got %v", err)
	}

	release()
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	service := NewService(reopened)
	if appended, err := service.RecordOnce(event); err != nil || appended {
		t.Fatalf("existing record after unlock: appended=%v err=%v", appended, err)
	}
	if appended, err := service.RecordOnce(Record{Module: ModuleSFTP, RefID: "after-lock"}); err != nil || !appended {
		t.Fatalf("append after unlock: appended=%v err=%v", appended, err)
	}
	records, bad, err := reopened.ReadAll()
	if err != nil || bad != 0 || len(records) != 2 || records[0].RefID != "before-lock" || records[1].RefID != "after-lock" {
		t.Fatalf("unexpected records after unlock: %+v bad=%d err=%v", records, bad, err)
	}
}
