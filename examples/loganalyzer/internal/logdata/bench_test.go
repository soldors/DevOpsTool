package logdata

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

var benchTemplates = []string{
	"2026-01-01T00:00:00Z INFO worker=1 request alpha completed\n",
	"2026-01-01T00:00:01Z DEBUG worker=1 cache hit key=alpha\n",
	"2026-01-01T00:00:02Z WARN worker=2 slow request needle=latency\n",
	"2026-01-01T00:00:03Z ERROR worker=2 request failed code=500\n",
	"2026-01-01T00:00:04Z INFO worker=3 request beta completed\n",
	"2026-01-01T00:00:05Z INFO worker=3 flush checkpoint ok\n",
	"2026-01-01T00:00:06Z DEBUG worker=4 metrics payload\n",
	"2026-01-01T00:00:07Z ERROR worker=4 retry needle failure\n",
}

// benchFixture creates an independent synthetic file for one benchmark. The
// generation cost and disk writes are outside every timer.
func benchFixture(b *testing.B, total int) string {
	b.Helper()
	dir, err := os.MkdirTemp("", "p37bench-*")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, fmt.Sprintf("synthetic-%d.log", total))
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 256<<10)
	for i := 0; i < total; i++ {
		if _, err := w.WriteString(benchTemplates[i%len(benchTemplates)]); err != nil {
			_ = f.Close()
			b.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		_ = f.Close()
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
	return path
}

func benchTotals() []int { return []int{10_000, 1_000_000} }

func BenchmarkP37FirstPage(b *testing.B) {
	for _, total := range benchTotals() {
		b.Run(fmt.Sprintf("%d-lines", total), func(b *testing.B) {
			path := benchFixture(b, total)
			opts := Options{PageSize: DefaultPageSize, PreviewLimit: DefaultPreviewLimit, CacheLimit: 4 << 20}
			b.ReportAllocs()
			b.ResetTimer()
			var readBytes, cachePeak int64
			for i := 0; i < b.N; i++ {
				src, err := Open(path, opts)
				if err != nil {
					b.Fatal(err)
				}
				p, err := src.Page(1)
				if err != nil || len(p.Lines) != DefaultPageSize {
					b.Fatalf("first page err=%v lines=%d", err, len(p.Lines))
				}
				readBytes += src.BytesRead()
				if cs := src.CacheStats(); cs.Peak > cachePeak {
					cachePeak = cs.Peak
				}
				if err := src.Close(); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(readBytes)/float64(b.N), "read-bytes/op")
			b.ReportMetric(float64(cachePeak), "cache-peak-bytes")
		})
	}
}

func BenchmarkP37FixedPage(b *testing.B) {
	for _, tc := range []struct {
		total int
		page  int
	}{{10_000, 40}, {1_000_000, 4000}} {
		b.Run(fmt.Sprintf("%d-lines", tc.total), func(b *testing.B) {
			path := benchFixture(b, tc.total)
			src, err := Open(path, Options{PageSize: DefaultPageSize, PreviewLimit: DefaultPreviewLimit, CacheLimit: 4 << 20})
			if err != nil {
				b.Fatal(err)
			}
			defer src.Close()
			if err := src.BuildIndex(context.Background(), nil); err != nil {
				b.Fatal(err)
			}
			if p, err := src.Page(tc.page); err != nil || len(p.Lines) != DefaultPageSize {
				b.Fatalf("warm page %d err=%v lines=%d", tc.page, err, len(p.Lines))
			}
			b.ReportAllocs()
			b.ResetTimer()
			var readBytes int64
			for i := 0; i < b.N; i++ {
				src.ClearCache()
				before := src.BytesRead()
				p, err := src.Page(tc.page)
				if err != nil || len(p.Lines) != DefaultPageSize {
					b.Fatalf("page %d err=%v lines=%d", tc.page, err, len(p.Lines))
				}
				readBytes += src.BytesRead() - before
			}
			b.StopTimer()
			b.ReportMetric(float64(readBytes)/float64(b.N), "read-bytes/op")
			b.ReportMetric(float64(DefaultPageSize), "page-lines")
			b.ReportMetric(float64(src.CacheStats().Peak), "cache-peak-bytes")
		})
	}
}

func BenchmarkP37StreamingSearch(b *testing.B) {
	for _, total := range benchTotals() {
		b.Run(fmt.Sprintf("%d-lines", total), func(b *testing.B) {
			path := benchFixture(b, total)
			src, err := Open(path, Options{PageSize: DefaultPageSize, CacheLimit: 4 << 20})
			if err != nil {
				b.Fatal(err)
			}
			defer src.Close()
			q := Query{Text: "needle"}
			b.ReportAllocs()
			b.ResetTimer()
			var readBytes, matches, scanned int64
			for i := 0; i < b.N; i++ {
				before := src.BytesRead()
				fi, err := src.ScanFilter(context.Background(), q, DefaultPageSize, nil)
				if err != nil {
					b.Fatal(err)
				}
				readBytes += src.BytesRead() - before
				if fi.Matches%int64(total/4) != 0 || fi.Matches == 0 {
					b.Fatalf("unexpected match count %d", fi.Matches)
				}
				matches = fi.Matches
				scanned = fi.ScannedLines
			}
			b.StopTimer()
			b.ReportMetric(float64(readBytes)/float64(b.N), "read-bytes/op")
			b.ReportMetric(float64(scanned), "lines/op")
			b.ReportMetric(float64(matches), "matches/op")
			b.ReportMetric(float64(src.CacheStats().Peak), "cache-peak-bytes")
		})
	}
}

func BenchmarkP37Export(b *testing.B) {
	for _, total := range benchTotals() {
		b.Run(fmt.Sprintf("%d-lines", total), func(b *testing.B) {
			path := benchFixture(b, total)
			target := filepath.Join(filepath.Dir(path), "exported.log")
			src, err := Open(path, Options{PageSize: DefaultPageSize, CacheLimit: 4 << 20})
			if err != nil {
				b.Fatal(err)
			}
			defer src.Close()
			opts := ExportOptions{Format: FormatRaw, Query: Query{Text: "needle"}, Path: target, Overwrite: true}
			b.ReportAllocs()
			b.ResetTimer()
			var readBytes, outBytes, matches int64
			for i := 0; i < b.N; i++ {
				before := src.BytesRead()
				stats, err := src.Export(context.Background(), opts)
				if err != nil {
					b.Fatal(err)
				}
				readBytes += src.BytesRead() - before
				outBytes = stats.Bytes
				matches = stats.Matches
			}
			b.StopTimer()
			b.ReportMetric(float64(readBytes)/float64(b.N), "read-bytes/op")
			b.ReportMetric(float64(outBytes), "out-bytes/op")
			b.ReportMetric(float64(matches), "matches/op")
			b.ReportMetric(float64(src.CacheStats().Peak), "cache-peak-bytes")
		})
	}
}

func BenchmarkP37LongRecordIndex(b *testing.B) {
	for _, mib := range []int{1, 16} {
		b.Run(fmt.Sprintf("%dMiB", mib), func(b *testing.B) {
			backend := &bytesBackend{data: bytes.Repeat([]byte{'x'}, mib<<20)}
			b.SetBytes(int64(len(backend.data)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				src := NewSource(backend, Options{})
				if err := src.BuildIndex(context.Background(), nil); err != nil {
					b.Fatal(err)
				}
				if err := src.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
