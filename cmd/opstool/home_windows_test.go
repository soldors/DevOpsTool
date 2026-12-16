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
