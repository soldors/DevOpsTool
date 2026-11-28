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
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestLiveLocalDBTextQueryBudgetPrecisionAndCSV(t *testing.T) {
	fixture := startLocalDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	adminTarget := fixture.target
	adminTarget.ConnectUser = fixture.adminLogin
	adminSecrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	adminDB := openIsolatedDB(t, ctx, adminTarget, adminSecrets)
	database := "opstool_query_" + strings.TrimPrefix(fixture.name, "opstool_")
	created := false
	adapter := New()
	closePools()
	t.Cleanup(func() {
		adapter.Close()
		closePools()
		cleanupCtx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		if created {
			_, _ = adminDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(database)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(database)); err != nil {
				t.Errorf("drop isolated text-query database %s: %v", database, err)
				return
			}
			var remaining int
			if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.databases WHERE name = @name", sql.Named("name", database)).Scan(&remaining); err != nil {
				t.Errorf("verify isolated text-query database cleanup: %v", err)
			} else if remaining != 0 {
				t.Errorf("isolated text-query database %s remained after cleanup", database)
			}
		}
		_ = adminDB.Close()
	})
	if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(database)); err != nil {
		t.Fatalf("create isolated text-query database: %v", err)
	}
	created = true
	table := quoteIdent(database) + ".[dbo].[query_fixture]"
	raw := "0x" + strings.Repeat("AB", 80)
	setup := "USE " + quoteIdent(database) + `;
CREATE TABLE [dbo].[query_fixture] (
[id] bigint NOT NULL,
[amount] decimal(38,10) NOT NULL,
[label] nvarchar(100) NOT NULL,
[nullable] nvarchar(100) NULL,
[empty_value] nvarchar(100) NOT NULL,
[local_time] datetime2(7) NOT NULL,
[offset_time] datetimeoffset(7) NOT NULL,
[raw] varbinary(max) NOT NULL,
[payload] nvarchar(max) NULL);
INSERT INTO [dbo].[query_fixture] ([id],[amount],[label],[nullable],[empty_value],[local_time],[offset_time],[raw],[payload])
VALUES (1, 12345678901234567890.1234567890, N'中文', NULL, N'', '2026-11-27T01:02:03.1234567', '2026-11-27T01:02:03.1234567+08:00', ` + raw + `, N'small');`
	for id := int64(2); id <= 11; id++ {
		setup += fmt.Sprintf("INSERT INTO [dbo].[query_fixture] ([id],[amount],[label],[nullable],[empty_value],[local_time],[offset_time],[raw],[payload]) VALUES (%d, 2.0000000000, N'row', NULL, N'', '2026-01-01T00:00:00', '2026-01-01T00:00:00+00:00', 0x01, N'small');", id)
	}
	setup += "INSERT INTO [dbo].[query_fixture] ([id],[amount],[label],[nullable],[empty_value],[local_time],[offset_time],[raw],[payload]) VALUES (99, 3.0000000000, N'large', NULL, N'', '2026-01-01T00:00:00', '2026-01-01T00:00:00+00:00', 0x01, REPLICATE(CONVERT(nvarchar(max), N'x'), 1049600));"
	if _, err := adminDB.ExecContext(ctx, setup); err != nil {
		t.Fatalf("prepare isolated text-query fixture: %v", err)
	}
	if _, err := adminDB.ExecContext(ctx, "USE [master]"); err != nil {
		t.Fatalf("return text-query fixture administrator to master: %v", err)
	}

	target := adminTarget
	target.Database = database
	for _, tt := range []struct {
		name      string
		query     string
		limit     int
		wantRows  int
		truncated bool
	}{
		{name: "zero", query: "SELECT [id] FROM " + table + " WHERE 1 = 0", limit: 10},
		{name: "nine", query: "SELECT TOP (9) [id] FROM " + table + " WHERE [id] <= 11 ORDER BY [id]", limit: 10, wantRows: 9},
		{name: "exact", query: "SELECT TOP (10) [id] FROM " + table + " WHERE [id] <= 11 ORDER BY [id]", limit: 10, wantRows: 10},
		{name: "extra", query: "SELECT TOP (11) [id] FROM " + table + " WHERE [id] <= 11 ORDER BY [id]", limit: 10, wantRows: 10, truncated: true},
		{name: "default", query: "SELECT TOP (2) [id] FROM " + table + " ORDER BY [id]", limit: 0, wantRows: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			snapshot, err := adapter.RunQuery(ctx, target, adminSecrets, tt.query, tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			if snapshot.ReadRows != tt.wantRows || snapshot.Truncated != tt.truncated {
				t.Fatalf("live row boundary: rows=%d truncated=%v notice=%q", snapshot.ReadRows, snapshot.Truncated, snapshot.Notice)
			}
		})
	}

	typed, err := adapter.RunQuery(ctx, target, adminSecrets, "SELECT [id], [amount], [label], [nullable], [empty_value], [local_time], [offset_time], [raw] FROM "+table+" WHERE [id] = 1", 10)
	if err != nil {
		t.Fatal(err)
	}
	row := typed.Rows[0]
	if row[1].Text != "12345678901234567890.1234567890" || row[2].Text != "中文" || row[3].Value != nil || row[3].Text != "" || row[4].Value != "" || row[4].Text != "" || row[5].Text != "2026-11-27 01:02:03.1234567" || !strings.HasSuffix(row[6].Text, "+08:00") || !strings.HasPrefix(row[7].Text, "0xABAB") || !typed.Truncated {
		t.Fatalf("live text-query precision/NULL/empty/binary: %+v", row)
	}
	large, err := adapter.RunQuery(ctx, target, adminSecrets, "SELECT [payload] FROM "+table+" WHERE [id] = 99", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(large.Rows) != 0 || !large.Truncated || !strings.Contains(large.Notice, "总字节上限") || !strings.Contains(large.Notice, "驱动解码") {
		t.Fatalf("live large-field materialization boundary: rows=%d notice=%q", len(large.Rows), large.Notice)
	}

	snapshot, err := adapter.RunQuery(ctx, target, adminSecrets, "SELECT [id], [amount], [label] FROM "+table+" WHERE [id] <= 11 ORDER BY [id]", 20)
	if err != nil {
		t.Fatal(err)
	}
	view := result.New(snapshot)
	if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpGe, Value: "10"}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Sort([]result.SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	path := filepath.Join(t.TempDir(), "text-query.csv")
	exporter := export.NewService(core.NewDispatcher())
	defer exporter.Close()
	if _, err := exporter.StartSync(ctx, export.Request{TargetPath: path, Snapshot: snapshot, Order: []int{rows[0].Index, rows[1].Index}, IncludeHeader: true}); err != nil {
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
	want := [][]string{{"id", "amount", "label"}, {"11", "2.0000000000", "row"}, {"10", "2.0000000000", "row"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("live text-query CSV readback: %#v", records)
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	poolBeforeLarge := poolSnapshot()
	if _, err := adapter.RunQuery(ctx, target, adminSecrets, "SELECT [payload] FROM "+table+" WHERE [id] = 99", 10); err != nil {
		t.Fatal(err)
	}
	poolAfterLarge := poolSnapshot()
	adapter.Close()
	closePools()
	runtime.GC()
	runtime.ReadMemStats(&after)
	poolAfterClose := poolSnapshot()
	if poolAfterClose.Count != 0 || poolAfterClose.Open != 0 || poolAfterClose.Idle != 0 || poolAfterClose.InUse != 0 {
		t.Fatalf("live text-query resources after close: %+v", poolAfterClose)
	}
	t.Logf("client memory before heap=%d total=%d; after large-field query and close heap=%d total=%d; heapDelta=%d totalDelta=%d", before.HeapAlloc, before.TotalAlloc, after.HeapAlloc, after.TotalAlloc, int64(after.HeapAlloc)-int64(before.HeapAlloc), int64(after.TotalAlloc)-int64(before.TotalAlloc))
	t.Logf("pool stats before large=%+v after large=%+v after close=%+v", poolBeforeLarge, poolAfterLarge, poolAfterClose)
	t.Logf("LocalDB %s: row boundaries, precision, large-field notice and filtered CSV passed", fixture.name)
}
