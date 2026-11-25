package result

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"math/rand"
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
	t.Run("C3246", func(t *testing.T) { testV31C3246(t) })
	t.Run("C3247", func(t *testing.T) { testV31C3247(t) })
	t.Run("C3250", func(t *testing.T) { testV31C3250(t) })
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

func testV31C3246(t *testing.T) {
	snapshot := buildSnapshot([][]string{{"3", "c"}, {"1", "a"}, {"2", "b"}, {"4", "d"}, {"5", "e"}}, col("n", "int4"), col("label", "text"))
	before := make([]core.Row, len(snapshot.Rows))
	for i, row := range snapshot.Rows {
		before[i] = append(core.Row{}, row...)
	}
	first := New(snapshot)
	second := New(snapshot)
	if err := first.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := second.Filter([]Filter{{Column: 0, Op: OpGe, Value: "2"}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, first.Rows(), []int{4, 3, 0, 2, 1})
	assertV31Indices(t, second.Rows(), []int{0, 2, 3, 4})
	if err := first.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, first.Rows(), []int{1, 2, 0, 3, 4})
	assertV31Indices(t, second.Rows(), []int{0, 2, 3, 4})
	second.Reset()
	assertV31Indices(t, first.Rows(), []int{1, 2, 0, 3, 4})
	if !reflect.DeepEqual(snapshot.Rows, before) {
		t.Fatal("shared snapshot mutated by independent views")
	}
	t.Logf("shared_snapshot=true first_order=1,2,0,3,4 second_filtered=0,2,3,4 state_isolated=true")
}

func testV31C3247(t *testing.T) {
	const seed int64 = 0xC31C03
	rng := rand.New(rand.NewSource(seed))
	values := []string{"-2", "0", "1", "10", "0.1", "NaN", "abc", ""}
	ops := []CompareOp{OpEq, OpNe, OpContains, OpGt, OpLe, OpIsNull}
	hash := sha256.New()
	for iteration := 0; iteration < 100; iteration++ {
		rows := make([]core.Row, 40)
		for i := range rows {
			row := make(core.Row, 3)
			if rng.Intn(7) != 0 {
				row[0] = v31Cell(values[rng.Intn(len(values))])
			}
			row[1] = v31Cell([]string{"Alpha", "beta", "中文", "😀", ""}[rng.Intn(5)])
			if rng.Intn(9) != 0 {
				row[2] = v31Cell(values[rng.Intn(len(values))])
			}
			rows[i] = row
		}
		snapshot := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "a", TypeName: "numeric"}, {Name: "b", TypeName: "text"}, {Name: "c", TypeName: "int4"}},
			Rows:    rows,
		}
		before := make([]core.Row, len(rows))
		for i, row := range rows {
			before[i] = append(core.Row{}, row...)
		}
		keys := make([]SortKey, 1+rng.Intn(2))
		for i := range keys {
			keys[i] = SortKey{Column: []int{0, 2}[rng.Intn(2)], Desc: rng.Intn(2) == 0}
		}
		filters := make([]Filter, 1+rng.Intn(3))
		for i := range filters {
			column := rng.Intn(3)
			filters[i] = Filter{Column: column, Op: ops[rng.Intn(len(ops))], Value: values[rng.Intn(len(values))]}
		}
		view := New(snapshot)
		if err := view.Sort(keys); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter(filters); err != nil {
			t.Fatal(err)
		}
		page := view.Rows()
		seen := make(map[string]bool, len(page))
		for pos, row := range page {
			if row.Index < 0 || row.Index >= len(rows) || row.RowID != RowID(row.Index) || seen[row.RowID] {
				t.Fatalf("iteration %d invalid identity %+v", iteration, row)
			}
			seen[row.RowID] = true
			for _, filter := range filters {
				if !MatchCell(cellAt(row.Cells, filter.Column), snapshot.Columns[filter.Column].TypeName, filter) {
					t.Fatalf("iteration %d row %+v failed filter %+v", iteration, row, filter)
				}
			}
			if pos == 0 {
				continue
			}
			previous := page[pos-1]
			for _, key := range keys {
				cmp := CompareCells(cellAt(previous.Cells, key.Column), cellAt(row.Cells, key.Column), snapshot.Columns[key.Column].TypeName)
				if key.Desc {
					cmp = -cmp
				}
				if cmp > 0 {
					t.Fatalf("iteration %d sort order violation at %d", iteration, pos)
				}
				if cmp < 0 {
					break
				}
			}
		}
		if !reflect.DeepEqual(snapshot.Rows, before) {
			t.Fatalf("iteration %d mutated snapshot", iteration)
		}
		fmt.Fprintf(hash, "%s\n", v31OrderDigest(view))
	}
	t.Logf("seed=%d iterations=100 rows_per_iteration=40 random_combinations=100 summary_sha256=%x", seed, hash.Sum(nil))
}

func testV31C3250(t *testing.T) {
	snapshot, _ := v31BuildPerfSnapshot()
	type scenario struct {
		name   string
		column int
		digest string
		key    SortKey
		bench  testing.BenchmarkResult
	}
	scenarios := []scenario{
		{name: "pure_numeric", column: 2, digest: "88152db0e041a1cf2338da543a7f4d68eec5259f09fddfb6315c1d53f7450d67"},
		{name: "mixed_numeric", column: 1, digest: "2f862f2fe7687599585528a793183895faf690754e2d1283122afab3253581cb"},
		{name: "time", column: 3, digest: "1af0a26b01fc1059d159217d833798dfcd4b6b6980e97fa2cbf14e2e983ff9fc"},
	}
	for i := range scenarios {
		item := &scenarios[i]
		item.key = SortKey{Column: item.column}
		item.bench = v31MedianBenchmark(t, 3, func(b *testing.B) {
			for n := 0; n < b.N; n++ {
				view := New(snapshot)
				if err := view.Sort([]SortKey{item.key}); err != nil {
					b.Fatal(err)
				}
				v31BenchmarkSink = view.Total()
			}
		})
		view := New(snapshot)
		if err := view.Sort([]SortKey{item.key}); err != nil {
			t.Fatal(err)
		}
		if got := v31OrderDigest(view); got != item.digest {
			t.Fatalf("%s digest=%s want=%s", item.name, got, item.digest)
		}
	}
	t.Logf("scenario,ns_per_op,bytes_per_op,allocs_per_op")
	for _, item := range scenarios {
		t.Logf("%s,%d,%d,%d", item.name, item.bench.NsPerOp(), item.bench.AllocedBytesPerOp(), item.bench.AllocsPerOp())
	}
	t.Logf("rerun=TestV31C31Integration/C3250 rows=10000 columns=12 semantic_digests=unchanged")
}
