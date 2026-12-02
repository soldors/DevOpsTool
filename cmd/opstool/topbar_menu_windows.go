package main

// topbar_menu_windows.go · 顶栏主题下拉。使用统一自绘下拉浮层，
// 与工具栏/右键菜单共享「先离屏完稿，再一次性显窗」的首帧管线。

func (d *nativeWindow) setNativeTheme(dark bool) {
	p := d.preferences()
	p.Theme = condStr(dark, "dark", "light")
	if err := d.applyPreferences(p); err != nil {
		d.setToast("主题保存失败，请检查设置目录")
		return
	}
	d.ApplyThemeAtomic(ThemeMode(dark))
}
