package main

// v10 标签滚动回归：手动翻页不再被激活标签拉回。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func tabsFixture(t *testing.T, count int) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	d.painter.release()
	d.painter = newNativePainter(96, newTheme(false))
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.theme = newTheme(false)
	for i := 0; i < count; i++ {
		s := &session{id: d.app.nextID, name: "新建查询 " + string(rune('1'+i)) + ".sql", view: defaultView()}
		d.app.nextID++
		d.app.sessions = append(d.app.sessions, s)
	}
	d.app.active = len(d.app.sessions) - 1
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(720)})
	return d
}

func paintSession(t *testing.T, d *nativeWindow) {
	t.Helper()
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	d.hits.reset()
	d.paintSessionBar(surface.dc, d.layout)
	surface.release()
}

func TestV10ArrowsStepActiveTab(t *testing.T) {
	d := tabsFixture(t, 16)
	paintSession(t, d)
	d.activateSession(d.app.active)
	paintSession(t, d)
	if d.tabScroll == 0 {
		t.Fatal("初始应滚到激活标签")
	}
	// 左箭头：激活标签依次前移（8 → 7 → 6 …）。
	start := d.app.active
	for i := 1; i <= 3; i++ {
		d.activateSession(d.app.active - 1)
		paintSession(t, d)
		if d.app.active != start-i {
			t.Fatalf("左移第 %d 步激活=%d 期望 %d", i, d.app.active, start-i)
		}
	}
	// 到第一个后左箭头禁用。
	d.activateSession(0)
	paintSession(t, d)
	for _, h := range d.hits.regions {
		if h.action.kind == "tab-step" && h.action.n == -1 {
			t.Fatal("首个标签仍可左移")
		}
	}
	// 右箭头逐步后移，最后一个禁用。
	for d.app.active < len(d.app.sessions)-1 {
		d.activateSession(d.app.active + 1)
	}
	paintSession(t, d)
	for _, h := range d.hits.regions {
		if h.action.kind == "tab-step" && h.action.n == 1 {
			t.Fatal("最后一个标签仍可右移")
		}
	}
	// 手动滚轮滚动不被激活标签拉回：滚到最左后重绘保持。
	d.tabScroll = 0
	paintSession(t, d)
	if d.tabScroll != 0 {
		t.Fatalf("重绘把滚动位置拉回: %d", d.tabScroll)
	}
}

func TestV10TabWidthStableAcrossActivation(t *testing.T) {
	d := tabsFixture(t, 6)
	paintSession(t, d)
	widths := append([]int32(nil), d.tabWidths...)
	d.app.active = 3
	paintSession(t, d)
	for i := range widths {
		if widths[i] != d.tabWidths[i] {
			t.Fatalf("标签 %d 宽度随激活态变化: %d -> %d", i, widths[i], d.tabWidths[i])
		}
	}
}
