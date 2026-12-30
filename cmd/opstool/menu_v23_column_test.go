package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV23ColumnHeaderContextMenu(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.theme = newTheme(false)
	res := &resultSnapshot{status: statusDone, eivedRows: 3}
	res.columns = []column{{key: "a", label: "交易时间"}, {key: "b", label: "ID"}}
	for i := 0; i < 3; i++ {
		res.rows = append(res.rows, cellRow{"a": "2026", "b": "1"})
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
	var header wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "grid-col" {
			header = h.rect
			break
		}
	}
	if header.Right == 0 {
		t.Skip("no column header hit")
	}
	d.showColumnContextMenu((header.Left+header.Right)/2, (header.Top+header.Bottom)/2)
	if !d.explorerMenu.open {
		t.Fatal("列头右键未弹出菜单")
	}
	found := false
	for _, it := range d.explorerMenu.items {
		if it.label == "复制列名" {
			found = true
		}
	}
	if !found {
		t.Fatal("列头菜单缺少复制列名")
	}
	sortIndex := -1
	for i, it := range d.explorerMenu.items {
		if it.kind == "col-sort-asc" {
			if it.disabled {
				t.Fatal("ascending sort must be enabled")
			}
			sortIndex = i
		}
	}
	if sortIndex < 0 {
		t.Fatal("column menu missing ascending sort")
	}
	d.explorerMenuChoose(sortIndex)
	if s.view.sortKey != "a" || !s.view.sortAsc {
		t.Fatalf("sort state=%q asc=%v", s.view.sortKey, s.view.sortAsc)
	}
	if d.explorerMenu.open {
		t.Fatal("menu should close after choosing sort")
	}
}
