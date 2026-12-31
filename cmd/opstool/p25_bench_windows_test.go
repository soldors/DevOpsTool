package main

import (
	"context"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type p25Counted struct {
	*largeTextSource
	reads int
}

func (s *p25Counted) At(i int) widget.LogEntry { s.reads++; return s.largeTextSource.At(i) }
func p25Frame(t testing.TB) *host.Frame {
	runtime.LockOSThread()
	buf := gfx.NewDIB(0, 640, 400)
	f := &host.Frame{DC: buf.DC(), Bounds: gfx.Rect{Right: 640, Bottom: 400}, DPI: 96, Theme: gfx.DefaultTheme(false), Fonts: gfx.NewFontSet(96, gfx.QualityStandard), Raster: &gfx.Raster{}}
	t.Cleanup(func() { f.Fonts.Close(); f.Raster.Close(); buf.Close(); gfx.Flush(); runtime.UnlockOSThread() })
	return f
}

func p25Samples(run func(string, string)) {
	for _, tc := range []struct {
		name string
		n    int
	}{{"rows1k", 1000}, {"rows1m", 1000000}, {"line1MiB", 1 << 20}} {
		text := ""
		if tc.name == "line1MiB" {
			text = strings.Repeat("x", tc.n)
		} else {
			text = strings.Repeat("synthetic line\n", tc.n-1) + "last"
		}
		run(tc.name, text)
	}
}

func TestP25ViewportReads(t *testing.T) {
	f := p25Frame(t)
	p25Samples(func(name, body string) {
		raw, err := indexLargeText(context.Background(), []string{body})
		if err != nil {
			t.Fatal(err)
		}
		s := &p25Counted{largeTextSource: raw}
		v := widget.TextView{ShowLineNo: true}
		for _, pos := range []int{0, s.Len() / 2, s.Len() - 1} {
			s.reads = 0
			v.Offset = pos
			v.Draw(f, 1, 0, f.Bounds, s)
			if s.reads == 0 || s.reads > 100 {
				t.Fatalf("%s viewport at %d read %d rows", name, pos, s.reads)
			}
		}
	})
}

func BenchmarkP25(b *testing.B) {
	ctx := context.Background()
	p25Samples(func(name, body string) {
		raw, err := indexLargeText(ctx, []string{body})
		if err != nil {
			b.Fatal(err)
		}
		for _, op := range []string{"index", "draw", "scroll", "search", "export", "selection"} {
			b.Run(name+"/"+op, func(b *testing.B) {
				f := p25Frame(b)
				s := &p25Counted{largeTextSource: raw}
				v := widget.TextView{ShowLineNo: true}
				v.Draw(f, 1, 0, f.Bounds, s)
				gfx.Flush()
				s.reads = 0
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					switch op {
					case "index":
						fresh, err := indexLargeText(ctx, []string{body})
						if err != nil || fresh.Len() != raw.Len() {
							b.Fatal("index")
						}
					case "scroll", "draw":
						if op == "scroll" {
							v.Offset = i % max(1, s.Len()-20)
							v.OffsetX = int32(i % 128)
						}
						v.Draw(f, 1, 0, f.Bounds, s)
						gfx.Flush()
					case "search":
						v.SetSearch(nil, s, "missing", true, widget.SearchOptions{BatchLines: 128, MaxMatches: 1024})
						for v.StepSearchBatch(s) {
						}
						v.ClearSearch()
					case "export":
						if err := (largeTextRange{raw, -1, -1}).write(ctx, io.Discard); err != nil {
							b.Fatal(err)
						}
					case "selection":
						if _, err := widget.WriteSelectionTo(ctx, io.Discard, s, 0, s.Len()-1, widget.SelectionWriteOptions{}); err != nil {
							b.Fatal(err)
						}
					}
				}
				b.StopTimer()
				b.ReportMetric(float64(s.reads)/float64(b.N), "reads/op")
			})
		}
	})
}
