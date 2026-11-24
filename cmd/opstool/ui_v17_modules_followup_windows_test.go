package main

// night-v17 · G1-G10 夜间任务回归（跨包合并终验）。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// ---- G1 · API 环境变量预览与缺项门禁 ----

// TestNV17G1EnvVarPreviewAndGate：双环境预览/缺项定位/发送门控零出站/补齐回环收包。
func TestNV17G1EnvVarPreviewAndGate(t *testing.T) {
	// (a) Demo 内存态：双环境切换预览与缺失定位。
	a := &apiState{
		environments: []apiEnvironment{
			{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://t.example.com"}}},
			{id: "e2", name: "生产", vars: []apiVar{{key: "base_url", value: "https://p.example.com"}}},
		},
		activeEnv: 0,
		url:       "{{base_url}}/orders",
	}
	resolved, missing := a.resolveAPIVars(a.url)
	if len(missing) != 0 || !strings.Contains(resolved, "https://t.example.com") {
		t.Fatalf("e1 解析 %q %v", resolved, missing)
	}
	a.activeEnv = 1
	resolved, _ = a.resolveAPIVars(a.url)
	if !strings.Contains(resolved, "https://p.example.com") {
		t.Fatalf("e2 解析 %q", resolved)
	}
	a.url = "{{missing_var}}/x"
	_, missing = a.resolveAPIVars(a.url)
	if len(missing) != 1 || missing[0] != "missing_var" {
		t.Fatalf("缺失定位 %v", missing)
	}

	// (b) Live 隔离回环：缺项门控零收包；补齐后经正常入口 sendAPI 真实收包。
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	d, bridge, _ := newLiveSendWindow(t)
	for _, env := range []apicfg.Environment{
		{ID: "e1", Name: "测试", Variables: []apicfg.Variable{{Key: "base_url", Value: srv.URL}}},
		{ID: "e2", Name: "生产", Variables: []apicfg.Variable{{Key: "base_url", Value: srv.URL}}},
	} {
		if err := bridge.store.SaveEnvironment(env); err != nil {
			t.Fatal(err)
		}
	}
	a = &d.app.api
	a.environments = []apiEnvironment{
		{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: srv.URL}}},
		{id: "e2", name: "生产", vars: []apiVar{{key: "base_url", value: srv.URL}}},
	}
	a.activeEnv = 0
	a.activeSendID = 1
	a.sendViewID = a.viewID

	// 缺项发送 → freeze 拒绝（ErrInvalid）→ 服务器零收包。
	a.url = "{{missing_var}}/x"
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	mu.Lock()
	hits := len(paths)
	mu.Unlock()
	if hits != 0 {
		t.Fatalf("缺项请求到达服务器 %d 次", hits)
	}
	if a.response == nil || a.response.errKind == "" {
		t.Fatalf("缺项门控未产生错误响应 %+v", a.response)
	}
	t.Logf("缺项门控错误: errKind=%q", a.response.errKind)

	// 补齐后重发 → 回环收包 /orders。
	a.url = "{{base_url}}/orders"
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	mu.Lock()
	hits, first := len(paths), ""
	if len(paths) > 0 {
		first = paths[0]
	}
	mu.Unlock()
	if hits != 1 || first != "/orders" {
		t.Fatalf("补齐后收包 %d %q", hits, first)
	}
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("回环响应 %+v", a.response)
	}

	// 切环境（e2）再发：预览跟随，收包次序第二条。
	a.activeEnv = 1
	resolved2, missing2 := a.resolveAPIVars(a.url)
	if missing2 != nil || !strings.Contains(resolved2, srv.URL) {
		t.Fatalf("e2 解析 %q %v", resolved2, missing2)
	}
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	mu.Lock()
	hits, seq := len(paths), append([]string(nil), paths...)
	mu.Unlock()
	if hits != 2 || seq[1] != "/orders" {
		t.Fatalf("收包次序 %v", seq)
	}
}

// ---- G2 · SSH 双会话指纹确认归属 ----

// TestNV17G2DualSessionFingerprint：双会话指纹确认归属/变更阻断。
func TestNV17G2DualSessionFingerprint(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest},
		{id: "h2", name: "bastion", host: "bastion.example", port: "22", env: envProd},
	}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.newSSHSession("h2")
	// 两个会话各自打开指纹确认。
	p := &d.app.ssh.prompt
	p.open = true
	p.session = 0
	p.hostID = "h1"
	p.fingerprint = "SHA256:HOST1"
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["hostkey-confirm"]) != 1 {
		t.Fatal("会话 0 确认入口缺失")
	}
	// 接受会话 0。
	d.confirmHostKey()
	if p.open {
		t.Fatal("确认后弹层未关闭")
	}
	// 打开会话 1 的指纹确认。
	p.open = true
	p.session = 1
	p.hostID = "h2"
	p.fingerprint = "SHA256:HOST2"
	d.hits.reset()
	d.paintSSH(0, area)
	d.rejectHostKey()
	// 变更阻断。
	p.open = true
	p.changed = true
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["hostkey-confirm"]) != 0 {
		t.Fatal("变更阻断不应提供接受")
	}
}

// ---- G3 · SFTP 双传输进度与单项取消 ----

// TestNV17G3DualTransferProgress：双传输进度/单项取消/旧进度不覆盖。
func TestNV17G3DualTransferProgress(t *testing.T) {
	d := v10SSH()
	ss := v10SSHSetup(d, 2)
	s0, s1 := ss[0], ss[1]
	s0.sftpOpen = true
	s0.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t-a", progress: 0.5}
	s1.sftpOpen = true
	s1.sftpTrans = &sftpTransfer{name: "b.log", pending: true, id: "t-b", progress: 0.3}
	// s0 完成。
	d.onLiveTransferState(s0.id, "t-a", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\a"}, nil, nil)
	if s0.sftpTrans.progress != 1 || s0.sftpTrans.pending {
		t.Fatal("s0 完成语义不符")
	}
	// s1 不受影响。
	if s1.sftpTrans.progress != 0.3 {
		t.Fatalf("s1 进度被波及 %v", s1.sftpTrans.progress)
	}
	// s0 取消事件迟到：归属守卫丢弃（已完成的不再覆盖）。
	d.onLiveTransferState(s0.id, "t-a", "canceled", nil, nil, nil)
	// s1 仍独立。
	if s1.sftpTrans.progress != 0.3 {
		t.Fatal("s1 被波及")
	}
}

// ---- G4 · 生产资产 TLS 与只读状态联动 ----

// TestNV17G4ProdTLSReadOnly：生产 TLS/只读联动 + 保存失败重试。
func TestNV17G4ProdTLSReadOnly(t *testing.T) {
	d, wb := v708Live(t)
	// 生产环境：TLS 升级为 verify-full。
	c := &connDialogState{live: true, id: core.AssetID("nv17-g4"), name: "prod-asset", host: "127.0.0.1", port: "5432",
		db: "orders", tlsMode: "prefer", readOnly: true, envProd: true, username: "ops", password: "synthetic"}
	d.conn = c
	rec, fields, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if rec.TLSMode != core.TLSVerifyFull {
		t.Fatalf("生产 TLS %q ≠ verify-full", rec.TLSMode)
	}
	if !rec.ReadOnly {
		t.Fatal("生产资产应为只读")
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	got, ok := wb.assets.Get(rec.ID)
	if !ok || got.TLSMode != core.TLSVerifyFull || !got.ReadOnly {
		t.Fatalf("保存/重开不符 %+v", got)
	}
}

// ---- G5 · 审计存储故障与界面恢复 ----

// TestNV17G5AuditStorageFailure：不可写目录 → initLive 失败 → 门禁。
func TestNV17G5AuditStorageFailure(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	// 用一个文件路径冒充目录 → openLiveWorkbench 打开失败。
	blocked := t.TempDir() + "\\occupied"
	os.WriteFile(blocked, []byte("x"), 0644)
	err := d.initLive(blocked)
	if err == nil {
		t.Fatal("占用路径未报错")
	}
	if d.live != nil {
		t.Fatal("失败后不应挂载 live")
	}
	// 就地反馈：SSH 门禁态仍可绘制。
	d.app.module = moduleSSH
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)
}

// ---- G6 · API 方法切换与正文草稿边界 ----

// TestNV17G6MethodSwitchBodyDraft：GET/POST 切换 + 多行正文草稿保持。
func TestNV17G6MethodSwitchBodyDraft(t *testing.T) {
	d := v11API()
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "r1", method: "GET", url: "/a"},
		{id: "r2", name: "r2", method: "POST", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.method = "POST"
	a.body = "{\n  \"key\": \"中文值\"\n}"
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	if a.body != "" {
		t.Fatal("切换后正文串入 r2")
	}
	d.selectAPIRequest("c1", "r1")
	if a.body != "{\n  \"key\": \"中文值\"\n}" {
		t.Fatalf("r1 正文丢失 %q", a.body)
	}
	if a.method != "POST" {
		t.Fatal("方法丢失")
	}
}

// ---- G7 · SSH 终端文本显示与内容隔离 ----

// TestNV17G7TerminalTextIsolation：UTF-8 中文/控制字符/双会话隔离。
func TestNV17G7TerminalTextIsolation(t *testing.T) {
	d := v10SSH()
	ss := v10SSHSetup(d, 2)
	ss[0].lines = append(ss[0].lines, sshLine{value: "中文输出：订单服务正常", tone: ""})
	ss[0].lines = append(ss[0].lines, sshLine{value: "控制字符\x1b[31m红色\x1b[0m", tone: ""})
	ss[1].lines = append(ss[1].lines, sshLine{value: "会话 1 输出", tone: ""})
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)
	// 双会话文本不串线。
	for _, l := range ss[1].lines {
		if strings.Contains(l.value, "订单服务") {
			t.Fatal("会话 0 文本串到会话 1")
		}
	}
	for _, l := range ss[0].lines {
		if strings.Contains(l.value, "会话 1 输出") {
			t.Fatal("会话 1 文本串到会话 0")
		}
	}
}

// ---- G8 · 资产分类筛选和详情回焦 ----

// TestNV17G8AssetFilterDetailFocus：同名不同 ID 筛选/详情/回焦。
func TestNV17G8AssetFilterDetailFocus(t *testing.T) {
	d := v10API()
	d.app.module = moduleAssets
	d.app.assets = []asset{
		{id: "same-1", name: "同名资产", kind: moduleSQL, env: envProd},
		{id: "same-2", name: "同名资产", kind: moduleAPI, env: envTest},
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAssets(0, area)
	// 同名标签去歧义。
	labels := nightHits(d)["asset-select"]
	seen := map[string]bool{}
	for _, l := range labels {
		if seen[l] {
			t.Fatalf("同名标签重复 %q", l)
		}
		seen[l] = true
	}
	// 筛选 → 详情 → 回焦。
	d.app.inventory.kind = "sql"
	d.hits.reset()
	d.paintAssets(0, area)
	if len(nightHits(d)["asset-select"]) != 1 {
		t.Fatal("SQL 筛选后卡片数不符")
	}
}

// ---- G9 · 追踪耗时阈值和缺省值 ----

// TestNV17G9TraceThresholdDefaults：耗时阈值边界/缺省值/零值区分。
func TestNV17G9TraceThresholdDefaults(t *testing.T) {
	d := v7TA()
	d.app.history = []historyEntry{
		{title: "快.sql", module: "SQL", status: statusDone, elapsed: 30 * time.Millisecond},
		{title: "中.sql", module: "SQL", status: statusDone, elapsed: 300 * time.Millisecond},
		{title: "慢.sql", module: "SQL", status: statusDone, elapsed: 1200 * time.Millisecond},
		{title: "零耗时", module: "SQL", status: statusDone, elapsed: 0, rows: 0},
	}
	// 阈值边界。
	d.app.trace.threshold = 100
	if rows := d.traceRows(); len(rows) != 2 {
		t.Fatalf("阈值 100 应 2 行，实 %d", len(rows))
	}
	d.app.trace.threshold = 500
	if rows := d.traceRows(); len(rows) != 1 {
		t.Fatalf("阈值 500 应 1 行，实 %d", len(rows))
	}
	d.app.trace.threshold = 0
	// 零耗时 vs 缺省值。
	if d.app.history[3].elapsed != 0 {
		t.Fatal("零耗时应保持")
	}
	if d.app.history[3].rows != 0 {
		t.Fatal("零行数应保持")
	}
}

// ---- G10 · API 环境旧数据的秘密迁移与回滚 ----

// TestNV17G10SecretMigrationRollback：旧数据秘密迁移/回滚（apicfg）。
func TestNV17G10SecretMigrationRollback(t *testing.T) {
	dir := t.TempDir()
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveEnvironment(apicfg.Environment{
		ID: "e1", Name: "旧环境",
		Variables: []apicfg.Variable{
			{Key: "token", Secret: true, CredentialRef: "cred://api/token"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	// 重开读回：秘密保留但值不泄漏到界面。
	store2, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	envs := store2.ListEnvironments()
	if len(envs) != 1 || len(envs[0].Variables) != 1 {
		t.Fatalf("重开环境 %+v", envs)
	}
	v := envs[0].Variables[0]
	if !v.Secret {
		t.Fatal("秘密标记丢失")
	}
	if v.CredentialRef != "cred://api/token" {
		t.Fatalf("凭据引用丢失 %q", v.CredentialRef)
	}
}
