package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV8CompactCountFormat(t *testing.T) {
	cases := []struct {
		count     int
		truncated bool
		want      string
	}{
		{0, false, ""},
		{1, false, "1"},
		{960, false, "960"},
		{1200, false, "1.2k"},
		{5000, false, "5k"},
		{10000, true, "10k+"},
		{12345, false, "12k"},
	}
	for _, tc := range cases {
		if got := formatCompactCount(tc.count, tc.truncated); got != tc.want {
			t.Fatalf("formatCompactCount(%d,%v)=%q want %q", tc.count, tc.truncated, got, tc.want)
		}
	}
}

// TestV8ResultTabsAutoFit 动态页签宽度必须完整包住文字与胶囊，且互不重叠。
func TestV8ResultTabsAutoFit(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d, s := v4TestSession()
		defer p17ReleaseWindowGDI(d, d.painter)
		d.dpi = dpi
		d.painter = newNativePainter(dpi, newTheme(false))
		defer p17ReleaseWindowGDI(d, d.painter)
		d.app.theme = newTheme(false)
		s.result = &resultSnapshot{status: statusDone, eivedRows: 10000, truncated: true,
			elapsed: 392_000_000}
		rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(500)}
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(720)})
		surface, _, ok := newIconBitmap(0, d.px(1200))
		if !ok {
			t.Skip("no DIB")
		}
		defer surface.release()
		d.hits.reset()
		d.paintResults(surface.dc, d.layout)
		var tabs []wapi.RECT
		for _, r := range d.hits.regions {
			if r.action.kind == "restab" {
				tabs = append(tabs, r.rect)
			}
		}
		if len(tabs) != 5 {
			t.Fatalf("dpi=%d 页签命中数量=%d", dpi, len(tabs))
		}
		for i := 1; i < len(tabs); i++ {
			if tabs[i].Left < tabs[i-1].Right {
				t.Fatalf("dpi=%d 页签 %d 与 %d 重叠", dpi, i-1, i)
			}
			if gap := tabs[i].Left - tabs[i-1].Right; gap < d.px(3) || gap > d.px(6) {
				t.Fatalf("dpi=%d 页签间距异常: %d", dpi, gap)
			}
		}
		if w := tabs[0].Right - tabs[0].Left; w < d.px(11)*2+textWidth(surface.dc, d.painter.bodyStrong, "结果")+d.px(16) {
			t.Fatalf("dpi=%d 结果页签宽度不足（胶囊被挤压）: %d", dpi, w)
		}
		_ = rect
	}
}
