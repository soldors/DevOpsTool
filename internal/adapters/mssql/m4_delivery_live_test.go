package mssql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestM4LiveFrozenDelivery(t *testing.T) {
	fixture := startLocalDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	adminTarget := fixture.target
	adminTarget.ConnectUser = fixture.adminLogin
	adminSecrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	adminDB := openIsolatedDB(t, ctx, adminTarget, adminSecrets)
	database := "opstool_m4_" + strings.TrimPrefix(fixture.name, "opstool_")
	created := false
	closePools()
	t.Cleanup(func() {
		defer adminDB.Close()
		closePools()
		cleanupCtx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		if created {
			_, _ = adminDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(database)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(database)); err != nil {
				t.Errorf("drop isolated M4 database %s: %v", database, err)
				return
			}
			var remaining int
			if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.databases WHERE name = @name", sql.Named("name", database)).Scan(&remaining); err != nil {
				t.Errorf("verify isolated M4 database cleanup: %v", err)
			} else if remaining != 0 {
				t.Errorf("isolated M4 database %s remained after cleanup", database)
			}
		}
	})
	if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(database)); err != nil {
		t.Fatal(err)
	}
	created = true
	table := quoteIdent(database) + ".[dbo].[m4_delivery]"
	setup := "USE " + quoteIdent(database) + `;
CREATE TABLE [dbo].[m4_delivery] (
[id] bigint NOT NULL,
[amount] decimal(38,18) NOT NULL,
[instant] datetimeoffset(7) NOT NULL,
[version] rowversion NOT NULL,
[label] nvarchar(200) NOT NULL,
[payload] nvarchar(max) NOT NULL,
[nullable] nvarchar(50) NULL,
[empty_value] nvarchar(50) NOT NULL);
INSERT INTO [dbo].[m4_delivery] ([id],[amount],[instant],[label],[payload],[nullable],[empty_value]) VALUES
(9007199254740992, 1.000000000000000000, '2024-01-01T00:30:00+01:00', N'base,"quoted"' + CHAR(10) + N'下一行', N'small', NULL, N''),
(9007199254740993, 0.100000000000000001, '2023-12-31T23:30:00Z', N'precise', N'small', N'', N''),
(9007199254740994, -0.000000000000000001, '2024-01-01T07:30:00+08:00', N'+中文', N'small', NULL, N''),
(9007199254740995, 2.000000000000000000, '2023-12-31T23:30:00Z', N'=SUM(A1:A2)', N'small', N'nullable', N'not-empty'),
(9007199254740996, 3.000000000000000000, '2023-12-31T23:30:00Z', N'large', REPLICATE(CONVERT(nvarchar(max), N'x'), 70000), NULL, N'');`
	if _, err := adminDB.ExecContext(ctx, setup); err != nil {
		t.Fatalf("prepare isolated M4 fixture: %v", err)
	}
	if _, err := adminDB.ExecContext(ctx, "USE [master]"); err != nil {
		t.Fatal(err)
	}

	target := adminTarget
	target.AssetID = core.AssetID("asset-" + database)
	target.Database = database
	target.CredentialRef = "m4-localdb"
	target.ReadOnly = true
	queryService := exec.NewService(core.NewDispatcher(), liveMSSQLSecretResolver{secrets: adminSecrets})
	queryService.RegisterRunner(core.DriverMSSQL, New())
	defer queryService.Close()
	query := "SELECT [id] AS [dup], [amount] AS [dup], [instant], [version], [label], [payload], [nullable], [empty_value] FROM " + table + " ORDER BY [id]"

	t.Run("original-order", func(t *testing.T) {
		snapshot := m4RunQuery(t, ctx, queryService, target, query, 10)
		m4AssertSnapshotSemantics(t, snapshot, false)
		view := result.New(snapshot)
		frozen, err := export.Freeze(export.Request{
			TargetPath: filepath.Join(t.TempDir(), "original.csv"), Snapshot: snapshot,
			Order: view.Order(), Columns: []int{4, 1, 0, 2, 3, 5, 6, 7}, IncludeHeader: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		prep, err := frozen.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		outcome, data, records := m4ExportSync(t, ctx, frozen)
		if outcome.RowsWritten != int64(prep.Rows) || outcome.Bytes != prep.EstimatedBytes || outcome.Bytes != int64(len(data)) {
			t.Fatalf("preflight/success mismatch: prep=%+v outcome=%+v bytes=%d", prep, outcome, len(data))
		}
		want := m4ExpectedRecords(snapshot, view.Order(), []int{4, 1, 0, 2, 3, 5, 6, 7})
		if !reflect.DeepEqual(records, want) {
			t.Fatalf("independent CSV readback differs: got %d records, want %d", len(records), len(want))
		}
	})

	t.Run("filtered-reordered-truncated", func(t *testing.T) {
		snapshot := m4RunQuery(t, ctx, queryService, target, query, 3)
		m4AssertSnapshotSemantics(t, snapshot, true)
		view := result.New(snapshot)
		if err := view.Filter([]result.Filter{{Column: 2, Op: result.OpEq, Value: "2023-12-31T23:30:00Z"}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Sort([]result.SortKey{{Column: 1}}); err != nil {
			t.Fatal(err)
		}
		order := view.Order()
		if !reflect.DeepEqual(order, []int{2, 1, 0}) {
			t.Fatalf("filtered exact-decimal order = %v", order)
		}
		frozen, err := export.Freeze(export.Request{
			TargetPath: filepath.Join(t.TempDir(), "filtered.csv"), Snapshot: snapshot,
			Order: order, Columns: []int{4, 1, 0, 2, 3, 5, 6, 7}, IncludeHeader: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		prep, err := frozen.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		overview := frozen.Overview()
		if prep.Rows != 3 || overview.LoadedRows != 3 || !prep.Truncated || !overview.Truncated || snapshot.Notice == "" {
			t.Fatalf("filtered truncation mismatch: prep=%+v overview=%+v notice=%q", prep, overview, snapshot.Notice)
		}
		outcome, data, records := m4ExportSync(t, ctx, frozen)
		if outcome.RowsWritten != int64(prep.Rows) || outcome.Bytes != prep.EstimatedBytes || outcome.Bytes != int64(len(data)) {
			t.Fatalf("filtered preflight/success mismatch: prep=%+v outcome=%+v bytes=%d", prep, outcome, len(data))
		}
		want := m4ExpectedRecords(snapshot, order, []int{4, 1, 0, 2, 3, 5, 6, 7})
		if !reflect.DeepEqual(records, want) {
			t.Fatalf("filtered independent CSV readback differs")
		}
		m4CancelPreservesOldAndRetry(t, ctx, frozen, prep.Rows)
	})
	t.Logf("isolated LocalDB %s: exec -> snapshot -> view -> frozen export -> independent CSV passed", fixture.name)
}

func m4RunQuery(t *testing.T, ctx context.Context, service *exec.Service, target core.Target, query string, preview int) *core.ResultSnapshot {
	t.Helper()
	got, err := service.Run(ctx, exec.Request{SessionID: "m4-session", Generation: 1, Target: target, SQL: query, Preview: preview, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if got.RunID != got.Snapshot.RunID || got.Snapshot.Target.AssetID != target.AssetID || got.Snapshot.Permission != core.PermissionReadOnly {
		t.Fatalf("exec snapshot ownership/permission mismatch: %+v", got)
	}
	return got.Snapshot
}

func m4AssertSnapshotSemantics(t *testing.T, snapshot *core.ResultSnapshot, truncated bool) {
	t.Helper()
	if len(snapshot.Rows) == 0 || snapshot.Truncated != truncated {
		t.Fatalf("snapshot rows/truncation = %d/%v", len(snapshot.Rows), snapshot.Truncated)
	}
	wantIDs := []string{"9007199254740992", "9007199254740993", "9007199254740994", "9007199254740995", "9007199254740996"}
	wantAmounts := []string{"1.000000000000000000", "0.100000000000000001", "-0.000000000000000001", "2.000000000000000000", "3.000000000000000000"}
	for i, row := range snapshot.Rows {
		if row[0].Text != wantIDs[i] || row[1].Text != wantAmounts[i] {
			t.Fatalf("exact numeric row %d = %q/%q", i, row[0].Text, row[1].Text)
		}
		stamp, err := time.Parse(time.RFC3339Nano, row[2].Text)
		if err != nil || !stamp.Equal(time.Date(2023, 12, 31, 23, 30, 0, 0, time.UTC)) {
			t.Fatalf("zoned time row %d = %q (%v)", i, row[2].Text, err)
		}
		if _, ok := row[3].Value.([]byte); !ok {
			t.Fatalf("binary/rowversion row %d lost native bytes: %+v", i, row[3])
		}
	}
	if snapshot.Rows[0][6].Value != nil || snapshot.Rows[1][6].Value != "" || snapshot.Rows[0][7].Value != "" {
		t.Fatalf("NULL/empty semantics changed: %+v / %+v", snapshot.Rows[0], snapshot.Rows[1])
	}
	if !strings.Contains(snapshot.Rows[0][4].Text, "\n") {
		t.Fatal("newline label was not preserved")
	}
}

func m4ExportSync(t *testing.T, ctx context.Context, frozen *export.FrozenExport) (*export.Outcome, []byte, [][]string) {
	t.Helper()
	events := core.NewDispatcher()
	stream := make(chan core.Event, 32)
	events.Subscribe(func(ev core.Event) { stream <- ev })
	service := export.NewService(events)
	defer service.Close()
	id, err := service.StartSyncFrozen(ctx, frozen)
	if err != nil {
		t.Fatal(err)
	}
	terminal := m4WaitExportTerminal(t, stream, id)
	if terminal.State != "succeeded" {
		t.Fatalf("export terminal = %+v", terminal)
	}
	outcome, ok := terminal.Payload.(*export.Outcome)
	if !ok {
		t.Fatalf("export outcome type = %T", terminal.Payload)
	}
	data, err := os.ReadFile(frozen.TargetPath())
	if err != nil {
		t.Fatal(err)
	}
	records, err := m4ReadCSV(data)
	if err != nil {
		t.Fatal(err)
	}
	return outcome, data, records
}

func m4CancelPreservesOldAndRetry(t *testing.T, ctx context.Context, frozen *export.FrozenExport, rows int) {
	t.Helper()
	old := []byte("old-target-content")
	if err := os.WriteFile(frozen.TargetPath(), old, 0o600); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	stream := make(chan core.Event, 32)
	events.Subscribe(func(ev core.Event) { stream <- ev })
	service := export.NewService(events)
	defer service.Close()
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	id, err := service.StartFrozen(canceledCtx, frozen)
	if err != nil {
		t.Fatal(err)
	}
	if terminal := m4WaitExportTerminal(t, stream, id); terminal.State != "canceled" {
		t.Fatalf("pre-canceled export terminal = %+v", terminal)
	}
	data, err := os.ReadFile(frozen.TargetPath())
	if err != nil || !bytes.Equal(data, old) {
		t.Fatalf("canceled export changed old target: %q (%v)", data, err)
	}
	m4AssertNoPartFiles(t, filepath.Dir(frozen.TargetPath()))
	retryID, err := service.StartFrozen(ctx, frozen)
	if err != nil {
		t.Fatal(err)
	}
	terminal := m4WaitExportTerminal(t, stream, retryID)
	if terminal.State != "succeeded" {
		t.Fatalf("retry terminal = %+v", terminal)
	}
	outcome := terminal.Payload.(*export.Outcome)
	if outcome.RowsWritten != int64(rows) || bytes.Equal(mustReadM4(t, frozen.TargetPath()), old) {
		t.Fatalf("retry outcome = %+v", outcome)
	}
	m4AssertNoPartFiles(t, filepath.Dir(frozen.TargetPath()))
}

func m4WaitExportTerminal(t *testing.T, stream <-chan core.Event, id core.TransferID) core.Event {
	t.Helper()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev := <-stream:
			if ev.Kind == core.EventExport && ev.ID == string(id) {
				switch ev.State {
				case "succeeded", "failed", "canceled":
					return ev
				}
			}
		case <-timer.C:
			t.Fatalf("export %s did not terminate", id)
			return core.Event{}
		}
	}
}

func m4ExpectedRecords(snapshot *core.ResultSnapshot, order []int, columns []int) [][]string {
	header := make([]string, len(columns))
	for i, column := range columns {
		header[i] = snapshot.Columns[column].Name
	}
	records := [][]string{header}
	for _, rowIndex := range order {
		row := snapshot.Rows[rowIndex]
		record := make([]string, len(columns))
		for i, column := range columns {
			if column < len(row) && row[column].Value != nil {
				record[i] = m4GuardLabel(row[column].Text)
			}
		}
		records = append(records, record)
	}
	return records
}

func m4GuardLabel(text string) string {
	if strings.HasPrefix(text, "=") || strings.HasPrefix(text, "+") {
		return "'" + text
	}
	return text
}

func m4ReadCSV(data []byte) ([][]string, error) {
	if len(data) < 3 || !bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
		return nil, fmt.Errorf("missing UTF-8 BOM")
	}
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	return reader.ReadAll()
}

func m4AssertNoPartFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".part") {
			t.Fatalf("export temporary file remained: %s", entry.Name())
		}
	}
}

func mustReadM4(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
