package main

// zz_ssh_p2_groups_config_test.go · P2-3 主机分组/环境风险色/SSH Config 导入回归。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func sshP2GroupRect(t *testing.T, d *nativeWindow, group string) wapi.RECT {
	t.Helper()
	for _, h := range d.hits.regions {
		if h.action.kind == "ssh-group" && h.action.a == group {
			return h.rect
		}
	}
	t.Fatalf("missing group header hit for %q", group)
	return wapi.RECT{}
}

func sshP2HostHitCount(d *nativeWindow) int {
	n := 0
	for _, h := range d.hits.regions {
		if h.action.kind == "ssh-host" {
			n++
		}
	}
	return n
}

func sshP2ConfigRow(t *testing.T, st *sshConfigImportState, name string) *sshConfigImportRow {
	t.Helper()
	for i := range st.rows {
		if st.rows[i].name == name {
			return &st.rows[i]
		}
	}
	t.Fatalf("missing config preview row %q", name)
	return nil
}

// TestSSHP2GroupSidebarCollapseSearchAutoExpand 覆盖分组折叠、持久化、搜索自动展开与键盘顺序。
func TestSSHP2GroupSidebarCollapseSearchAutoExpand(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.liveDataDir = t.TempDir()
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{
		{id: "web", name: "web", host: "10.0.0.1", port: "22", user: "ops", Group: "生产"},
		{id: "db", name: "db", host: "10.0.0.2", port: "22", user: "ops", Group: "生产"},
		{id: "lab", name: "lab", host: "10.0.0.3", port: "22", user: "ops", Group: "测试"},
		{id: "solo", name: "solo", host: "10.0.0.4", port: "22", user: "ops"},
	}
	d.app.ssh.hostSel = -1
	paint := func() {
		d.hits.reset()
		d.paintSSHHosts(0, box(0, 0, 268, 610))
	}
	paint()
	groups := d.app.ssh.sshHostGroups("")
	if len(groups) != 3 || groups[0].Label != "生产" || len(groups[0].Hosts) != 2 ||
		groups[1].Label != "测试" || len(groups[1].Hosts) != 1 ||
		groups[2].Label != "未分组" || len(groups[2].Hosts) != 1 {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	if got := len(nightHits(d)["ssh-group"]); got != 3 {
		t.Fatalf("group header hits=%d want 3", got)
	}
	if got := sshP2HostHitCount(d); got != 4 {
		t.Fatalf("expanded host hits=%d want 4", got)
	}
	// 折叠「生产」：成员行消失，分组头仍可命中，状态落盘。
	d.dispatch(act("ssh-group", "生产", 0))
	if !d.app.ssh.sshGroupCollapsed("生产") {
		t.Fatal("group was not collapsed")
	}
	paint()
	if got := sshP2HostHitCount(d); got != 2 {
		t.Fatalf("collapsed host hits=%d want 2", got)
	}
	if got := len(nightHits(d)["ssh-group"]); got != 3 {
		t.Fatalf("collapsed group headers=%d want 3", got)
	}
	if got := d.app.ssh.sshVisibleHostOrder(); !slices.Equal(got, []int{2, 3}) {
		t.Fatalf("visible host order=%v want [2 3]", got)
	}
	raw, err := os.ReadFile(filepath.Join(d.liveDataDir, "ssh_sidebar.json"))
	if err != nil || !strings.Contains(string(raw), "生产") {
		t.Fatalf("collapsed group was not persisted: err=%v data=%s", err, raw)
	}
	// 搜索命中时自动展开，即使该分组仍处于折叠状态。
	d.app.ssh.hostFilter = "10.0.0.1"
	paint()
	if got := sshP2HostHitCount(d); got != 1 {
		t.Fatalf("search auto-expand host hits=%d want 1", got)
	}
	if got := len(nightHits(d)["ssh-group"]); got != 1 {
		t.Fatalf("search group headers=%d want 1", got)
	}
	searchGroups := d.app.ssh.sshHostGroups("10.0.0.1")
	if len(searchGroups) != 1 || searchGroups[0].Collapsed {
		t.Fatalf("search must auto-expand matching group: %+v", searchGroups)
	}
	d.app.ssh.hostFilter = ""
	if !d.app.ssh.sshGroupCollapsed("生产") {
		t.Fatal("search auto-expand must not erase stored collapsed state")
	}
	// 键盘导航遵循视觉顺序，跳过折叠分组里的主机。
	d.app.ssh.hostSel = -1
	if !d.sshHostListKey(0x28) || d.app.ssh.hostSel != 2 {
		t.Fatalf("keyboard down selected=%d want 2 (lab)", d.app.ssh.hostSel)
	}
	// 重新加载工作区后折叠状态仍在。
	d.app.ssh.sidebar.sshSidebarData = sshSidebarData{}
	d.loadSSHSidebar()
	if !d.app.ssh.sshGroupCollapsed("生产") {
		t.Fatal("collapsed group state was lost on reload")
	}
}

// TestSSHP2GroupEnvSemanticMappingAndTabStatus 覆盖环境解析/序列化、语义色、图例、标签与状态栏。
func TestSSHP2GroupEnvSemanticMappingAndTabStatus(t *testing.T) {
	c := newTheme(false).color
	cases := []struct {
		raw       string
		want      environment
		canonical string
		label     string
		short     string
		fg, bg    uint32
	}{
		{"prod", envProd, "production", "生产环境", "生产", c.Danger, c.DangerBg},
		{"production", envProd, "production", "生产环境", "生产", c.Danger, c.DangerBg},
		{"test", envTest, "testing", "测试环境", "测试", c.Accent, c.AccentSoft},
		{"testing", envTest, "testing", "测试环境", "测试", c.Accent, c.AccentSoft},
		{"development", envDev, "development", "开发环境", "开发", c.Success, c.SuccessBg},
		{"custom", envCustom, "custom", "自定义环境", "自定义", c.Muted, c.Raised},
	}
	for _, tc := range cases {
		got := parseEnv(tc.raw)
		if got != tc.want || envCanonical(got) != tc.canonical || got.label() != tc.label ||
			got.shortLabel() != tc.short || envRiskColor(c, got) != tc.fg || envRiskBg(c, got) != tc.bg {
			t.Fatalf("env %q mapping mismatch: %+v", tc.raw, got)
		}
		if got.riskLabel() == "" {
			t.Fatalf("env %q risk label is empty", tc.raw)
		}
	}
	if envKey(envProd) != "prod" || envKey(envTest) != "test" {
		t.Fatalf("legacy envKey compatibility broken: %q/%q", envKey(envProd), envKey(envTest))
	}
	legend := sshEnvLegend(c)
	if len(legend) != 4 || legend[0].Label != "生产" || legend[1].Label != "测试" ||
		legend[2].Label != "开发" || legend[3].Label != "自定义" ||
		legend[0].Color != c.Danger || legend[1].Color != c.Accent ||
		legend[2].Color != c.Success || legend[3].Color != c.Muted {
		t.Fatalf("unexpected env legend: %+v", legend)
	}

	d := sshHostModalTestWindow(t)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{
		{id: "p", name: "p", host: "10.0.0.1", port: "22", user: "ops", env: envProd},
		{id: "d", name: "d", host: "10.0.0.2", port: "22", user: "ops", env: envDev},
	}
	d.newSSHSession("p")
	d.app.ssh.sessions[0].status = sshConnected
	marker, ink, ok := d.sshStatusEnvMarker()
	if !ok || marker != "[生产]" || ink != c.Danger {
		t.Fatalf("status env marker=%q ink=%#x ok=%v", marker, ink, ok)
	}
	if env, ok := d.sshEnvForHost("d"); !ok || env != envDev {
		t.Fatalf("host env lookup=%v/%v", env, ok)
	}
	// 标签环境条与状态栏标记走同一语义色，绘制不应 panic。
	d.hits.reset()
	d.paintSSH(0, v5WorkArea(1200, 800))
	d.hits.reset()
	d.paintStatusBar(0, layout{statusBar: box(0, 772, 1200, 28)})
}

// TestSSHP2GroupHostModalPersistence 覆盖主机弹窗分组/环境的选择、保存、编辑回填与落盘。
func TestSSHP2GroupHostModalPersistence(t *testing.T) {
	// 1) 新建保存：分组 + 生产环境写入主机记录。
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	d.app.ssh.hostForm = sshHostForm{
		open: true, authMode: sshAuthPassword, name: "web", host: "10.0.0.1", port: "22",
		user: "ops", password: "pw", group: "生产", env: envProd, envSet: true,
	}
	d.sshHostModalSave()
	h := d.sshHostByID("web")
	if h == nil || h.Group != "生产" || h.env != envProd {
		t.Fatalf("new host group/env not saved: %+v err=%q", h, d.app.ssh.hostForm.err)
	}
	// 2) 旧 envProd 兼容语义保持不变。
	legacy := sshHostForm{authMode: sshAuthPassword}
	if sshFormEnv(&legacy) != envTest {
		t.Fatal("unset environment must keep legacy test default")
	}
	legacy.envProd = true
	if sshFormEnv(&legacy) != envProd {
		t.Fatal("legacy envProd must still map to production")
	}
	legacy.envSet, legacy.env = true, envDev
	if sshFormEnv(&legacy) != envDev {
		t.Fatal("explicit env selection must win")
	}
	// 3) 编辑保存：更新分组/环境并原子写回 ssh_hosts.json，再重新加载。
	dir := t.TempDir()
	d2 := sshHostModalTestWindow(t)
	d2.liveDataDir = dir
	d2.app.ssh.hosts = []sshHost{{
		id: "h1", name: "h1", host: "10.0.0.1", port: "22", user: "ops",
		credRef: "cred://ssh/h1", authKind: sshAuthPassword, env: envTest, live: true,
	}}
	if !d2.openSSHHostEditForm("h1") {
		t.Fatal("edit form did not open")
	}
	f := &d2.app.ssh.hostForm
	if f.group != "" || f.env != envTest || !f.envSet {
		t.Fatalf("edit form did not load host group/env: %+v", f)
	}
	f.group, f.env, f.envSet, f.envProd = "核心生产", envProd, true, true
	if !d2.sshHostUpdateExisting() {
		t.Fatalf("update failed: %s", f.err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ssh_hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recs []sshHostRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Group != "核心生产" || recs[0].Env != "production" {
		t.Fatalf("persisted record mismatch: %+v", recs)
	}
	d2.app.ssh.hosts = nil
	d2.loadLiveSSHHosts(dir)
	if got := d2.sshHostByID("h1"); got == nil || got.Group != "核心生产" || got.env != envProd {
		t.Fatalf("reloaded host group/env mismatch: %+v", got)
	}
	// 4) 环境分段与分组快速选择交互（离屏绘制后点击）。
	d3 := sshHostModalTestWindow(t)
	d3.app.ssh.hosts = []sshHost{{id: "a", name: "a", Group: "生产"}}
	d3.openSSHHostForm()
	d3.modal = modalDialog{
		kind: modalSSHHost, open: true, width: d3.sshHostModalWidth(), height: d3.sshHostModalDesiredHeight(),
		connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{}, hover: -1, pressed: -1,
	}
	surface, _, ok := newIconBitmap(0, d3.px(600))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d3.sshHostModalLayout()
	d3.paintSSHHostModal(surface.dc, box(0, 0, d3.modal.width, d3.modal.height))
	if len(d3.modal.connSegRects["sshEnv"]) != 0 {
		t.Fatal("新建主机不应显示运行环境")
	}
	newHeight := d3.modal.height
	pick := d3.sshHostGroupPickRect()
	if !d3.sshHostModalClick((pick.Left+pick.Right)/2, (pick.Top+pick.Bottom)/2) || !d3.modal.sshGroupPickerOpen {
		t.Fatal("group picker did not open")
	}
	d3.paintSSHHostModal(surface.dc, box(0, 0, d3.modal.width, d3.modal.height))
	idx := slices.Index(d3.modal.sshGroupChoiceNames, "生产")
	if idx < 0 {
		t.Fatalf("existing group missing from picker: %v", d3.modal.sshGroupChoiceNames)
	}
	choice := d3.modal.sshGroupChoices[idx]
	if !d3.sshHostModalClick((choice.Left+choice.Right)/2, (choice.Top+choice.Bottom)/2) {
		t.Fatal("group choice click not handled")
	}
	if d3.app.ssh.hostForm.group != "生产" || d3.modal.sshGroupPickerOpen {
		t.Fatalf("group quick choose failed: group=%q open=%v", d3.app.ssh.hostForm.group, d3.modal.sshGroupPickerOpen)
	}
	d3.openSSHHostEditForm("a")
	d3.modal.height = d3.sshHostModalDesiredHeight()
	if d3.modal.height-newHeight != d3.px(sshHostRowStep) {
		t.Fatal("新建弹窗应减少一行高度")
	}
	d3.paintSSHHostModal(surface.dc, box(0, 0, d3.modal.width, d3.modal.height))
	envRects := d3.modal.connSegRects["sshEnv"]
	if len(envRects) != 4 {
		t.Fatalf("env segments=%d want 4", len(envRects))
	}
	r := envRects[2]
	if !d3.sshHostModalClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) {
		t.Fatal("env segment click not handled")
	}
	if f := &d3.app.ssh.hostForm; f.env != envDev || !f.envSet || f.envProd {
		t.Fatalf("env segment click mismatch: env=%v set=%v prod=%v", f.env, f.envSet, f.envProd)
	}

}

// TestSSHP2SSHConfigImportPreviewConflictsSave 覆盖解析 → 预览 → 冲突去重 → 原子保存 → 无秘密。
func TestSSHP2SSHConfigImportPreviewConflictsSave(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	secretKey := "-----BEGIN OPENSSH PRIVATE KEY-----\nSECRET-KEY-MATERIAL\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(keyPath, []byte(secretKey), 0o600); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`Host gateway
  HostName 10.0.0.5
  User ops
  Port 22

Host app
  HostName 10.0.0.20
  User deploy
  Port 2200
  IdentityFile %s
  ProxyJump gateway

Host web
  HostName 10.0.0.99
  User deploy
  Port 22
  ProxyJump gateway

Host bastion
  HostName 10.0.0.1
  User ops
  Port 22

Host db
  HostName 10.0.0.99
  User deploy
  Port 22
`, keyPath)
	configPath := filepath.Join(dir, "config")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	newWindow := func() *nativeWindow {
		d := sshHostModalTestWindow(t)
		d.liveDataDir = dir
		d.app.ssh.hosts = []sshHost{
			{id: "web", name: "web", host: "10.0.0.98", port: "22", user: "deploy", env: envProd, live: true},
			{id: "jump", name: "jump", host: "10.0.0.1", port: "22", user: "ops", env: envTest, live: true},
		}
		d.app.ssh.configImport = sshConfigImportState{
			open: true, path: configPath, group: "导入组", env: envDev, envSet: true,
		}
		if !d.sshConfigLoadPreview(configPath) {
			t.Fatalf("preview failed: %s", d.app.ssh.configImport.err)
		}
		return d
	}

	d := newWindow()
	st := &d.app.ssh.configImport
	if len(st.rows) != 5 {
		t.Fatalf("preview rows=%d want 5", len(st.rows))
	}
	gateway, app := sshP2ConfigRow(t, st, "gateway"), sshP2ConfigRow(t, st, "app")
	web, bastion, db := sshP2ConfigRow(t, st, "web"), sshP2ConfigRow(t, st, "bastion"), sshP2ConfigRow(t, st, "db")
	if gateway.conflict != "" || app.conflict != "" || web.conflict != "name" ||
		bastion.conflict != "endpoint" || db.conflict != "duplicate" {
		t.Fatalf("conflicts mismatch: gateway=%q app=%q web=%q bastion=%q db=%q",
			gateway.conflict, app.conflict, web.conflict, bastion.conflict, db.conflict)
	}
	if app.authKind != sshAuthKey || app.keyPath != keyPath || web.authKind != sshAuthPassword {
		t.Fatalf("auth mapping mismatch: app=%+v web=%+v", app, web)
	}
	if app.jumpHostID != "gateway" || web.jumpHostID != "" {
		t.Fatalf("preview ProxyJump resolution mismatch: app=%q web=%q", app.jumpHostID, web.jumpHostID)
	}
	// 默认跳过冲突：只导入 gateway + app。
	plan := d.sshConfigPlan()
	if plan.imported != 2 || plan.skipped != 3 {
		t.Fatalf("plan imported/skipped=%d/%d want 2/3", plan.imported, plan.skipped)
	}
	if !d.sshConfigConfirmImport() {
		t.Fatalf("confirm failed: %s", st.err)
	}
	if d.sshHostByID("gateway") == nil || d.sshHostByID("app") == nil ||
		d.sshHostByID("bastion") != nil || d.sshHostByID("web").host != "10.0.0.98" {
		t.Fatalf("default import wrote wrong hosts: %+v", d.app.ssh.hosts)
	}
	importedApp := d.sshHostByID("app")
	if importedApp.JumpHostID != "gateway" || importedApp.Group != "导入组" || importedApp.env != envDev ||
		importedApp.authKind != sshAuthKey || importedApp.keyPath != keyPath {
		t.Fatalf("imported app mismatch: %+v", importedApp)
	}
	if d.sshHostByID("gateway").JumpHostID != "" {
		t.Fatal("gateway should not have a jump host")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ssh_hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "SECRET-KEY-MATERIAL") || strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatal("private key contents leaked into ssh_hosts.json")
	}
	if strings.Contains(string(raw), `"password":`) {
		t.Fatal("plaintext password field leaked into ssh_hosts.json")
	}
	var recs []sshHostRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	foundApp := false
	for _, rec := range recs {
		key := sshEndpointKey(rec.User, rec.Host, rec.Port)
		if seen[key] {
			t.Fatalf("duplicate endpoint after import: %s (%+v)", key, rec)
		}
		seen[key] = true
		if rec.ID == "app" {
			foundApp = true
			if rec.AuthKind != sshAuthKey || rec.KeyPath != keyPath || rec.Group != "导入组" ||
				rec.Env != "development" || rec.JumpHostID != "gateway" {
				t.Fatalf("persisted app record mismatch: %+v", rec)
			}
		}
	}
	if !foundApp {
		t.Fatal("app was not persisted")
	}

	// 覆盖模式：同名覆盖 web、同端点覆盖 jump（保留原 id/name）、批内重复 db 仍跳过。
	d2 := newWindow()
	st2 := &d2.app.ssh.configImport
	st2.overwrite = true
	d2.sshConfigRefreshJumps()
	if w := sshP2ConfigRow(t, st2, "web"); w.jumpHostID != "gateway" {
		t.Fatalf("overwrite preview ProxyJump resolution=%q want gateway", w.jumpHostID)
	}
	plan2 := d2.sshConfigPlan()
	if plan2.imported != 4 || plan2.skipped != 1 {
		t.Fatalf("overwrite plan imported/skipped=%d/%d want 4/1", plan2.imported, plan2.skipped)
	}
	if d2.sshConfigApply(func(_, _, _ string) bool { return false }) || d2.sshHostByID("web").env != envProd {
		t.Fatal("production change without approval")
	}
	if !d2.sshConfigApply(func(_, _, _ string) bool { return true }) {
		t.Fatalf("overwrite confirm failed: %s", st2.err)
	}
	if got := len(d2.app.ssh.hosts); got != 4 {
		t.Fatalf("overwrite host count=%d want 4", got)
	}
	if w := d2.sshHostByID("web"); w == nil || w.host != "10.0.0.99" || w.env != envDev ||
		w.Group != "导入组" || w.JumpHostID != "gateway" {
		t.Fatalf("name-conflict overwrite mismatch: %+v", w)
	}
	if j := d2.sshHostByID("jump"); j == nil || j.name != "jump" || j.host != "10.0.0.1" ||
		j.env != envDev || j.Group != "导入组" {
		t.Fatalf("endpoint-conflict overwrite mismatch: %+v", j)
	}
	if d2.sshHostByID("bastion") != nil || d2.sshHostByID("db") != nil {
		t.Fatalf("duplicate/aliased hosts were imported twice: %+v", d2.app.ssh.hosts)
	}
	raw2, err := os.ReadFile(filepath.Join(dir, "ssh_hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	seen = map[string]bool{}
	for _, rec := range mustSSHHostRecords(t, raw2) {
		key := sshEndpointKey(rec.User, rec.Host, rec.Port)
		if seen[key] {
			t.Fatalf("duplicate endpoint after overwrite import: %s", key)
		}
		seen[key] = true
	}
}

func mustSSHHostRecords(t *testing.T, raw []byte) []sshHostRecord {
	t.Helper()
	var recs []sshHostRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		t.Fatal(err)
	}
	return recs
}

// TestSSHP2SSHConfigModalOpenConfirm 用真实模态窗口覆盖打开、预览绘制、点击导入与关闭清理。
func TestSSHP2SSHConfigModalOpenConfirm(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(home, ".ssh", "config")
	if err := os.WriteFile(configPath, []byte("Host alpha\n  HostName 10.0.0.9\n  User ops\n  Port 2200\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("USERPROFILE", home)
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	wapi.MoveWindow(d.hwnd, 0, 0, 1000, 700, false)
	d.liveDataDir = t.TempDir()
	defer d.releaseEditBrush()
	defer d.closeModal()
	d.openSSHConfigImport()
	m := &d.modal
	if !m.open || m.kind != modalSSHConfigImport || m.hwnd == 0 || len(m.configEdits) != 2 {
		t.Fatalf("import modal did not open correctly: open=%v kind=%v hwnd=%#x edits=%d",
			m.open, m.kind, m.hwnd, len(m.configEdits))
	}
	st := &d.app.ssh.configImport
	if len(st.rows) != 1 || st.rows[0].name != "alpha" || st.rows[0].hostName != "10.0.0.9" {
		t.Fatalf("default config path was not parsed: %+v err=%q", st.rows, st.err)
	}
	surface, _, ok := newIconBitmap(0, d.px(900))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintModal(surface.dc)
	importRect, ok := m.configHits["import"]
	if !ok || importRect.Right <= importRect.Left {
		t.Fatal("import button hit rect missing after paint")
	}
	if !d.sshConfigModalClick((importRect.Left+importRect.Right)/2, (importRect.Top+importRect.Bottom)/2) {
		t.Fatal("import button click not handled")
	}
	if d.modal.open || d.modal.kind == modalSSHConfigImport || st.open {
		t.Fatal("import modal did not close after confirm")
	}
	alpha := d.sshHostByID("alpha")
	if alpha == nil || alpha.host != "10.0.0.9" || alpha.port != "2200" || alpha.user != "ops" {
		t.Fatalf("alpha was not imported: %+v", alpha)
	}
	if alpha.env != envTest || alpha.Group != "" || alpha.authKind != sshAuthPassword {
		t.Fatalf("default import metadata mismatch: %+v", alpha)
	}
}

// TestSSHP2GroupRightClickRenameAndNewGroup 覆盖分组头右键菜单、按组新建与重命名落盘。
func TestSSHP2GroupRightClickRenameAndNewGroup(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.liveDataDir = t.TempDir()
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{
		{id: "a", name: "a", host: "10.0.0.1", port: "22", user: "ops", Group: "生产"},
		{id: "b", name: "b", host: "10.0.0.2", port: "22", user: "ops", Group: "生产"},
		{id: "c", name: "c", host: "10.0.0.3", port: "22", user: "ops", Group: "测试"},
	}
	d.app.ssh.hostSel = -1
	d.hits.reset()
	d.paintSSHHosts(0, box(0, 0, 268, 610))
	rect := sshP2GroupRect(t, d, "生产")
	pt := sshSidebarTestPoint(rect)
	if !d.openSSHHostContextMenu(pt.X, pt.Y) || !d.explorerMenu.open {
		t.Fatal("group right-click did not open shared popup")
	}
	if d.explorerMenu.header != "分组 · 生产" {
		t.Fatalf("group menu header=%q", d.explorerMenu.header)
	}
	var labels []string
	for _, item := range d.explorerMenu.items {
		labels = append(labels, item.label)
	}
	if !slices.Equal(labels, []string{"重命名分组...", "新建该组主机...", "删除分组..."}) {
		t.Fatalf("group menu items=%v", labels)
	}
	idx := slices.IndexFunc(d.explorerMenu.items, func(e explorerMenuEntry) bool { return e.kind == "new-in-group" })
	if idx < 0 {
		t.Fatal("missing new-in-group item")
	}
	d.explorerMenuDispatch(idx)
	d.drainPending()
	if !d.app.ssh.hostForm.open || d.app.ssh.hostForm.group != "生产" {
		t.Fatalf("new-in-group did not preset group: open=%v group=%q", d.app.ssh.hostForm.open, d.app.ssh.hostForm.group)
	}
	d.app.ssh.hostForm = sshHostForm{}
	// 未分组头不可重命名。
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{id: "u", name: "u", host: "10.0.0.4", port: "22", user: "ops"})
	if _, items := d.sshGroupMenu(""); !items[0].disabled {
		t.Fatal("未分组 rename must be disabled")
	}
	// 重命名：更新全部成员并落盘，折叠状态跟随迁移。
	d.sshSetGroupCollapsed("生产", true)
	if !d.sshRenameGroup("生产", "核心生产") {
		t.Fatal("rename group failed")
	}
	for _, h := range d.app.ssh.hosts {
		if h.id == "a" || h.id == "b" {
			if h.Group != "核心生产" {
				t.Fatalf("member %s not updated: %q", h.id, h.Group)
			}
		}
		if h.id == "c" && h.Group != "测试" {
			t.Fatalf("other group changed: %+v", h)
		}
	}
	if !d.app.ssh.sshGroupCollapsed("核心生产") || d.app.ssh.sshGroupCollapsed("生产") {
		t.Fatal("collapsed state did not follow renamed group")
	}
	raw, err := os.ReadFile(filepath.Join(d.liveDataDir, "ssh_hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recs []sshHostRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		t.Fatal(err)
	}
	for _, rec := range recs {
		if rec.ID == "a" || rec.ID == "b" {
			if rec.Group != "核心生产" {
				t.Fatalf("renamed group not persisted: %+v", rec)
			}
		}
	}
	if d.sshRenameGroup("不存在的分组", "x") {
		t.Fatal("renaming a missing group should fail")
	}
}
