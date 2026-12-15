package main

import (
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
	"strings"
	"testing"
)

func TestTracerViewportControls(t *testing.T) {
	d := tracerTestWindow(t)
	d.hwnd = newFilterHostWindow(t)
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	for i := 0; i < 130; i++ {
		sess.ring.Append(msEvent(int64(100+i), float64(i), "SELECT "+itoa(i)))
	}
	sess.ring.Append(msEvent(500, 900, strings.Repeat("SELECT '中文'\n", 80)))
	s := &d.app.tracer
	v := &s.view
	buf := testOffscreenSurface(t, 1100)
	draw := func() { d.hits.reset(); d.paintTracer(buf.dc, box(0, 0, 890, 680)) }
	draw()
	for _, kind := range []string{traceTargetEdit, traceQuickEdit} {
		h := d.sidebarFilterEdit(kind)
		if h == 0 || !wapi.IsWindowVisible(h) {
			t.Fatal(kind, " not visible")
		}
		d.dispatch(act(kind, "", 0))
		q := "1433"
		if kind == traceQuickEdit {
			q = "中文"
		}
		for _, r := range q {
			wapi.SendMessageW(h, 0x102, uintptr(r), 1)
		}
		draw()
		if d.sidebarFilterKeyword(kind) != q || kind == traceQuickEdit && len(d.tracerVisibleEvents()) != 1 || kind == traceTargetEdit && len(d.tracerFilteredTargets()) != 1 {
			t.Fatal("filter", kind, d.sidebarFilterKeyword(kind))
		}
		wapi.SendMessageW(h, 0x100, vkEscape, 0)
		draw()
		if d.sidebarFilterKeyword(kind) != "" {
			t.Fatal("Esc", kind)
		}
	}
	if !v.vbar.Visible || !v.hbar.Visible || s.scroll == 0 {
		t.Fatal("missing scrollbars")
	}
	bottom := s.scroll
	d.windowHover.x, d.windowHover.y = v.table.Left+30, v.table.Top+55
	d.onMouseWheel(120 << 16)
	if s.follow || s.scroll != bottom-3 {
		t.Fatal("wheel", s.scroll, bottom)
	}
	sess.ring.Append(msEvent(501, 23, "SELECT 1"))
	draw()
	if s.scroll != bottom-3 {
		t.Fatal("jumped to new event")
	}
	d.scrollTracer(v.table.Left+50, v.table.Top+50, -120, true)
	if v.hbar.Pos == 0 {
		t.Fatal("horizontal wheel")
	}
	pos := func(x, y int32) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
	drag := func(r wapi.RECT, to int32) {
		x := (r.Left + r.Right) / 2
		d.onMouseDown(pos(x, (r.Top+r.Bottom)/2))
		d.onMouseMove(pos(x, to))
		d.onMouseUp(pos(x, to))
		draw()
	}
	drag(v.vbar.Thumb, v.vbar.Track.Top)
	if s.scroll != 0 || v.drag != nil {
		t.Fatal("scroll thumb", s.scroll)
	}
	d.dispatch(act("tracer-follow", "", 0))
	draw()
	if !s.follow || s.scroll != bottom+1 {
		t.Fatal("follow")
	}
	d.dispatch(act("tracer-row", "", 130))
	draw()
	if !v.sql.Visible {
		t.Fatal("long SQL")
	}
	d.scrollTracer(v.detail.Left+40, v.detail.Top+60, -120, false)
	if v.sql.Pos != 3 {
		t.Fatal("SQL detail wheel")
	}
	edge := v.table.Bottom
	drag(v.split, edge-110)
	if v.table.Bottom > edge-100 || s.splitDrag {
		t.Fatal("divider up", edge, v.table.Bottom)
	}
	drag(v.split, edge)
	if v.table.Bottom < edge-3 {
		t.Fatal("divider down")
	}
	d.dispatch(act("tracer-toolbar-more", "", 0))
	if !d.explorerMenu.open {
		t.Fatal("toolbar overflow dispatch")
	}
	d.explorerMenu.onChoose("tracer-slow-toggle")
	if _, ok := tracerFilterMenuKinds(d)["tracer-slow-error"]; !ok {
		t.Fatal("missing slow menu")
	}
}

func TestTracerLocalAdvancedMatch(t *testing.T) {
	ev := msEvent(42, 650, "select 1")
	ev.ClientHost = "workstation"
	for _, f := range []tracer.FilterSpec{{Databases: []string{"other"}}, {ExcludeDBs: []string{"ORDERS"}}, {AppName: "other"}, {ClientHost: "remote"}, {Schema: "other"}, {Login: "other"}, {SQLID: "41"}} {
		if tracerViewMatches(f, ev) {
			t.Fatalf("ignored %+v", f)
		}
	}
	if !tracerViewMatches(tracer.FilterSpec{Databases: []string{"orders"}, AppName: "ward", ClientHost: "STATION", Login: "SA", SQLID: "42"}, ev) {
		t.Fatal("combined match")
	}
}

func TestTracerExactThreshold(t *testing.T) {
	for _, v := range []string{"NaN", "+Inf", "-1", "1e308s"} {
		if _, ok := tracerParseMS(v); ok {
			t.Fatal(v)
		}
	}
	for input, want := range map[string]string{"750毫秒": "≥750ms", "1.5秒": "≥1.5s"} {
		ms, ok := tracerParseMS(input)
		if !ok || tracerThresholdText(ms) != want {
			t.Fatal(input, ms)
		}
	}
}
