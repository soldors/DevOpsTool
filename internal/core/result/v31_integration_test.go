package result

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

func TestV31C31Integration(t *testing.T) {
	t.Run("C3243", func(t *testing.T) { testV31C3243(t) })
	t.Run("C3244", func(t *testing.T) { testV31C3244(t) })
	t.Run("C3245", func(t *testing.T) { testV31C3245(t) })
}

func testV31C3243(t *testing.T) {
	rows := make([][]string, 512)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("%d", (i*37)%1000), fmt.Sprintf("row-%04d", i)}
	}
	snapshot := buildSnapshot(rows, col("n", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0, Desc: true}, {Column: 1}}); err != nil {
		t.Fatal(err)
	}
	order := make([]int, view.Total())
	for i, row := range view.Rows() {
		order[i] = row.Index
	}
	path := filepath.Join(t.TempDir(), "cross-arch.csv")
	service := export.NewService(core.NewDispatcher())
	if _, err := service.StartSync(context.Background(), export.Request{
		TargetPath: path, Snapshot: snapshot, Order: order, IncludeHeader: true,
	}); err != nil {
		t.Fatal(err)
	}
	service.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 513 || records[1][1] != view.Rows()[0].Cells[1].Text {
		t.Fatalf("cross-architecture CSV rows=%d first=%q", len(records), records[1])
	}
	digest := v31OrderDigest(view)
	csvDigest := sha256.Sum256(data)
	const wantOrder = "c42a43d60390f20416967bcddbdb90c31c7d6c255d7c7292ddc81a4501b0b446"
	const wantCSV = "3e0b9a1e049aa0cae19a53b06ae62f78774ef9a3505c8e6d6d35f95bbcd4fd42"
	if digest != wantOrder || fmt.Sprintf("%x", csvDigest) != wantCSV {
		t.Fatalf("cross-architecture digest mismatch: order=%s csv=%x", digest, csvDigest)
	}
	t.Logf("arch=%s rows=%d order_sha256=%s csv_sha256=%x", runtime.GOARCH, len(records)-1, digest, csvDigest)
}

func testV31C3244(t *testing.T) {
	original := buildSnapshot([][]string{{"1", "old-a"}, {"2", "old-b"}, {"3", "old-c"}}, col("n", "int4"), col("label", "text"))
	request := export.Request{
		TargetPath: filepath.Join(t.TempDir(), "original.csv"), Snapshot: original,
		Order: []int{2, 0, 1}, IncludeHeader: true,
	}
	current := original
	replacement := buildSnapshot([][]string{{"9", "new-x"}, {"8", "new-y"}}, col("n", "int4"), col("label", "text"))
	current = replacement
	if current == original {
		t.Fatal("snapshot replacement failed")
	}
	service := export.NewService(core.NewDispatcher())
	if _, err := service.StartSync(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	service.Close()
	data, err := os.ReadFile(request.TargetPath)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"n", "label"}, {"3", "old-c"}, {"1", "old-a"}, {"2", "old-b"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("reader saw replacement snapshot: got=%q want=%q", records, want)
	}
	t.Logf("request_snapshot=original replacement_rows=2 exported_rows=3 labels=old-c,old-a,old-b")
}

func testV31C3245(t *testing.T) {
	snapshot := buildSnapshot([][]string{{"10", "Alpha"}, {"2", "beta"}, {"1", "ALPHA"}}, col("n", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 1, Op: OpContains, Value: "alpha"}}); err != nil {
		t.Fatal(err)
	}
	page := view.Page(0, 10)
	if len(page) != 2 || page[0].RowID != "r2" || page[1].RowID != "r0" {
		t.Fatalf("headless view result = %+v", page)
	}
	t.Logf("goos=%s cgo=disabled consumer=core.ResultSnapshot hwnd=none gdi=none rows=%d row_ids=r2,r0", runtime.GOOS, len(page))
}
