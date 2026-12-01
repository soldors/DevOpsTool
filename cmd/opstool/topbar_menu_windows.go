package main

// topbar_menu_windows.go · 顶栏主题下拉。使用统一自绘下拉浮层，
// 与工具栏/右键菜单共享「先离屏完稿，再一次性显窗」的首帧管线。

func (d *nativeWindow) setNativeTheme(dark bool) {
	d.ApplyThemeAtomic(ThemeMode(dark))
}

func (d *nativeWindow) showThemeSettings() {
	if d.hwnd == 0 {
		return
	}
	_, settings, _ := d.topBarControls(d.layout.topBar)
	d.openToolPopup("theme", settings)
}
