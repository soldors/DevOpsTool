package main

import (
	"fmt"
	"strings"
	"testing"

	"opstool/internal/adapters/tracer"
)

func TestTracerTopSQLScrollAndMultiColumnSort(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	for i := 0; i < 50; i++ {
		ev := msEvent(int64(i+1), float64(100+i), fmt.Sprintf("SELECT * FROM t%d WHERE id = %d", i, i))
		ev.Fingerprint = fmt.Sprintf("fp%02d", i)
		sess.ring.Append(ev)
	}
	top := d.tracerTopSQL()
	if len(top) != 50 {
		t.Fatalf("top sql rows=%d want50", len(top))
	}
	// Make all sortable columns independent and non-monotonic in source order.
	for i := range top {
		top[i].Calls = int64(i + 1)
		top[i].TotalMS = float64(51 - i)
		top[i].MaxMS = float64((i*13)%50 + 1)
		top[i].TotalLogical = int64((i*17)%50 + 1)
		top[i].Errors = int64((i * 23) % 50)
	}
	s := &d.app.tracer
	for _, key := range []string{"calls", "total", "avg", "max", "logical", "errors"} {
		s.topSortKey, s.topSortDesc = key, true
		got := d.tracerTopSQLSorted()
		if len(got) != 50 {
			t.Fatalf("sorted len=%d", len(got))
		}
		for i := 1; i < len(got); i++ {
			if tracerTopSortValue(got[i-1], key) < tracerTopSortValue(got[i], key) {
				t.Fatalf("top sort %s not descending at %d: %v < %v", key, i, tracerTopSortValue(got[i-1], key), tracerTopSortValue(got[i], key))
			}
		}
	}
	// toggling the same column flips direction, unknown key is refused.
	s.topSortKey, s.topSortDesc = "total", true
	d.tracerTopSortBy("calls")
	if s.topSortKey != "calls" || !s.topSortDesc {
		t.Fatal("top sort first click should select calls desc")
	}
	d.tracerTopSortBy("calls")
	if s.topSortDesc || tracerTopSortValue(d.tracerTopSQLSorted()[0], "calls") > tracerTopSortValue(d.tracerTopSQLSorted()[49], "calls") {
		t.Fatal("top sort second click should ascend")
	}
	s.topSortKey, s.topSortDesc = "total", true
	d.tracerTopSortBy("bogus")
	if s.topSortKey != "total" || !s.topSortDesc {
		t.Fatal("invalid top sort key changed state")
	}

	surf, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surf.release()
	area := box(0, 0, d.px(760), d.px(220))
	s.detailTab = 2
	s.view.detail = area
	d.hits.reset()
	d.paintTracerTopSQL(surf.dc, area)
	bar := &s.view.topBar
	if !bar.Visible || bar.Content != 50 || bar.Viewport <= 0 || bar.Viewport >= 50 {
		t.Fatalf("top scrollbar not visible/metrics=%+v", *bar)
	}
	if bar.Track.Right <= bar.Track.Left || bar.Track.Bottom <= bar.Track.Top {
		t.Fatalf("top scrollbar track missing: %+v", bar.Track)
	}
	before := bar.Pos
	d.scrollTracer(area.Left+10, area.Top+50, -120, false)
	if bar.Pos <= before {
		t.Fatalf("top scroll wheel did not advance: before=%d after=%d", before, bar.Pos)
	}
	// top sort header hits exist with sortable keys; non-sortable SQL column has none.
	sortHits := map[string]bool{}
	row00 := 0
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-top-sort" {
			sortHits[h.action.a] = true
		}
		if h.action.kind == "tracer-top-row" {
			row00++
		}
	}
	for _, k := range []string{"calls", "total", "avg", "max", "logical", "errors"} {
		if !sortHits[k] {
			t.Fatalf("missing top sort hit %q", k)
		}
	}
	if row00 == 0 {
		t.Fatal("no visible top row hits")
	}
	// Repaint after scroll and open a top row right-click menu.
	d.hits.reset()
	d.paintTracerTopSQL(surf.dc, area)
	var rowHit *hitRegion
	for i := range d.hits.regions {
		if d.hits.regions[i].action.kind == "tracer-top-row" {
			rowHit = &d.hits.regions[i]
			break
		}
	}
	if rowHit == nil {
		t.Fatal("top row hit missing after scroll")
	}
	cx, cy := (rowHit.rect.Left+rowHit.rect.Right)/2, (rowHit.rect.Top+rowHit.rect.Bottom)/2
	if !d.openTracerContextMenu(cx, cy) || !d.explorerMenu.open {
		t.Fatal("top row right-click menu unreachable")
	}
	labels := ""
	for _, it := range d.explorerMenu.items {
		labels += it.label + "|"
	}
	for _, want := range []string{"在 SQL 编辑器中打开", "复制示例 SQL", "按此指纹筛选"} {
		if !strings.Contains(labels, want) {
			t.Fatalf("top row menu missing %q: %s", want, labels)
		}
	}
	wantFP := d.tracerTopSQLSorted()[rowHit.action.n].Fingerprint
	d.explorerMenu.onChoose("filter-fp")
	if s.filter.Fingerprint == "" || s.filter.Fingerprint != wantFP {
		t.Fatalf("filter by fingerprint failed: %q", s.filter.Fingerprint)
	}
}

func TestTracerSidebarEnginePillsNoOverlapAndMySQLPGRouting(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := uiGateWindow(dpi, dpi == 144)
		defer p17ReleaseWindowGDI(d, d.painter)
		d.app.module = moduleTrace
		d.app.tracer = newTracerState()
		d.app.tracer.enabled = true
		d.app.assets = []asset{
			{id: "ms1", name: "orders-ms", driver: "SQL Server", host: "10.0.0.1", port: "1433", db: "Orders", kind: moduleSQL},
			{id: "or1", name: "hr-ora", driver: "Oracle", host: "10.0.0.2", port: "1521", db: "ORCL", kind: moduleSQL},
			{id: "my1", name: "shop-my", driver: "MySQL", host: "10.0.0.5", port: "3306", db: "shop", kind: moduleSQL},
			{id: "pg1", name: "stat-pg", driver: "PostgreSQL", host: "10.0.0.6", port: "5432", db: "stat", kind: moduleSQL},
		}
		d.app.settings.LocalOracle.Disabled = false
		surf := testOffscreenSurface(t, d.px(1200))
		side := box(0, 0, d.px(300), d.px(680))
		d.hits.reset()
		d.paintTracerSidebar(surf.dc, side)
		var pills []hitRegion
		for _, h := range d.hits.regions {
			if h.action.kind == "tracer-engine-filter" {
				pills = append(pills, h)
			}
		}
		if len(pills) != 6 {
			t.Fatalf("dpi=%d engine pills=%d want6", dpi, len(pills))
		}
		keys := map[string]bool{}
		for i, p := range pills {
			keys[p.action.a] = true
			if p.rect.Left < side.Left || p.rect.Right > side.Right || p.rect.Top < side.Top || p.rect.Bottom > side.Bottom {
				t.Fatalf("dpi=%d pill %q out of sidebar: %+v", dpi, p.action.a, p.rect)
			}
			for j := i + 1; j < len(pills); j++ {
				q := pills[j].rect
				a := p.rect
				if a.Left < q.Right && q.Left < a.Right && a.Top < q.Bottom && q.Top < a.Bottom {
					t.Fatalf("dpi=%d pills overlap: %q %+v vs %q %+v", dpi, p.action.a, p.rect, pills[j].action.a, q)
				}
			}
		}
		for _, k := range []string{"", "ms", "or", "my", "pg", "local"} {
			if !keys[k] {
				t.Fatalf("dpi=%d missing pill %q", dpi, k)
			}
		}
		// routing: both new engines appear as targets and filter correctly
		targets := d.tracerTargets()
		got := map[string]tracer.Engine{}
		for _, tg := range targets {
			got[tg.assetID] = tg.engine
		}
		if got["my1"] != tracer.EngineMySQL || got["pg1"] != tracer.EnginePostgres {
			t.Fatalf("target routing=%v", got)
		}
		d.app.tracer.engineFilter = "my"
		if f := d.tracerFilteredTargets(); len(f) != 1 || f[0].assetID != "my1" || f[0].engine.Badge() != "MY" {
			t.Fatalf("mysql filter=%+v", f)
		}
		d.app.tracer.engineFilter = "pg"
		if f := d.tracerFilteredTargets(); len(f) != 1 || f[0].assetID != "pg1" || f[0].engine.Badge() != "PG" {
			t.Fatalf("pg filter=%+v", f)
		}
		d.app.tracer.engineFilter = ""
		d.hits.reset()
		d.paintTracerSidebar(surf.dc, side)
		for _, id := range []string{"my1", "pg1"} {
			found := false
			for _, h := range d.hits.regions {
				if h.action.kind == "tracer-target" && h.action.a == id {
					found = true
				}
			}
			if !found {
				t.Fatalf("dpi=%d target %s missing from painted sidebar", dpi, id)
			}
		}
	}
}
