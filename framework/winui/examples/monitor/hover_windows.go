package main

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

var _ host.HoverDamageView = (*dashboard)(nil)

func monitorContains(r gfx.Rect, p gfx.Point) bool {
	return r.Left <= p.X && p.X < r.Right && r.Top <= p.Y && p.Y < r.Bottom
}

func monitorUnion(a, b gfx.Rect) gfx.Rect {
	return gfx.Rect{
		Left: min(a.Left, b.Left), Top: min(a.Top, b.Top),
		Right: max(a.Right, b.Right), Bottom: max(a.Bottom, b.Bottom),
	}
}

func (d *dashboard) resetHover(client gfx.Rect) {
	d.hoverClient = client
	d.hoverControlN = 0
	d.hoverCardN = 0
	d.hoverReady = false
}

func (d *dashboard) addHoverControl(r gfx.Rect) {
	if d.hoverControlN < len(d.hoverControls) {
		d.hoverControls[d.hoverControlN] = r
		d.hoverControlN++
	}
}

func (d *dashboard) addHoverCard(r gfx.Rect) {
	if d.hoverCardN < len(d.hoverCards) {
		d.hoverCards[d.hoverCardN] = r
		d.hoverCardN++
	}
}

// HoverDamage covers the exact top-bar controls and chart cards drawn by the
// overview. A union answers cross-target moves, so the old hover is cleared
// and the new hover is drawn in one local frame. The process view has row
// hover, header shortcuts, scrollbars and a native edit, so it conservatively
// requests a full repaint.
func (d *dashboard) HoverDamage(from, to gfx.Point) (gfx.Rect, bool) {
	if d.processes || !d.hoverReady || !monitorContains(d.hoverClient, from) || !monitorContains(d.hoverClient, to) {
		return gfx.Rect{}, false
	}
	var out gfx.Rect
	any := false
	add := func(r gfx.Rect) {
		if r.Right <= r.Left || r.Bottom <= r.Top {
			return
		}
		if !any {
			out, any = r, true
			return
		}
		out = monitorUnion(out, r)
	}
	for i := 0; i < d.hoverControlN; i++ {
		r := d.hoverControls[i]
		if monitorContains(r, from) || monitorContains(r, to) {
			add(r)
		}
	}
	for i := 0; i < d.hoverCardN; i++ {
		r := d.hoverCards[i]
		if monitorContains(r, from) || monitorContains(r, to) {
			add(r)
		}
	}
	if !any {
		return gfx.Rect{}, true
	}
	return out, true
}
