package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v24Grid(t *testing.T) (*nativeWindow, *session, map[string]wapi.RECT) {
	t.Helper()
	d, s, _ := completionTestWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &d.windowHover
	d.app.theme = newTheme(false)
	res := &resultSnapshot{status: statusDone, eivedRows: 6}
	res.columns = []column{{key: "a", label: "A"}, {key: "b", label: "B"}, {key: "c", label: "C"}}
	for i := 0; i < 6; i++ {
		res.rows = append(res.rows, cellRow{"a": "1", "b": "2", "c": "3"})
	}
	s.result = res
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintResults(surface.dc, d.layout)
	cells := map[string]wapi.RECT{}
	for _, h := range d.hits.regions {
		if h.action.kind == "cell" {
			cells[h.action.a+"-"+v24Itoa(h.action.n)] = h.rect
		}
	}
	return d, s, cells
}

func v24Itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b []byte
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	return string(b)
}

func mousePoint(r wapi.RECT) uintptr {
	return uintptr((r.Left+r.Right)/2) | uintptr((r.Top+r.Bottom)/2)<<16
}

func TestV24ClickSelectsImmediately(t *testing.T) {
	d, s, cells := v24Grid(t)
	a := cells["a-1"]
	b := cells["a-1"]
	if a.Right == 0 {
		t.Skip("no cell")
	}
	d.onMouseDown(mousePoint(a))
	if s.view.selRow != 1 || s.view.selCol != 0 || s.view.selMode != selCell {
		t.Fatalf("单击未立即生效: row=%d col=%d mode=%d", s.view.selRow, s.view.selCol, s.view.selMode)
	}
	// 不抬起鼠标，直接点击下一格：必须立即切换到新格。
	b = cells["b-2"]
	d.onMouseDown(mousePoint(b))
	if s.view.selRow != 2 || s.view.selCol != 1 {
		t.Fatalf("第二次点击滞后一拍: row=%d col=%d", s.view.selRow, s.view.selCol)
	}
}

func TestV24DragSelectsRectangle(t *testing.T) {
	d, s, cells := v24Grid(t)
	start := cells["a-1"]
	end := cells["c-4"]
	if start.Right == 0 || end.Right == 0 {
		t.Skip("no cells")
	}
	d.onMouseDown(mousePoint(start))
	d.onMouseMove(mousePoint(end))
	if s.view.selMode != selRange {
		t.Fatalf("拖拽未进入矩形选区: mode=%d", s.view.selMode)
	}
	r0, r1, c0, c1, ok := d.selectedBounds(s)
	if !ok || r0 != 1 || r1 != 4 || c0 != 0 || c1 != 2 {
		t.Fatalf("矩形范围=%d..%d,%d..%d ok=%v", r0, r1, c0, c1, ok)
	}
	d.onMouseUp(mousePoint(end))
	if d.gridSelecting {
		t.Fatal("松手后拖拽状态未复位")
	}
	if s.view.selMode != selRange {
		t.Fatal("松手后选区被清空")
	}
}
