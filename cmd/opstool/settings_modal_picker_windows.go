package main

import "github.com/soldors/winui/host"

var settingsPickFolder = pickSettingsFolderNative

func pickSettingsFolderNative(owner uintptr, _ string) (string, bool) {
	dir, ok, err := host.ChooseFolderForOwner(owner, "选择 SFTP 下载目录")
	if err != nil || !ok {
		return "", false
	}
	return dir, true
}
