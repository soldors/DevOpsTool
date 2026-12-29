package main

// ssh_key_picker_windows.go · SSH 私钥文件选择（comdlg32!GetOpenFileNameW）。
//
// 仅用系统自带 comdlg32，无第三方依赖；默认定位 %USERPROFILE%\.ssh（存在时），
// 过滤器同时涵盖常见私钥文件名与「所有文件」。测试通过 sshHostFilePicker seam
// 注入，避免弹起真实对话框阻塞自动化。

import (
	"os"
	"path/filepath"

	"github.com/soldors/winui/host"
)

// sshHostFilePicker 是可注入的「选择私钥文件」入口：返回 selected 与是否确认。
// 生产实现为系统文件对话框；测试可替换为固定返回值。
var sshHostFilePicker func(initialDir string) (string, bool)

// sshConfigFilePicker 是「选择 SSH Config 文件」的可注入入口。
var sshConfigFilePicker func(initialDir string) (string, bool)

// sshKeyInitialDir 返回默认起始目录：%USERPROFILE%\.ssh（存在时）否则用户目录。
func sshKeyInitialDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	sshDir := filepath.Join(home, ".ssh")
	if st, err := os.Stat(sshDir); err == nil && st.IsDir() {
		return sshDir
	}
	return home
}

// pickSSHKeyFile 弹出系统文件选择框，返回所选路径。
func pickSSHKeyFile(owner uintptr, initialDir string) (string, bool) {
	if sshHostFilePicker != nil {
		return sshHostFilePicker(initialDir)
	}
	const pattern = "*.pem;*.key;id_rsa;id_ed25519;id_ecdsa;*.ppk"
	return pickOpenFile(owner, host.FileDialog{Directory: initialDir, Title: "选择私钥文件", Filters: []host.FileFilter{
		{Name: "私钥文件 (" + pattern + ")", Pattern: pattern},
		{Name: "所有文件 (*.*)", Pattern: "*.*"},
	}})
}

// pickSSHConfigFile 弹出系统文件选择框选择 OpenSSH 客户端配置。
func pickSSHConfigFile(owner uintptr, initialDir string) (string, bool) {
	if sshConfigFilePicker != nil {
		return sshConfigFilePicker(initialDir)
	}
	return pickOpenFile(owner, host.FileDialog{Directory: initialDir, Title: "选择 SSH Config 文件", Filters: []host.FileFilter{
		{Name: "SSH 配置文件 (config;*.conf)", Pattern: "config;*.conf"},
		{Name: "所有文件 (*.*)", Pattern: "*.*"},
	}})
}
