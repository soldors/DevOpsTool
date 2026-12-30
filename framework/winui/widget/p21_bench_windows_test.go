package widget

import (
	"fmt"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
)

func BenchmarkP21SteadyDraw(b *testing.B) {
	for _, n := range []int{1000, 1000000} {
		b.Run(fmt.Sprintf("rows%d", n), func(b *testing.B) {
			// Prebuild content outside timed loop:
			lines := make([]string, n)
			var srcBytes int64
			for i := 0; i < n; i++ {
				lines[i] = fmt.Sprintf("2026-12-31 12:%02d:%02d INFO row %d payload message text", (i/60)%60, i%60, i)
				srcBytes += int64(len(lines[i]))
			}
			cs := &p21CountingSource{lines: lines}
			f, _ := p15OffscreenDIB(b, 96, false, 960, 540)
			box := f.Bounds
			v := &TextView{Follow: false, ShowLineNo: true, Offset: n / 2}
			v.Draw(f, 1, 0, box, cs) // warm outside timed measurement
			cs.setCallsZero()
			gfx.Flush()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				v.Draw(f, 1, 0, box, cs)
			}
			b.StopTimer()
			callsPerOp := float64(cs.getCalls()) / float64(b.N)
			b.ReportMetric(callsPerOp, "src_at/op")
			b.ReportMetric(float64(srcBytes), "src_payload_bytes")
			b.ReportMetric(float64(n), "peak_lines")
			tLogBenchCapacity(b, n, int(srcBytes), callsPerOp, v.VisibleRows())
		})
	}
}

func BenchmarkP21LongLineScroll(b *testing.B) {
	// 1 MiB single line (ASCII + periodic Chinese/emoji) prebuilt outside timer:
	unit := "abcdefghij0123456789中文😀mnopqrstuv"
	line := strings.Repeat(unit, (1<<20)/len(unit)+16)
	line = line[:alignRuneDown(line, 1<<20)]
	const offsetsCount = 256
	maxOff := int32(len(line) * 9)
	offsets := make([]int32, offsetsCount)
	for i := range offsets {
		offsets[i] = int32(int64(maxOff) * int64(i) / offsetsCount)
	}
	cs := &p21CountingSource{lines: []string{line}}
	f, _ := p15OffscreenDIB(b, 96, false, 960, 540)
	box := f.Bounds
	v := &TextView{Follow: false, ShowLineNo: true}
	v.SetSearch(nil, cs, "中文", false)
	for v.StepSearchBatch(cs) {
	}
	v.Draw(f, 1, 0, box, cs)
	cs.setCallsZero()

	// Compute peak visible slice bytes across the offsets (constant metric, outside timer):
	maxVis := 0
	for _, off := range offsets {
		b0, b1, _ := findLineWindow(line, off, int32(900), v.charW, v.cjkW, 0, 0)
		if b1-b0 > maxVis {
			maxVis = b1 - b0
		}
	}
	gfx.Flush()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v.OffsetX = offsets[i%offsetsCount]
		v.Draw(f, 1, 0, box, cs)
	}
	b.StopTimer()
	callsPerOp := float64(cs.getCalls()) / float64(b.N)
	b.ReportMetric(callsPerOp, "src_at/op")
	b.ReportMetric(float64(maxVis), "max_vis_slice_bytes")
	b.ReportMetric(1<<20, "line_bytes")
}

func BenchmarkP21BoundedAppend(b *testing.B) {
	for _, cfg := range []struct {
		name string
		cfg  BoundedLogConfig
	}{{"cap1k_lines_bytes2MiB", BoundedLogConfig{MaxLines: 1000, MaxBytes: 2 << 20, MaxLineBytes: 64 * 1024}},
		{"cap20k_lines_bytes16MiB", BoundedLogConfig{MaxLines: 20000, MaxBytes: 16 << 20, MaxLineBytes: 64 * 1024}}} {
		b.Run(cfg.name, func(b *testing.B) {
			// Prebuild chunks outside timer: each chunk contains several complete lines plus a partial tail:
			chunks := make([][]byte, 256)
			for c := range chunks {
				var sb strings.Builder
				for k := 0; k < 4; k++ {
					fmt.Fprintf(&sb, "log chunk %d part %d message payload text\r\n", c, k)
				}
				sb.WriteString("partial-tail-")
				chunks[c] = []byte(sb.String())
			}
			bs := NewBoundedLogSource(cfg.cfg)
			// Pre-fill ring to steady state outside timer:
			for i := 0; i < cfg.cfg.MaxLines*2+100 && i < 200000; i++ {
				bs.AppendLine("warm line")
			}
			gfx.Flush()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				bs.AppendChunk(chunks[i&255])
			}
			b.StopTimer()
			st := bs.Stats()
			b.ReportMetric(float64(st.Bytes), "peak_retained_bytes")
			b.ReportMetric(float64(st.MaxBytes), "max_bytes_budget")
			b.ReportMetric(float64(st.Lines), "peak_retained_lines")
			b.ReportMetric(float64(st.MaxLines), "max_lines_budget")
			b.ReportMetric(0, "src_at/op") // AppendChunk never random-access calls At
		})
	}
}

// coldSearchBatches scans prebuilt lines slice via bounded batches using pure slice closures (no source copy).
func coldSearchBatches(lines []string, query string, batchLines, maxMatches int) (found, scanned int) {
	folded := foldQueryLower(query)
	pos := 0
	for pos < len(lines) {
		count := min(batchLines, len(lines)-pos)
		out := runSearchBatch(nil, func(r int) (string, uint64) {
			return lines[r-pos], 0
		}, pos, 0, count, query, folded, false, maxMatches, nil)
		found += len(out.matches)
		scanned += out.linesRead
		if out.cacheFull {
			return found, scanned
		}
		pos += out.linesRead
		if out.linesRead == 0 {
			break
		}
	}
	return found, scanned
}

func BenchmarkP21ColdSearch(b *testing.B) {
	for _, n := range []int{10000, 200000} {
		b.Run(fmt.Sprintf("lines%d", n), func(b *testing.B) {
			lines := make([]string, n)
			for i := 0; i < n; i++ {
				if i%200 == 0 {
					lines[i] = fmt.Sprintf("row %d NEEDLE_token present", i)
				} else {
					lines[i] = fmt.Sprintf("row %d ordinary payload content", i)
				}
			}
			gfx.Flush()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _ = coldSearchBatches(lines, "needle_token", 128, 4096) // case-insensitive
			}
			b.StopTimer()
			// Source access lines per query = rows read before hitting cap or end (bounded):
			_, scanned := coldSearchBatches(lines, "needle_token", 128, 4096)
			b.ReportMetric(float64(scanned), "src_lines_scanned/query")
			b.ReportMetric(float64(n), "source_lines")
		})
	}
}

func BenchmarkP21HotNavigation(b *testing.B) {
	for _, cached := range []int{100, 500} {
		b.Run(fmt.Sprintf("cached%d", cached), func(b *testing.B) {
			lines := make([]string, 20000)
			for i := 0; i < 20000; i++ {
				lines[i] = fmt.Sprintf("row %d hotnav_target", i)
			}
			cs := &p21CountingSource{lines: lines}
			tv := &TextView{}
			tv.SetSearch(nil, cs, "hotnav_target", true, SearchOptions{MaxMatches: cached, BatchLines: 256})
			for tv.StepSearchBatch(cs) {
			}
			// Hot navigation among already-cached matches (bounded inside cache, never cold source scan):
			tv.search.cursor = cached / 2
			cs.setCallsZero()
			gfx.Flush()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if tv.search.cursor+1 >= tv.SearchStats().CachedMatches {
					tv.search.cursor = 0
				}
				_ = tv.NextMatch(nil, cs)
			}
			b.StopTimer()
			callsPerOp := float64(cs.getCalls()) / float64(b.N)
			b.ReportMetric(callsPerOp, "src_at/op")
			b.ReportMetric(float64(cached), "retained_cap")
		})
	}
}

func tLogBenchCapacity(b *testing.B, lines, bytesN int, callsPerOp float64, visible int) {
	b.Logf("peak source prebuilt lines=%d payloadBytes=%d steady src At/op=%.1f visible=%d", lines, bytesN, callsPerOp, visible)
}
