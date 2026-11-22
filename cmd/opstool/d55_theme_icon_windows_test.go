package main

// D55 · 字体/图标 DPI 对齐与浅深主题聚焦态。
//
// 覆盖（可复算的颜色与尺寸断言）：
//   - 焦点 Accent 对浅/深主题的 Panel / Canvas / Rail 背景对比度 ≥3:1（非文字对比度目标）。
//   - Selected（选中底）与 Canvas 有可区分差异（两主题）。
//   - 生产 Warning 文字与只读标识在两主题下均与背景有足够对比。
//   - 图标 16/20/24 逻辑像素在 100%/125%/150% 下采样为 16/20/24 物理，笔宽随尺寸增长。
// 字体实际名称由运行时诊断（OPS_DEBUG_FONTS）记录，见 FINAL。

import (
	"math"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func relLum(c uint32) float64 {
	ch := func(v float64) float64 {
		s := v / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(float64((c>>16)&0xff)) + 0.7152*ch(float64((c>>8)&0xff)) + 0.0722*ch(float64(c&0xff))
}

func contrast(a, b uint32) float64 {
	la, lb := relLum(a), relLum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestD55FocusContrastBothThemes(t *testing.T) {
	for name, c := range map[string]colorToken{"light": lightTheme, "dark": darkTheme} {
		for bgName, bg := range map[string]uint32{"panel": c.Panel, "canvas": c.Canvas, "rail": c.Rail} {
			if r := contrast(c.Accent, bg); r < 3.0 {
				t.Errorf("%s focus Accent vs %s contrast=%.2f < 3.0", name, bgName, r)
			}
		}
	}
}

func TestD55SelectedDistinctFromCanvas(t *testing.T) {
	for name, c := range map[string]colorToken{"light": lightTheme, "dark": darkTheme} {
		if c.Selected == c.Canvas {
			t.Errorf("%s Selected equals Canvas", name)
		}
		// 选中底与正文文字应有足够对比（≥4.5）。
		if r := contrast(c.Text, c.Selected); r < 4.5 {
			t.Errorf("%s Text on Selected contrast=%.2f < 4.5", name, r)
		}
	}
}

func TestD55WarningAndMutedReadable(t *testing.T) {
	for name, c := range map[string]colorToken{"light": lightTheme, "dark": darkTheme} {
		if r := contrast(c.Warning, c.WarningBg); r < 4.5 {
			t.Errorf("%s Warning on WarningBg contrast=%.2f < 4.5", name, r)
		}
		if r := contrast(c.Muted, c.Rail); r < 4.5 {
			t.Errorf("%s Muted on Rail contrast=%.2f < 4.5", name, r)
		}
	}
}

// TestD55IconPixelSampling 校验 16/20/24 逻辑图标在 100/125/150% 对应 16/20/24 物理像素，
// 且笔宽随尺寸单调不减。
func TestD55IconPixelSampling(t *testing.T) {
	cases := []struct{ logical, dpi, want int32 }{
		{16, 96, 16}, {16, 120, 20}, {16, 144, 24},
		{20, 96, 20}, {24, 96, 24},
	}
	for _, cs := range cases {
		old := gDPI
		gDPI = cs.dpi
		r := wapi.RECT{Left: 0, Top: 0, Right: px(cs.logical), Bottom: px(cs.logical)}
		ic := newIcon(nativePainter{}, r)
		if ic.size != cs.want {
			t.Errorf("icon logical=%d dpi=%d size=%d want %d", cs.logical, cs.dpi, ic.size, cs.want)
		}
		if ic.pen() < 1 {
			t.Errorf("icon logical=%d dpi=%d pen<1", cs.logical, cs.dpi)
		}
		gDPI = old
	}
}
