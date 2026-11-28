package export

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/result"
)

const (
	deliveryBenchmarkRows    = 10000
	deliveryBenchmarkColumns = 48
)

var (
	deliveryBenchmarkAnySink   any
	deliveryBenchmarkIntSink   int
	deliveryBenchmarkBytesSink int64
	deliveryBenchmarkOrderSink []int
)

func deliveryBenchmarkSnapshot() *core.ResultSnapshot {
	columns := make([]core.Column, deliveryBenchmarkColumns)
	columns[0] = core.Column{Name: "id", TypeName: "int8"}
	columns[1] = core.Column{Name: "amount", TypeName: "numeric"}
	columns[2] = core.Column{Name: "created_at", TypeName: "timestamptz"}
	columns[3] = core.Column{Name: "label", TypeName: "text"}
	payloads := make([]string, deliveryBenchmarkColumns-4)
	for i := range payloads {
		column := i + 4
		columns[column] = core.Column{Name: fmt.Sprintf("payload_%02d", column), TypeName: "text"}
		payloads[i] = fmt.Sprintf("列%d-内容-0123456789", column)
	}
	rows := make([]core.Row, deliveryBenchmarkRows)
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for rowIndex := range rows {
		row := make(core.Row, deliveryBenchmarkColumns)
		id := int64(rowIndex)
		row[0] = core.Cell{Value: id, Text: strconv.FormatInt(id, 10)}
		row[1] = core.Cell{Value: fmt.Sprintf("%d.%02d", rowIndex%1000, rowIndex%100), Text: fmt.Sprintf("%d.%02d", rowIndex%1000, rowIndex%100)}
		row[2] = core.Cell{Value: base.Add(time.Duration(rowIndex) * time.Second), Text: base.Add(time.Duration(rowIndex) * time.Second).Format(time.RFC3339Nano)}
		label := fmt.Sprintf("行-%05d,\"引号\"\n第二行", rowIndex)
		row[3] = core.Cell{Value: label, Text: label}
		for i, payload := range payloads {
			row[i+4] = core.Cell{Value: payload, Text: payload}
		}
		rows[rowIndex] = row
	}
	return &core.ResultSnapshot{
		RunID:    "run-m3-benchmark",
		Target:   core.Target{AssetID: "asset-m3-benchmark"},
		Columns:  columns,
		Rows:     rows,
		ReadRows: len(rows),
	}
}

func deliveryBenchmarkRequest(tb testing.TB, snapshot *core.ResultSnapshot, order []int) Request {
	tb.Helper()
	return Request{
		TargetPath:    filepath.Join(tb.TempDir(), "result.csv"),
		Snapshot:      snapshot,
		Order:         order,
		IncludeHeader: true,
	}
}

func deliveryBenchmarkOrderByRows(view *result.View) []int {
	rows := view.Rows()
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	return order
}

func BenchmarkDeliverySort10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	keys := []result.SortKey{{Column: 1}, {Column: 0, Desc: true}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		view.Reset()
		if err := view.Sort(keys); err != nil {
			b.Fatal(err)
		}
	}
	deliveryBenchmarkIntSink = view.Total()
}

func BenchmarkDeliveryFilterEmpty10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	filters := []result.Filter{{Column: 0, Op: result.OpEq, Value: "no-such-row"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		view.Reset()
		if err := view.Filter(filters); err != nil {
			b.Fatal(err)
		}
	}
	deliveryBenchmarkIntSink = view.Total()
}

func BenchmarkDeliveryFilterSelective10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	filters := []result.Filter{{Column: 0, Op: result.OpEq, Value: "42"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		view.Reset()
		if err := view.Filter(filters); err != nil {
			b.Fatal(err)
		}
	}
	deliveryBenchmarkIntSink = view.Total()
}

func BenchmarkDeliveryOverviewAll10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deliveryBenchmarkIntSink = view.VisibleOverview().LoadedRows
	}
}

func BenchmarkDeliveryOverviewEmpty10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpEq, Value: "no-such-row"}}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deliveryBenchmarkIntSink = view.VisibleOverview().LoadedRows
	}
}

func BenchmarkDeliveryOverviewSelective10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpEq, Value: "42"}}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deliveryBenchmarkIntSink = view.VisibleOverview().LoadedRows
	}
}

func BenchmarkDeliveryFreezeRequest10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	req := deliveryBenchmarkRequest(b, snapshot, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deliveryBenchmarkAnySink = freezeRequest(req)
	}
}

func BenchmarkDeliveryPrepare10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	req := deliveryBenchmarkRequest(b, snapshot, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		prep, err := Prepare(req)
		if err != nil {
			b.Fatal(err)
		}
		deliveryBenchmarkBytesSink = prep.EstimatedBytes
	}
}

func BenchmarkDeliveryWrite10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	req := deliveryBenchmarkRequest(b, snapshot, nil)
	svc := NewService(core.NewDispatcher())
	b.Cleanup(svc.Close)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.StartSync(context.Background(), req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDeliveryExportOrderFromRows10000x48(b *testing.B) {
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deliveryBenchmarkOrderSink = deliveryBenchmarkOrderByRows(view)
	}
}

type deliveryResourceSample struct {
	Stage              string `json:"stage"`
	ElapsedNanos       int64  `json:"elapsedNanos"`
	SampledPeakHeap    uint64 `json:"sampledPeakHeap"`
	HeapEnd            uint64 `json:"heapEnd"`
	TotalAllocDelta    uint64 `json:"totalAllocDelta"`
	HeapAllocDelta     int64  `json:"heapAllocDelta"`
	SamplingIntervalNs int64  `json:"samplingIntervalNs"`
	ProfilerOverhead   uint64 `json:"profilerOverheadAlloc"`
}

func TestDeliveryResourceProfile(t *testing.T) {
	if os.Getenv("OPSTOOL_DELIVERY_PROFILE") != "1" {
		t.Skip("set OPSTOOL_DELIVERY_PROFILE=1 to profile 10000x48 delivery stages")
	}
	snapshot := deliveryBenchmarkSnapshot()
	view := result.New(snapshot)
	req := deliveryBenchmarkRequest(t, snapshot, nil)
	svc := NewService(core.NewDispatcher())
	defer svc.Close()
	stages := []struct {
		name string
		run  func()
	}{
		{"sort", func() {
			view.Reset()
			if err := view.Sort([]result.SortKey{{Column: 1}, {Column: 0, Desc: true}}); err != nil {
				t.Fatal(err)
			}
		}},
		{"filter-empty", func() {
			view.Reset()
			if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpEq, Value: "no-such-row"}}); err != nil {
				t.Fatal(err)
			}
		}},
		{"filter-selective", func() {
			view.Reset()
			if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpEq, Value: "42"}}); err != nil {
				t.Fatal(err)
			}
		}},
		{"overview-all", func() {
			view.Reset()
			deliveryBenchmarkIntSink = view.VisibleOverview().LoadedRows
		}},
		{"overview-empty", func() {
			view.Reset()
			if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpEq, Value: "no-such-row"}}); err != nil {
				t.Fatal(err)
			}
			deliveryBenchmarkIntSink = view.VisibleOverview().LoadedRows
		}},
		{"overview-selective", func() {
			view.Reset()
			if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpEq, Value: "42"}}); err != nil {
				t.Fatal(err)
			}
			deliveryBenchmarkIntSink = view.VisibleOverview().LoadedRows
		}},
		{"freeze-request", func() {
			deliveryBenchmarkAnySink = freezeRequest(req)
		}},
		{"prepare", func() {
			prep, err := Prepare(req)
			if err != nil {
				t.Fatal(err)
			}
			deliveryBenchmarkBytesSink = prep.EstimatedBytes
		}},
		{"write", func() {
			if _, err := svc.StartSync(context.Background(), req); err != nil {
				t.Fatal(err)
			}
		}},
	}
	overhead := measureDeliveryResources("profiler-overhead", func() {})
	t.Logf("stage=profiler-overhead elapsed=%s sampled_peak_heap=%d heap_end=%d total_alloc_delta=%d heap_alloc_delta=%d sampling_interval=%s",
		time.Duration(overhead.ElapsedNanos), overhead.SampledPeakHeap, overhead.HeapEnd,
		overhead.TotalAllocDelta, overhead.HeapAllocDelta, time.Duration(overhead.SamplingIntervalNs))
	samples := make([]deliveryResourceSample, 0, len(stages))
	for _, stage := range stages {
		sample := measureDeliveryResources(stage.name, stage.run)
		if sample.TotalAllocDelta >= overhead.TotalAllocDelta {
			sample.TotalAllocDelta -= overhead.TotalAllocDelta
		}
		sample.HeapAllocDelta -= overhead.HeapAllocDelta
		sample.ProfilerOverhead = overhead.TotalAllocDelta
		samples = append(samples, sample)
		t.Logf("stage=%s elapsed=%s sampled_peak_heap=%d heap_end=%d total_alloc_delta=%d heap_alloc_delta=%d profiler_overhead=%d sampling_interval=%s",
			sample.Stage, time.Duration(sample.ElapsedNanos), sample.SampledPeakHeap, sample.HeapEnd,
			sample.TotalAllocDelta, sample.HeapAllocDelta, sample.ProfilerOverhead, time.Duration(sample.SamplingIntervalNs))
	}
	if path := os.Getenv("OPSTOOL_DELIVERY_PROFILE_JSON"); path != "" {
		data, err := json.MarshalIndent(samples, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func measureDeliveryResources(name string, run func()) deliveryResourceSample {
	const interval = 50 * time.Microsecond
	runtime.GC()
	done := make(chan struct{})
	ready := make(chan struct{})
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var peak uint64
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var warm runtime.MemStats
		for i := 0; i < 10; i++ {
			runtime.ReadMemStats(&warm)
		}
		close(ready)
		<-start
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				var current runtime.MemStats
				runtime.ReadMemStats(&current)
				mu.Lock()
				if current.HeapAlloc > peak {
					peak = current.HeapAlloc
				}
				mu.Unlock()
			}
		}
	}()
	<-ready
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	peak = before.HeapAlloc
	close(start)
	started := time.Now()
	run()
	elapsed := time.Since(started)
	close(done)
	wg.Wait()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if after.HeapAlloc > peak {
		peak = after.HeapAlloc
	}
	return deliveryResourceSample{
		Stage:              name,
		ElapsedNanos:       int64(elapsed),
		SampledPeakHeap:    peak,
		HeapEnd:            after.HeapAlloc,
		TotalAllocDelta:    after.TotalAlloc - before.TotalAlloc,
		HeapAllocDelta:     int64(after.HeapAlloc) - int64(before.HeapAlloc),
		SamplingIntervalNs: int64(interval),
	}
}
