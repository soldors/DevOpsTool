package main

// zz_ssh_key_auth_ui_test.go · SSH 私钥认证 UI 侧回归。
//
// 覆盖：
//  1) 「私钥」分段下「浏览…」按钮坐标有效，经注入 seam 选择后回填路径并随保存落库；
//  2) 私钥凭据按 KindSSHKey 写入（路径进主机配置、口令进加密凭据），主机列表徽标显示 KEY；
//  3) 编辑已有主机自动切回「私钥」分段并回显路径，保存走原地更新（不新增主机/不建会话）；
//  4) 旧 cred:// 引用保持向后兼容。

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

// TestSSHHostBrowseButtonAndFill 「浏览…」命中、回填与保存落库。
func TestSSHHostBrowseButtonAndFill(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	d.openSSHHostForm()
	d.app.ssh.hostForm.authMode = sshAuthKey
	// headless：手动给定模态尺寸，使字段布局可计算。
	d.modal = modalDialog{kind: modalSSHHost, open: true,
		width: d.sshHostModalWidth(), height: d.sshHostModalDesiredHeight()}

	br := d.sshHostBrowseRect()
	if br.Right <= br.Left || br.Bottom <= br.Top {
		t.Fatalf("浏览按钮矩形无效: %+v", br)
	}
	// 按钮必须落在私钥路径字段外壳内。
	shell := d.sshHostFieldShell("keyPath")
	if br.Left < shell.Left || br.Right > shell.Right || br.Top < shell.Top || br.Bottom > shell.Bottom {
		t.Fatalf("浏览按钮越出字段外壳: btn=%+v shell=%+v", br, shell)
	}

	// 注入文件选择 seam：返回固定私钥路径。
	prev := sshHostFilePicker
	sshHostFilePicker = func(initialDir string) (string, bool) {
		return `C:\Users\test\.ssh\id_ed25519`, true
	}
	t.Cleanup(func() { sshHostFilePicker = prev })

	d.sshHostBrowseKey()
	if got := d.app.ssh.hostForm.keyPath; got != `C:\Users\test\.ssh\id_ed25519` {
		t.Fatalf("浏览未回填路径: %q", got)
	}

	// 填齐其余字段后保存：私钥方式应落库并写 KindSSHKey 凭据。
	f := &d.app.ssh.hostForm
	f.name, f.host, f.port, f.user = "jump-key", "10.0.0.5", "22", "root"
	f.keyPass = "pp-secret"
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 1 {
		t.Fatalf("私钥主机未保存：hosts=%d err=%q", len(d.app.ssh.hosts), d.app.ssh.hostForm.err)
	}
	h := d.app.ssh.hosts[0]
	if h.authKind != sshAuthKey {
		t.Fatalf("认证方式=%q want key", h.authKind)
	}
	if h.keyPath != `C:\Users\test\.ssh\id_ed25519` {
		t.Fatalf("主机未记录私钥路径: %q", h.keyPath)
	}
	if h.credRef != sshCredRefForHost("jump-key") {
		t.Fatalf("凭据引用=%q", h.credRef)
	}
	mp := d.authProv.(*mockAuthProvider)
	ref := core.CredentialRef(h.credRef)
	entry, ok := mp.entries[ref]
	if !ok {
		t.Fatal("未写入私钥凭据")
	}
	if entry.Kind != "sshkey" {
		t.Fatalf("凭据种类=%q want sshkey", entry.Kind)
	}
	sec := mp.secrets[ref]
	if sec["keyPath"] != `C:\Users\test\.ssh\id_ed25519` {
		t.Fatalf("凭据缺少 keyPath: %+v", sec)
	}
	if sec["passphrase"] != "pp-secret" {
		t.Fatalf("口令未进入凭据存储: %+v", sec)
	}
	if sec["username"] != "root" {
		t.Fatalf("凭据缺少用户名: %+v", sec)
	}
}

// TestSSHHostBadgeFollowsAuthKind 主机徽标随认证方式联动（SSH / KEY）。
func TestSSHHostBadgeFollowsAuthKind(t *testing.T) {
	if got := sshHostBadgeText(sshHost{authKind: sshAuthKey}); got != "KEY" {
		t.Fatalf("私钥主机徽标=%q want KEY", got)
	}
	if got := sshHostBadgeText(sshHost{authKind: sshAuthPassword}); got != "SSH" {
		t.Fatalf("密码主机徽标=%q want SSH", got)
	}
	// 旧档未记录 authKind 但有 cred:// 引用：按密码处理（不误判为私钥）。
	if got := sshHostBadgeText(sshHost{credRef: "cred://ssh/x"}); got != "SSH" {
		t.Fatalf("旧档徽标=%q want SSH", got)
	}
}

// TestSSHHostEditEchoesKeyAuth 编辑私钥主机：自动切分段 + 回显路径 + 原地更新。
func TestSSHHostEditEchoesKeyAuth(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	d.app.ssh.hosts = []sshHost{{
		id: "jump-key", name: "jump-key", host: "10.0.0.5", port: "22", user: "root",
		credRef: "cred://ssh/jump-key", authKind: sshAuthKey, keyPath: `C:\keys\id_rsa`,
	}}
	if !d.openSSHHostEditForm("jump-key") {
		t.Fatal("编辑入口失败")
	}
	f := &d.app.ssh.hostForm
	if f.authMode != sshAuthKey {
		t.Fatalf("编辑未切到私钥分段: %q", f.authMode)
	}
	if f.keyPath != `C:\keys\id_rsa` {
		t.Fatalf("未回显私钥路径: %q", f.keyPath)
	}
	if f.editingHostID != "jump-key" {
		t.Fatalf("编辑目标=%q", f.editingHostID)
	}
	// 改名并保存：原地更新，不新增主机。
	f.name = "jump-key-2"
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 1 {
		t.Fatalf("编辑不应新增主机: %d", len(d.app.ssh.hosts))
	}
	if d.app.ssh.hosts[0].name != "jump-key-2" {
		t.Fatalf("名称未更新: %q", d.app.ssh.hosts[0].name)
	}
	if d.app.ssh.hosts[0].keyPath != `C:\keys\id_rsa` {
		t.Fatalf("编辑后私钥路径丢失: %q", d.app.ssh.hosts[0].keyPath)
	}
}

// TestSSHHostKeyModeLegacyCredRef 旧 cred:// 引用保持向后兼容。
func TestSSHHostKeyModeLegacyCredRef(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthKey,
		name: "legacy", host: "10.0.0.6", port: "22", user: "ops", keyPath: "cred://ssh/legacy"}
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 1 {
		t.Fatalf("旧引用未保存: err=%q", d.app.ssh.hostForm.err)
	}
	h := d.app.ssh.hosts[0]
	if h.credRef != "cred://ssh/legacy" {
		t.Fatalf("旧引用被改写: %q", h.credRef)
	}
	if h.authKind != sshAuthKey {
		t.Fatalf("认证方式=%q want key", h.authKind)
	}
	// 旧引用不应再写入新凭据（复用既有）。
	if mp := d.authProv.(*mockAuthProvider); len(mp.entries) != 0 {
		t.Fatalf("旧引用不应重复写凭据: %+v", mp.entries)
	}
}

// TestSSHHostKeyModeRejectsMissingPath 私钥方式缺路径时报错且不落库。
func TestSSHHostKeyModeRejectsMissingPath(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthKey,
		name: "nokey", host: "10.0.0.7", port: "22", user: "ops"}
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 0 {
		t.Fatal("缺私钥路径不应保存")
	}
	if !strings.Contains(d.app.ssh.hostForm.err, "私钥") {
		t.Fatalf("错误文案不明确: %q", d.app.ssh.hostForm.err)
	}
}

// TestSSHHostEditRejectsDuplicateName 编辑改名与其它主机重名时拒绝。
func TestSSHHostEditRejectsDuplicateName(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "alpha", host: "10.0.0.1", port: "22", user: "root", authKind: sshAuthPassword},
		{id: "h2", name: "beta", host: "10.0.0.2", port: "22", user: "root", authKind: sshAuthPassword},
	}
	if !d.openSSHHostEditForm("h2") {
		t.Fatal("编辑入口失败")
	}
	d.app.ssh.hostForm.name = "alpha"
	d.sshHostModalSave()
	if d.app.ssh.hosts[1].name != "beta" {
		t.Fatalf("重名不应改名: %q", d.app.ssh.hosts[1].name)
	}
	if d.app.ssh.hostForm.err == "" {
		t.Fatal("重名应给出内联错误")
	}
}
