package export

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestDay27C8IndependentCSVProjections(t *testing.T) {
	t.Run("duplicate_columns", func(t *testing.T) {
		snapshot := snap([][]string{{"a", "1"}, {"b", "2"}}, core.Column{Name: "zero"}, core.Column{Name: "one"})
		data, outcome := c8Export(t, "duplicate", snapshot, []int{1, 0, 1}, true)
		c8AssertRecords(t, data, [][]string{{"one", "zero", "one"}, {"1", "a", "1"}, {"2", "b", "2"}})
		c8AssertOutcome(t, outcome, 2, len(data))
	})

	t.Run("empty_columns", func(t *testing.T) {
		snapshot := snap([][]string{{"a"}, {"b"}}, core.Column{Name: "zero"})
		data, outcome := c8Export(t, "empty-columns", snapshot, []int{}, true)
		if want := append([]byte{0xEF, 0xBB, 0xBF}, []byte("\r\n\r\n\r\n")...); !bytes.Equal(data, want) {
			t.Fatalf("empty-column bytes = %q, want %q", data, want)
		}
		if got := bytes.Count(data, []byte("\r\n")); got != 3 {
			t.Fatalf("empty-column CRLF records = %d, want 3", got)
		}
		records, err := c8ReadRecords(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(records) != 0 {
			t.Fatalf("encoding/csv unexpectedly returned zero-field records: %q", records)
		}
		c8AssertOutcome(t, outcome, 2, len(data))
	})

	t.Run("empty_data_header", func(t *testing.T) {
		snapshot := &core.ResultSnapshot{Columns: []core.Column{{Name: "名称"}}}
		data, outcome := c8Export(t, "empty-header", snapshot, nil, true)
		c8AssertRecords(t, data, [][]string{{"名称"}})
		c8AssertOutcome(t, outcome, 0, len(data))
	})

	t.Run("empty_data_no_header", func(t *testing.T) {
		snapshot := &core.ResultSnapshot{Columns: []core.Column{{Name: "名称"}}}
		data, outcome := c8Export(t, "empty-bom", snapshot, nil, false)
		if !bytes.Equal(data, []byte{0xEF, 0xBB, 0xBF}) {
			t.Fatalf("empty no-header bytes = %q", data)
		}
		c8AssertRecords(t, data, nil)
		c8AssertOutcome(t, outcome, 0, len(data))
	})

	t.Run("truncated_preview", func(t *testing.T) {
		rows := make([]core.Row, core.PreviewRowLimit)
		for i := range rows {
			rows[i] = core.Row{{Value: i, Text: fmt.Sprintf("行-%04d", i)}}
		}
		snapshot := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "值"}}, Rows: rows,
			ReadRows: core.PreviewRowLimit + 1, Truncated: true,
		}
		data, outcome := c8Export(t, "truncated", snapshot, nil, true)
		records, err := c8ReadRecords(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(records) != core.PreviewRowLimit+1 || records[1][0] != "行-0000" || records[core.PreviewRowLimit][0] != "行-9999" {
			t.Fatalf("truncated CSV row boundary = %d, first=%q last=%q", len(records), records[1], records[core.PreviewRowLimit])
		}
		c8AssertOutcome(t, outcome, int64(core.PreviewRowLimit), len(data))
	})

	t.Run("unicode_crlf_formula_null", func(t *testing.T) {
		snapshot := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "文本"}, {Name: "NULL"}, {Name: "空串"}},
			Rows: []core.Row{{
				{Value: "中文,引号\"\r\n下一行", Text: "中文,引号\"\r\n下一行"},
				{},
				{Value: "", Text: ""},
			}},
		}
		data, outcome := c8Export(t, "unicode", snapshot, nil, true)
		if !bytes.Contains(data, []byte("\"中文,引号\"\"\r\n下一行\"")) {
			t.Fatalf("embedded CRLF or quote encoding changed: %q", data)
		}
		c8AssertRecords(t, data, [][]string{{"文本", "NULL", "空串"}, {"中文,引号\"\n下一行", "", ""}})
		c8AssertOutcome(t, outcome, 1, len(data))

		formulaRows := [][]string{{"=1+1", "+2", "@3", "\tstart", "-9007199254740993", "-1e1000"}}
		formulaSnapshot := snap(formulaRows,
			core.Column{Name: "eq"}, core.Column{Name: "plus"}, core.Column{Name: "at"},
			core.Column{Name: "tab"}, core.Column{Name: "int"}, core.Column{Name: "exp"})
		formulaData, formulaOutcome := c8Export(t, "formula", formulaSnapshot, nil, true)
		c8AssertRecords(t, formulaData, [][]string{
			{"eq", "plus", "at", "tab", "int", "exp"},
			{"'=1+1", "'+2", "'@3", "'\tstart", "-9007199254740993", "-1e1000"},
		})
		c8AssertOutcome(t, formulaOutcome, 1, len(formulaData))
	})
}

func c8Export(t *testing.T, name string, snapshot *core.ResultSnapshot, columns []int, header bool) ([]byte, *Outcome) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".csv")
	svc, events := c9NewService()
	id, err := svc.StartSync(context.Background(), Request{
		TargetPath: path, Snapshot: snapshot, Columns: columns, IncludeHeader: header,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Close()
	ev := c9Terminal(t, events, id)
	if ev.State != "succeeded" {
		t.Fatalf("export terminal = %+v", ev)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("missing UTF-8 BOM")
	}
	if evidenceDir := os.Getenv("OPSTOOL_C8_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		if err := os.WriteFile(filepath.Join(evidenceDir, "c8-"+name+".csv.b64"), []byte(encoded+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return data, c9Outcome(t, ev)
}

func c8ReadRecords(data []byte) ([][]string, error) {
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	return reader.ReadAll()
}

func c8AssertRecords(t *testing.T, data []byte, want [][]string) {
	t.Helper()
	got, err := c8ReadRecords(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CSV records = %q, want %q", got, want)
	}
}

func c8AssertOutcome(t *testing.T, outcome *Outcome, rows int64, byteCount int) {
	t.Helper()
	if outcome.RowsWritten != rows || outcome.Bytes != int64(byteCount) {
		t.Fatalf("outcome = %+v, want rows=%d bytes=%d", outcome, rows, byteCount)
	}
	if strings.Contains(outcome.Path, ".part") {
		t.Fatalf("outcome path is temporary: %q", outcome.Path)
	}
}
