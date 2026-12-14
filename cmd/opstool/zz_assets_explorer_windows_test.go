package main

import (
	"github.com/twgh/xcgui/wapi"
	"testing"
)

func TestAssetsExplorerDragBothWays(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := assetsBugfixWindow(t)
		d.dpi = dpi
		area := box(3, d.px(52), d.px(1280), d.px(700))
		d.layout.workArea = area
		y := area.Top + d.px(140)
		pos := func(x int32) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
		for _, target := range []int32{420, 268, 208, 300} {
			d.hits.reset()
			d.paintAssets(0, area)
			x := area.Left + d.assetsSidebarWidth(area) - d.px(2)
			d.onMouseDown(pos(x))
			if !d.explorerDragging {
				t.Fatalf("dpi=%d no capture", dpi)
			}
			move := pos(area.Left + d.px(target) - d.px(2))
			d.onMouseMove(move)
			d.onMouseUp(move)
			if d.explorerDragging || d.assetsSidebarWidth(area) != d.px(target) {
				t.Fatalf("dpi=%d want=%d got=%d", dpi, target, d.app.inventory.width)
			}
		}
	}
}

func TestAssetsExplorerNativeSearch(t *testing.T) {
	d := assetsBugfixWindow(t)
	d.hwnd = newFilterHostWindow(t)
	d.layout.workArea = v5WorkArea(1280, 800)
	draw := func() { d.hits.reset(); d.paintAssets(0, d.layout.workArea) }
	draw()
	h := d.sidebarFilter.assetHwnd
	if h == 0 || !wapi.IsWindowVisible(h) {
		t.Fatal("missing asset edit")
	}
	d.dispatch(act("inv-search", "", 0))
	if f, _, _ := uiaNativeFocus.Call(); f != h {
		t.Fatal("no focus")
	}
	for _, q := range []string{"订单", "POSTGRES", "10.0.0.9:22", "不存在"} {
		d.app.inventory.cardRow = 4
		for _, c := range q {
			wapi.SendMessageW(h, 0x0102, uintptr(c), 1)
		}
		draw()
		want := 1
		if q == "不存在" {
			want = 0
		}
		if d.app.inventory.search != q || d.app.inventory.cardRow != 0 || len(d.assetRowsFiltered()) != want {
			t.Fatalf("query=%s got=%q rows=%d", q, d.app.inventory.search, len(d.assetRowsFiltered()))
		}
		if q == "订单" {
			for _, r := range d.hits.regions {
				if r.action.kind == "inv-search-clear" {
					d.dispatch(r.action)
					break
				}
			}
		} else {
			wapi.SendMessageW(h, 0x0100, vkEscape, 0)
		}
		if nativeEditText(h) != "" || len(d.assetRowsFiltered()) != 3 {
			t.Fatal("clear failed")
		}
	}
	d.app.module = moduleSQL
	d.syncSidebarFilterEdits()
	if wapi.IsWindowVisible(h) {
		t.Fatal("asset edit visible after module change")
	}
}
