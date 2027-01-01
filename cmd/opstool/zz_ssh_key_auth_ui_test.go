package main

// zz_ssh_key_auth_ui_test.go · SSH 私钥认证 UI 侧回归。
//
// 覆盖：
//  1) 「私钥」分段下「浏览…」按钮坐标有效，经注入 seam 选择后回填路径并随保存落库；
//  2) 私钥凭据按 KindSSHKey 写入（路径进主机配置、口令进加密凭据），主机列表徽标显示 KEY；
//  3) 编辑已有主机自动切回「私钥」分段并回显路径，保存走原地更新（不新增主机/不建会话）；
//  4) 旧 cred:// 引用保持向后兼容。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// TestSSHHostBrowseButtonAndFill 「浏览…」命中、回填与保存落库。
func TestSSHHostBrowseButtonAndFill(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.authProv = newMockAuthProvider()
	d.openSSHHostForm()
	// 先关闭首个弹窗（销毁回调会清空表单），再以私钥方式重新打开。
	wapi.SendMessageW(snapshotOwnedModal(t, d), wapi.WM_KEYDOWN, 27, 0)
	pumpMessages()
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthKey, port: "22"}
	d.openSSHHostModal()
	if !d.modal.open || d.modal.sshHostUI == nil || d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("SSH host modal did not open")
	}
	st := d.modal.sshHostUI
	br := st.browseKey
	if br.Right <= br.Left || br.Bottom <= br.Top {
		t.Fatalf("浏览按钮矩形无效: %+v", br)
	}
	// 按钮必须落在私钥路径字段外壳内。
	shell, ok := st.editShells["keyPath"]
	if !ok {
		t.Fatal("私钥路径外壳缺失")
	}
	if br.Left < shell.Left || br.Right > shell.Right || br.Top < shell.Top || br.Bottom > shell.Bottom {
		t.Fatalf("浏览按钮越出字段外壳: btn=%+v shell=%+v", br, shell)
	}

	// 注入文件选择 seam：返回固定私钥路径。
	prev := sshHostFilePicker
	sshHostFilePicker = func(initialDir string) (string, bool) {
		return `C:\Users\test\.ssh\id_ed25519`, true
	}
	t.Cleanup(func() { sshHostFilePicker = prev })

	clickOwnedModal(t, d, br)
	if got := d.app.ssh.hostForm.keyPath; got != `C:\Users\test\.ssh\id_ed25519` {
		t.Fatalf("浏览未回填路径: %q", got)
	}
	if st.edits["keyPath"].Value != `C:\Users\test\.ssh\id_ed25519` {
		t.Fatalf("浏览未回填控件: %q", st.edits["keyPath"].Value)
	}
	d.closeModal()

	// 填齐其余字段后保存：私钥方式应落库并写 KindSSHKey 凭据。
	// 关闭清理会清空表单，这里恢复私钥方式与浏览回填的路径。
	f := &d.app.ssh.hostForm
	f.authMode = sshAuthKey
	f.keyPath = `C:\Users\test\.ssh\id_ed25519`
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

// seedStoredCred 预置一条已存凭据（模拟此前保存过密码/口令）。
func seedStoredCred(t *testing.T, d *nativeWindow, ref string, kind credentials.Kind, fields map[string]string) {
	t.Helper()
	mp := d.authProv.(*mockAuthProvider)
	if err := mp.Put(core.CredentialRef(ref), kind, fields); err != nil {
		t.Fatalf("预置凭据失败: %v", err)
	}
}

// TestSSHHostEditKeepsStoredPassphraseWhenBlank 编辑改名/改端口且口令留空 → 沿用旧口令。
func TestSSHHostEditKeepsStoredPassphraseWhenBlank(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	ref := sshCredRefForHost("jump-key")
	seedStoredCred(t, d, ref, credentials.KindSSHKey, map[string]string{
		"username": "root", "keyPath": `C:\keys\id_rsa`, "passphrase": "old-pass",
	})
	d.app.ssh.hosts = []sshHost{{
		id: "jump-key", name: "jump-key", host: "10.0.0.5", port: "22", user: "root",
		credRef: ref, authKind: sshAuthKey, keyPath: `C:\keys\id_rsa`,
	}}
	if !d.openSSHHostEditForm("jump-key") {
		t.Fatal("编辑入口失败")
	}
	f := &d.app.ssh.hostForm
	f.name = "jump-key-2" // 改名
	f.port = "2222"       // 改端口
	f.keyPass = ""        // 口令留空 → 应沿用
	if got, reused := d.sshHostEffectiveSecrets(); !reused || got["passphrase"] != "old-pass" {
		t.Fatalf("留空未沿用旧口令: reused=%v sec=%+v", reused, got)
	}
	d.sshHostModalSave()
	if d.app.ssh.hosts[0].name != "jump-key-2" || d.app.ssh.hosts[0].port != "2222" {
		t.Fatalf("改名/改端口未生效: %+v", d.app.ssh.hosts[0])
	}
	newRef := sshCredRefForHost("jump-key-2")
	sec := d.authProv.(*mockAuthProvider).secrets[core.CredentialRef(newRef)]
	if sec["passphrase"] != "old-pass" {
		t.Fatalf("保存未沿用旧口令（禁止空值覆盖）: %+v", sec)
	}
	if sec["keyPath"] != `C:\keys\id_rsa` {
		t.Fatalf("私钥路径丢失: %+v", sec)
	}
}

// TestSSHHostEditKeepsStoredPasswordWhenBlank 密码模式留空沿用旧密码（保存与测试连接同源）。
func TestSSHHostEditKeepsStoredPasswordWhenBlank(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	ref := sshCredRefForHost("jump-pw")
	seedStoredCred(t, d, ref, credentials.KindUserPass, map[string]string{
		"username": "root", "password": "old-pw",
	})
	d.app.ssh.hosts = []sshHost{{
		id: "jump-pw", name: "jump-pw", host: "10.0.0.8", port: "22", user: "root",
		credRef: ref, authKind: sshAuthPassword,
	}}
	if !d.openSSHHostEditForm("jump-pw") {
		t.Fatal("编辑入口失败")
	}
	f := &d.app.ssh.hostForm
	f.password = "" // 留空
	// 「测试连接」与「保存」共用 sshHostEffectiveSecrets。
	sec, reused := d.sshHostEffectiveSecrets()
	if !reused || sec["password"] != "old-pw" {
		t.Fatalf("测试连接/保存未回退已存密码: reused=%v sec=%+v", reused, sec)
	}
	d.sshHostModalSave()
	stored := d.authProv.(*mockAuthProvider).secrets[core.CredentialRef(ref)]
	if stored["password"] != "old-pw" {
		t.Fatalf("保存用空值覆盖了旧密码: %+v", stored)
	}
}

// TestSSHHostEditNewKeyPathDropsOldPassphrase 换私钥路径后不沿用旧口令。
func TestSSHHostEditNewKeyPathDropsOldPassphrase(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	ref := sshCredRefForHost("jump-key")
	seedStoredCred(t, d, ref, credentials.KindSSHKey, map[string]string{
		"username": "root", "keyPath": `C:\keys\id_rsa`, "passphrase": "old-pass",
	})
	d.app.ssh.hosts = []sshHost{{
		id: "jump-key", name: "jump-key", host: "10.0.0.5", port: "22", user: "root",
		credRef: ref, authKind: sshAuthKey, keyPath: `C:\keys\id_rsa`,
	}}
	if !d.openSSHHostEditForm("jump-key") {
		t.Fatal("编辑入口失败")
	}
	f := &d.app.ssh.hostForm
	f.keyPath = `C:\keys\other_key` // 换路径
	f.keyPass = ""                  // 留空也不应沿用
	sec, reused := d.sshHostEffectiveSecrets()
	if reused || sec["passphrase"] != "" {
		t.Fatalf("换私钥路径后不应沿用旧口令: reused=%v sec=%+v", reused, sec)
	}
	d.sshHostModalSave()
	stored := d.authProv.(*mockAuthProvider).secrets[core.CredentialRef(ref)]
	if stored["passphrase"] != "" {
		t.Fatalf("换路径后凭据仍带旧口令: %+v", stored)
	}
	if stored["keyPath"] != `C:\keys\other_key` {
		t.Fatalf("新私钥路径未写入: %+v", stored)
	}
}

// TestSSHHostEditSwitchAuthDropsStored 切换认证方式后不沿用旧密码/口令。
func TestSSHHostEditSwitchAuthDropsStored(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	ref := sshCredRefForHost("jump-pw")
	seedStoredCred(t, d, ref, credentials.KindUserPass, map[string]string{
		"username": "root", "password": "old-pw",
	})
	d.app.ssh.hosts = []sshHost{{
		id: "jump-pw", name: "jump-pw", host: "10.0.0.8", port: "22", user: "root",
		credRef: ref, authKind: sshAuthPassword,
	}}
	if !d.openSSHHostEditForm("jump-pw") {
		t.Fatal("编辑入口失败")
	}
	f := &d.app.ssh.hostForm
	f.authMode = sshAuthKey // 切到私钥
	f.keyPath = `C:\keys\id_rsa`
	f.keyPass = ""
	if _, reused := d.sshHostEffectiveSecrets(); reused {
		t.Fatal("切换认证方式后不应沿用旧凭据")
	}
	// 密码模式同样：切到私钥后 effective 不再含旧密码。
	if sec, _ := d.sshHostEffectiveSecrets(); sec["password"] != "" {
		t.Fatalf("切到私钥后仍带旧密码: %+v", sec)
	}
}
