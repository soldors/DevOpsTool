package main

import (
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	createThemeMenu  = user32.NewProc("CreatePopupMenu")
	appendThemeMenu  = user32.NewProc("AppendMenuW")
	trackThemeMenu   = user32.NewProc("TrackPopupMenu")
	destroyThemeMenu = user32.NewProc("DestroyMenu")
)

func (d *nativeWindow) setNativeTheme(dark bool) {
	if dark == d.app.theme.dark {
		return
	}
	d.app.theme = newTheme(dark)
	d.painter.theme = d.app.theme
	// 主题切换后图标位图缓存键(shape,edge,color)中的 color 已全部失效，释放旧位图避免
	// 仅在达到上限时才回收；随后按新主题色按需重建。
	d.painter.releaseIconBitmaps()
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
	menu, _, _ := createThemeMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyThemeMenu.Call(menu)
	const checked = 0x0008 // MF_CHECKED
	for index, label := range [...]string{"浅色主题", "深色主题"} {
		flags := uintptr(0) // MF_STRING
		if (index == 1) == d.app.theme.dark {
			flags = checked
		}
		text, _ := windows.UTF16PtrFromString(label)
		if ok, _, _ := appendThemeMenu.Call(menu, flags, uintptr(index+1), uintptr(unsafe.Pointer(text))); ok == 0 {
			return
		}
	}
	_, settings, _ := d.topBarControls(d.layout.topBar)
	anchor := wapi.POINT{X: settings.Right, Y: settings.Bottom}
	if !wapi.ClientToScreen(d.hwnd, &anchor) {
		return
	}
	const menuFlags = 0x0100 | 0x0080 | 0x0008 // TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTALIGN
	id, _, _ := trackThemeMenu.Call(menu, menuFlags, uintptr(anchor.X), uintptr(anchor.Y), 0, d.hwnd, 0)
	if id == 1 || id == 2 {
		d.setNativeTheme(id == 2)
	}
}
