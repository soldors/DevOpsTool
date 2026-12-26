package main

import "github.com/twgh/xcgui/wapi"

type tracerViewport struct {
	selectedID string
	sessionID  int

	area, table, detail, split wapi.RECT
	vbar, hbar, sql            SlimScrollBarCore
	topBar                     SlimScrollBarCore
	drag                       *SlimScrollBarCore
	inset                      int32
	wheel                      [4]int
}

func (d *nativeWindow) tracerSplitHeight(area wapi.RECT, h int32) int32 {
	available := max(0, area.Bottom-area.Top-1)
	lo := min(available/2, d.px(30+tracerRowH*2))
	hi := available - min(available/2, d.px(104))
	return max(lo, min(h, hi))
}

func (d *nativeWindow) drawTraceBars(dc uintptr, bars ...*SlimScrollBarCore) {
	for _, bar := range bars {
		if bar.Visible {
			bar.Draw(d.painter, dc, d.ws().Surface, d.app.theme.dark)
		}
	}
}

func (d *nativeWindow) setTracerPosition(bar *SlimScrollBarCore, pos int64) {
	s := &d.app.tracer
	bar.SetMetrics(bar.Viewport, bar.Content, pos)
	if bar == &s.view.vbar {
		s.scroll = int(bar.Pos)
		s.follow = bar.Pos == bar.MaxPos
	}
	d.invalidate()
}

func (d *nativeWindow) scrollTracer(x, y int32, delta int, horizontal bool) {
	s := &d.app.tracer
	if !horizontal && !d.modal.open && !d.confirm.open && s.sidebarTab == 0 && inside(s.targetsView, x, y) {
		s.targetWheel += delta
		s.targetOffset = max(0, min(s.targetMax, s.targetOffset-s.targetWheel/120))
		s.targetWheel %= 120
		d.invalidate()
		return
	}
	if s.activeSession() == nil || d.modal.open || d.confirm.open {
		return
	}
	v := &s.view
	bar, i, step := &v.vbar, 0, int64(3)
	if inside(v.detail, x, y) {
		if s.detailTab == 2 {
			bar, i = &v.topBar, 3
		} else {
			bar, i = &v.sql, 1
		}
	} else if !inside(v.table, x, y) {
		return
	} else if horizontal {
		bar, i, step = &v.hbar, 2, int64(d.px(60))
	}
	if !bar.Visible {
		return
	}
	v.wheel[i] += delta
	ticks := v.wheel[i] / 120
	v.wheel[i] %= 120
	if ticks != 0 {
		d.setTracerPosition(bar, bar.Pos-int64(ticks)*step)
	}
}

func (d *nativeWindow) beginTracerDrag(x, y int32) bool {
	s := &d.app.tracer
	if d.app.module != moduleTrace || !s.enabled || s.activeSession() == nil || d.modal.open || d.confirm.open {
		return false
	}
	v := &s.view
	if inside(v.split, x, y) {
		s.splitDrag = true
		v.inset = v.table.Bottom - y
	} else {
		for _, bar := range []*SlimScrollBarCore{&v.vbar, &v.hbar, &v.sql, &v.topBar} {
			if bar.Visible && bar.OnMouseDown(int(x), int(y)) {
				v.drag = bar
				d.setTracerPosition(bar, bar.Pos)
				break
			}
		}
		if v.drag == nil {
			return false
		}
	}
	if d.hwnd != 0 {
		procSetCapture.Call(d.hwnd)
	}
	d.invalidate()
	return true
}

func (d *nativeWindow) moveTracerDrag(x, y int32) bool {
	s := &d.app.tracer
	v := &s.view
	if s.splitDrag {
		height := d.tracerSplitHeight(v.area, y+v.inset-v.area.Top)
		s.splitRatio = float64(height) / float64(max(1, v.area.Bottom-v.area.Top))
		d.invalidate()
		return true
	}
	if v.drag != nil {
		if changed, pos := v.drag.OnMouseMove(int(x), int(y)); changed {
			d.setTracerPosition(v.drag, pos)
		}
		return true
	}
	return false
}

func (d *nativeWindow) endTracerDrag(release bool) bool {
	s := &d.app.tracer
	if !s.splitDrag && s.view.drag == nil {
		return false
	}
	s.splitDrag = false
	if s.view.drag != nil {
		s.view.drag.OnMouseUp()
		s.view.drag = nil
	}
	if release && d.hwnd != 0 {
		procReleaseCapture.Call()
	}
	d.invalidate()
	return true
}
