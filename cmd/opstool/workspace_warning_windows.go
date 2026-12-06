package main

import "github.com/twgh/xcgui/wapi"

func showWorkspaceInUse(e *workspaceInUseError, opts startOptions) {
	const title = "工作区已在使用"
	message := "关闭已打开的 OpsTool 后重试。\n\n" +
		"需要多开时，在已打开的窗口进入「设置 → 常规与存储」。\n" +
		"开启「允许多开」后，新实例会使用独立工作区。\n\n" +
		"工作区目录\n" + e.dir
	settings := loadSettingsFile(settingsPath())
	dark := settings.Theme == "dark"
	switch opts.theme {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	dpi := opts.forceDPI
	if dpi <= 0 {
		dpi = systemDPI()
	}
	dpi = max(96, (dpi*int32(settings.UIScale)+50)/100)
	if !showConfirmNotice(title, message, dpi, newThemeAccent(dark, settings.Accent)) {
		wapi.MessageBoxW(0, message, title, wapi.MB_IconWarning|wapi.MB_SetForeground)
	}
}
