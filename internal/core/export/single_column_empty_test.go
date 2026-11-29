package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core"
)

func TestSingleColumnEmptyFieldsRoundTrip(t *testing.T) {
	headers := []struct {
		name       string
		include    bool
		columnName string
	}{
		{name: "with-header", include: true, columnName: "value"},
		{name: "without-header", columnName: "value"},
		{name: "empty-header", include: true, columnName: ""},
	}
	for _, entry := range []string{"legacy", "frozen"} {
		for _, header := range headers {
			t.Run(entry+"/"+header.name, func(t *testing.T) {
				snapshot := &core.ResultSnapshot{
					Columns: []core.Column{{Name: header.columnName, TypeName: "text"}, {Name: "other", TypeName: "text"}, {Name: "third", TypeName: "text"}},
					Rows: []core.Row{
						{{Value: nil, Text: "ignored"}, {Value: "x", Text: "x"}, {Value: "x", Text: "x"}},
						{{Value: "", Text: ""}, {Value: "y", Text: "y"}, {Value: "y", Text: "y"}},
						{{Value: "ok", Text: "ok"}, {Value: "z", Text: "z"}, {Value: "z", Text: "z"}},
						{},
					},
				}
				request := Request{
					TargetPath: filepath.Join(t.TempDir(), "single-column.csv"), Snapshot: snapshot,
					Columns: []int{0}, IncludeHeader: header.include,
				}
				var preparation Preparation
				var err *core.Error
				var frozen *FrozenExport
				if entry == "frozen" {
					frozen, err = Freeze(request)
					if err == nil {
						preparation, err = frozen.Prepare()
					}
				} else {
					preparation, err = Prepare(request)
				}
				if err != nil {
					t.Fatal(err)
				}
				if preparation.Rows != 4 || !reflect.DeepEqual(preparation.Columns, []string{header.columnName}) || !hasProblem(preparation.Problems, "short-row") {
					t.Fatalf("preparation mismatch: %+v", preparation)
				}

				events := core.NewDispatcher()
				gotEvents := eventRecorder(events)
				svc := NewService(events)
				defer svc.Close()
				var id core.TransferID
				var startErr error
				if entry == "frozen" {
					id, startErr = svc.StartSyncFrozen(context.Background(), frozen)
				} else {
					id, startErr = svc.StartSync(context.Background(), request)
				}
				if startErr != nil {
					t.Fatal(startErr)
				}
				terminal := waitTerminalState(t, gotEvents, id)
				if terminal.State != "succeeded" {
					t.Fatalf("export terminal = %+v", terminal)
				}
				outcome := terminal.Payload.(*Outcome)
				data, readErr := os.ReadFile(request.TargetPath)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if len(data) < 3 || !bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
					t.Fatalf("missing UTF-8 BOM: %q", data)
				}
				reader := csv.NewReader(bytes.NewReader(data[3:]))
				reader.FieldsPerRecord = -1
				records, readErr := reader.ReadAll()
				if readErr != nil {
					t.Fatal(readErr)
				}
				want := [][]string{{""}, {""}, {"ok"}, {""}}
				headerRows := 0
				if header.include {
					want = append([][]string{{header.columnName}}, want...)
					headerRows = 1
				}
				if !reflect.DeepEqual(records, want) {
					t.Fatalf("CSV records = %q, want %q", records, want)
				}
				if preparation.Rows != 4 || outcome.RowsWritten != int64(preparation.Rows) || len(records)-headerRows != preparation.Rows {
					t.Fatalf("row mismatch: prep=%d outcome=%d read=%d", preparation.Rows, outcome.RowsWritten, len(records)-headerRows)
				}
				if preparation.EstimatedBytes != outcome.Bytes || outcome.Bytes != int64(len(data)) {
					t.Fatalf("byte mismatch: estimated=%d outcome=%d actual=%d", preparation.EstimatedBytes, outcome.Bytes, len(data))
				}
				wantBody := ""
				if header.include {
					if header.columnName == "" {
						wantBody += "\"\"\r\n"
					} else {
						wantBody += header.columnName + "\r\n"
					}
				}
				wantBody += "\"\"\r\n\"\"\r\nok\r\n\"\"\r\n"
				wantData := append([]byte{0xEF, 0xBB, 0xBF}, []byte(wantBody)...)
				if !bytes.Equal(data, wantData) {
					t.Fatalf("CSV bytes = %q, want %q", data, wantData)
				}
			})
		}
	}
}
