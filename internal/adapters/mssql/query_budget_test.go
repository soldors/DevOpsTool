package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"opstool/internal/core"
)

func installQueryConnector(t *testing.T, connector *previewConnector) {
	t.Helper()
	installPoolOpener(t, func(string) (*sql.DB, error) { return sql.OpenDB(connector), nil })
}

func queryValues(count int) [][]driver.Value {
	values := make([][]driver.Value, count)
	for i := range values {
		values[i] = []driver.Value{int64(i + 1)}
	}
	return values
}

func textSnapshotBytes(snapshot *core.ResultSnapshot) int {
	total := 0
	for _, column := range snapshot.Columns {
		total += len(column.Name)
	}
	for _, row := range snapshot.Rows {
		for _, cell := range row {
			total += len(cell.Text)
			if raw, ok := cell.Value.([]byte); ok {
				total += len(raw)
			}
		}
	}
	return total
}

func TestRunQueryRowLimitBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name      string
		rows      int
		limit     int
		wantRows  int
		truncated bool
	}{
		{name: "zero rows", rows: 0, limit: 10, wantRows: 0},
		{name: "limit minus one", rows: 9, limit: 10, wantRows: 9},
		{name: "exact limit", rows: 10, limit: 10, wantRows: 10},
		{name: "limit plus one", rows: 11, limit: 10, wantRows: 10, truncated: true},
		{name: "zero uses default", rows: 2, limit: 0, wantRows: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			connector := &previewConnector{columns: []string{"id"}, types: []string{"bigint"}, values: queryValues(tt.rows)}
			installQueryConnector(t, connector)
			snapshot, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id]", tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			if snapshot.ReadRows != tt.wantRows || len(snapshot.Rows) != tt.wantRows || snapshot.Truncated != tt.truncated {
				t.Fatalf("row boundary: read=%d len=%d truncated=%v notice=%q", snapshot.ReadRows, len(snapshot.Rows), snapshot.Truncated, snapshot.Notice)
			}
			if tt.truncated && !strings.Contains(snapshot.Notice, "行数上限") {
				t.Fatalf("missing row truncation reason: %q", snapshot.Notice)
			}
		})
	}
}

func TestRunQueryRejectsLimitAboveMaximumBeforeConnecting(t *testing.T) {
	connector := &previewConnector{}
	installQueryConnector(t, connector)
	if _, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id]", core.PreviewRowLimit+1); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("above-maximum limit: %v", err)
	}
	if connector.connects != 0 {
		t.Fatalf("above-maximum limit opened %d connections", connector.connects)
	}
}

func TestRunQueryProgressPublishedOnceAtRowBoundary(t *testing.T) {
	connector := &previewConnector{columns: []string{"id"}, types: []string{"bigint"}, values: queryValues(3)}
	installQueryConnector(t, connector)
	reports := 0
	snapshot, err := New().RunQueryWithProgress(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id]", 2, func(rows int, truncated bool) {
		reports++
		if rows != 1 || truncated {
			t.Fatalf("first-row progress=(%d,%v)", rows, truncated)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if reports != 1 || snapshot.ReadRows != 2 || !snapshot.Truncated {
		t.Fatalf("progress/row boundary: reports=%d snapshot=%+v", reports, snapshot)
	}
}

func TestRunQueryCallerCancellationAfterFieldTruncation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	connector := &previewConnector{columns: []string{"raw"}, types: []string{"varbinary"},
		values: [][]driver.Value{{make([]byte, maxPreviewBytes+1)}}, rowsErr: context.Canceled}
	installQueryConnector(t, connector)
	reports := 0
	snapshot, err := New().RunQueryWithProgress(ctx, poolTarget("demo"), core.Secrets{"password": "p"},
		"SELECT [raw]", 10, func(int, bool) {
			reports++
			cancel()
		})
	if snapshot != nil || !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("caller cancellation lost after field truncation: snapshot=%+v err=%v", snapshot, err)
	}
	if reports != 1 {
		t.Fatalf("first-row progress reports=%d", reports)
	}
}

func TestRunQueryCallerTimeoutAtByteBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	connector := &previewConnector{columns: []string{"payload"}, types: []string{"nvarchar"},
		values: [][]driver.Value{{strings.Repeat("x", core.TextQueryByteLimit)}}}
	installQueryConnector(t, connector)
	reports := 0
	snapshot, err := New().RunQueryWithProgress(ctx, poolTarget("demo"), core.Secrets{"password": "p"},
		"SELECT [payload]", 10, func(int, bool) {
			reports++
			<-ctx.Done()
		})
	if snapshot != nil || !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("caller timeout lost at byte budget: snapshot=%+v err=%v", snapshot, err)
	}
	if reports != 1 {
		t.Fatalf("first-row progress reports=%d", reports)
	}
}

func TestRunQueryTextByteBudget(t *testing.T) {
	const column = "payload"
	exact := strings.Repeat("x", core.TextQueryByteLimit-len(column))
	for _, tt := range []struct {
		name      string
		value     string
		wantRows  int
		truncated bool
	}{
		{name: "exact byte budget", value: exact, wantRows: 1},
		{name: "one byte over", value: exact + "x", wantRows: 0, truncated: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			connector := &previewConnector{columns: []string{column}, types: []string{"nvarchar"}, values: [][]driver.Value{{tt.value}}}
			installQueryConnector(t, connector)
			reports := 0
			snapshot, err := New().RunQueryWithProgress(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [payload]", 10, func(int, bool) { reports++ })
			if err != nil {
				t.Fatal(err)
			}
			if reports != 1 || snapshot.ReadRows != tt.wantRows || snapshot.Truncated != tt.truncated || textSnapshotBytes(snapshot) > core.TextQueryByteLimit {
				t.Fatalf("byte boundary: reports=%d rows=%d bytes=%d truncated=%v notice=%q", reports, snapshot.ReadRows, textSnapshotBytes(snapshot), snapshot.Truncated, snapshot.Notice)
			}
			if tt.truncated && (!strings.Contains(snapshot.Notice, "总字节上限") || !strings.Contains(snapshot.Notice, "驱动解码") || !strings.Contains(snapshot.Notice, "未保留")) {
				t.Fatalf("missing materialization/budget notice: %q", snapshot.Notice)
			}
		})
	}
}

func TestRunQueryByteBudgetKeepsEarlierRowsAndProgress(t *testing.T) {
	connector := &previewConnector{columns: []string{"id", "payload"}, types: []string{"bigint", "nvarchar"},
		values: [][]driver.Value{{int64(1), strings.Repeat("中", 8)}, {int64(2), strings.Repeat("x", core.TextQueryByteLimit)}}}
	installQueryConnector(t, connector)
	reports := 0
	snapshot, err := New().RunQueryWithProgress(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id], [payload]", 10, func(int, bool) { reports++ })
	if err != nil {
		t.Fatal(err)
	}
	if reports != 1 || snapshot.ReadRows != 1 || len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != "1" || !snapshot.Truncated {
		t.Fatalf("earlier rows/progress changed: reports=%d snapshot=%+v", reports, snapshot)
	}
	if !utf8.ValidString(snapshot.Rows[0][1].Text) || textSnapshotBytes(snapshot) > core.TextQueryByteLimit {
		t.Fatalf("retained Unicode row exceeded budget: %+v", snapshot.Rows)
	}
}

func TestRunQueryRejectsOversizedColumnHeaders(t *testing.T) {
	connector := &previewConnector{columns: []string{strings.Repeat("x", core.TextQueryByteLimit+1)}, types: []string{"nvarchar"},
		values: [][]driver.Value{{"value"}}}
	installQueryConnector(t, connector)
	if _, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [payload]", 10); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("oversized result headers: %v", err)
	}
}

func TestRunQueryBinaryPreviewReportsTruncation(t *testing.T) {
	medium := binaryCell(make([]byte, maxPreviewBytes))
	if len(medium.Value.([]byte)) != maxPreviewBytes || len(medium.Text) != 2+2*maxPreviewBytes {
		t.Fatalf("medium binary preview changed native/display value: %+v", medium)
	}
	raw := make([]byte, maxPreviewBytes+1)
	connector := &previewConnector{columns: []string{"raw"}, types: []string{"varbinary"}, values: [][]driver.Value{{raw}}}
	installQueryConnector(t, connector)
	snapshot, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [raw]", 10)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ReadRows != 1 || !snapshot.Truncated || !strings.Contains(snapshot.Notice, "二进制字段") || !strings.Contains(snapshot.Rows[0][0].Text, "字节") {
		t.Fatalf("binary preview truncation changed: %+v", snapshot)
	}
	if retained := len(snapshot.Rows[0][0].Value.([]byte)); retained != binaryPreviewBytes {
		t.Fatalf("binary snapshot retained %d native bytes, want %d", retained, binaryPreviewBytes)
	}
}

func TestRunQueryFieldTruncationDoesNotStopReading(t *testing.T) {
	connector := &previewConnector{columns: []string{"raw"}, types: []string{"varbinary"},
		values: [][]driver.Value{{make([]byte, maxPreviewBytes+1)}, {[]byte{0x01}}}}
	installQueryConnector(t, connector)
	reports := 0
	snapshot, err := New().RunQueryWithProgress(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"},
		"SELECT [raw]", 10, func(int, bool) { reports++ })
	if err != nil {
		t.Fatal(err)
	}
	if reports != 1 || snapshot.ReadRows != 2 || len(snapshot.Rows) != 2 || !snapshot.Truncated {
		t.Fatalf("field truncation stopped reading: reports=%d snapshot=%+v", reports, snapshot)
	}
	if !strings.Contains(snapshot.Notice, "二进制字段") || strings.Contains(snapshot.Notice, "行数上限") || strings.Contains(snapshot.Notice, "总字节上限") {
		t.Fatalf("field truncation reported a stop reason: %q", snapshot.Notice)
	}
}

func TestRunQueryPreservesTypesNullEmptyAndColumnOrder(t *testing.T) {
	zone := time.FixedZone("UTC+08", 8*60*60)
	columns := []string{"big", "amount", "nullable", "empty", "local_time", "offset_time", "flag", "text", "raw", "unknown"}
	types := []string{"bigint", "decimal", "nvarchar", "nvarchar", "datetime2", "datetimeoffset", "bit", "nvarchar", "varbinary", "unknown"}
	raw := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	unknown := []byte{0xFF, 0x00}
	connector := &previewConnector{columns: columns, types: types, values: [][]driver.Value{{
		int64(9223372036854775807), []byte("12345678901234567890.123456789"), nil, "",
		time.Date(2026, 11, 27, 1, 2, 3, 123456700, time.UTC), time.Date(2026, 11, 27, 1, 2, 3, 0, zone),
		true, "中文", raw, unknown,
	}}}
	installQueryConnector(t, connector)
	snapshot, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [big], [amount], [nullable], [empty], [local_time], [offset_time], [flag], [text], [raw], [unknown]", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Columns) != len(columns) || len(snapshot.Rows) != 1 || len(snapshot.Rows[0]) != len(columns) {
		t.Fatalf("column/row shape changed: %+v", snapshot)
	}
	for i := range columns {
		if snapshot.Columns[i].Name != columns[i] || snapshot.Columns[i].TypeName != strings.ToUpper(types[i]) {
			t.Fatalf("column %d order/type changed: %+v", i, snapshot.Columns[i])
		}
	}
	row := snapshot.Rows[0]
	if row[0].Value != int64(9223372036854775807) || row[0].Text != "9223372036854775807" {
		t.Fatalf("bigint precision: %+v", row[0])
	}
	if row[1].Value != "12345678901234567890.123456789" || row[1].Text != row[1].Value {
		t.Fatalf("decimal precision: %+v", row[1])
	}
	if row[2].Value != nil || row[2].Text != "" || row[3].Value != "" || row[3].Text != "" {
		t.Fatalf("NULL/empty distinction: %+v %+v", row[2], row[3])
	}
	if _, ok := row[4].Value.(time.Time); !ok || row[4].Text != "2026-11-27 01:02:03.1234567" {
		t.Fatalf("datetime2 precision: %+v", row[4])
	}
	if _, ok := row[5].Value.(time.Time); !ok || !strings.HasSuffix(row[5].Text, "+08:00") {
		t.Fatalf("datetimeoffset precision: %+v", row[5])
	}
	if row[6].Value != true || row[6].Text != "true" || row[7].Text != "中文" {
		t.Fatalf("bit/text mapping: %+v %+v %+v", row[6], row[7], row[8])
	}
	if string(row[8].Value.([]byte)) != string(raw) || row[8].Text != "0xDEADBEEF" {
		t.Fatalf("binary projection: %+v", row[8])
	}
	if string(row[9].Value.([]byte)) != string(unknown) || row[9].Text != "0xFF00" {
		t.Fatalf("unknown binary degradation: %+v", row[9])
	}
}
