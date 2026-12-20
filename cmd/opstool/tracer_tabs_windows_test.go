package main

import (
	"opstool/internal/adapters/tracer"
	"testing"
)

func TestTracerTabsOverflowMenu(t *testing.T) {
	d := tracerTestWindow(t)
	s := &d.app.tracer
	surface := testOffscreenSurface(t, 2100)
	for i := 0; i < 12; i++ {
		s.sessions = append(s.sessions, &tracerSession{id: i, connName: tracerTabTitle(s.sessions, "orders"), engine: tracer.EngineMSSQL, ring: tracer.NewRing(1)})
	}
	if s.sessions[11].connName != "orders #12" {
		t.Fatal("duplicate tab number")
	}
	s.active = 11
	paint := func(width int32, overflow bool) {
		t.Helper()
		d.hits.reset()
		d.paintTracerTabs(surface.dc, box(0, 0, d.px(width), d.px(40)))
		var visible, more, closeHit bool
		limit := d.px(width)
		for _, h := range d.hits.regions {
			switch h.action.kind {
			case "tracer-tabs-all", "tracer-tab-step":
				limit = min(limit, h.rect.Left)
				if h.action.kind == "tracer-tabs-all" {
					more = true
				}
			case "tracer-tab":
				if h.rect.Right > limit {
					t.Fatal("tab overlaps navigation")
				}
				if h.action.n == s.active {
					visible = true
				}
			case "tracer-tab-close":
				if h.action.n == s.active && h.rect.Right-h.rect.Left == d.px(18) {
					closeHit = true
				}
			}
		}
		if !visible || !closeHit || more != overflow {
			t.Fatalf("active=%d width=%d visible=%t close=%t more=%t", s.active, width, visible, closeHit, more)
		}
	}
	paint(450, true)
	d.tracerDispatch(act("tracer-tabs-all", "", 0))
	m := d.explorerMenu
	if len(m.items) != 12 || !m.items[11].checked || m.onChoose == nil {
		t.Fatal("incomplete tab menu")
	}
	m.onChoose(m.items[0].kind)
	if s.active != 0 {
		t.Fatal("menu did not activate first tab")
	}
	paint(450, true)
	d.tracerDispatch(act("tracer-tab-step", "", 1))
	if s.active != 1 {
		t.Fatal("next tab")
	}
	d.tracerCloseTab(1)
	if tracerTabTitle(s.sessions, "orders") != "orders #2" {
		t.Fatal("missing reusable number")
	}
	m.onChoose(m.items[11].kind)
	if s.active != 10 {
		t.Fatal("selection did not follow session ID")
	}
	paint(230, true)
	s.sessions = s.sessions[:2]
	s.active = 1
	paint(800, false)
}
