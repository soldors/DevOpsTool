package result

import (
	"crypto/sha256"
	"fmt"
	"math/big"
	"runtime"
	"sort"
	"testing"
	"time"

	"opstool/internal/core"
)

var v31BenchmarkSink int

type v31PerfStats struct {
	Rows          int
	Columns       int
	NullCells     int
	InvalidNumber int
	ValidTimes    int
	TextCells     int
}

func TestV31C31Performance(t *testing.T) {
	t.Run("C3231", func(t *testing.T) { testV31C3231(t) })
	t.Run("C3232", func(t *testing.T) { testV31C3232(t) })
	t.Run("C3233", func(t *testing.T) { testV31C3233(t) })
	t.Run("C3234", func(t *testing.T) { testV31C3234(t) })
	t.Run("C3235", func(t *testing.T) { testV31C3235(t) })
	t.Run("C3236", func(t *testing.T) { testV31C3236(t) })
	t.Run("C3237", func(t *testing.T) { testV31C3237(t) })
	t.Run("C3239", func(t *testing.T) { testV31C3239(t) })
	t.Run("C3240", func(t *testing.T) { testV31C3240(t) })
}

func testV31C3231(t *testing.T) {
	snapshot, stats := v31BuildPerfSnapshot()
	if stats.Rows != 10_000 || stats.Columns != 12 || stats.ValidTimes != 9_900 || stats.TextCells != 40_000 {
		t.Fatalf("fixed fixture distribution = %+v", stats)
	}
	if len(snapshot.Rows) != stats.Rows || len(snapshot.Columns) != stats.Columns {
		t.Fatalf("fixture dimensions = %d x %d", len(snapshot.Rows), len(snapshot.Columns))
	}
	t.Logf("rows=%d columns=%d column_types=7numeric,1time,4text null_cells=%d invalid_numeric=%d valid_times=%d text_cells=%d",
		stats.Rows, stats.Columns, stats.NullCells, stats.InvalidNumber, stats.ValidTimes, stats.TextCells)
}

func testV31C3232(t *testing.T) {
	snapshot, _ := v31BuildPerfSnapshot()
	bench := v31MedianBenchmark(t, 3, func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			view := New(snapshot)
			if err := view.Sort([]SortKey{{Column: 2}}); err != nil {
				b.Fatal(err)
			}
			v31BenchmarkSink = view.Total()
		}
	})
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 2}}); err != nil {
		t.Fatal(err)
	}
	v31AssertNumericOrder(t, view, 2)
	t.Logf("pure_numeric_sort median_runs=3 ns_per_op=%d bytes_per_op=%d allocs_per_op=%d order_sha256=%s",
		bench.NsPerOp(), bench.AllocedBytesPerOp(), bench.AllocsPerOp(), v31OrderDigest(view))
}

func testV31C3233(t *testing.T) {
	snapshot, _ := v31BuildPerfSnapshot()
	bench := v31MedianBenchmark(t, 5, func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			view := New(snapshot)
			if err := view.Sort([]SortKey{{Column: 1}}); err != nil {
				b.Fatal(err)
			}
			v31BenchmarkSink = view.Total()
		}
	})
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 1}}); err != nil {
		t.Fatal(err)
	}
	v31AssertNumericOrder(t, view, 1)
	t.Logf("mixed_numeric_sort median_runs=5 ns_per_op=%d bytes_per_op=%d allocs_per_op=%d order_sha256=%s",
		bench.NsPerOp(), bench.AllocedBytesPerOp(), bench.AllocsPerOp(), v31OrderDigest(view))
}

func testV31C3234(t *testing.T) {
	snapshot, stats := v31BuildPerfSnapshot()
	bench := v31MedianBenchmark(t, 3, func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			view := New(snapshot)
			if err := view.Sort([]SortKey{{Column: 3}}); err != nil {
				b.Fatal(err)
			}
			v31BenchmarkSink = view.Total()
		}
	})
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 3}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	for i := 1; i < len(rows); i++ {
		if CompareCells(rows[i-1].Cells[3], rows[i].Cells[3], "timestamptz") > 0 {
			t.Fatalf("time order violation at %d", i)
		}
	}
	t.Logf("time_sort_repeated_parse median_runs=3 valid_times=%d ns_per_op=%d bytes_per_op=%d allocs_per_op=%d order_sha256=%s",
		stats.ValidTimes, bench.NsPerOp(), bench.AllocedBytesPerOp(), bench.AllocsPerOp(), v31OrderDigest(view))
}

func testV31C3235(t *testing.T) {
	snapshot, stats := v31BuildPerfSnapshot()
	bench := v31MedianBenchmark(t, 3, func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			view := New(snapshot)
			if err := view.Filter([]Filter{{Column: 4, Op: OpContains, Value: "ROW"}}); err != nil {
				b.Fatal(err)
			}
			v31BenchmarkSink = view.Total()
		}
	})
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	view := New(snapshot)
	if err := view.Filter([]Filter{{Column: 4, Op: OpContains, Value: "ROW"}}); err != nil {
		t.Fatal(err)
	}
	runtime.KeepAlive(view)
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if view.Total() != stats.Rows {
		t.Fatalf("full text filter total = %d, want %d", view.Total(), stats.Rows)
	}
	growth := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("full_text_filter rows=%d median_runs=3 ns_per_op=%d bytes_per_op=%d allocs_per_op=%d heap_growth_bytes=%d",
		view.Total(), bench.NsPerOp(), bench.AllocedBytesPerOp(), bench.AllocsPerOp(), growth)
}

func testV31C3236(t *testing.T) {
	snapshot, _ := v31BuildPerfSnapshot()
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	peak := before.HeapAlloc
	var last *View
	for i := 0; i < 20; i++ {
		last = New(snapshot)
		if err := last.Sort([]SortKey{{Column: 1}}); err != nil {
			t.Fatal(err)
		}
		if err := last.Filter([]Filter{{Column: 4, Op: OpContains, Value: "ROW"}}); err != nil {
			t.Fatal(err)
		}
		_ = last.Page(0, 50)
		var current runtime.MemStats
		runtime.ReadMemStats(&current)
		if current.HeapAlloc > peak {
			peak = current.HeapAlloc
		}
	}
	runtime.KeepAlive(last)
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	peakGrowth := int64(peak) - int64(before.HeapAlloc)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	if peakGrowth > 32*1024*1024 || retained > 4*1024*1024 {
		t.Fatalf("repeated filtering memory too high: peak_growth=%d retained=%d", peakGrowth, retained)
	}
	t.Logf("repeated_views=20 peak_heap_growth_bytes=%d retained_after_gc_bytes=%d limits=32MiB,4MiB", peakGrowth, retained)
}

func testV31C3237(t *testing.T) {
	values := v31NegativeExponentValues()
	exact := v31MedianBenchmark(t, 3, func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for _, text := range values {
				value, ok := parseDecimal(text)
				if !ok || !value.negative || value.zero {
					b.Fatalf("invalid negative exponent value %q", text)
				}
			}
			v31BenchmarkSink = len(values)
		}
	})
	rational := v31MedianBenchmark(t, 3, func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for _, text := range values {
				if _, ok := new(big.Rat).SetString(text); !ok {
					b.Fatalf("Rat rejected %q", text)
				}
			}
			v31BenchmarkSink = len(values)
		}
	})
	for i := 0; i < 100; i++ {
		leftText, rightText := values[i], values[(i*37)%len(values)]
		left, leftOK := parseDecimal(leftText)
		right, rightOK := parseDecimal(rightText)
		leftRat, leftRatOK := new(big.Rat).SetString(leftText)
		rightRat, rightRatOK := new(big.Rat).SetString(rightText)
		if !leftOK || !rightOK || !leftRatOK || !rightRatOK || left.compare(right) != leftRat.Cmp(rightRat) {
			t.Fatalf("negative exponent oracle mismatch at %d", i)
		}
	}
	t.Logf("negative_exponent_values=%d parse_calls_per_op=%d exact_ns=%d exact_allocs=%d rat_ns=%d rat_allocs=%d oracle_pairs=100",
		len(values), len(values), exact.NsPerOp(), exact.AllocsPerOp(), rational.NsPerOp(), rational.AllocsPerOp())
}

func testV31C3239(t *testing.T) {
	values := make([]string, 200)
	for i := range values {
		sign := ""
		if i%2 == 0 {
			sign = "-"
		}
		values[i] = fmt.Sprintf("%s%d.%03de%d", sign, i%97+1, i%997, (i%41)-20)
	}
	hash := sha256.New()
	for _, leftText := range values {
		left, leftOK := parseDecimal(leftText)
		leftRat, leftRatOK := new(big.Rat).SetString(leftText)
		if !leftOK || !leftRatOK {
			t.Fatalf("property parser rejected %q", leftText)
		}
		for _, rightText := range values {
			right, rightOK := parseDecimal(rightText)
			rightRat, rightRatOK := new(big.Rat).SetString(rightText)
			if !rightOK || !rightRatOK {
				t.Fatalf("property parser rejected %q", rightText)
			}
			got, want := left.compare(right), leftRat.Cmp(rightRat)
			if got != want {
				t.Fatalf("property mismatch %q vs %q: %d != %d", leftText, rightText, got, want)
			}
			hash.Write([]byte{byte(got + 1)})
		}
	}
	t.Logf("hotspot_change=none oracle=big.Rat values=%d pairs=%d comparison_sha256=%x",
		len(values), len(values)*len(values), hash.Sum(nil))
}

func testV31C3240(t *testing.T) {
	snapshot, _ := v31BuildPerfSnapshot()
	bench := v31MedianBenchmark(t, 3, func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			view := New(snapshot)
			if err := view.Sort([]SortKey{{Column: 2}}); err != nil {
				b.Fatal(err)
			}
			v31BenchmarkSink = view.Total()
		}
	})
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 2}}); err != nil {
		t.Fatal(err)
	}
	digest := v31OrderDigest(view)
	const wantDigest = "88152db0e041a1cf2338da543a7f4d68eec5259f09fddfb6315c1d53f7450d67"
	if digest != wantDigest {
		t.Fatalf("cross-architecture order digest = %s, want %s", digest, wantDigest)
	}
	t.Logf("arch=%s pure_numeric_sort median_runs=3 ns_per_op=%d bytes_per_op=%d allocs_per_op=%d order_sha256=%s",
		runtime.GOARCH, bench.NsPerOp(), bench.AllocedBytesPerOp(), bench.AllocsPerOp(), digest)
}

func v31NegativeExponentValues() []string {
	values := make([]string, 10_000)
	for i := range values {
		values[i] = fmt.Sprintf("-%de-%d", 1+i%9, 1000+i)
	}
	return values
}

func v31BuildPerfSnapshot() (*core.ResultSnapshot, v31PerfStats) {
	columns := []core.Column{
		{Name: "id", TypeName: "int8"},
		{Name: "mixed", TypeName: "numeric"},
		{Name: "number", TypeName: "numeric"},
		{Name: "happened", TypeName: "timestamptz"},
		{Name: "label", TypeName: "text"},
		{Name: "small", TypeName: "int4"},
		{Name: "text_a", TypeName: "text"},
		{Name: "number_a", TypeName: "numeric"},
		{Name: "number_b", TypeName: "int8"},
		{Name: "number_c", TypeName: "decimal"},
		{Name: "text_b", TypeName: "text"},
		{Name: "text_c", TypeName: "text"},
	}
	mixed := []string{"0.1", "0.10000000000000001", "1e100", "-2", "NaN", "Inf", "oops"}
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := make([]core.Row, 10_000)
	stats := v31PerfStats{Rows: len(rows), Columns: len(columns)}
	for r := range rows {
		row := make(core.Row, len(columns))
		if r%997 == 0 {
			stats.NullCells++
		} else {
			row[0] = v31Cell(fmt.Sprintf("%d", int64(9007199254740992)+int64(r%1000)))
		}
		if r%89 == 0 {
			row[1] = core.Cell{}
			stats.NullCells++
		} else {
			value := mixed[r%len(mixed)]
			row[1] = v31Cell(value)
			if _, ok := parseDecimal(value); !ok {
				stats.InvalidNumber++
			}
		}
		row[2] = v31Cell(fmt.Sprintf("%d.%03d", (r*31)%1000, (r*17)%1000))
		if r%101 == 0 {
			row[3] = core.Cell{}
			stats.NullCells++
		} else {
			row[3] = v31Cell(base.Add(time.Duration(r%1000) * time.Second).Format(time.RFC3339Nano))
			stats.ValidTimes++
		}
		row[4] = v31Cell(fmt.Sprintf("Row-%05d-α", r))
		row[5] = v31Cell(fmt.Sprintf("%d", (r*7)%100))
		row[6] = v31Cell(fmt.Sprintf("text-a-%05d", r))
		row[7] = v31Cell(fmt.Sprintf("%d.%02d", (r*13)%100, (r*19)%100))
		row[8] = v31Cell(fmt.Sprintf("%d", int64(9007199254740992)+int64(r%1000)))
		row[9] = v31Cell(fmt.Sprintf("%de-%d", (r%9)+1, (r%7)-3))
		row[10] = v31Cell(fmt.Sprintf("text-b-%05d", r))
		row[11] = v31Cell(fmt.Sprintf("text-c-%05d", r))
		stats.TextCells += 4
		rows[r] = row
	}
	return &core.ResultSnapshot{RunID: core.NewRunID(), Columns: columns, Rows: rows}, stats
}

func v31MedianBenchmark(t *testing.T, runs int, fn func(*testing.B)) testing.BenchmarkResult {
	t.Helper()
	results := make([]testing.BenchmarkResult, runs)
	for i := range results {
		results[i] = testing.Benchmark(fn)
	}
	sort.Slice(results, func(i, j int) bool { return results[i].NsPerOp() < results[j].NsPerOp() })
	return results[runs/2]
}

func v31AssertNumericOrder(t *testing.T, view *View, column int) {
	t.Helper()
	rows := view.Rows()
	for i := 1; i < len(rows); i++ {
		if CompareCells(rows[i-1].Cells[column], rows[i].Cells[column], view.Columns()[column].TypeName) > 0 {
			t.Fatalf("numeric order violation at %d: %q > %q", i, rows[i-1].Cells[column].Text, rows[i].Cells[column].Text)
		}
	}
}

func v31OrderDigest(view *View) string {
	hash := sha256.New()
	for _, row := range view.Rows() {
		fmt.Fprintf(hash, "%d,", row.Index)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}
