package main

import (
	"github.com/twgh/xcgui/wapi"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHomeOverviewNavigation(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	for _, key := range []string{"sql", "api", "ssh", "all"} {
		d.app.module = moduleHome
		inv := &d.app.inventory
		inv.search, inv.env, inv.cardRow, inv.detailsOpen = "old", "prod", 9, true
		d.homeAction(act2("home", "overview", key))
		if d.app.module != moduleAssets || inv.kind != key || inv.env != "all" || inv.search != "" || inv.cardRow != 0 || inv.detailsOpen {
			t.Fatal(key, *inv)
		}
	}
}
func TestHomeTraceSources(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	dir := t.TempDir()
	d.app.tracer.snapshotDir = dir
	d.app.tracer.sessions = []*tracerSession{{id: 4, connName: "active", started: time.Now()}}
	file := filepath.Join(dir, "db-a-20261216-101112.json")
	for _, path := range []string{file, filepath.Join(dir, "other.json")} {
		if err := os.WriteFile(path, []byte("not decoded"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d.app.module = moduleHome
	d.enterHome()
	d.home.sideOffset = 3
	d.homeAction(act("home", "filter", 4))
	rows := d.home.items
	if len(rows) != 2 || d.home.sideOffset != 0 {
		t.Fatal(rows)
	}
	found := false
	for _, v := range rows {
		if v.id == file && v.name == "快照 · db-a" && v.at.Hour() == 10 {
			found = true
		} else if v.traceID != 4 {
			t.Fatal(v)
		}
	}
	if !found {
		t.Fatal(rows)
	}
}
func TestHomeIndependentScroll(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	h := &d.home
	h.pinList, h.side = box(100, 10, 80, 100), box(10, 10, 80, 100)
	h.pinLimit, h.sideLimit = 2, 2
	d.scrollHome(wapi.POINT{X: 120, Y: 30}, -120)
	if h.pinOffset != 1 || h.sideOffset != 0 {
		t.Fatal("pin scroll")
	}
	d.scrollHome(wapi.POINT{X: 20, Y: 30}, -120)
	if h.pinOffset != 1 || h.sideOffset != 1 {
		t.Fatal("recent scroll")
	}
}
