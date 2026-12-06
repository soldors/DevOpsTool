package main

// topbar_menu_windows.go · 顶栏主题下拉。使用统一自绘下拉浮层，
// 与工具栏/右键菜单共享「先离屏完稿，再一次性显窗」的首帧管线。

func (d *nativeWindow) setNativeTheme(dark bool) {
	if d == nil || d.app == nil {
		return
	}
	before := d.app.settings
	next := before
	next.Theme = condStr(dark, "dark", "light")
	if next.Theme != before.Theme {
		if err := saveSettingsChanges(before, next); err != nil {
			d.setToast("主题设置保存失败")
			return
		}
	}
	d.ApplyThemeAtomic(ThemeMode(dark))
}

func (d *nativeWindow) showThemeSettings() {
	if d.hwnd == 0 {
		return
	}
	d.openSettings()
}
