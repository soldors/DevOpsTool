package main

// ui_night30_shell_theme_windows_test.go · night-v30 D38/D39: 浅色对比/深色图标与焦点（颜色令牌）。
//
// 浅色：正文/辅助/警告/注意底色令牌互不相同(可读区分)；深色：Rail/Text 与浅色不同(主题切换生效)；
// 焦点 Accent 在两主题均定义。实像素对照见 D38/D39 shots。
import "testing"

func TestN30LightContrastTokens(t *testing.T) {
	c := newTheme(false).color
	pairs := [][2]uint32{{c.Text, c.Muted}, {c.Text, c.Warning}, {c.Warning, c.WarningBg}}
	for _, p := range pairs {
		if p[0] == p[1] { t.Fatalf("light tokens not distinct: %08x", p[0]) }
	}
	if c.Text == 0 || c.Accent == 0 || c.Warning == 0 { t.Fatalf("light essential token zero") }
}

func TestN30DarkVsLightTheme(t *testing.T) {
	light := newTheme(false).color
	dark := newTheme(true).color
	if light.Rail == dark.Rail || light.Text == dark.Text {
		t.Fatalf("dark theme not different from light (Rail/Text equal)")
	}
	// 焦点 Accent 两主题均定义
	if light.Accent == 0 || dark.Accent == 0 { t.Fatalf("accent undefined") }
}
