package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func paintTabsWithCount(t *testing.T, count int) (*nativeWindow, map[string]wapi.RECT) {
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
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	d.hits.reset()
	d.paintSessionBar(surface.dc, d.layout)
	surface.release()
	out := map[string]wapi.RECT{}
	for _, h := range d.hits.regions {
		if h.action.kind == "tab-step" || h.action.kind == "tab-list" {
			out[h.action.kind+":"+string(rune('0'+int(h.action.n+1)))] = h.rect
		}
	}
	return d, out
}

func TestV9TabOverflowControls(t *testing.T) {
	_, none := paintTabsWithCount(t, 0)
	if len(none) != 0 {
		t.Fatalf("未溢出却显示切换控件: %+v", none)
	}
	d, many := paintTabsWithCount(t, 16)
	hasList := false
	arrows := 0
	for k := range many {
		if len(k) >= 8 && k[:8] == "tab-list" {
			hasList = true
		}
		if len(k) >= 8 && k[:8] == "tab-step" {
			arrows++
		}
	}
	if !hasList || arrows == 0 {
		t.Fatalf("溢出时切换控件缺失: %+v", many)
	}
	// 箭头是否禁用随滚动位置联动（活动标签始终自动可见，端点处对应箭头禁用）。
	// 滚到最左时左翻禁用；滚到最右时右翻禁用。
	d.app.active = 0
	d.tabScroll = 0
	d.hits.reset()
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintSessionBar(surface.dc, d.layout)
	for _, h := range d.hits.regions {
		if h.action.kind == "tab-step" && h.action.n == -1 {
			t.Fatal("最左端左翻应禁用")
		}
	}
	d.scrollTabs(1)
	if d.tabScroll <= 0 {
		t.Fatalf("右翻未改变偏移: %d", d.tabScroll)
	}
}

func TestV9TabListPopup(t *testing.T) {
	d, _ := paintTabsWithCount(t, 8)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(720)})
	d.openToolbarPopup("tabs", wapi.RECT{Left: d.px(100), Top: d.px(6), Right: d.px(122), Bottom: d.px(32)})
	if !d.toolPopup.open || d.toolPopup.kind != "tabs" {
		t.Fatal("标签列表弹窗未打开")
	}
	if len(d.toolPopup.items) != len(d.app.sessions) {
		t.Fatalf("标签列表项数量 %d != %d", len(d.toolPopup.items), len(d.app.sessions))
	}
	before := d.app.active
	d.toolPopupChoose(1)
	if d.app.active != 1 {
		t.Fatalf("列表切换未生效: %d (before %d)", d.app.active, before)
	}
}
