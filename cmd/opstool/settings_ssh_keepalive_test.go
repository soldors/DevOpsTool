package main

import (
	"os"
	"testing"

	"opstool/internal/core"
)

// TestSSHKeepaliveSettingsDefaultMigrateAndValidate 默认 30、旧配置缺省迁移、合法选项校验。
func TestSSHKeepaliveSettingsDefaultMigrateAndValidate(t *testing.T) {
	def := defaultSettings()
	if def.SSHKeepaliveSec != 30 {
		t.Fatalf("默认心跳间隔=%d want 30", def.SSHKeepaliveSec)
	}
	if got := (AppSettings{Version: 2}).normalized(); got.SSHKeepaliveSec != 30 || got.Version != settingsVersion {
		t.Fatalf("v2 旧配置迁移错误: %+v", got)
	}
	// v3 显式 0（关闭）必须保留，不得被迁移覆盖。
	for _, want := range []int{0, 15, 30, 60, 120} {
		got := AppSettings{Version: settingsVersion, SSHKeepaliveSec: want}.normalized()
		if got.SSHKeepaliveSec != want {
			t.Fatalf("合法选项 %d 被改写为 %d", want, got.SSHKeepaliveSec)
		}
	}
	if got := (AppSettings{Version: settingsVersion, SSHKeepaliveSec: 17}).normalized(); got.SSHKeepaliveSec != 30 {
		t.Fatalf("非法选项应回落 30，实得 %d", got.SSHKeepaliveSec)
	}
	if !SettingsDirtyDiff(AppSettings{Version: settingsVersion, SSHKeepaliveSec: 15},
		AppSettings{Version: settingsVersion, SSHKeepaliveSec: 30}) {
		t.Fatal("心跳字段变更未被 DirtyDiff 识别")
	}
}

// TestSSHKeepaliveSettingsFileMigration 磁盘旧 JSON 无字段时加载为 30；显式 0 保留。
func TestSSHKeepaliveSettingsFileMigration(t *testing.T) {
	dir := t.TempDir()
	oldPath := dir + "/old.json"
	if err := os.WriteFile(oldPath, []byte(`{"version":2,"theme":"dark","sshAutoReconnect":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadSettingsFile(oldPath); got.SSHKeepaliveSec != 30 || got.Theme != "dark" {
		t.Fatalf("旧配置文件迁移失败: %+v", got)
	}
	newPath := dir + "/new.json"
	if err := os.WriteFile(newPath, []byte(`{"version":3,"sshKeepaliveSec":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadSettingsFile(newPath); got.SSHKeepaliveSec != 0 {
		t.Fatalf("显式关闭(0)被改写: %+v", got)
	}
}

// TestSSHKeepaliveSettingsModalPaintAndSegment SSH 页注册分段选项并实时应用保存。
func TestSSHKeepaliveSettingsModalPaintAndSegment(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	_ = saveSettingsFile(settingsPath(), d.app.settings)
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings, page: 3, width: 900, height: 700}
	buf := popupBackBuffer(0, 900, 700)
	if buf == nil {
		t.Fatal("no memory DIB")
	}
	defer releasePopupBuffer(0)
	d.settingsModalPaint(buf.mem, 900, 700)
	want := map[string]bool{
		"seg:keepalive:0": false, "seg:keepalive:15": false, "seg:keepalive:30": false,
		"seg:keepalive:60": false, "seg:keepalive:120": false,
	}
	for _, h := range d.settingsDlg.hits {
		if _, ok := want[h.id]; ok {
			want[h.id] = true
		}
	}
	for id, ok := range want {
		if !ok {
			t.Fatalf("SSH 页缺少心跳分段命中 %s", id)
		}
	}
	d.settingsModalSegment(settingsHit{id: "seg:keepalive:60"})
	if d.settingsDlg.working.SSHKeepaliveSec != 60 || d.app.settings.SSHKeepaliveSec != 60 {
		t.Fatalf("心跳选择未实时应用: dlg=%d app=%d", d.settingsDlg.working.SSHKeepaliveSec, d.app.settings.SSHKeepaliveSec)
	}
	if got := loadSettingsFile(settingsPath()); got.SSHKeepaliveSec != 60 {
		t.Fatalf("心跳设置未持久化: %+v", got)
	}
}

// TestSSHKeepaliveSettingsResetRollback 恢复本页默认与保存失败回滚。
func TestSSHKeepaliveSettingsResetRollback(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings, page: 3}
	d.settingsModalSegment(settingsHit{id: "seg:keepalive:120"})
	if d.app.settings.SSHKeepaliveSec != 120 {
		t.Fatalf("set 120 failed: %d", d.app.settings.SSHKeepaliveSec)
	}
	// 恢复本页默认（两段确认）→ 心跳回到 30，其他页字段不受影响。
	d.settingsDlg.resetArmed = false
	d.settingsModalResetPage() // 首次点击：仅武装
	if d.app.settings.SSHKeepaliveSec != 120 {
		t.Fatal("首次点击恢复默认不应立即生效")
	}
	d.settingsModalResetPage()
	if d.app.settings.SSHKeepaliveSec != 30 || d.settingsDlg.working.SSHKeepaliveSec != 30 {
		t.Fatalf("恢复本页默认后心跳=%d", d.app.settings.SSHKeepaliveSec)
	}
	// 保存失败：工作草稿与已应用值都回滚到旧值。
	persist := settingsPersist
	settingsPersist = func(string, AppSettings) error {
		return core.NewError(core.ErrStorage, "settings", "磁盘只读", nil)
	}
	t.Cleanup(func() { settingsPersist = persist })
	d.settingsModalSegment(settingsHit{id: "seg:keepalive:15"})
	if d.app.settings.SSHKeepaliveSec != 30 || d.settingsDlg.working.SSHKeepaliveSec != 30 {
		t.Fatalf("保存失败未回滚: app=%d working=%d", d.app.settings.SSHKeepaliveSec, d.settingsDlg.working.SSHKeepaliveSec)
	}
	if d.settingsDlg.toast != "保存设置失败" {
		t.Fatalf("保存失败提示=%q", d.settingsDlg.toast)
	}
	// Esc 关闭设置窗：已应用的有效配置保持，不被半途状态改写。
	settingsPersist = persist
	d.settingsModalEscape()
	if d.settingsDlg.open {
		t.Fatal("Esc 未关闭设置窗")
	}
	if d.app.settings.SSHKeepaliveSec != 30 {
		t.Fatalf("Esc 关闭后配置被破坏: %d", d.app.settings.SSHKeepaliveSec)
	}
}
