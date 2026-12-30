package main

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
)

func multiResultCoreSnapshot() *core.ResultSnapshot {
	return &core.ResultSnapshot{
		RunID:   "multi-run",
		Columns: []core.Column{{Name: "order_id", TypeName: "int"}},
		Rows: []core.Row{
			{{Value: int64(1), Text: "1"}},
			{{Value: int64(2), Text: "2"}},
		},
		ReadRows: 2,
		AdditionalSets: []core.ResultSet{
			{
				Columns: []core.Column{{Name: "customer_name", TypeName: "nvarchar"}},
				Rows: []core.Row{
					{{Value: "张三", Text: "张三"}},
				},
				ReadRows: 1,
			},
			{
				Columns: []core.Column{{Name: "status", TypeName: "nvarchar"}, {Name: "total", TypeName: "int"}},
				Rows: []core.Row{
					{{Value: "open", Text: "open"}, {Value: int64(9), Text: "9"}},
					{{Value: "closed", Text: "closed"}, {Value: int64(7), Text: "7"}},
					{{Value: "hold", Text: "hold"}, {Value: int64(4), Text: "4"}},
				},
				ReadRows: 3,
			},
		},
		Messages: []string{"PRINT: hello from server", "SQL Server info message"},
	}
}

func resultSetSelectHits(d *nativeWindow) []hitRegion {
	var out []hitRegion
	for _, h := range d.hits.regions {
		if h.action.kind == "result-set-select" {
			out = append(out, h)
		}
	}
	return out
}

func TestMultiResultSetTabStripSwitchingCopyAndRowDetail(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.view = defaultView()
	area := wapi.RECT{Right: d.px(1280), Bottom: d.px(800)}
	d.layout = d.computeLayout(area)
	surface := testOffscreenSurface(t, 1280)
	paint := func() {
		d.hits.reset()
		d.paintResults(surface.dc, d.layout)
	}
	// Single result set: no switch strip at all (pixel/layout behaviour unchanged).
	s.result = liveSnapshot(&core.ResultSnapshot{
		RunID: "single", Columns: []core.Column{{Name: "id"}}, Rows: []core.Row{{{Value: "1", Text: "1"}}}, ReadRows: 1,
	})
	paint()
	if hits := resultSetSelectHits(d); len(hits) != 0 {
		t.Fatalf("single result set must not show switch strip: %d", len(hits))
	}
	// Multi result set: strip shows every set and defaults to set 1.
	s.result = liveSnapshot(multiResultCoreSnapshot())
	if len(s.result.sets) != 3 || s.result.active() != s.result.sets[0] {
		t.Fatalf("multi snapshot sets=%d activeSet=%d", len(s.result.sets), s.result.activeSet)
	}
	paint()
	hits := resultSetSelectHits(d)
	if len(hits) != 3 {
		t.Fatalf("result-set-select hits=%d want 3", len(hits))
	}
	for i, h := range hits {
		if h.action.n != i {
			t.Fatalf("strip hit %d action.n=%d", i, h.action.n)
		}
	}
	if !strings.Contains(hits[0].label, "结果集 1") || !strings.Contains(hits[1].label, "结果集 2") {
		t.Fatalf("strip labels: %q %q", hits[0].label, hits[1].label)
	}
	// Seed an old selection then switch. The old selection must be cleared, sorting
	// and scroll state reset, and all data paths must read result set 2.
	s.view.selected = 0
	s.view.selMode = selCell
	s.view.selRow, s.view.selCol = 0, 0
	s.view.selSnapshot = s.result.sets[0]
	s.view.sortKey, s.view.sortAsc = "order_id", true
	s.view.gridScrollX, s.view.gridScrollY = 33, 44
	d.dispatch(act("result-set-select", "", 1))
	if s.result.activeSet != 1 || s.result.active() != s.result.sets[1] {
		t.Fatalf("activeSet=%d active=%p want set2", s.result.activeSet, s.result.active())
	}
	if s.view.selected != -1 || s.view.selMode != selNone || s.view.selSnapshot != nil ||
		s.view.sortKey != "" || s.view.gridScrollX != 0 || s.view.gridScrollY != 0 {
		t.Fatalf("selection/sort/scroll not reset: %+v", s.view)
	}
	d.layout = d.computeLayout(area)
	paint()
	if d.gridPaint.snapshot != s.result.sets[1] {
		t.Fatal("painted grid did not follow active result set 2")
	}
	active := s.result.active()
	if len(active.columns) != 1 || active.columns[0].label != "customer_name" {
		t.Fatalf("active columns=%+v", active.columns)
	}
	s.view.selected = 0
	got, ok := d.resultRowCopyText()
	if !ok || got != rowOriginal(active, 0, active.columns) || got != "张三" {
		t.Fatalf("copy row after switch = %q ok=%v", got, ok)
	}
	if !d.openRowDetailFromAction(action{}) {
		t.Fatal("row detail did not open from active set")
	}
	if d.modal.rowDetail == nil || d.modal.rowDetail.snapshot != s.result.sets[1] || d.modal.rowDetail.sourceIndex != 0 {
		t.Fatalf("row detail snapshot not result set 2: %+v", d.modal.rowDetail)
	}
	d.closeModal()
}

func TestMultiResultSetMessagesAndMemoryRelease(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSQL
	s.result = liveSnapshot(multiResultCoreSnapshot())
	if len(s.result.serverMessages) != 2 || s.result.serverMessages[0] != "PRINT: hello from server" {
		t.Fatalf("serverMessages not transferred: %+v", s.result.serverMessages)
	}
	// Switching carries serverMessages to the active view as well.
	d.dispatch(act("result-set-select", "", 1))
	if len(s.result.active().serverMessages) != 2 {
		t.Fatal("active set lost serverMessages")
	}
	buf := testOffscreenSurface(t, 1000)
	s.view.resultTab = resultTabMessages
	before := gdiHandleCount()
	d.paintMessages(buf.dc, wapi.RECT{Right: 1000, Bottom: 420}, s)
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("paintMessages grew GDI: %d -> %d", before, after)
	}
	// Closing the tab must drop every set slice reference.
	res := s.result
	children := res.sets
	d.app.sessions = []*session{s}
	d.app.active = 0
	d.removeQuerySession(0)
	if s.result != nil || len(res.sets) != 0 || res.activeSet != 0 {
		t.Fatalf("result set slices not released: sets=%d active=%d", len(res.sets), res.activeSet)
	}
	for _, set := range children {
		if set != nil && (set.raw != nil || set.columns != nil || set.rows != nil || set.nulls != nil) {
			t.Fatal("result set child still holds data after tab close")
		}
	}
}
