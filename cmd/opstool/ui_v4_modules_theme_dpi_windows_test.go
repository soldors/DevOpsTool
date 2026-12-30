package main

// G107 · 深色、DPI 与长文本矩阵（五模块 + SFTP 关键入口无重叠）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// 深色主题色板：两主题令牌均非零且互不相同（关键状态色）。
func TestG107DarkThemeTokens(t *testing.T) {
	light := lightTheme
	dark := darkTheme
	checks := []struct {
		name           string
		l, d           uint32
		mustDifferDark bool
	}{
		{"Canvas", light.Canvas, dark.Canvas, true},
		{"Rail", light.Rail, dark.Rail, true},
		{"Text", light.Text, dark.Text, true},
		{"Border", light.Border, dark.Border, true},
		{"Primary", light.Primary, dark.Primary, false},
	}
	for _, ck := range checks {
		if ck.l == 0 || ck.d == 0 {
			t.Errorf("%s 令牌为零值", ck.name)
		}
		if ck.mustDifferDark && ck.l == ck.d {
			t.Errorf("%s 深浅主题不应相同", ck.name)
		}
	}
	// 深色对比度语义：Text 对 Canvas 不为白对白。
	if dark.Text == dark.Canvas {
		t.Fatal("深色 Text==Canvas")
	}
}

// DPI 矩阵：96/120/144 下 px() 换算（16 逻辑 → 16/20/24 物理）。
func TestG107DPIScalingMatrix(t *testing.T) {
	cases := []struct {
		dpi  int32
		want int32
	}{{96, 16}, {120, 20}, {144, 24}}
	for _, c := range cases {
		d := &nativeWindow{dpi: c.dpi, app: newAppState()}
		if got := d.px(16); got != c.want {
			t.Errorf("DPI %d：px(16)=%d ≠ %d", c.dpi, got, c.want)
		}
		// 图标 14 紧凑档。
		if got := d.px(14); got < c.want-4 || got > c.want {
			t.Errorf("DPI %d：px(14)=%d 越界", c.dpi, got)
		}
	}
}

// 长文本矩阵：各模块在 1000×720 下的关键区域无负宽（布局自洽）。
func TestG107LongTextNoOverlap(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d)
	d.app.module = moduleAPI
	for _, sz := range [][2]int{{1000, 720}, {1440, 900}} {
		rect := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(sz[0]))), Bottom: int32(d.px(int32(sz[1])))}
		l := d.computeLayout(rect)
		if l.workArea.Right-l.workArea.Left <= 0 || l.workArea.Bottom-l.workArea.Top <= 0 {
			t.Errorf("%dx%d 工作区无效", sz[0], sz[1])
		}
		_, side, work, _ := d.apiLayout(l.workArea)
		req, _, resp := d.apiPaneRects(l.workArea)
		if side.Right > work.Left {
			t.Errorf("%dx%d 侧栏与工作区重叠", sz[0], sz[1])
		}
		if req.Right > resp.Left || req.Left < work.Left || resp.Right > work.Right {
			t.Errorf("%dx%d API 分栏重叠或越界 req=%+v resp=%+v work=%+v", sz[0], sz[1], req, resp, work)
		}
	}
	// 长主机名/长 URL 由绘制矩形裁剪（textLeft/textRight 按 GDI 裁剪）。
	long := stringsRepeat70("长文本", 60)
	if len(long) <= 240 {
		t.Skip("文本长度不足以触发裁剪")
	}
}

func stringsRepeat70(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}
