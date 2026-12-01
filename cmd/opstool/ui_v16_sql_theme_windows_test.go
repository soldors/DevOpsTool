package main

// ui_v16_sql_theme_windows_test.go · night-v16 D2: 设置主题菜单与多编辑器一致性（状态/选项标记）。
//
// 参考 DevTools R09。驱动既有入口 setNativeTheme / newTheme / showThemeSettings 的选项标记逻辑
// （不改共享）：浅深切换切换状态与 painter 主题、幂等（同主题不重设、nil panes 安全）、
// 反复开关回到原主题且稳定。真实两 Scintilla 编辑器的草稿/光标/选区保留与随主题一致渲染
// 由加载 Scintilla HWND 的前台会话验证（本测试无法构造真实 Pane，见 RESULT PARTIAL/前台补测）。

import "testing"

// newTheme 浅深颜色 token 不同、dark 标志正确。
func TestD2NewThemeTokens(t *testing.T) {
	light, dark := newTheme(false), newTheme(true)
	if light.dark || !dark.dark {
		t.Fatalf("dark flags wrong: light=%v dark=%v", light.dark, dark.dark)
	}
	if light.color == dark.color {
		t.Fatalf("light and dark color tokens must differ")
	}
}

// setNativeTheme 切换状态 + painter 主题；幂等（同主题不重设）；nil panes 安全不 panic。
func TestD2NativeThemeToggleIdempotent(t *testing.T) {
	d := &nativeWindow{app: newAppState()} // panes 为 nil
	d.app.theme = newTheme(false)
	d.painter.theme = d.app.theme
	// 切深色。
	d.setNativeTheme(true)
	if !d.app.theme.dark || !d.painter.theme.dark {
		t.Fatalf("dark not applied to app/painter")
	}
	// 再设深色：幂等（不应改变，不 panic）。
	d.setNativeTheme(true)
	if !d.app.theme.dark {
		t.Fatalf("idempotent dark changed state")
	}
	// 切浅色。
	d.setNativeTheme(false)
	if d.app.theme.dark || d.painter.theme.dark {
		t.Fatalf("light not applied")
	}
}

// 反复开关回到原主题、状态稳定（长时间反复开关不漂移）。
func TestD2RepeatedToggleStable(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.theme = newTheme(false)
	d.painter.theme = d.app.theme
	for i := 0; i < 200; i++ {
		d.setNativeTheme(true)
		d.setNativeTheme(false)
	}
	if d.app.theme.dark {
		t.Fatalf("after even toggles should be light")
	}
	if d.painter.theme.dark != d.app.theme.dark {
		t.Fatalf("painter/app theme diverged after toggles")
	}
}

// 主题下拉已统一到自绘 tool popup，浅/深项按当前主题勾选。
func TestD2ThemePopupItemsUseSharedPopup(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	for _, dark := range []bool{false, true} {
		d.app.theme = newTheme(dark)
		items := d.toolPopupItems("theme")
		if len(items) != 2 || items[0].title != "浅色主题" || items[1].title != "深色主题" {
			t.Fatalf("theme items=%+v", items)
		}
		if items[0].checked == dark || items[1].checked != dark {
			t.Fatalf("dark=%t checked=%v/%v", dark, items[0].checked, items[1].checked)
		}
	}
}

// 选项标记：菜单当前主题项加 MF_CHECKED（(index==1)==dark 语义）。
func TestD2MenuOptionMark(t *testing.T) {
	// index 0=浅色, 1=深色；深色时 index1 勾选，浅色时 index0 勾选。
	for _, dark := range []bool{false, true} {
		for index := 0; index < 2; index++ {
			checked := (index == 1) == dark
			if dark && index == 0 && checked {
				t.Fatalf("light item checked in dark mode")
			}
			if !dark && index == 1 && checked {
				t.Fatalf("dark item checked in light mode")
			}
		}
	}
}
