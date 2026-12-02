package main

// settings_modal_picker_windows.go · SFTP 目录选择器。
//
// 优先 IFileDialog + FOS_PICKFOLDERS；COM 不可用时降级 Win7 的
// SHBrowseForFolderW。Owner 固定为设置弹窗 HWND；测试可注入 settingsPickFolder。

import (
	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	settingsPickFolder = pickSettingsFolderNative
	coUninitialize     = windows.NewLazySystemDLL("ole32.dll").NewProc("CoUninitialize")
	coTaskMemFree      = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")
)

func pickSettingsFolderNative(owner uintptr, initial string) (string, bool) {
	if dir, ok, handled := pickSettingsFolderCOM(owner); handled {
		return dir, ok
	}
	return pickSettingsFolderSHBrowse(owner, initial)
}

func pickSettingsFolderSHBrowse(owner uintptr, initial string) (string, bool) {
	_ = initial
	title, err := windows.UTF16PtrFromString("选择 SFTP 下载目录")
	if err != nil {
		return "", false
	}
	var display [windows.MAX_PATH]uint16
	info := wapi.BrowseInfoW{
		HwndOwner:      owner,
		PszDisplayName: &display[0],
		LpszTitle:      title,
		UlFlags:        wapi.BIF_RETURNONLYFSDIRS | wapi.BIF_USENEWUI,
	}
	pidl := wapi.SHBrowseForFolderW(&info)
	if pidl == 0 {
		// BIF_NEWDIALOGSTYLE 在 MTA 下会失败；退回经典 Win7 目录树。
		info.UlFlags = wapi.BIF_RETURNONLYFSDIRS
		pidl = wapi.SHBrowseForFolderW(&info)
	}
	if pidl == 0 {
		return "", false
	}
	defer coTaskMemFree.Call(pidl)
	var dir string
	if !wapi.SHGetPathFromIDListW(pidl, &dir) || dir == "" {
		return "", false
	}
	return dir, true
}
