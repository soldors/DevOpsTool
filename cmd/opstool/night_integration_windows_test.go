package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func reviewWithWindow(t *testing.T, fn func(*nativeWindow, uintptr)) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen := acquireDC(0)
	if screen == 0 {
		t.Fatal("screen DC unavailable")
	}
	defer freeDC(0, screen)
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	defer d.painter.release()
	var buffer paintBuffer
	if !buffer.prepare(screen, 1440, 900) {
		t.Fatal("offscreen GDI buffer unavailable")
	}
	defer buffer.release()
	fn(d, buffer.dc)
}

func reviewHit(d *nativeWindow, kind, arg string, number int) (hitRegion, bool) {
	for _, region := range d.hits.regions {
		if region.action.kind == kind && (arg == "" || region.action.a == arg) &&
			(number < 0 || region.action.n == number) {
			return region, true
		}
	}
	return hitRegion{}, false
}

func reviewHitCenter(d *nativeWindow, r wapi.RECT) (hitRegion, bool) {
	return d.hits.at((r.Left+r.Right)/2, (r.Top+r.Bottom)/2)
}

func TestReviewAssetCardButtonClicks(t *testing.T) {
	reviewWithWindow(t, func(d *nativeWindow, dc uintptr) {
		d.app.module = moduleAssets
		d.paintFrame(dc, box(0, 0, 1000, 720), false)
		for _, kind := range []string{"asset-detail", "asset-open"} {
			button, found := reviewHit(d, kind, "orders-prod", -1)
			if !found {
				t.Errorf("%s missing", kind)
				continue
			}
			hit, _ := reviewHitCenter(d, button.rect)
			if hit.action.kind != kind {
				t.Errorf("%s resolves to %s for mouse clicks", kind, hit.action.kind)
			}
			if kind == "asset-detail" {
				d.dispatch(hit.action)
				d.paintFrame(dc, box(0, 0, 1000, 720), false)
				if _, found := reviewHit(d, "asset-detail-close", "", -1); !found {
					t.Error("demo asset details did not open")
				}
			}
		}
	})
}

func TestReviewAssetCategoryDispatch(t *testing.T) {
	reviewWithWindow(t, func(d *nativeWindow, dc uintptr) {
		d.app.module = moduleAssets
		d.paintFrame(dc, box(0, 0, 1000, 720), false)
		for _, change := range []struct{ kind, arg string }{
			{"inv-kind-pick", "sql"}, {"inv-env-pick", "prod"},
		} {
			r, found := reviewHit(d, change.kind, change.arg, -1)
			if !found {
				t.Errorf("missing %s", change.kind)
				continue
			}
			hit, _ := reviewHitCenter(d, r.rect)
			d.dispatch(hit.action)
		}
		if d.app.inventory.kind != "sql" || d.app.inventory.env != "prod" {
			t.Errorf("categories remained %q / %q", d.app.inventory.kind, d.app.inventory.env)
		}
	})
}

func TestReviewAssetLastCardReachable(t *testing.T) {
	reviewWithWindow(t, func(d *nativeWindow, dc uintptr) {
		d.app.module = moduleAssets
		one := d.app.assets[0]
		d.app.assets = nil
		for i := 0; i < 20; i++ {
			one.id = fmt.Sprintf("review-%02d", i)
			d.app.assets = append(d.app.assets, one)
		}
		rect := box(0, 0, 1000, 720)
		d.paintFrame(dc, rect, false)
		d.windowHover.active, d.windowHover.x, d.windowHover.y = true, 400, 400
		for i := 0; i < 25; i++ {
			d.onMouseWheel(uintptr(65416) << 16) // WHEEL_DELTA is -120.
		}
		d.paintFrame(dc, rect, false)
		if _, found := reviewHit(d, "asset-open", "review-19", -1); !found {
			t.Error("last asset still has no open action after 25 wheel steps")
		}
	})
}

func TestReviewSQLShowsCurrentTabAfterAddingMany(t *testing.T) {
	reviewWithWindow(t, func(d *nativeWindow, dc uintptr) {
		for id := 3; id <= 12; id++ {
			d.app.sessions = append(d.app.sessions, &session{
				id: id, name: fmt.Sprintf("新建查询 %d.sql", id),
				assetID: "orders-prod", view: defaultView(),
			})
		}
		d.app.active = len(d.app.sessions) - 1
		for _, width := range []int32{1000, 760} {
			d.app.inspector = true
			d.paintFrame(dc, box(0, 0, width, 720), false)
			if _, found := reviewHit(d, "tab", "", d.app.active); !found {
				t.Errorf("width %d: active SQL session index %d has no visible tab", width, d.app.active)
			}
			if _, found := reviewHit(d, "tab-new", "", -1); !found {
				t.Errorf("width %d: new SQL tab action disappeared", width)
			}
			for _, direction := range []int{-1, 1} {
				if _, found := reviewHit(d, "tab-cycle", "", direction); !found {
					t.Errorf("width %d: missing tab navigation %d", width, direction)
				}
			}
		}
	})
}

func TestReviewSQLTargetShowsDatabaseAndReadOnly(t *testing.T) {
	target := asset{name: "orders-prod", db: "sales_database", env: envProd, readOnly: true}
	label, readOnly := sqlTargetCaption(&target)
	if !strings.Contains(label, target.env.label()) || !strings.Contains(label, target.db) || !readOnly {
		t.Fatalf("target caption = %q, readOnly = %v", label, readOnly)
	}
}

func TestReviewAPIRequestDetailsKeepsEditingAndSaving(t *testing.T) {
	reviewWithWindow(t, func(d *nativeWindow, dc uintptr) {
		d.app.module = moduleAPI
		d.app.api.detailsOpen = true
		for _, width := range []int32{1000, 950, 760} {
			d.paintFrame(dc, box(0, 0, width, 720), false)
			url, found := reviewHit(d, "api-url", "", -1)
			if !found || url.rect.Right-url.rect.Left <= 20 {
				t.Errorf("width %d: URL has %d px, text inset needs 20 px", width, url.rect.Right-url.rect.Left)
			}
			if _, found := reviewHit(d, "api-req-save", "", -1); !found {
				t.Errorf("width %d: Save is unreachable with details open", width)
			}
		}
	})
}
