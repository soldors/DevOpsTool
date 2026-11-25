package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV31C31Export(t *testing.T) {
	t.Run("C3251", func(t *testing.T) { testV31C3251(t) })
	t.Run("C3252", func(t *testing.T) { testV31C3252(t) })
	t.Run("C3253", func(t *testing.T) { testV31C3253(t) })
	t.Run("C3254", func(t *testing.T) { testV31C3254(t) })
	t.Run("C3255", func(t *testing.T) { testV31C3255(t) })
	t.Run("C3256", func(t *testing.T) { testV31C3256(t) })
	t.Run("C3257", func(t *testing.T) { testV31C3257(t) })
	t.Run("C3258", func(t *testing.T) { testV31C3258(t) })
	t.Run("C3259", func(t *testing.T) { testV31C3259(t) })
	t.Run("C3260", func(t *testing.T) { testV31C3260(t) })
}

func testV31C3251(t *testing.T) {
	snapshot := snap([][]string{{"甲", "1"}, {"乙", "2"}}, core.Column{Name: "名称"}, core.Column{Name: "值"})
	data, outcome := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "bom.csv"), Snapshot: snapshot, IncludeHeader: true})
	if !bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) || !bytes.HasPrefix(data[3:], []byte("名称,值\r\n")) {
		t.Fatalf("BOM/first row = %q", data)
	}
	records := v31ReadCSV(t, data)
	want := [][]string{{"名称", "值"}, {"甲", "1"}, {"乙", "2"}}
	if !reflect.DeepEqual(records, want) || outcome.RowsWritten != 2 || outcome.Bytes != int64(len(data)) {
		t.Fatalf("records=%q outcome=%+v", records, outcome)
	}
	t.Logf("bom=EFBBBF first_row=名称,值 CRLF=true rows=2 bytes=%d", len(data))
}

func testV31C3252(t *testing.T) {
	snapshot := snap([][]string{{"a\nb", "c\r\nd"}, {"plain", "x"}}, core.Column{Name: "lf"}, core.Column{Name: "crlf"})
	data, _ := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "newlines.csv"), Snapshot: snapshot, IncludeHeader: true})
	if !bytes.Contains(data, []byte("\"a\nb\",\"c\r\nd\"\r\n")) {
		t.Fatalf("embedded newline bytes = %q", data)
	}
	records := v31ReadCSV(t, data)
	want := [][]string{{"lf", "crlf"}, {"a\nb", "c\nd"}, {"plain", "x"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("newline readback = %q, want %q", records, want)
	}
	t.Logf("record_delimiter=CRLF embedded_LF=preserved embedded_CRLF=raw_preserved reader_normalizes=LF")
}

func testV31C3253(t *testing.T) {
	snapshot := snap([][]string{{"中文", "😀", "引号\"x", "逗号,值"}}, core.Column{Name: "中文"}, core.Column{Name: "补充"}, core.Column{Name: "引号"}, core.Column{Name: "逗号"})
	data, _ := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "unicode.csv"), Snapshot: snapshot, IncludeHeader: true})
	records := v31ReadCSV(t, data)
	want := [][]string{{"中文", "补充", "引号", "逗号"}, {"中文", "😀", "引号\"x", "逗号,值"}}
	if !reflect.DeepEqual(records, want) || !bytes.Contains(data, []byte("\"引号\"\"x\"")) || !bytes.Contains(data, []byte("\"逗号,值\"")) {
		t.Fatalf("unicode/quote readback = %q data=%q", records, data)
	}
	t.Logf("chinese=中文 supplementary=😀 quote_doubled=true comma_quoted=true")
}

func testV31C3254(t *testing.T) {
	snapshot := snap([][]string{{"\x00NULL", ""}, {"", "\x00NULL"}}, core.Column{Name: "a"}, core.Column{Name: "b"})
	before := append([]core.Row(nil), snapshot.Rows...)
	data, _ := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "null-empty.csv"), Snapshot: snapshot, IncludeHeader: true})
	records := v31ReadCSV(t, data)
	want := [][]string{{"a", "b"}, {"", ""}, {"", ""}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("NULL/empty CSV = %q", records)
	}
	if snapshot.Rows[0][0].Value != nil || snapshot.Rows[0][1].Value == nil || snapshot.Rows[1][0].Value == nil || snapshot.Rows[1][1].Value != nil {
		t.Fatalf("snapshot NULL/empty distinction changed: %+v", snapshot.Rows)
	}
	if !reflect.DeepEqual(snapshot.Rows, before) {
		t.Fatal("export mutated snapshot")
	}
	t.Logf("csv_null_and_empty=both_empty_fields snapshot_distinction=preserved rows=2")
}

func testV31C3255(t *testing.T) {
	snapshot := snap([][]string{{"a", "1"}, {"b", "2"}}, core.Column{Name: "name"}, core.Column{Name: "n"})
	data, outcome := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "no-header.csv"), Snapshot: snapshot, IncludeHeader: false})
	if !bytes.HasPrefix(data[3:], []byte("a,1\r\nb,2\r\n")) {
		t.Fatalf("headerless bytes = %q", data)
	}
	records := v31ReadCSV(t, data)
	want := [][]string{{"a", "1"}, {"b", "2"}}
	if !reflect.DeepEqual(records, want) || outcome.RowsWritten != 2 {
		t.Fatalf("headerless records=%q outcome=%+v", records, outcome)
	}
	t.Logf("header=false first_record=a,1 records=2 independent_reader=true")
}

func testV31C3256(t *testing.T) {
	snapshot := snap([][]string{{"", "", ""}, {"a", "", "c"}, {"", "b", ""}}, core.Column{Name: "a"}, core.Column{Name: "b"}, core.Column{Name: "c"})
	data, _ := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "empty-fields.csv"), Snapshot: snapshot, IncludeHeader: true})
	records := v31ReadCSV(t, data)
	if len(records) != 4 {
		t.Fatalf("record count = %d", len(records))
	}
	empty := 0
	for i, record := range records {
		if len(record) != 3 {
			t.Fatalf("record %d field count = %d", i, len(record))
		}
		for _, field := range record {
			if field == "" {
				empty++
			}
		}
	}
	if empty != 6 {
		t.Fatalf("empty data fields = %d, want 6", empty)
	}
	t.Logf("records=4 fields_per_record=3 empty_data_fields=6 standard_reader=true")
}

func testV31C3257(t *testing.T) {
	snapshot := snap([][]string{{"a", "1"}, {"b", "2"}}, core.Column{Name: "name"}, core.Column{Name: "n"})
	data, outcome := v31ExportSync(t, Request{
		TargetPath: filepath.Join(t.TempDir(), "empty-projection.csv"), Snapshot: snapshot,
		Order: allOrder(snapshot), Columns: []int{}, IncludeHeader: true,
	})
	if got, want := string(data[3:]), "\r\n\r\n\r\n"; got != want {
		t.Fatalf("empty projection bytes = %q, want %q", got, want)
	}
	if outcome.RowsWritten != 2 || outcome.Bytes != int64(len(data)) {
		t.Fatalf("empty projection outcome = %+v", outcome)
	}
	t.Logf("columns=0 raw_records=3 CRLF_records=3 outcome_rows=2 bytes=%d", len(data))
}

func testV31C3258(t *testing.T) {
	snapshot := snap([][]string{{"a0", "b0", "c0"}, {"a1", "b1", "c1"}},
		core.Column{Name: "dup"}, core.Column{Name: "dup"}, core.Column{Name: "tail"})
	data, _ := v31ExportSync(t, Request{
		TargetPath: filepath.Join(t.TempDir(), "duplicate-columns.csv"), Snapshot: snapshot,
		Order: []int{1, 0}, Columns: []int{2, 0, 2, 1}, IncludeHeader: true,
	})
	records := v31ReadCSV(t, data)
	want := [][]string{{"tail", "dup", "tail", "dup"}, {"c1", "a1", "c1", "b1"}, {"c0", "a0", "c0", "b0"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("duplicate/reordered projection = %q, want %q", records, want)
	}
	t.Logf("column_positions=2,0,2,1 row_order=1,0 duplicate_names=positional true")
}

func testV31C3259(t *testing.T) {
	values := []string{"=1", "+SUM(A1:A2)", "@cmd", "\t=1", "  =1", "-5", "-1e1000", "-abc", "-1/2", "plain"}
	want := []string{"'=1", "'+SUM(A1:A2)", "'@cmd", "'\t=1", "'  =1", "-5", "-1e1000", "'-abc", "'-1/2", "plain"}
	rows := make([][]string, len(values))
	for i, value := range values {
		rows[i] = []string{value}
	}
	snapshot := snap(rows, core.Column{Name: "value"})
	data, _ := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "formula.csv"), Snapshot: snapshot, IncludeHeader: true})
	records := v31ReadCSV(t, data)
	if len(records) != len(values)+1 {
		t.Fatalf("formula records = %d", len(records))
	}
	for i, expected := range want {
		if records[i+1][0] != expected {
			t.Fatalf("formula row %d = %q, want %q", i, records[i+1][0], expected)
		}
	}
	t.Logf("formula_samples=%d dangerous_prefixes=guarded negative_decimal=preserved invalid_negative_text=guarded", len(values))
}

func testV31C3260(t *testing.T) {
	values := []string{"-0", "-5", "-9007199254740993", "-0.10000000000000001", "-1e1000", "+5", "+1.20", "1e+3", " -1e1000"}
	want := []string{"-0", "-5", "-9007199254740993", "-0.10000000000000001", "-1e1000", "'+5", "'+1.20", "1e+3", " -1e1000"}
	rows := make([][]string, len(values))
	for i, value := range values {
		rows[i] = []string{value}
	}
	snapshot := snap(rows, core.Column{Name: "signed"})
	data, _ := v31ExportSync(t, Request{TargetPath: filepath.Join(t.TempDir(), "signed.csv"), Snapshot: snapshot, IncludeHeader: true})
	records := v31ReadCSV(t, data)
	for i, expected := range want {
		if records[i+1][0] != expected {
			t.Fatalf("signed row %d = %q, want %q", i, records[i+1][0], expected)
		}
	}
	t.Logf("negative_numeric=original positive_plus=formula_guarded leading_space_negative=original samples=%d", len(values))
}

func v31ExportSync(t *testing.T, request Request) ([]byte, *Outcome) {
	t.Helper()
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 1)
	events.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && isTerminalExport(event.State) {
			terminal <- event
		}
	})
	service := NewService(events)
	id, err := service.StartSync(context.Background(), request)
	if err != nil {
		service.Close()
		t.Fatal(err)
	}
	var event core.Event
	select {
	case event = <-terminal:
	case <-time.After(5 * time.Second):
		service.Close()
		t.Fatal("terminal event timeout")
	}
	service.Close()
	if event.ID != string(id) || event.State != "succeeded" {
		t.Fatalf("terminal = %+v", event)
	}
	outcome, ok := event.Payload.(*Outcome)
	if !ok {
		t.Fatalf("outcome type = %T", event.Payload)
	}
	data, err := os.ReadFile(request.TargetPath)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Bytes != int64(len(data)) {
		t.Fatalf("outcome bytes = %d, file = %d", outcome.Bytes, len(data))
	}
	return data, outcome
}

func v31ReadCSV(t *testing.T, data []byte) [][]string {
	t.Helper()
	if !bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("missing UTF-8 BOM")
	}
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}
