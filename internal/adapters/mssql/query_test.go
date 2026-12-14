package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestFormatCellTypes(t *testing.T) {
	guidBytes := []byte{0x33, 0x22, 0x11, 0x00, 0x55, 0x44, 0x77, 0x66, 0x88, 0x99, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}
	cases := []struct {
		value    any
		typeName string
		want     string
	}{
		{nil, "NVARCHAR", ""},
		{[]byte("123.45"), "DECIMAL", "123.45"},
		{[]byte("9"), "MONEY", "9"},
		{guidBytes, "UNIQUEIDENTIFIER", "00112233-4455-6677-8899-AABBCCDDEEFF"},
		{true, "BIT", "true"},
		{int64(42), "INT", "42"},
		{[]byte("中文文本"), "NVARCHAR", "中文文本"},
		{[]byte{0xDE, 0xAD, 0xBE, 0xEF}, "VARBINARY", "0xDEADBEEF"},
		{time.Date(2026, 11, 28, 1, 30, 0, 0, time.Local), "DATETIME", "2026-11-28 01:30:00"},
	}
	for _, tc := range cases {
		got := formatCell(tc.value, tc.typeName)
		if got.Text != tc.want {
			t.Fatalf("formatCell(%v,%s)=%q want %q", tc.value, tc.typeName, got.Text, tc.want)
		}
	}
}

func TestHexPreviewTruncatesLongValues(t *testing.T) {
	long := make([]byte, 100)
	text := hexPreview(long)
	if !strings.Contains(text, "100 字节") || !strings.HasPrefix(text, "0x") {
		t.Fatalf("long binary preview=%q", text)
	}
	short := hexPreview([]byte{1, 2, 3})
	if short != "0x010203" {
		t.Fatalf("short preview=%q", short)
	}
}

func TestRunQueryReadOnlyAndProgress(t *testing.T) {
	target := core.Target{Driver: core.DriverMSSQL, Host: "query-fixture.invalid", Port: 1433,
		Database: "demo", ConnectUser: "reader", ReadOnly: true}
	connector := &previewConnector{columns: []string{"id", "label"}, types: []string{"bigint", "nvarchar"},
		values: [][]driver.Value{{int64(1), "alpha"}, {int64(2), "中文"}}}
	db := sql.OpenDB(connector)
	key, err := poolKey(target, nil)
	if err != nil {
		t.Fatal(err)
	}
	poolMu.Lock()
	previous, existed := pools[key]
	poolUseSeq++
	pools[key] = &poolEntry{db: db, lastUsed: poolUseSeq}
	poolMu.Unlock()
	t.Cleanup(func() {
		poolMu.Lock()
		if existed {
			pools[key] = previous
		} else {
			delete(pools, key)
		}
		poolMu.Unlock()
		_ = db.Close()
	})

	adapter := New()
	query := "SELECT [id], [label] FROM [dbo].[fixture]"
	snapshot, err := adapter.RunQuery(context.Background(), target, nil, query, 10)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.SQL != query || snapshot.Permission != core.PermissionReadOnly || snapshot.ReadRows != 2 || len(snapshot.Rows) != 2 {
		t.Fatalf("read-only text query snapshot: %+v", snapshot)
	}
	if snapshot.Rows[0][0].Text != "1" || snapshot.Rows[1][1].Text != "中文" {
		t.Fatalf("text query values changed: %+v", snapshot.Rows)
	}

	reports := 0
	progressSnapshot, err := adapter.RunQueryWithProgress(context.Background(), target, nil, query, 10, func(rows int, truncated bool) {
		reports++
		if rows != 1 || truncated {
			t.Fatalf("first-row progress=(%d,%v)", rows, truncated)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if reports != 1 || progressSnapshot.ReadRows != 2 || len(connector.queries) != 2 {
		t.Fatalf("progress callback or query dispatch changed: reports=%d queries=%q", reports, connector.queries)
	}
}

func TestRunQueryRejectsWritesBeforeConnecting(t *testing.T) {
	adapter := New()
	target := core.Target{Driver: core.DriverMSSQL, Host: "write-fixture.invalid", Port: 1433, Database: "demo", ReadOnly: true}
	for _, query := range []string{
		"INSERT INTO [dbo].[fixture] ([id]) VALUES (1)",
		"UPDATE [dbo].[fixture] SET [id] = 2",
		"DELETE FROM [dbo].[fixture]",
		"CREATE TABLE [dbo].[forbidden] ([id] int)",
	} {
		if _, err := adapter.RunQuery(context.Background(), target, nil, query, 10); !core.IsKind(err, core.ErrPermission) || !errors.Is(err, core.ErrReadOnlyProtection) {
			t.Fatalf("write query %q was not rejected: %v", query, err)
		}
	}
}

func TestWritableQueryDoesNotReplayAfterLostResponse(t *testing.T) {
	connector := &previewConnector{queryErrors: []error{errors.New("tcp connection lost after submission")}}
	installPoolOpener(t, func(string) (*sql.DB, error) { return sql.OpenDB(connector), nil })
	target := poolTarget("no-replay")
	const update = "UPDATE [dbo].[fixture] SET [id] = [id] + 1"
	if _, err := New().RunQuery(context.Background(), target, nil, update, 10); !core.IsKind(err, core.ErrAddress) {
		t.Fatalf("write must return the original connection error: %v", err)
	}
	if len(connector.queries) != 1 || connector.queries[0] != update {
		t.Fatalf("writable query was not submitted exactly once: %q", connector.queries)
	}
}

func TestConnStringUsesTargetDatabase(t *testing.T) {
	target := core.Target{Driver: core.DriverMSSQL, Host: "10.0.0.5", Port: 1433,
		Database: "IcsHis6", ConnectUser: "sa"}
	dsn, err := ConnString(target, core.Secrets{"password": "p"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "database=\"IcsHis6\"") {
		t.Fatalf("DSN 未包含目标库: %s", dsn)
	}
	master := target
	master.Database = "master"
	firstKey, err := poolKey(target, nil)
	if err != nil {
		t.Fatal(err)
	}
	masterKey, err := poolKey(master, nil)
	if err != nil {
		t.Fatal(err)
	}
	if firstKey == masterKey {
		t.Fatal("不同数据库的连接池键必须不同")
	}
}
