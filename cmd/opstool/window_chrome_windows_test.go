package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestWindowCaptionKeepsTopBarControlsClickable(t *testing.T) {
	for _, dpi := range [...]int32{96, 120, 144} {
		d := &nativeWindow{dpi: dpi}
		client := box(0, 0, d.px(1000), d.px(720))
		bar := box(0, 0, client.Right, d.px(topBarHeight))
		theme, settings, captions := d.topBarControls(bar)
		tabs := d.topBarModules(bar, theme.Left)
		buttons := append([]wapi.RECT{theme, settings}, captions[:]...)
		buttons = append(buttons, tabs[:]...)
		for _, maximized := range [...]bool{false, true} {
			d.maximized = maximized
			for _, r := range buttons {
				if got := d.hitTestClient(client, (r.Left+r.Right)/2, (r.Top+r.Bottom)/2); got != hitClient {
					t.Errorf("DPI=%d maximized=%t: control %+v hit=%d", dpi, maximized, r, got)
				}
			}
			for _, x := range [...]int32{d.px(40), (tabs[len(tabs)-1].Right + theme.Left) / 2} {
				if got := d.hitTestClient(client, x, bar.Bottom/2); got != hitCaption {
					t.Errorf("DPI=%d maximized=%t: title bar x=%d hit=%d", dpi, maximized, x, got)
				}
			}
			if got := d.hitTestClient(client, d.px(50), bar.Bottom+d.px(40)); got != hitClient {
				t.Errorf("DPI=%d maximized=%t: content hit=%d", dpi, maximized, got)
			}
		}
		d.maximized = false
		if got := d.hitTestClient(client, client.Right/2, 0); got != 12 {
			t.Errorf("DPI=%d: top resize edge hit=%d, want HTTOP", dpi, got)
		}
	}
}

func TestInitialWindowRectCenteredInWorkArea(t *testing.T) {
	tests := []struct {
		dpi    int32
		size   string
		area   wapi.RECT
		width  int32
		height int32
	}{
		{96, "", box(0, 0, 1920, 1040), 1280, 800},
		{144, "", box(-1920, 40, 1920, 1040), 1700, 980},
		{96, "800x600", box(40, 0, 1024, 728), 800, 600},
		{144, "1920x1080", box(0, 32, 1024, 668), 1000, 608},
	}
	for _, tc := range tests {
		d := &nativeWindow{dpi: tc.dpi, startSize: tc.size}
		got := d.initialWindowRect(tc.area)
		want := box(
			tc.area.Left+(tc.area.Right-tc.area.Left-tc.width)/2,
			tc.area.Top+(tc.area.Bottom-tc.area.Top-tc.height)/2,
			tc.width, tc.height,
		)
		if got != want {
			t.Errorf("DPI=%d size=%q work area=%+v: got %+v, want %+v", tc.dpi, tc.size, tc.area, got, want)
		}
	}
}
