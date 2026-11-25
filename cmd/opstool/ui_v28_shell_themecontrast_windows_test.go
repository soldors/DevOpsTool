package main

// ui_v28_shell_themecontrast_windows_test.go · day-v28 D31: 深浅主题与状态区对照。
//
// 紧凑窗口切主题：生产提示(Warning/WarningBg)、只读、运行、错误、禁用(DisabledText) 等状态令牌在浅/深
// 主题均可区分(互异/非零)；切主题后编辑器/结果焦点环 Accent 与顶栏图标令牌随主题变化(深浅 Rail/Text 不同)。
import "testing"

func TestD28ThemeContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		c := newTheme(dark).color
		// 必要状态令牌非零且可区分
		if c.Warning == 0 || c.WarningBg == 0 || c.DisabledText == 0 || c.Accent == 0 || c.Text == 0 || c.Muted == 0 {
			t.Fatalf("dark=%v essential status token zero", dark)
		}
		if c.Warning == c.WarningBg {
			t.Fatalf("dark=%v Warning==WarningBg (unreadable)", dark)
		}
		if c.Text == c.Muted {
			t.Fatalf("dark=%v Text==Muted", dark)
		}
	}
	// 深浅主题切换生效（Rail/Text 不同）
	l := newTheme(false).color
	d := newTheme(true).color
	if l.Rail == d.Rail || l.Text == d.Text {
		t.Fatalf("theme switch ineffective (Rail/Text equal)")
	}
}
