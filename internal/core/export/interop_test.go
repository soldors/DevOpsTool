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
	"testing"

	"opstool/internal/core"
)

func TestC10CSVIndependentReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "interop.csv")
	snapshot := &core.ResultSnapshot{
		Columns: []core.Column{
			{Name: "名称,列"}, {Name: "quote\"头"}, {Name: "line\n头"},
			{Name: "=header"}, {Name: "negative"}, {Name: "empty"}, {Name: "null"},
		},
		Rows: []core.Row{
			{
				{Value: "中文,值", Text: "中文,值"}, {Value: "引号\"", Text: "引号\""},
				{Value: "first\r\nsecond", Text: "first\r\nsecond"}, {Value: "=1+1", Text: "=1+1"},
				{Value: "-9007199254740993", Text: "-9007199254740993"}, {Value: "", Text: ""}, {},
			},
			{
				{Value: "bare\nnewline", Text: "bare\nnewline"}, {Value: "bare\rcarriage", Text: "bare\rcarriage"},
				{Value: "+SUM(A1:A2)", Text: "+SUM(A1:A2)"}, {Value: "@cmd", Text: "@cmd"},
				{Value: "-0.10000000000000001", Text: "-0.10000000000000001"}, {Value: "\tstart", Text: "\tstart"},
				{Value: "-1e1000", Text: "-1e1000"},
			},
			{
				{Value: "  = spaced", Text: "  = spaced"}, {Value: "-1/2", Text: "-1/2"},
				{Value: "-abc", Text: "-abc"}, {Value: "\rleading", Text: "\rleading"},
				{Value: "\nleading", Text: "\nleading"}, {Value: " leading space", Text: " leading space"}, {},
			},
		},
	}
	svc := NewService(core.NewDispatcher())
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if evidenceDir := os.Getenv("OPSTOOL_C10_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		if err := os.WriteFile(filepath.Join(evidenceDir, "c10-interop.csv.b64"), []byte(encoded+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("missing UTF-8 BOM")
	}
	if !bytes.Contains(data, []byte("\r\n")) || !bytes.Contains(data, []byte("\"first\r\nsecond\"")) || !bytes.Contains(data, []byte("\"bare\nnewline\"")) {
		t.Fatal("CRLF record delimiter or quoted embedded newline missing")
	}
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		// csv.Reader normalizes embedded CRLF; the raw-byte assertion above preserves it.
		{"名称,列", "quote\"头", "line\n头", "'=header", "negative", "empty", "null"},
		{"中文,值", "引号\"", "first\nsecond", "'=1+1", "-9007199254740993", "", ""},
		{"bare\nnewline", "bare\rcarriage", "'+SUM(A1:A2)", "'@cmd", "-0.10000000000000001", "'\tstart", "-1e1000"},
		{"'  = spaced", "'-1/2", "'-abc", "'\rleading", "'\nleading", " leading space", ""},
	}
	if evidenceDir := os.Getenv("OPSTOOL_C10_EVIDENCE_DIR"); evidenceDir != "" {
		summary := fmt.Sprintf("records=%q\nwant=%q\nnull_and_empty=both empty fields\n", records, want)
		if err := os.WriteFile(filepath.Join(evidenceDir, "c10-readback.txt"), []byte(summary), 0o600); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(records, want) {
			before, err := os.ReadFile(filepath.Join(evidenceDir, "c10-interop.csv.b64"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(evidenceDir, "c10-before-failure.csv.b64"), before, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("independent CSV readback = %q, want %q", records, want)
	}
}

func TestC10FormulaGuardAndNegativeOriginals(t *testing.T) {
	cases := []struct{ input, want string }{
		{"=1+1", "'=1+1"},
		{"+SUM(A1:A2)", "'+SUM(A1:A2)"},
		{"@cmd", "'@cmd"},
		{"\t=1", "'\t=1"},
		{"\r=1", "'\r=1"},
		{"\n=1", "'\n=1"},
		{"  =1", "'  =1"},
		{"-5", "-5"},
		{"-9007199254740993", "-9007199254740993"},
		{"-0.10000000000000001", "-0.10000000000000001"},
		{"-1e3", "-1e3"},
		{"-1e1000", "-1e1000"},
		{" -1e1000", " -1e1000"},
		{"-.5", "-.5"},
		{"-5.", "-5."},
		{"-1e+1000", "-1e+1000"},
		{"-1e", "'-1e"},
		{"-1e+", "'-1e+"},
		{"--1", "'--1"},
		{"-1/2", "'-1/2"},
		{"-abc", "'-abc"},
		{"", ""},
		{" ", " "},
		{"1e1000", "1e1000"},
	}
	for _, tc := range cases {
		if got := formulaGuard(tc.input); got != tc.want {
			t.Errorf("formulaGuard(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestC10NullAndEmptyRemainIndistinguishable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "null-empty.csv")
	snapshot := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "null"}, {Name: "empty"}, {Name: "literal"}},
		Rows:    []core.Row{{{}, {Value: "", Text: ""}, {Value: "NULL", Text: "NULL"}}},
	}
	svc := NewService(core.NewDispatcher())
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"null", "empty", "literal"}, {"", "", "NULL"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("NULL/empty readback = %q, want %q", records, want)
	}
}
