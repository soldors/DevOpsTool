package main

// topbar_menu_windows.go · 顶栏主题下拉。使用统一自绘下拉浮层，
// 与工具栏/右键菜单共享「先离屏完稿，再一次性显窗」的首帧管线。

func (d *nativeWindow) setNativeTheme(dark bool) {
	if dark == d.app.theme.dark {
		return
	}
	d.app.theme = newTheme(dark)
	d.painter.theme = d.app.theme
	// 主题切换后图标位图缓存键(shape,edge,color)中的 color 已全部失效，释放旧位图避免
	// 仅在达到上限时才回收；随后按新主题色按需重建。
	d.painter.releaseIconBitmaps()
	// 所有下拉/菜单离屏缓存也按旧主题保存，必须丢弃以免再次打开时闪旧主题。
	releaseAllPopupBuffers()
	for _, pane := range d.panes {
		pane.ApplyTheme(dark, d.dpi)
	}
	d.setToast(condStr(dark, "已切换到深色主题", "已切换到浅色主题"))
	d.invalidate()
}

func (d *nativeWindow) showThemeSettings() {
	if d.hwnd == 0 {
		return
	}
	_, settings, _ := d.topBarControls(d.layout.topBar)
	d.openToolPopup("theme", settings)
}
