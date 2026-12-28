package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"math"
	"testing"
	"time"
)

type dataPage struct {
	t              Table
	tree           Tree
	cols           []Column
	count, cells   int
	selected       uint64
	reversed, menu bool
	notice         Feedback
	now            time.Time
}

func (p *dataPage) RowKey(i int) uint64 {
	p.count++
	if p.reversed {
		return uint64(1000000 - i)
	}
	return uint64(i + 1)
}
func (p *dataPage) CellText(i int, k uint64) string { p.cells++; return "项目" }
func (p *dataPage) Draw(f *host.Frame) {
	px := f.Px
	p.cells, p.count = 0, 0
	p.t.Draw(f, f.ID(1), 1, rect(px(10), px(45), px(300), px(217)), p.cols, 1000000, p)
	r := rect(px(310), px(45), px(410), px(217))
	p.tree.Draw(f, f.ID(2), 2, r)
	p.notice.Tooltip(f, 2, r, "查看")
	p.notice.drawAt(f, p.now)
}
func (p *dataPage) Drag(id host.WidgetID, c host.CommandID, pt gfx.Point, start bool) bool {
	return c == 1 && p.t.Resize(p.cols, id, pt.X, start)
}
func (p *dataPage) Activate(w *host.Window, id host.WidgetID, c host.CommandID) {
	switch c {
	case 1:
		p.selected = p.t.Row(id)
	case 2:
		p.selected = p.tree.Node(id)
	case 3:
		p.menu = false
		p.notice.Toast(w, "已复制", false)
	}
}
func (p *dataPage) Context(w *host.Window, id host.WidgetID, c host.CommandID, at gfx.Point) {
	p.menu = p.t.Row(id) != 0 && OpenContextMenu(w, id, at, []MenuItem{{Command: 5, Label: "不可用", Disabled: true}, {Command: 3, Label: "复制"}})
}
func TestDataViewport(t *testing.T) {
	if a, b := ListRange(math.MaxInt, math.MaxInt, 112, 28); a != math.MaxInt-4 || b != math.MaxInt {
		t.Fatal(a, b)
	}
	for _, h := range []int32{-1, 0, 27} {
		if a, b := ListRange(100, 5, h, 28); a != 0 || b != 0 {
			t.Fatal(a, b)
		}
	}
	var tree Tree
	nodes := []TreeNode{{Key: 1, Expanded: true}, {Key: 2, Depth: 1, Expanded: true}, {Key: 3, Depth: 2}, {Key: 4}}
	if tree.Reset(nodes) != nil || tree.Count() != 4 || !tree.Toggle(1) || tree.Count() != 2 || !tree.Toggle(1) || tree.Count() != 4 || tree.Toggle(3) {
		t.Fatal("tree state")
	}
	for _, bad := range [][]TreeNode{{{Key: 1}, {Key: 1}}, {{}}, {{Key: 1, Depth: 1}}, {{Key: 1}, {Key: 2, Depth: 2}}} {
		if tree.Reset(bad) == nil || tree.Count() != 4 {
			t.Fatal("non-atomic reset")
		}
	}
	p := &dataPage{tree: tree, cols: []Column{{Key: 5, Width: 120, MinWidth: 60}, {Key: 9, MinWidth: 70}}, now: time.Now()}
	if e := host.Run(func(a *host.App) error {
		w, e := a.Open(host.Options{Width: 440, Height: 260}, p)
		if e != nil {
			return e
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		send := func(m uintptr, x, y int32) {
			x = x * w.DPI() / 96
			y = y * w.DPI() / 96
			win32.Send(h, m, 0, uintptr(uint16(x))|uintptr(uint16(y))<<16)
			win32.Update(h)
		}
		draw()
		if p.count != 5 || p.cells != 10 || len(p.t.rows) != 5 || p.t.Header(p.t.columns[0].header) != 5 {
			t.Fatalf("virtual rows %d cells %d", p.count, p.cells)
		}
		send(0x201, 48, 88)
		p.reversed = true
		draw()
		send(0x202, 48, 88)
		if p.selected != 0 {
			t.Fatal("stale row press")
		}
		p.t.Offset = math.MaxInt
		draw()
		send(0x201, 48, 88)
		send(0x202, 48, 88)
		if p.selected != 5 || p.t.Offset != 999995 {
			t.Fatal(p.selected, p.t.Offset)
		}
		win32.Send(h, 0x7b, h, ^uintptr(0))
		draw()
		if !p.menu {
			t.Fatal("keyboard context menu")
		}
		win32.Send(h, 0x100, 13, 0)
		draw()
		if p.menu || p.notice.message != "已复制" {
			t.Fatal("disabled item or menu dispatch")
		}
		p.now = time.Now().Add(3 * time.Second)
		send(0x200, 345, 88)
		if p.notice.hover != 2 || p.notice.message != "" {
			t.Fatal("toast expiry / hover")
		}
		p.now = p.now.Add(time.Second)
		draw()
		send(0x201, 345, 88)
		send(0x202, 345, 88)
		if p.selected != 2 {
			t.Fatal("tree click", p.selected)
		}
		send(0x201, 127, 55)
		send(0x200, 410, 55)
		send(0x202, 410, 55)
		if p.cols[0].Width != 220 || len(p.t.columns) != 2 {
			t.Fatal("lost grip", p.cols)
		}
		send(0x201, 227, 55)
		send(0x202, 1, 55)
		if p.cols[0].Width != 60 {
			t.Fatal("minimum", p.cols)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	for _, dpi := range []int32{96, 144, 192} {
		p.t.drag.dpi = dpi
		p.t.columns[0].box = rect(0, 0, 100*dpi/96, 10)
		id := p.t.columns[0].grip
		if !p.t.Resize(p.cols, id, 0, true) || !p.t.Resize(p.cols, id, 30*dpi/96, false) || p.cols[0].Width != 130 {
			t.Fatal(dpi, p.cols)
		}
	}
}
