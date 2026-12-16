package main

import (
	"opstool/internal/homemon"
	"runtime"
	"testing"
	"time"
)

func TestHomeLifecycle(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleHome
	d.home.ready = true
	d.syncHome()
	defer d.home.mon.Close()
	if !d.home.mon.Running() {
		t.Fatal("not running")
	}
	d.home.minimized = true
	d.syncHome()
	if d.home.mon.Running() {
		t.Fatal("minimized")
	}
	d.home.minimized = false
	d.syncHome()
	if !d.home.mon.Running() {
		t.Fatal("restore")
	}
	d.app.module = moduleSQL
	d.syncHome()
	if d.home.mon.Running() {
		t.Fatal("hidden")
	}
}
func TestHomePaint(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{true, false} {
			d := &nativeWindow{dpi: dpi, app: newAppState()}
			d.app.module = moduleHome
			d.paintHover = &d.windowHover
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(dpi, d.app.theme)
			edge := d.px(1120)
			surface, _, ok := newIconBitmap(0, edge)
			if !ok {
				t.Fatal("DIB")
			}
			for i := 0; i < 60; i++ {
				d.home.mon.History = append(d.home.mon.History, homemon.Snapshot{At: time.Now().Add(time.Duration(i-60) * 5 * time.Second), Values: [5]float64{float64(i), 54, 60, 1, 2}})
			}
			for _, w := range []int32{760, 1120} {
				for _, id := range []string{"", "analytics-prod"} {
					d.home.target = id
					d.home.showLocal = id != "" && dark
					d.paintFrame(surface.dc, box(0, 0, d.px(w), d.px(540)), false)
					if d.home.list.Right >= d.home.side.Left || d.home.anchors["target"].Right >= d.home.anchors["interval"].Left || d.home.anchors["refresh"].Right > d.layout.workArea.Right {
						t.Fatal("overlap", w, dpi)
					}
				}
			}
			surface.release()
			d.painter.release()
		}
	}
}

func TestHomePreferencesAndPause(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleHome
	d.app.settings.HomePins = "analytics-prod"
	d.home.mon.Paused = true
	d.home.ready = true
	d.home.mon.History = []homemon.Snapshot{{Sessions: 42}}
	d.syncHome()
	if rows := d.homePins(); len(rows) != 1 || rows[0].id != "analytics-prod" {
		t.Fatal(rows)
	}
	d.switchModule(moduleSQL)
	d.switchModule(moduleHome)
	if d.home.mon.Running() || d.home.latest().Sessions != 42 {
		t.Fatal("manual pause lost")
	}
	d.homeAction(act("home", "pause", 0))
	defer d.home.mon.Close()
	if !d.home.mon.Running() {
		t.Fatal("resume failed")
	}
	d.switchModule(moduleSQL)
	if d.home.mon.Running() {
		t.Fatal("switch failed to stop")
	}
}

func TestHomeChartPausePixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, newTheme(false))
		edge := d.px(360)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Fatal("DIB")
		}
		c := d.painter.col()
		end := time.Now()
		for _, mode := range []string{"continuous", "paused", "missing"} {
			d.painter.fillRect(surface.dc, box(0, 0, edge, edge), c.Panel)
			a, b := homemon.Empty(), homemon.Empty()
			a.At = end.Add(-2 * time.Minute)
			b.At = end
			a.Values[0], b.Values[0] = 50, 50
			b.Break = mode == "paused"
			if mode == "missing" {
				a.Values[0] = -1
			}
			d.home.mon.History = []homemon.Snapshot{a, b}
			d.homePlot(surface.dc, box(0, 0, d.px(336), d.px(120)), 0, c.Accent)
			flushIconGDI.Call()
			marked, total := 0, 0
			for x := d.px(220); x < d.px(330); x++ {
				total++
				for y := d.px(58); y <= d.px(62); y++ {
					if pixels[y*edge+x]&0xffffff != c.Panel {
						marked++
						break
					}
				}
			}
			t.Log(dpi, mode, marked, total)
			if mode == "missing" && marked != 0 || mode == "continuous" && marked != total || mode == "paused" && (marked == 0 || marked == total) {
				t.Fatal("wrong gap style")
			}
		}
		surface.release()
		d.painter.release()
	}
}
