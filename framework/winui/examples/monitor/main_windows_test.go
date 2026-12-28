package main

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }

func TestCounterChanges(t *testing.T) {
	if unsafe.Sizeof(interfaceRow{}) != 1352 || unsafe.Offsetof(interfaceRow{}.rx) != 1208 || unsafe.Offsetof(interfaceRow{}.tx) != 1280 {
		t.Fatal("MIB_IF_ROW2 layout")
	}
	now := time.Now()
	a := counters{when: now, kernel: 100, user: 25, idle: 50, adapters: map[uint64]traffic{1: {5, 6}, 2: {300, 400}, 3: {300, 400}}}
	b := counters{when: now.Add(2 * time.Second), kernel: 160, user: 65, idle: 90, physical: 400, available: 120, total: 200, free: 9,
		adapters: map[uint64]traffic{1: {2000005, 4000006}, 3: {10, 15}, 4: {6000000, 7000000}}}
	s := differenceAt(a, b, time.Second)
	if s.values != [series]float64{60, 70, 95.5, 1, 2} || s.valid != [series]bool{true, true, true, true, true} {
		t.Fatalf("counter deltas %+v", s)
	}
	for _, c := range []counters{{}, b, {when: now.Add(-time.Minute), kernel: 100}} {
		s = differenceAt(c, b, time.Second)
		if s.valid[cpu] || s.valid[up] || s.valid[down] || !s.valid[disk] {
			t.Errorf("bad baseline: %+v", s)
		}
	}
}

func TestMonitorDualWindow(t *testing.T) {
	if result := run(false, true); result != 0 {
		t.Fatalf("live sampling failed: %d", result)
	}
}

func TestMonitorHistory(t *testing.T) {
	d := &dashboard{}
	start := time.Date(2026, 1, 1, 10, 20, 0, 0, time.Local)
	for i := range 300 {
		x := float64(i)
		d.appendSample(sample{
			when:        start.Add(time.Duration(i) * time.Second),
			valid:       [series]bool{true, true, true, true, true},
			values:      [series]float64{25 + 15*math.Sin(x*.38) + 10*math.Cos(x*.81), 60 + 4*math.Cos(x*.19), 95.5, 3 + 2*math.Sin(x*.27), 1 + .7*math.Sin(x*.61)},
			totalMemory: 32 << 30, freeDisk: 21 << 30,
		})
	}
	if len(d.history) != 61 || d.history[0].when != start.Add(239*time.Second) {
		t.Fatal("history not bounded")
	}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "资源监控    ·    WinUI", Width: 880, Height: 600, MinWidth: 640, MinHeight: 450}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		d.stop = make(chan struct{})
		for i, theme := range []string{"light", "dark"} {
			d.dark = i == 1
			palette := gfx.DefaultTheme(d.dark)
			w.SetTheme(palette)
			w.Invalidate()
			img := w.Snapshot()
			if img == nil {
				t.Fatal("missing frame")
			}
			count := func(c gfx.Color) int {
				n := 0
				for j := 0; j < len(img.Pix); j += 4 {
					if img.Pix[j+3] != 255 {
						t.Fatal("transparent snapshot")
					}
					if gfx.RGB(img.Pix[j], img.Pix[j+1], img.Pix[j+2]) == c {
						n++
					}
				}
				return n
			}
			for _, color := range []gfx.Color{palette.Success, palette.Danger, palette.Accent} {
				if count(color) < 100 {
					t.Fatalf("%s missing chart %v", theme, color)
				}
			}
			if out := os.Getenv("WINUI_PREVIEW_DIR"); out != "" {
				h, err := os.OpenFile(filepath.Join(out, theme+".png"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(h, img)
				if closeErr := h.Close(); err != nil || closeErr != nil {
					t.Fatal(err, closeErr)
				}
			}
		}
		d.Activate(w, 0, pause)
		if d.stop != nil {
			t.Error("pause did not stop sampler")
		}
		d.Activate(w, 0, toggleTheme)
		if d.dark {
			t.Error("theme not changed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
