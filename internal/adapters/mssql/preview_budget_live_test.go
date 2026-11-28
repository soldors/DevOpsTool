package mssql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/exec"
	"opstool/internal/core/export"
)

type liveMSSQLSecretResolver struct{ secrets core.Secrets }

func (r liveMSSQLSecretResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return r.secrets, nil
}

func TestLiveMSSQLPreviewBudget(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" || os.Getenv("OPSTOOL_MSSQL_ALLOW_FIXTURE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and OPSTOOL_MSSQL_ALLOW_FIXTURE=1 to create an isolated large-field preview fixture")
	}
	target, secrets := liveMSSQLIdentity(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	masterDSN, err := ConnString(target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	masterDB, err := sql.Open(driverName, masterDSN)
	if err != nil {
		t.Fatal(err)
	}
	masterDB.SetMaxOpenConns(1)
	fixture := fmt.Sprintf("opstool_budget_%d", time.Now().UnixNano())
	if _, err := masterDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(fixture)); err != nil {
		masterDB.Close()
		t.Fatalf("create isolated fixture database: %v", err)
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		_, _ = masterDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(fixture)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
		_, _ = masterDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(fixture))
		_ = masterDB.Close()
	}()
	target.Database = fixture
	fixtureDSN, err := ConnString(target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	fixtureDB, err := sql.Open(driverName, fixtureDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer fixtureDB.Close()
	tableSQL := `CREATE TABLE [dbo].[budget_fixture] (
[id] bigint NOT NULL,
[text_a] nvarchar(max) NULL,
[text_b] nvarchar(max) NULL,
[raw] varbinary(max) NULL,
[null_value] nvarchar(max) NULL,
[empty_value] nvarchar(max) NOT NULL DEFAULT N'',
[amount] decimal(38,10) NOT NULL,
[offset_time] datetimeoffset(7) NOT NULL)`
	if _, err := fixtureDB.ExecContext(ctx, tableSQL); err != nil {
		t.Fatal(err)
	}
	insertSQL := `INSERT INTO [dbo].[budget_fixture] ([id],[text_a],[text_b],[raw],[null_value],[empty_value],[amount],[offset_time])
VALUES (1, REPLICATE(CONVERT(nvarchar(max), N'x'), 2097152), REPLICATE(CONVERT(nvarchar(max), N'y'), 1572864),
CAST(REPLICATE(CAST(N'AB' AS nvarchar(max)), 524288) AS varbinary(max)), NULL, N'', 12345678901234567890.1234567890, '2026-11-28T08:09:10.1234567+08:00'),
(2, N'small', N'second', CONVERT(varbinary(max), 0x01), NULL, N'', 2.0000000000, '2026-11-28T08:09:10+08:00')`
	if _, err := fixtureDB.ExecContext(ctx, insertSQL); err != nil {
		t.Fatal(err)
	}
	var rawLength int64
	if err := fixtureDB.QueryRowContext(ctx, "SELECT DATALENGTH([raw]) FROM [dbo].[budget_fixture] WHERE [id] = 1").Scan(&rawLength); err != nil {
		t.Fatal(err)
	}
	if rawLength != 2097152 {
		t.Fatalf("large binary fixture length=%d", rawLength)
	}
	adapter := New()
	parent := browse.ExplorerEntry{Database: fixture, Schema: "dbo"}
	tables, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: parent}, core.Paging{Limit: 10})
	if err != nil || len(tables) != 1 {
		t.Fatalf("fixture table discovery: %+v %v", tables, err)
	}
	ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: fixture, Schema: "dbo",
		Relation: "budget_fixture", Kind: browse.ObjectTable, OID: tables[0].OID}
	target.CredentialRef = "live-mssql-budget"
	service := exec.NewService(core.NewDispatcher(), liveMSSQLSecretResolver{secrets: secrets})
	defer service.Close()
	service.RegisterRunner(core.DriverMSSQL, adapter)
	execResult, err := service.Run(ctx, exec.Request{SessionID: "live-mssql-budget", Generation: 1, Target: target,
		Object: &browse.ObjectPreviewRequest{Object: ref, Limit: 1}, Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := execResult.Snapshot
	if len(snapshot.Rows) != 1 || !snapshot.Truncated || !strings.Contains(snapshot.SQL, "LEFT(CONVERT(nvarchar(max)") || !strings.Contains(snapshot.SQL, "LEFT(CONVERT(varbinary(max)") {
		t.Fatalf("large fields were not bounded in the server projection: rows=%d sql=%q", len(snapshot.Rows), snapshot.SQL)
	}
	row := snapshot.Rows[0]
	if len(row[1].Text) >= 2097152 || len(row[2].Text) >= 1572864 || len(row[3].Text) >= 2097154 {
		t.Fatalf("full large values reached the snapshot: text=%d,%d binary-text=%d", len(row[1].Text), len(row[2].Text), len(row[3].Text))
	}
	total := len(row[0].Text) + len(row[1].Text) + len(row[2].Text) + len(row[3].Text) + len(row[4].Text) + len(row[5].Text) + len(row[6].Text) + len(row[7].Text)
	for _, column := range snapshot.Columns {
		total += len(column.Name)
	}
	if total > core.PreviewByteLimit {
		t.Fatalf("snapshot budget exceeded: %d", total)
	}
	if row[4].Value != nil || row[5].Value != "" || row[6].Text != "12345678901234567890.1234567890" || !strings.HasSuffix(row[7].Text, "+08:00") {
		t.Fatalf("NULL/empty/precision/offset changed: null=%#v empty=%#v amount=%q offset=%q", row[4].Value, row[5].Value, row[6].Text, row[7].Text)
	}
	if !strings.Contains(snapshot.Notice, "服务端读取预算") || !strings.Contains(snapshot.Notice, "快照预算") || !strings.Contains(snapshot.Notice, "预览上限") {
		t.Fatalf("budget notices=%q", snapshot.Notice)
	}
	t.Logf("projected text bytes=%d,%d binary hex bytes=%d snapshot bytes=%d truncated=%v notice=%q", len(row[1].Text), len(row[2].Text), len(row[3].Text), total, snapshot.Truncated, snapshot.Notice)
	path := filepath.Join(t.TempDir(), "budget.csv")
	exporter := export.NewService(core.NewDispatcher())
	defer exporter.Close()
	if _, err := exporter.StartSync(ctx, export.Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || len(records[0]) != len(row) || len(records[1]) != len(row) || records[1][1] != row[1].Text || records[1][2] != row[2].Text || records[1][3] != row[3].Text {
		t.Fatalf("live CSV did not preserve projected snapshot values: records=%d", len(records))
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := adapter.RunObjectPreview(canceled, target, secrets, browse.ObjectPreviewRequest{Object: ref, Limit: 1}); !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("live cancellation mapping: %v", err)
	}
}
