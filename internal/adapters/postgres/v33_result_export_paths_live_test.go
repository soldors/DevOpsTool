//go:build live && windows

package postgres

import (
	"bytes"
	"context"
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

func TestV33C3571ResultExportPaths(t *testing.T) {
	pg := newV33PG(t, 16)
	v33SeedExportPath(t, pg)
	snapshot := v33ExecutionSnapshot(t, pg, `SELECT * FROM export_path ORDER BY id`)
	t.Run("C3571", func(t *testing.T) {
		view := result.New(snapshot)
		if err := view.Filter([]result.Filter{{Column: 1, Op: result.OpEq, Value: "keep"}}); err != nil {
			t.Fatal(err)
		}
		page := view.Page(0, 7)
		projection := []int{0, 1, 2, 3, 63}
		path := filepath.Join(t.TempDir(), "wide-filter.csv")
		data, outcome := v33ExportView(t, snapshot, page, path, projection)
		if outcome.RowsWritten != int64(len(page)) || view.Snapshot() != snapshot {
			t.Fatalf("export did not reuse the filtered snapshot: outcome=%+v", outcome)
		}
		records := v33ReadCSV(t, data)
		want := v33ProjectedRecords(t, snapshot, page, projection)
		if !reflect.DeepEqual(records, want) {
			t.Fatalf("wide filtered CSV mismatch: got=%q want=%q", records, want)
		}
	})
	t.Run("C3572", func(t *testing.T) {
		view := result.New(snapshot)
		if err := view.Filter([]result.Filter{
			{Column: 0, Op: result.OpGe, Value: "9007199254740992"},
			{Column: 0, Op: result.OpLe, Value: "9007199254740996"},
		}); err != nil {
			t.Fatal(err)
		}
		if err := view.Sort([]result.SortKey{{Column: 2}}); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "precise-sort.csv")
		data, _ := v33ExportView(t, snapshot, view.Rows(), path, []int{0, 2})
		records := v33ReadCSV(t, data)
		wantIDs := []string{"9007199254740992", "9007199254740996", "9007199254740993", "9007199254740994", "9007199254740995"}
		gotIDs := make([]string, len(records)-1)
		for i := range gotIDs {
			gotIDs[i] = records[i+1][0]
		}
		if !reflect.DeepEqual(gotIDs, wantIDs) || records[3][1] == records[4][1] {
			t.Fatalf("precise CSV order ids=%v records=%q", gotIDs, records)
		}
	})
	t.Run("C3573", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "cancel.csv")
		old := []byte("old-target\r\n")
		if err := os.WriteFile(path, old, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		service, stream := v33ExportService()
		_, err := service.StartSync(ctx, export.Request{TargetPath: path, Snapshot: snapshot, Columns: []int{0, 1}, IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("file cancellation error = %v", err)
		}
		terminal := v33ExportTerminal(t, stream)
		if terminal.State != "canceled" || terminal.Err == nil || terminal.Err.Kind != core.ErrCanceled {
			t.Fatalf("file cancellation terminal = %+v", terminal)
		}
		v33AssertOldExport(t, path, old)
	})
	t.Run("C3574", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "preserved.csv")
		old := []byte("prior-successful-export\r\n")
		if err := os.WriteFile(path, old, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		service := export.NewService(core.NewDispatcher())
		if _, err := service.StartSync(ctx, export.Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("preservation cancellation = %v", err)
		}
		service.Close()
		v33AssertOldExport(t, path, old)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != "preserved.csv" {
			t.Fatalf("temporary file was not cleaned: %+v", entries)
		}
	})
	t.Run("C3575", func(t *testing.T) {
		later := v33ExecutionSnapshot(t, pg, `SELECT 97 AS later_id`)
		if later.RunID == snapshot.RunID || later.SQL == snapshot.SQL || len(snapshot.Rows) != 128 {
			t.Fatalf("later task identity or prior snapshot changed: later=%+v prior_rows=%d", later, len(snapshot.Rows))
		}
		if len(later.Rows) != 1 || later.Rows[0][0].Text != "97" {
			t.Fatalf("later task result = %+v", later.Rows)
		}
	})
}

func v33SeedExportPath(t *testing.T, pg *v33PG) {
	t.Helper()
	columns := []string{"id bigint", "label text", "amount numeric", "payload text"}
	for i := 4; i < 64; i++ {
		columns = append(columns, fmt.Sprintf("c%02d text", i))
	}
	pg.exec(t, `CREATE TABLE export_path (`+joinV33SQL(columns)+`)`)
	pg.exec(t, `GRANT SELECT ON export_path TO v33_ro`)
	amounts := []string{"0.10000000000000001", "9007199254740993.0000000001", "1e1000", "2e1000", "10"}
	for i := 0; i < 128; i++ {
		label := "drop"
		if i%2 == 0 {
			label = "keep"
		}
		amount := fmt.Sprintf("%d.0000000000", i)
		if i < len(amounts) {
			amount = amounts[i]
		}
		payload := fmt.Sprintf("值-%03d", i)
		if i == 0 {
			payload = `=formula,"quoted"`
		}
		args := []any{int64(9007199254740992) + int64(i), label, amount, payload}
		for col := 4; col < 64; col++ {
			args = append(args, fmt.Sprintf("c%02d-r%03d", col, i))
		}
		if _, err := pg.conn.Exec(context.Background(), `INSERT INTO export_path VALUES (`+v33Placeholders(len(args))+`)`, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func joinV33SQL(values []string) string {
	var out string
	for i, value := range values {
		if i > 0 {
			out += ","
		}
		out += value
	}
	return out
}

func v33Placeholders(count int) string {
	var out string
	for i := 1; i <= count; i++ {
		if i > 1 {
			out += ","
		}
		out += fmt.Sprintf("$%d", i)
	}
	return out
}

func v33ExecutionSnapshot(t *testing.T, pg *v33PG, sql string) *core.ResultSnapshot {
	t.Helper()
	target, secrets := pg.target()
	target.CredentialRef = "credential-result-export"
	service := exec.NewService(core.NewDispatcher(), v33StaticResolver{secrets: secrets})
	service.RegisterRunner(core.DriverPostgres, New())
	result, err := service.Run(context.Background(), exec.Request{SessionID: "session-result-export", Generation: 1, Target: target, SQL: sql, Preview: 1000})
	if err != nil {
		t.Fatal(err)
	}
	return result.Snapshot
}

func v33ExportView(t *testing.T, snapshot *core.ResultSnapshot, rows []result.PageRow, path string, columns []int) ([]byte, export.Outcome) {
	t.Helper()
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	service, stream := v33ExportService()
	id, err := service.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot, Order: order, Columns: columns, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	service.Close()
	terminal := v33ExportTerminal(t, stream)
	if terminal.ID != string(id) || terminal.State != "succeeded" {
		t.Fatalf("export terminal = %+v", terminal)
	}
	outcome, ok := terminal.Payload.(*export.Outcome)
	if !ok {
		t.Fatalf("export payload = %+v", terminal.Payload)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Bytes != int64(len(data)) {
		t.Fatalf("outcome bytes=%d file bytes=%d", outcome.Bytes, len(data))
	}
	return data, *outcome
}

func v33ExportService() (*export.Service, <-chan core.Event) {
	dispatcher := core.NewDispatcher()
	stream := make(chan core.Event, 256)
	dispatcher.Subscribe(func(ev core.Event) { stream <- ev })
	return export.NewService(dispatcher), stream
}

func v33ExportTerminal(t *testing.T, stream <-chan core.Event) core.Event {
	t.Helper()
	for {
		select {
		case ev := <-stream:
			if ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled" {
				return ev
			}
		case <-time.After(5 * time.Second):
			t.Fatal("missing export terminal event")
		}
	}
}

func v33ReadCSV(t *testing.T, data []byte) [][]string {
	t.Helper()
	if len(data) < 3 || !bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("CSV is missing UTF-8 BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func v33ProjectedRecords(t *testing.T, snapshot *core.ResultSnapshot, rows []result.PageRow, columns []int) [][]string {
	t.Helper()
	records := make([][]string, 1, len(rows)+1)
	header := make([]string, len(columns))
	for i, col := range columns {
		header[i] = snapshot.Columns[col].Name
	}
	records[0] = header
	for _, row := range rows {
		record := make([]string, len(columns))
		for i, col := range columns {
			text := row.Cells[col].Text
			if strings.HasPrefix(text, "=") || strings.HasPrefix(text, "+") || strings.HasPrefix(text, "@") || strings.HasPrefix(text, "\t") {
				text = "'" + text
			}
			record[i] = text
		}
		records = append(records, record)
	}
	return records
}

func v33AssertOldExport(t *testing.T, path string, old []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, old) {
		t.Fatalf("old export changed: got=%q want=%q", got, old)
	}
}
