package widget

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
)

func BenchmarkP27ChunkedLineSearch(b *testing.B) {
	cases := []struct {
		name  string
		size  int
		kind  string
		query string
	}{
		{"1MiB-ascii", 1 << 20, "json", p27Token},
		{"8MiB-ascii", 8 << 20, "sql", p27Token},
		{"32MiB-ascii", 32 << 20, "xml", p27Token},
		{"8MiB-cjk-insensitive", 8 << 20, "chinese", "needle27"},
	}
	for _, tc := range cases {
		line := p27FillerLine(tc.kind, tc.size)
		line, _ = p27InsertToken(line, p27Token, len(line)-64-len(p27Token))
		matchCase := tc.query == p27Token
		folded := foldQueryLower(tc.query)
		b.Run(tc.name, func(bb *testing.B) {
			bb.ReportAllocs()
			// Warm the line and caches once before timing.
			var w [][2]int
			from := 0
			for {
				var part [][2]int
				var next int
				var ex bool
				var used int
				part, next, ex, used = lineSearchSpansBudget(line, tc.query, folded, matchCase, from, 0, defaultSearchBatchBytes, nil)
				w = append(w, part...)
				if ex {
					break
				}
				from = next
				if used == 0 {
					break
				}
			}
			if len(w) != 1 {
				bb.Fatalf("fixture mismatch spans=%v len(line)=%d", w, len(line))
			}
			bb.ResetTimer()
			for i := 0; i < bb.N; i++ {
				var batches, maxUsed int
				var bytes int64
				var found int
				from := 0
				for {
					var part [][2]int
					var next int
					var ex bool
					var used int
					part, next, ex, used = lineSearchSpansBudget(line, tc.query, folded, matchCase, from, 0, defaultSearchBatchBytes, nil)
					batches++
					bytes += int64(used)
					found += len(part)
					if used > maxUsed {
						maxUsed = used
					}
					if found > 1 {
						bb.Fatalf("fixture mismatch found=%d", found)
					}
					if ex {
						break
					}
					from = next
					if next <= 0 && used == 0 {
						bb.Fatal("no progress")
					}
				}
				if found != 1 {
					bb.Fatalf("fixture missing match found=%d", found)
				}
				if i == 0 {
					bb.ReportMetric(float64(batches), "batches/op")
					bb.ReportMetric(float64(maxUsed), "max-batch-bytes")
				}
				_ = bytes
			}
		})
	}
}

func BenchmarkP27WrappedViewport(b *testing.B) {
	line := strings.Repeat("中文字符 😀 wrap-token ", (16<<20)/(len("中文字符 😀 wrap-token ")-1))[:16<<20]
	for len(line) > 0 && !utf8.ValidString(line) {
		line = line[:len(line)-1]
	}
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 2, MaxBytes: 20 << 20, MaxLineBytes: 20 << 20})
	src.AppendLine(line)
	f, _ := p15OffscreenDIB(b, 96, false, 500, 320)
	tv := &TextView{ShowLineNo: true}
	tv.SetWrap(true)
	tv.SetSource(nil, src)
	tv.Draw(f, 1, 0, f.Bounds, src) // warm fonts/scratch/cache
	gfx.Flush()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tv.Draw(f, 1, 0, f.Bounds, src)
		gfx.Flush()
	}
	b.StopTimer()
	b.ReportMetric(float64(len(tv.visuals)), "visual-rows/op")
	b.ReportMetric(float64(tv.lastWrapBytes), "wrap-bytes/op")
	b.ReportMetric(float64(len(line)), "source-bytes")
}

func BenchmarkP27CharacterRangeCopy(b *testing.B) {
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 1000, MaxBytes: 4 << 20, MaxLineBytes: 1 << 20})
	for i := 0; i < 500; i++ {
		src.AppendLine(strings.Repeat("中文内容😀", 20) + " tail")
	}
	tv := &TextView{}
	tv.SetCharacterSelectionEnabled(true)
	tv.SetSource(nil, src)
	if !tv.SetCharacterSelection(0, 3, 100, 20) {
		b.Fatal("select")
	}
	cr, ok := tv.CharacterRange(src)
	if !ok {
		b.Fatal("range")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		text, trunc := CharacterRangeTextBounded(src, cr, DefaultShortCopyMaxBytes)
		if trunc || len(text) == 0 {
			b.Fatal("copy")
		}
	}
}

func BenchmarkP27PointerLookup(b *testing.B) {
	line := strings.Repeat("a中😀\t", 100000)
	vis := textVisual{startByte: 0, endByte: len(line), screenX0: 0}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if lineByteAtVisualX(line, vis, int32(i%600), 8, 16) < 0 {
			b.Fatal("lookup")
		}
	}
}
