package main

// v10 标签滚动回归：手动翻页不再被激活标签拉回。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func tabsFixture(t *testing.T, count int) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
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

func TestV10ManualScrollNotPulledBack(t *testing.T) {
	d := tabsFixture(t, 16)
	paintSession(t, d)
	d.ensureTabVisible(d.app.active)
	paintSession(t, d)
	if d.tabScroll == 0 {
		t.Fatal("初始应滚到激活标签")
	}
	// 连续左翻到最左。
	for i := 0; i < 40 && d.tabScroll > 0; i++ {
		d.scrollTabs(-1)
		paintSession(t, d)
	}
	if d.tabScroll != 0 {
		t.Fatalf("左翻未到最左: %d", d.tabScroll)
	}
	paintSession(t, d)
	if d.tabScroll != 0 {
		t.Fatalf("重绘把滚动位置拉回: %d", d.tabScroll)
	}
	if d.app.active != len(d.app.sessions)-1 {
		t.Fatal("翻页不应改变激活标签")
	}
	// 最左端：左箭头禁用（无命中）。
	for _, h := range d.hits.regions {
		if h.action.kind == "tab-scroll" && h.action.n == -1 {
			t.Fatal("最左端左翻仍可点击")
		}
	}
	// 右翻到最右。
	for i := 0; i < 40 && d.tabScroll < d.tabMaxScroll; i++ {
		d.scrollTabs(1)
		paintSession(t, d)
	}
	if d.tabScroll != d.tabMaxScroll {
		t.Fatalf("右翻未到最右: %d/%d", d.tabScroll, d.tabMaxScroll)
	}
	for _, h := range d.hits.regions {
		if h.action.kind == "tab-scroll" && h.action.n == 1 {
			t.Fatal("最右端右翻仍可点击")
		}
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
