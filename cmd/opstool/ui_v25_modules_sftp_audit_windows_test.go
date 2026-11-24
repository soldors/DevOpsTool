package main

import (
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
)

func TestDay25SFTPAuditRouteWritesOnlyOwnedTerminalEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := audit.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	bridge := &sshLive{
		d:         &nativeWindow{},
		audit:     audit.NewService(store),
		transfers: make(map[core.TransferID]transferOwner),
	}
	host := sshHost{id: "asset", host: "127.0.0.1", port: "22"}
	owner := transferOwner{uiID: 1, host: host, started: time.Now()}
	bridge.route(core.Event{Kind: core.EventSFTP, ID: "old-transfer", State: "failed"})
	for _, state := range []string{"succeeded", "canceled", "failed"} {
		id := core.TransferID("transfer-" + state)
		bridge.transfers[id] = owner
		bridge.route(core.Event{Kind: core.EventSFTP, ID: string(id), State: "running"})
		event := core.Event{Kind: core.EventSFTP, ID: string(id), State: state}
		if state == "succeeded" {
			event.Payload = &ssh.TransferOutcome{TransferID: id, Bytes: 17}
		}
		bridge.route(event)
		bridge.route(event)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := audit.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.Close() })
	records, bad, err := reopened.ReadAll()
	if err != nil || bad != 0 || len(records) != 3 {
		t.Fatalf("records=%d damaged=%d err=%v", len(records), bad, err)
	}
	want := map[string]string{
		"transfer-succeeded": "succeeded",
		"transfer-canceled":  "canceled",
		"transfer-failed":    "failed",
	}
	for _, record := range records {
		if record.Module != audit.ModuleSFTP || record.Action != "sftp-download" || record.State != want[record.RefID] {
			t.Fatalf("unexpected audit record: %+v", record)
		}
		delete(want, record.RefID)
	}
}
