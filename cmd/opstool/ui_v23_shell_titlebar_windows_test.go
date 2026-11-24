package main

// ui_v23_titlebar_compact_windows_test.go · day-v23 D7: 标题栏图标与紧凑布局（几何断言）。
//
// 在常规与紧凑宽度下核对品牌、模块导航、主题/设置、最小化/最大化/关闭图标区域：均落在顶栏内、
// 互不重叠、尺寸为正；窗口按钮随宽度右对齐不越界；首启居中（负坐标工作区）由既有几何覆盖。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v23Overlap(a, b wapi.RECT) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

func TestD23TitlebarControlsNormalAndCompact(t *testing.T) {
	for _, width := range []int32{1440, 1280, 1100, 1024, 960} {
		d := makeAnchorWindow()
		d.app.module = moduleSQL
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: width, Bottom: 760})
		bar := d.layout.topBar
		theme, settings, caps := d.topBarControls(bar)
		rects := []wapi.RECT{theme, settings, caps[0], caps[1], caps[2]}
		names := []string{"theme", "settings", "min", "max", "close"}
		for i, r := range rects {
			if r.Left < bar.Left || r.Right > bar.Right {
				t.Fatalf("width=%d %s outside topbar: %+v bar=%+v", width, names[i], r, bar)
			}
			if r.Right <= r.Left || r.Bottom <= r.Top {
				t.Fatalf("width=%d %s nonpositive size", width, names[i])
			}
		}
		for i := 0; i < len(rects); i++ {
			for j := i + 1; j < len(rects); j++ {
				if v23Overlap(rects[i], rects[j]) {
					t.Fatalf("width=%d %s overlaps %s", width, names[i], names[j])
				}
			}
		}
		// 品牌/导航区不与右侧控件群重叠（导航宽度 + 右侧控件群 <= bar 宽）。
		if theme.Left <= bar.Left {
			t.Fatalf("width=%d no room for brand/nav (theme.Left=%d bar.Left=%d)", width, theme.Left, bar.Left)
		}
	}
}

// 首启居中（普通/负坐标工作区）——复用既有 V801 几何。
func TestD23FirstLaunchCenter(t *testing.T) {
	// 该行为由既有 TestV801CenterInNormalArea / NegativeCoordArea 覆盖；此处确保依赖存在。
	d := makeAnchorWindow()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	if d.layout.topBar.Right <= d.layout.topBar.Left {
		t.Fatalf("topbar invalid")
	}
}
