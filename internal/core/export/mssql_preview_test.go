package export

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func mssqlPreviewSnapshot() *core.ResultSnapshot {
	return &core.ResultSnapshot{RunID: core.NewRunID(), Target: core.Target{AssetID: "mssql-asset", Driver: core.DriverMSSQL, Database: "demo"},
		Permission: core.PermissionReadOnly, SQL: "SELECT TOP (3) * FROM [demo].[dbo].[orders]",
		Columns: []core.Column{{Name: "id", TypeName: "bigint"}, {Name: "amount", TypeName: "decimal"}, {Name: "label", TypeName: "nvarchar"}},
		Rows: []core.Row{
			{{Value: int64(1), Text: "1"}, {Value: "10.50", Text: "10.50"}, {Value: "keep", Text: "keep"}},
			{{Value: int64(2), Text: "2"}, {Value: "2.00", Text: "2.00"}, {Value: nil, Text: ""}},
		}, ReadRows: 2}
}

func TestMSSQLPreviewExportFailureAndCancelPreserveTarget(t *testing.T) {
	for _, tt := range []struct {
		name   string
		cancel bool
		fail   bool
	}{
		{name: "replace-failure", fail: true},
		{name: "cancel", cancel: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "existing.csv")
			original := []byte("original-content")
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			svc := NewService(core.NewDispatcher())
			defer svc.Close()
			if tt.fail {
				svc.replaceFile = func(string, string) error { return os.ErrPermission }
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancel {
				cancel()
			}
			_, err := svc.StartSync(ctx, Request{TargetPath: path, Snapshot: mssqlPreviewSnapshot(), IncludeHeader: true})
			if err == nil {
				t.Fatal("expected export interruption")
			}
			if tt.cancel && !core.IsKind(err, core.ErrCanceled) || tt.fail && !core.IsKind(err, core.ErrStorage) {
				t.Fatalf("wrong export error: %v", err)
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(got, original) {
				t.Fatalf("existing target changed: %q %v", got, readErr)
			}
			entries, _ := os.ReadDir(filepath.Dir(path))
			for _, entry := range entries {
				if strings.HasSuffix(entry.Name(), ".part") {
					t.Fatalf("temporary export remained: %s", entry.Name())
				}
			}
		})
	}
}

func TestMSSQLPreviewExportFreezesRowsAcrossConnectionChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frozen.csv")
	snapshot := mssqlPreviewSnapshot()
	entered := make(chan struct{})
	release := make(chan struct{})
	svc := NewService(core.NewDispatcher())
	defer svc.Close()
	svc.createTemp = func(dir, pattern string) (*os.File, error) {
		close(entered)
		<-release
		return os.CreateTemp(dir, pattern)
	}
	events := core.NewDispatcher()
	svc.events = events
	var mu sync.Mutex
	var terminal core.Event
	events.Subscribe(func(event core.Event) {
		if isTerminalExport(event.State) {
			mu.Lock()
			terminal = event
			mu.Unlock()
		}
	})
	id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("export did not reach file creation")
	}
	snapshot.Target.AssetID = "new-mssql-asset"
	snapshot.Rows[0][2].Text = "changed-after-start"
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := terminal.ID == string(id) && terminal.State == "succeeded"
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	state := terminal.State
	mu.Unlock()
	if state != "succeeded" {
		t.Fatalf("export terminal: %+v", terminal)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("1,10.50,keep\r\n")) || bytes.Contains(data, []byte("changed-after-start")) {
		t.Fatalf("connection change polluted frozen export: %q", data)
	}
}
