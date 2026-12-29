package main

import "github.com/soldors/winui/host"

// fileDialogOwner returns the active modal window when present, otherwise the
// main window, so system file dialogs stay owned and never sink behind the app.
func (d *nativeWindow) fileDialogOwner() uintptr {
	if d == nil {
		return 0
	}
	if d.modal.hwnd != 0 {
		return d.modal.hwnd
	}
	return d.hwnd
}

// 调用方在所属窗口的 UI 线程上同步选择路径。取消时不改变已有选择。
func pickOpenFile(owner uintptr, o host.FileDialog) (string, bool) {
	path, ok, err := host.ChooseFileForOwner(owner, o)
	if err != nil || !ok {
		return "", false
	}
	return path, true
}

func pickOpenFiles(owner uintptr, o host.FileDialog) ([]string, error) {
	paths, ok, err := host.ChooseFilesForOwner(owner, o)
	if !ok {
		return nil, err
	}
	return paths, nil
}

func (d *nativeWindow) pickSaveFile(owner uintptr, o host.FileDialog) string {
	o.Save = true
	path, ok, err := host.ChooseFileForOwner(owner, o)
	if err != nil {
		d.setToast("无法选择保存路径：" + err.Error())
		return ""
	}
	if !ok {
		return ""
	}
	return path
}

func allFilesFilter() []host.FileFilter {
	return []host.FileFilter{{Name: "所有文件 (*.*)", Pattern: "*.*"}}
}
