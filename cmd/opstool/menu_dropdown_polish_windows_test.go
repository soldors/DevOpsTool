package main

import (
	"fmt"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestDropdownMenuWithoutIconsHasNoLeftGutterAndRendersCheckmark(t *testing.T) {
	items := []explorerMenuEntry{
		{label: "5 秒", checked: true},
		{label: "10 秒"},
		{label: "60 秒"},
	}
	hasIcon, hasCheck := menuItemsFeatures(items)
	if hasIcon || !hasCheck {
		t.Fatalf("text dropdown features = icon:%v check:%v, want false/true", hasIcon, hasCheck)
	}

	for _, dpi := range []int32{96, 144} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("dpi%d-dark%v", dpi, dark), func(t *testing.T) {
				d := uiGateWindow(dpi, dark)
				defer p17ReleaseWindowGDI(d, d.painter)
				edge := d.px(320)
				surface, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Skip("no memory DIB")
				}
				defer surface.release()
				d.hits.reset()
				rect := box(d.px(20), d.px(20), d.px(220), d.px(150))
				d.explorerMenu = explorerMenuState{open: true, items: items, header: "刷新频率", hover: -1, focus: -1}
				d.paintMenuAt(surface.dc, rect)
				if len(d.explorerMenu.itemRects) != len(items) {
					t.Fatalf("itemRects=%d want %d", len(d.explorerMenu.itemRects), len(items))
				}
				pal := d.ws()
				pxAt := func(x, y int32) uint32 { return pixels[int(y)*int(edge)+int(x)] & 0xffffff }
				leftmostInk := func(r wapi.RECT, x0, x1, y0, y1 int32) int32 {
					for x := x0; x <= x1; x++ {
						for y := y0; y <= y1; y++ {
							if pxAt(x, y) != pal.Surface&0xffffff {
								return x
							}
						}
					}
					return -1
				}
				headerTop := rect.Top + d.px(menuPadding)
				headerInk := leftmostInk(wapi.RECT{}, rect.Left+d.px(4), rect.Left+d.px(90),
					headerTop+d.px(3), headerTop+d.px(menuHeaderHeight)-d.px(3))
				plain := d.explorerMenu.itemRects[1]
				itemInk := leftmostInk(plain, plain.Left+d.px(4), plain.Left+d.px(90),
					plain.Top+d.px(4), plain.Bottom-d.px(4))
				if headerInk < 0 || itemInk < 0 {
					t.Fatalf("missing text ink: header=%d item=%d", headerInk, itemInk)
				}
				if delta := itemInk - headerInk; delta > d.px(3) || delta < -d.px(3) {
					t.Fatalf("no-icon item text is not left-aligned to header: headerInk=%d itemInk=%d delta=%d", headerInk, itemInk, delta)
				}
				if itemInk > rect.Left+d.px(16) {
					t.Fatalf("item text still starts after old icon gutter: itemInk=%d rect.Left=%d", itemInk, rect.Left)
				}

				checked := d.explorerMenu.itemRects[0]
				checkArea := box(checked.Right-d.px(24), checked.Top+d.px(4), d.px(16), checked.Bottom-checked.Top-d.px(8))
				checkedBg := blendColor(pal.Surface, pal.Accent, 0.08)
				checkPixels, accentPixels := 0, 0
				for y := checkArea.Top; y < checkArea.Bottom; y++ {
					for x := checkArea.Left; x < checkArea.Right; x++ {
						if pxAt(x, y) != checkedBg&0xffffff {
							checkPixels++
							if pxAt(x, y) == pal.Accent&0xffffff {
								accentPixels++
							}
						}
					}
				}
				t.Logf("checked check pixels=%d accent=%d bg=%06x accent=%06x", checkPixels, accentPixels, checkedBg, pal.Accent)
				if checkPixels == 0 {
					t.Fatalf("checked row has no checkmark pixels in %+v", checkArea)
				}
				if accentPixels == 0 {
					t.Fatalf("checked row checkmark has no accent-colored pixels in %+v", checkArea)
				}
				if got := pxAt(checked.Right-d.px(30), (checked.Top+checked.Bottom)/2); got != checkedBg&0xffffff {
					t.Fatalf("checked row selection background=%06x want %06x", got, checkedBg&0xffffff)
				}
				unchecked := d.explorerMenu.itemRects[1]
				plainArea := box(unchecked.Right-d.px(24), unchecked.Top+d.px(4), d.px(16), unchecked.Bottom-unchecked.Top-d.px(8))
				for y := plainArea.Top; y < plainArea.Bottom; y++ {
					for x := plainArea.Left; x < plainArea.Right; x++ {
						if pxAt(x, y) != pal.Surface&0xffffff {
							t.Fatalf("unchecked row right side is not pure surface at %d,%d: %06x", x, y, pxAt(x, y))
						}
					}
				}
			})
		}
	}
}

func TestDropdownMenuWidthsAndIconMenuCompatibility(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	surface := testOffscreenSurface(t, 2000)
	plain := explorerMenuEntry{label: "5 秒", checked: true}
	withoutIcon := d.menuEntryWidthFor(surface.dc, plain, false, true)
	withIcon := d.menuEntryWidthFor(surface.dc, plain, true, true)
	if withoutIcon >= withIcon {
		t.Fatalf("no-icon width=%d must be smaller than icon width=%d", withoutIcon, withIcon)
	}
	if got := d.menuEntryWidth(surface.dc, plain); got != d.menuEntryWidthFor(surface.dc, plain, true, false) {
		t.Fatalf("menuEntryWidth compatibility contract changed: got=%d want %d", got, d.menuEntryWidthFor(surface.dc, plain, true, false))
	}

	iconItems := []explorerMenuEntry{
		{label: "收藏", icon: menuIconStar, checked: true},
		{label: "复制", icon: menuIconCopy},
	}
	hasIcon, hasCheck := menuItemsFeatures(iconItems)
	if !hasIcon || hasCheck {
		t.Fatalf("icon menu features = icon:%v check:%v, want true/false", hasIcon, hasCheck)
	}
	copyItem := iconItems[1]
	oldWidth := d.menuEntryWidth(surface.dc, copyItem)
	if got := d.menuEntryWidthFor(surface.dc, copyItem, true, false); got != oldWidth {
		t.Fatalf("hasIcon width=%d old menuEntryWidth=%d", got, oldWidth)
	}
	want := d.px(10) + d.px(menuIconSize) + d.px(8) + textWidth(surface.dc, d.painter.menu, copyItem.label) + d.px(20)
	if oldWidth != want {
		t.Fatalf("legacy icon-column width=%d want=%d", oldWidth, want)
	}
}
