package main

// settings_preferences_windows.go · 兼容主线偏好读取。
//
// 新的设置弹窗以 AppSettings 为唯一快照。本文件只保留主线行高、SSH 终端和
// 查询默认值所需的只读投影，避免两套设置模型并行写盘。

import "time"

var explorerPageChoices = []int{50, 100, 200, 500, -1}

type appPreferences struct {
	Theme            string
	Accent           string
	Scale            int32
	Density          string
	EditorFont       string
	EditorSize       int32
	EditorAutoIndent bool
	EditorWrap       bool
	QueryRows        int
	QueryTimeout     int
	ExplorerPage     int
	SSHFont          string
	SSHSize          int32
	SSHBackground    string
	SSHHighlight     bool
	SSHDownloadDir   string
	ConfirmOnExit    bool
}

func (d *nativeWindow) preferences() appPreferences {
	if d == nil || d.app == nil {
		return appPreferences{}
	}
	s := d.app.settings
	return appPreferences{
		Theme: s.Theme, Accent: string(s.Accent), Scale: int32(s.UIScale), Density: "normal",
		EditorFont: s.EditorFont, EditorSize: int32(s.EditorFontSize), EditorAutoIndent: true, EditorWrap: s.WordWrap,
		QueryRows: s.MaxRows, QueryTimeout: s.TimeoutSec, ExplorerPage: s.ExplorerPage,
		SSHFont: "Consolas", SSHSize: 13, SSHBackground: "follow", SSHHighlight: false,
		SSHDownloadDir: d.settingsDownloadDir(), ConfirmOnExit: s.CloseConfirm,
	}
}

func (d *nativeWindow) preferenceRowHeight(base int32) int32 {
	return d.px(base)
}

func (d *nativeWindow) queryTimeout() time.Duration {
	return time.Duration(d.settingsTimeoutSeconds()) * time.Second
}
