package main

// ssh_snippet_modal_windows.go · SSH 命令片段编辑弹窗入口。
//
// 编辑弹窗已迁移到 WinUI 宿主（winui_ssh_snippet_windows.go，host.Edit 原生输入）；
// 变量填写弹窗 modalSSHSnippetVars 见 winui_ssh_vars_windows.go。

const (
	sshSnippetModalW = 560
	sshSnippetModalH = 520
)

func (d *nativeWindow) openSSHSnippetModal(id string) {
	d.openWinUISSHSnippetModal(id)
}
