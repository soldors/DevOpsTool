package main

// theme_atomic_windows.go · 浅/深主题原子事务：冻结 -> 全量换肤 -> 单次同步提交。

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ThemeMode 是唯一主题入口；避免各入口各自改 app.theme 导致撕裂。
type ThemeMode bool

const (
	ThemeLight ThemeMode = false
	ThemeDark  ThemeMode = true
)

// ThemePalette 是当前主题的颜色 Token 表别名。
type ThemePalette = colorToken

var (
	atomicSendMessage  = user32.NewProc("SendMessageW")
	atomicRedrawWindow = user32.NewProc("RedrawWindow")
	setWindowThemeProc = syscall.NewLazyDLL("uxtheme.dll").NewProc("SetWindowTheme")
)

func (d *nativeWindow) currentTheme() ThemeMode {
	if d == nil || d.app == nil {
		return ThemeLight
	}
	return ThemeMode(d.app.theme.dark)
}

// activeTheme 返回当前唯一生效的颜色 Token 表；所有自绘区域只通过它取色。
func (d *nativeWindow) activeTheme() ThemePalette {
	if d == nil || d.app == nil {
		return lightTheme
	}
	return d.app.theme.color
}

func (d *nativeWindow) traceTheme(step string) {
	if d != nil && d.themeTrace != nil {
		d.themeTrace(step)
	}
}

// closeThemePopups 在冻结屏幕前静默销毁所有可能残留旧主题的浮层。
func (d *nativeWindow) closeThemePopups() {
	d.closeToolPopup()
	d.explorerMenuClose()
	d.closeCompletionPopup()
	d.closeConfirm()
}

// applyScintillaTheme 同步 Scintilla 的系统滚动条/非客户区主题；
// 代码着色由 Pane.ApplyTheme 在同一个原子事务内完成。
func applyScintillaTheme(sciHWND uintptr, dark bool) {
	if sciHWND == 0 {
		return
	}
	if err := setWindowThemeProc.Find(); err != nil {
		return
	}
	theme := "Explorer"
	if dark {
		theme = "DarkMode_Explorer"
	}
	name, err := windows.UTF16PtrFromString(theme)
	if err != nil {
		return
	}
	setWindowThemeProc.Call(sciHWND, uintptr(unsafe.Pointer(name)), 0)
}

func applyDwmDarkMode(hwnd uintptr, dark bool) {
	if hwnd == 0 {
		return
	}
	if err := dwmSetWindowAttributeTransition.Find(); err != nil {
		return
	}
	value := int32(0)
	if dark {
		value = 1
	}
	for _, attr := range []uintptr{20, 19} {
		if status, _, _ := dwmSetWindowAttributeTransition.Call(hwnd, attr,
			uintptr(unsafe.Pointer(&value)), 4); status == 0 {
			return
		}
	}
}

func (d *nativeWindow) markThemeDirty() {
	d.titleBarDirty = true
	d.explorerTreeDirty = true
	d.tabBarDirty = true
	d.emptyStateDirty = true
	d.resultGridDirty = true
	d.rightDrawerDirty = true
	d.statusBarDirty = true
}

// modalEditBrush 返回当前主题的原生 EDIT 背景刷；旧刷在主题切换时销毁。
func (d *nativeWindow) modalEditBrush() uintptr {
	dark := d != nil && d.app != nil && d.app.theme.dark
	if d.editBrush != 0 && d.editBrushDark == dark {
		return d.editBrush
	}
	if d.editBrush != 0 {
		deleteObject.Call(d.editBrush)
		d.editBrush = 0
	}
	brush, _, _ := gdiCreateSolidBr.Call(uintptr(colorRef(d.ws().Bg)))
	d.editBrush, d.editBrushDark = brush, dark
	return brush
}

func (d *nativeWindow) releaseEditBrush() {
	if d != nil && d.editBrush != 0 {
		deleteObject.Call(d.editBrush)
		d.editBrush = 0
	}
}

// ApplyThemeAtomic 是唯一主题切换入口。返回是否实际发生切换。
func (d *nativeWindow) ApplyThemeAtomic(nextTheme ThemeMode) bool {
	if d == nil || d.app == nil {
		return false
	}
	theme := themeWithAccent(bool(nextTheme), d.preferences().Accent)
	if d.app.theme == theme {
		return false
	}
	d.traceTheme("close-popups")
	d.closeThemePopups()

	frozen := d.hwnd != 0
	if frozen {
		d.traceTheme("freeze")
		atomicSendMessage.Call(d.hwnd, 0x000B /* WM_SETREDRAW */, 0, 0)
	}
	defer func() {
		if frozen {
			atomicSendMessage.Call(d.hwnd, 0x000B, 1, 0)
			d.traceTheme("thaw")
			atomicRedrawWindow.Call(d.hwnd, 0, 0,
				uintptr(0x0001|0x0020|0x0100|0x0080)) // INVALIDATE|NOERASE|UPDATENOW|ALLCHILDREN
			d.traceTheme("redraw")
		}
	}()

	d.traceTheme("tokens")
	d.app.theme = theme
	d.painter.theme = d.app.theme
	d.painter.releaseIconBitmaps()
	d.releaseEditBrush()
	releaseAllPopupBuffers()

	d.traceTheme("dirty")
	d.markThemeDirty()
	d.markSlimScrollbarsDirty()

	d.traceTheme("scintilla")
	for _, pane := range d.panes {
		if pane == nil {
			continue
		}
		// 先切系统滚动条主题，再在 SCI_SETREDRAW(0) 内集中换色。
		applyScintillaTheme(pane.Hwnd(), bool(nextTheme))
		pane.ApplyTheme(bool(nextTheme), d.dpi)
		d.syncScintillaScrollbars(pane.Hwnd())
	}

	d.traceTheme("native")
	applyDwmDarkMode(d.hwnd, bool(nextTheme))
	d.updateWindowShadow()
	d.setToast(condStr(bool(nextTheme), "已切换到深色主题", "已切换到浅色主题"))
	d.invalidate()
	return true
}
