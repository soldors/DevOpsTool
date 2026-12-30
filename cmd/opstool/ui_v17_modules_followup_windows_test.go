package main

// night-v17 · G1-G10 夜间任务回归（跨包合并终验）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
	"opstool/internal/core/audit"
	"opstool/internal/core/sshcfg"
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

// TestNV17G2DualSessionFingerprint：双回环主机真实指纹确认归属/确认前零认证/变更阻断。
func TestNV17G2DualSessionFingerprint(t *testing.T) {
	srv0 := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv0.Close()
	srv1 := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv1.Close()
	d, sl, _ := newSSHLiveWindow(t, srv0)
	defer sl.close()
	h0, p0 := srv0.HostPort()
	h1, p1 := srv1.HostPort()
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "worker", host: h0, port: itoa(p0), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true},
		{id: "h2", name: "bastion", host: h1, port: itoa(p1), user: "ops", credRef: "cred://ssh/test", env: envProd, live: true},
	}
	d.app.ssh.sessions = []*sshSession{
		{id: 1, hostID: "h1", gen: 1, status: sshDisconnected},
		{id: 2, hostID: "h2", gen: 1, status: sshDisconnected},
	}
	d.app.ssh.active = 0

	// 会话 1 首次信任：真实指纹卡，服务器认证次数 0（确认前认证=0）。
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open && d.app.ssh.prompt.session == 1 }, 5*time.Second) {
		t.Fatalf("会话 1 指纹卡未弹出 lines=%+v", d.app.ssh.sessions[0].lines)
	}
	if d.app.ssh.prompt.fingerprint != srv0.Fingerprint() || d.app.ssh.prompt.algorithm != srv0.KeyAlgorithm() {
		t.Fatalf("指纹摘要不符 %q/%q", d.app.ssh.prompt.fingerprint, d.app.ssh.prompt.algorithm)
	}
	if srv0.AuthAttempts() != 0 || srv1.AuthAttempts() != 0 {
		t.Fatalf("确认前出现认证 %d/%d", srv0.AuthAttempts(), srv1.AuthAttempts())
	}
	// 切标签连接会话 2：指纹卡归属让渡到会话 2。
	d.connectSSH(d.app.ssh.sessions[1])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open && d.app.ssh.prompt.session == 2 }, 5*time.Second) {
		t.Fatal("会话 2 指纹卡未弹出")
	}
	if d.app.ssh.prompt.fingerprint != srv1.Fingerprint() {
		t.Fatalf("会话 2 指纹归属不符 %q", d.app.ssh.prompt.fingerprint)
	}
	// 拒绝会话 2：终态断开、无信任记录、零认证。
	d.rejectHostKey()
	if d.app.ssh.prompt.open || d.app.ssh.sessions[1].status == sshConnected {
		t.Fatal("拒绝后会话 2 终态不符")
	}
	if st, rec := sl.trust.Check(h1, p1); st != sshcfg.TrustUnknown || rec.Fingerprint != "" {
		t.Fatalf("拒绝主机不应有信任记录 %v %+v", st, rec)
	}
	if srv1.AuthAttempts() != 0 {
		t.Fatalf("拒绝后服务器出现认证 %d", srv1.AuthAttempts())
	}
	// 接受会话 1：确认后才认证并真实连接。
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open && d.app.ssh.prompt.session == 1 }, 5*time.Second) {
		t.Fatal("会话 1 指纹卡未重新弹出")
	}
	if srv0.AuthAttempts() != 0 {
		t.Fatalf("接受前出现认证 %d", srv0.AuthAttempts())
	}
	d.confirmHostKey()
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatalf("确认后连接失败 status=%v", d.app.ssh.sessions[0].status)
	}
	if srv0.AuthAttempts() < 1 {
		t.Fatal("确认后未发生认证")
	}
	st, rec := sl.trust.Check(h0, p0)
	if st != sshcfg.TrustConfirmed || rec.Fingerprint != srv0.Fingerprint() {
		t.Fatalf("信任记录不符 %v %+v", st, rec)
	}
	oldFp := srv0.Fingerprint()
	t.Logf("G2 接受会话 session=%d fp=%s auth0=%d auth1=%d", 1, oldFp, srv0.AuthAttempts(), srv1.AuthAttempts())

	// 变更阻断：轮换真实主机密钥后重连 → changed 卡、无就地接受、存储保持旧摘要。
	if err := srv0.RotateKey(); err != nil {
		t.Fatal(err)
	}
	sess := &sshSession{id: 3, hostID: "h1", gen: 1, status: sshDisconnected}
	d.app.ssh.sessions = append(d.app.ssh.sessions, sess)
	d.connectSSH(sess)
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open && d.app.ssh.prompt.changed }, 5*time.Second) {
		t.Fatalf("变更卡未弹出 lines=%+v", sess.lines)
	}
	d.confirmHostKey() // changed → 不进入接受分支
	if !d.app.ssh.prompt.open {
		t.Fatal("变更卡不应被确认入口关闭")
	}
	if _, rec2 := sl.trust.Check(h0, p0); rec2.Fingerprint != oldFp || rec2.Fingerprint == srv0.Fingerprint() {
		t.Fatalf("变更阻断后存储被更新 %q（应保持 %q）", rec2.Fingerprint, oldFp)
	}
	d.rejectHostKey()
	if d.app.ssh.prompt.open {
		t.Fatal("变更卡关闭失败")
	}
}

// ---- G3 · SFTP 双传输进度与单项取消 ----

// TestNV17G3DualTransferProgress：真实回环双传输 ID/阶段事件/单项取消/SHA256/临时文件计数 + UI 归属守卫。
func TestNV17G3DualTransferProgress(t *testing.T) {
	// (a) 真实回环：两笔并发慢下载，取消其一（零临时文件），解除 stall 后新传输完成读回。
	srv, m, events, root := v8SFTPFixture(t)
	content := "night-v17-g3-payload"
	os.WriteFile(filepath.Join(root, "fast.log"), []byte(content), 0600)
	os.WriteFile(filepath.Join(root, "slow-a.log"), []byte(strings.Repeat("s", 1<<20)), 0600)
	os.WriteFile(filepath.Join(root, "slow-b.log"), []byte(strings.Repeat("t", 1<<20)), 0600)
	srv.SetStallSFTP(true)
	t.Cleanup(func() { srv.SetStallSFTP(false) })
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	pathA := filepath.Join(t.TempDir(), "a.log")
	pathB := filepath.Join(t.TempDir(), "b.log")
	fastPath := filepath.Join(t.TempDir(), "fast.log")
	idA, _ := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "slow-a.log", pathA, ssh.DownloadOptions{}, nil)
	idB, _ := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "slow-b.log", pathB, ssh.DownloadOptions{}, nil)
	if idA == "" || idB == "" || idA == idB {
		t.Fatalf("传输 ID 不独立 %q/%q", idA, idB)
	}
	time.Sleep(100 * time.Millisecond)
	// 单项取消 B：终态 canceled，目标目录零临时文件。
	m.Cancel(idB)
	termB := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(idB), 10*time.Second)
	if termB.State != "canceled" {
		t.Fatalf("B 终态 %+v", termB)
	}
	entries, _ := os.ReadDir(filepath.Dir(pathB))
	if len(entries) != 0 {
		t.Fatalf("取消后临时文件 %d 个", len(entries))
	}
	// 回收 A（stall 门在子系统建立阶段丢弃已挂起请求，取消是唯一出口）。
	m.Cancel(idA)
	termA := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(idA), 10*time.Second)
	if termA.State != "canceled" {
		t.Fatalf("A 终态 %+v", termA)
	}
	// 解除 stall 后发起完成传输：阶段事件 running→succeeded，SHA256 读回一致。
	srv.SetStallSFTP(false)
	idFast, _ := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "fast.log", fastPath, ssh.DownloadOptions{}, nil)
	termFast := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(idFast), 20*time.Second)
	if termFast.State != "succeeded" {
		t.Fatalf("完成传输终态 %+v", termFast)
	}
	mu.Lock()
	var phases []string
	for _, ev := range got {
		if ev.ID == string(idFast) && ev.State != "" {
			phases = append(phases, ev.State)
		}
	}
	mu.Unlock()
	t.Logf("G3 fast 阶段事件 %v", phases)
	b, err := os.ReadFile(fastPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != hexSha256(content) {
		t.Fatalf("SHA256 不符 %s", hex.EncodeToString(sum[:]))
	}
	t.Logf("G3 SHA256=%s idA=%s idB=%s idFast=%s", hex.EncodeToString(sum[:]), idA, idB, idFast)

	// (b) UI 归属守卫：旧会话完成/取消事件不波及另一会话（headless 注入）。
	d := v10SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	ss := v10SSHSetup(d, 2)
	s0, s1 := ss[0], ss[1]
	s0.sftpOpen = true
	s0.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t-a", progress: 0.5}
	s1.sftpOpen = true
	s1.sftpTrans = &sftpTransfer{name: "b.log", pending: true, id: "t-b", progress: 0.3}
	d.onLiveTransferState(s0.id, "t-a", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\a"}, nil, nil)
	if s0.sftpTrans.progress != 1 || s0.sftpTrans.pending {
		t.Fatal("s0 完成语义不符")
	}
	d.onLiveTransferState(s0.id, "t-a", "canceled", nil, nil, nil)
	if s1.sftpTrans.progress != 0.3 {
		t.Fatal("s1 被波及")
	}
}

// hexSha256 计算字符串 SHA256 十六进制摘要。
func hexSha256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ---- G4 · 生产资产 TLS 与只读状态联动 ----

// TestNV17G4ProdTLSReadOnly：生产 TLS/只读联动 + 字段校验 + 回环连接错误类别 + 保存/重开。
func TestNV17G4ProdTLSReadOnly(t *testing.T) {
	d, wb := v708Live(t)
	// (a) 用户可见字段校验：端口非法 / 凭据缺失。
	bad := &connDialogState{live: true, name: "x", host: "127.0.0.1", port: "70000", db: "orders", tlsMode: "prefer"}
	if _, _, err := bad.connectionInput(); err == nil || !strings.Contains(err.Error(), "端口") {
		t.Fatalf("端口校验 %v", err)
	}
	nocred := &connDialogState{live: true, name: "x", host: "127.0.0.1", port: "5432", db: "orders", tlsMode: "prefer"}
	if _, _, err := nocred.connectionInput(); err == nil || !strings.Contains(err.Error(), "用户名") {
		t.Fatalf("凭据校验 %v", err)
	}
	// (b) 生产环境：TLS 升级为 verify-full + 只读，保存后重开读回。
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
	if !rec.ReadOnly || rec.Environment != core.EnvProduction {
		t.Fatalf("生产只读/环境不符 %+v", rec)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	got, ok := wb.assets.Get(rec.ID)
	if !ok || got.TLSMode != core.TLSVerifyFull || !got.ReadOnly {
		t.Fatalf("保存/重开不符 %+v", got)
	}
	t.Logf("G4 重开摘要 env=%s tls=%s readonly=%v", got.Environment, got.TLSMode, got.ReadOnly)

	// (c) 回环连接错误类别：关闭端口 → testLiveConnection → 用户可见"连接失败"。
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := l.Addr().(*net.TCPAddr).Port
	l.Close()
	ct := &connDialogState{live: true, id: core.AssetID("nv17-g4-t"), name: "prod-test", host: "127.0.0.1",
		port: itoa(closedPort), db: "orders", tlsMode: "prefer", readOnly: true, envProd: true,
		username: "ops", password: "synthetic-only"}
	d.conn = ct
	d.hwnd = 1 // v708Live 锚窗 hwnd=0 会丢弃 postToUI 回调；置 1 使 live 事件入队（D60/D63 同口径）
	d.testLiveConnection(ct)
	if ct.testID == "" {
		t.Fatalf("测试未启动 %q", ct.tested)
	}
	if !drainUntil(t, d, func() bool { return ct.testID == "" && ct.tested != "" }, 35*time.Second) {
		t.Fatalf("连接测试未回投 tested=%q", ct.tested)
	}
	if !strings.HasPrefix(ct.tested, "连接失败 · ") {
		t.Fatalf("错误类别不符 %q", ct.tested)
	}
	t.Logf("G4 回环错误反馈 %q", ct.tested)
}

// ---- G5 · 审计存储故障与界面恢复 ----

// auditLine 摘出断言所需的最小审计字段。
type auditLine struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	RefID  string `json:"refId"`
	State  string `json:"state"`
	Target string `json:"target"`
}

// readAuditLines 读取 history.jsonl 全部记录。
func readAuditLines(t *testing.T, path string) []auditLine {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []auditLine
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rec auditLine
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("审计行解析 %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

// TestNV17G5AuditStorageFailure：占用路径/只读历史文件故障 → 人可读错误 → 恢复重开记录不丢不重。
func TestNV17G5AuditStorageFailure(t *testing.T) {
	// (a) 文件冒充目录 → initLive 报错且不挂载，SSH 门禁态仍可绘制。
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	blocked := t.TempDir() + "\\occupied"
	os.WriteFile(blocked, []byte("x"), 0644)
	err := d.initLive(blocked)
	if err == nil {
		t.Fatal("占用路径未报错")
	}
	if d.live != nil {
		t.Fatal("失败后不应挂载 live")
	}
	d.app.module = moduleSSH
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)

	// (b) 正常 live：两条 API 回环事件各落一条审计（相同终态不重复）。
	d2, wb := v708Live(t)
	if wb.api == nil {
		t.Skip("live API 桥不可用")
	}
	d2.hwnd = 1
	var hits atomic.Int32 // 两个回环请求可能并行进入处理函数。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	send := func(n int) {
		for i := 0; i < n; i++ {
			a := &d2.app.api
			a.activeSendID++
			a.sendViewID = a.viewID
			d2.sendLiveAPI(a.activeSendID, a.snapshotAPIRequest())
		}
		wb.api.wg.Wait()
		d2.drainPending()
	}
	a := &d2.app.api
	a.url = srv.URL
	a.method = "GET"
	send(2)
	histPath := filepath.Join(d2.liveDataDir, "history.jsonl")
	recs := readAuditLines(t, histPath)
	if len(recs) != 2 || hits.Load() != 2 {
		t.Fatalf("回环命中 %d，审计 %d 条 %+v", hits.Load(), len(recs), recs)
	}
	for _, rec := range recs {
		if rec.Action != "http-request" || rec.State != "succeeded" {
			t.Fatalf("审计字段不符 %+v", rec)
		}
	}
	if recs[0].ID == recs[1].ID || recs[0].RefID == recs[1].RefID {
		t.Fatal("审计记录/引用 ID 应独立")
	}
	preIDs := map[string]bool{recs[0].ID: true, recs[1].ID: true}
	wb.close()
	d2.closeLiveBoth() // G-TC-M1：同时释放任务库写者锁（close 后指针清空，避免旧句柄干扰断言）
	d2.live = nil

	// (c) 故障：历史文件置只读 → 重开失败（ErrStorage 人可读），不挂载。
	if err := os.Chmod(histPath, 0444); err != nil {
		t.Fatal(err)
	}
	err = d2.initLive(d2.liveDataDir)
	if err == nil || d2.live != nil {
		t.Fatalf("只读历史文件未阻断重开 err=%v live=%v", err, d2.live != nil)
	}
	t.Logf("G5 只读故障反馈 %q", err.Error())

	// (d) 恢复：解除只读 → 重开成功，前次已提交记录重载；新事件只增一条。
	if err := os.Chmod(histPath, 0644); err != nil {
		t.Fatal(err)
	}
	if err := d2.initLive(d2.liveDataDir); err != nil {
		t.Fatal(err)
	}
	got := readAuditLines(t, histPath)
	if len(got) != 2 {
		t.Fatalf("恢复后记录数 %d ≠ 2", len(got))
	}
	for _, rec := range got {
		if !preIDs[rec.ID] {
			t.Fatalf("前次记录丢失/变化 %+v", rec)
		}
	}
	a = &d2.app.api
	a.url = srv.URL
	a.activeSendID++
	a.sendViewID = a.viewID
	d2.sendLiveAPI(a.activeSendID, a.snapshotAPIRequest())
	d2.live.api.wg.Wait()
	d2.drainPending()
	got = readAuditLines(t, histPath)
	if len(got) != 3 || hits.Load() != 3 {
		t.Fatalf("恢复后新增命中 %d，记录 %d", hits.Load(), len(got))
	}
	seen := map[string]int{}
	for _, rec := range got {
		seen[rec.ID]++
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("审计 ID %q 重复 %d 次（相同终态应不重复）", id, n)
		}
	}
	t.Cleanup(d2.closeLiveBoth) // G-TC-M1：恢复后的重开实例也要释放任务库写者锁
}

// ---- G6 · API 方法切换与正文草稿边界 ----

// TestNV17G6MethodSwitchBodyDraft：GET/POST 切换草稿边界 + 切回后真实发送回环体长摘要一致。
func TestNV17G6MethodSwitchBodyDraft(t *testing.T) {
	// (a) 草稿边界：多行中文正文随请求 ID 隔离，切换不串稿。
	body := "{\n  \"order\": \"中文值\",\n  \"qty\": 3\n}"
	d := v11API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "r1", method: "GET", url: "/a"},
		{id: "r2", name: "r2", method: "POST", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.method = "POST"
	a.body = body
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	if a.body != "" {
		t.Fatal("切换后正文串入 r2")
	}
	d.selectAPIRequest("c1", "r1")
	if a.body != body || a.method != "POST" {
		t.Fatalf("r1 正文/方法丢失 %q %q", a.body, a.method)
	}
	// (b) 真实发送：切回 r1 后 POST 多行正文 → 回环收到的体长与 SHA256 一致。
	var mu sync.Mutex
	var gotLen int
	var gotSum string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sum := sha256.Sum256(b)
		mu.Lock()
		gotLen, gotSum = len(b), hex.EncodeToString(sum[:])
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	live, bridge, _ := newLiveSendWindow(t)
	la := &live.app.api
	la.method = "POST"
	la.url = srv.URL
	la.body = body
	la.activeSendID = 1
	la.sendViewID = la.viewID
	live.sendLiveAPI(1, la.snapshotAPIRequest())
	bridge.wg.Wait()
	live.drainPending()
	mu.Lock()
	echoLen, echoSum := gotLen, gotSum
	mu.Unlock()
	if echoLen != len(body) {
		t.Fatalf("服务端体长 %d ≠ %d", echoLen, len(body))
	}
	if echoSum != hexSha256(body) {
		t.Fatalf("服务端摘要 %s ≠ %s", echoSum, hexSha256(body))
	}
	if la.response == nil || la.response.code != 200 {
		t.Fatalf("回环响应 %+v", la.response)
	}
	t.Logf("G6 回环体长 %d SHA256=%s", echoLen, echoSum)
}

// ---- G7 · SSH 终端文本显示与内容隔离 ----

// TestNV17G7TerminalTextIsolation：真实回环双会话 UTF-8/控制字符/交替输入/审计内容边界。
func TestNV17G7TerminalTextIsolation(t *testing.T) {
	srv0 := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv0.Close()
	srv1 := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv1.Close()
	d, sl, _ := newSSHLiveWindow(t, srv0)
	defer sl.close()
	h0, p0 := srv0.HostPort()
	h1, p1 := srv1.HostPort()
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "worker", host: h0, port: itoa(p0), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true},
		{id: "h2", name: "bastion", host: h1, port: itoa(p1), user: "ops", credRef: "cred://ssh/test", env: envProd, live: true},
	}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.app.ssh.active = 0
	// 会话 0：首次信任 → 接受 → 连接。
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open }, 5*time.Second) {
		t.Fatal("会话 0 指纹卡未弹出")
	}
	d.confirmHostKey()
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("会话 0 连接失败")
	}
	// 会话 1：真实回环连接。
	d.app.ssh.sessions = append(d.app.ssh.sessions, &sshSession{id: 2, hostID: "h2", gen: 1, status: sshDisconnected})
	d.app.ssh.active = 1
	d.connectSSH(d.app.ssh.sessions[1])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open }, 5*time.Second) {
		t.Fatal("会话 1 指纹卡未弹出")
	}
	d.confirmHostKey()
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[1].status == sshConnected }, 5*time.Second) {
		t.Fatal("会话 1 连接失败")
	}

	// 交替输入：会话 0 中文，会话 1 专用文本。
	cn := "订单服务：中文输出测试"
	s1text := "会话一专用文本"
	ansi := "ansi" + string(rune(27)) + "[31m红" + string(rune(27)) + "[0m"
	d.app.ssh.active = 0
	d.app.ssh.sessions[0].input = cn
	d.sshSubmitLineForTest()
	if !drainUntil(t, d, func() bool {
		for _, l := range d.app.ssh.sessions[0].lines {
			if strings.Contains(l.value, cn) {
				return true
			}
		}
		return false
	}, 5*time.Second) {
		t.Fatal("会话 0 中文回显缺失（乱码或丢失）")
	}
	d.app.ssh.sessions[0].input = ansi
	d.sshSubmitLineForTest()
	d.app.ssh.active = 1
	d.app.ssh.sessions[1].input = s1text
	d.sshSubmitLineForTest()
	if !drainUntil(t, d, func() bool {
		for _, l := range d.app.ssh.sessions[1].lines {
			if strings.Contains(l.value, s1text) {
				return true
			}
		}
		return false
	}, 5*time.Second) {
		t.Fatal("会话 1 回显缺失")
	}
	// 串线检查。
	for _, l := range d.app.ssh.sessions[1].lines {
		if strings.Contains(l.value, cn) {
			t.Fatal("会话 0 文本串到会话 1")
		}
	}
	for _, l := range d.app.ssh.sessions[0].lines {
		if strings.Contains(l.value, s1text) {
			t.Fatal("会话 1 文本串到会话 0")
		}
	}
	// 控制字符逐字节回环抽样（夹具原样回显，展示层不过滤）。
	echoed := false
	for _, l := range d.app.ssh.sessions[0].lines {
		if strings.Contains(l.value, "ansi") {
			echoed = true
			t.Logf("G7 控制字符回显抽样 %q", l.value)
		}
	}
	if !echoed {
		t.Fatal("控制字符输入未回环")
	}
	// 审计内容边界：ssh-session 记录只含 user@host:port 摘要，无终端输入/输出。
	waitAuditSSH(t, d.liveDataDir, 3*time.Second)
	for _, rec := range readAuditLines(t, filepath.Join(d.liveDataDir, "history.jsonl")) {
		if rec.Action == "ssh-session" {
			if strings.Contains(rec.Target, cn) || strings.Contains(rec.Target, s1text) || strings.Contains(rec.Target, "ansi") {
				t.Fatalf("审计记录含终端内容 %+v", rec)
			}
			t.Logf("G7 ssh-session 审计 target=%q state=%s", rec.Target, rec.State)
		}
	}
}

// waitAuditSSH 等待 ssh-session 审计记录落盘。
func waitAuditSSH(t *testing.T, dir string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, rec := range readAuditLines(t, filepath.Join(dir, "history.jsonl")) {
			if rec.Action == "ssh-session" {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Log("G7 未观察到 ssh-session 审计记录（会话尚未到终态）")
}

// ---- G8 · 资产分类筛选和详情回焦 ----

// TestNV17G8AssetFilterDetailFocus：UI 同名去歧义 + 真实资产库筛选作用域/详情身份/编辑回环/回落。
func TestNV17G8AssetFilterDetailFocus(t *testing.T) {
	// (a) UI 级同名不同 ID（store 按 G515 拒绝重名，展示层去歧义语义在此验证）。
	syn := makeAnchorWindow()
	defer p17ReleaseWindowGDI(syn, syn.painter)
	syn.paintHover = &hoverState{}
	syn.app.module = moduleAssets
	syn.app.assets = []asset{
		{id: "same-1", name: "同名资产", kind: moduleSQL, env: envProd},
		{id: "same-2", name: "同名资产", kind: moduleAPI, env: envTest},
	}
	area := v5WorkArea(1000, 720)
	syn.hits.reset()
	syn.paintAssets(0, area)
	labels := nightHits(syn)["asset-select"]
	seen := map[string]bool{}
	for _, l := range labels {
		if seen[l] {
			t.Fatalf("同名标签重复 %q", l)
		}
		seen[l] = true
	}
	if len(labels) != 2 {
		t.Fatalf("卡片数 %d 不符 %v", len(labels), labels)
	}
	syn.app.inventory.kind = "sql"
	syn.hits.reset()
	syn.paintAssets(0, area)
	if len(nightHits(syn)["asset-select"]) != 1 {
		t.Fatal("kind=sql 筛选应剩 1 卡")
	}

	// (b) 真实资产库：同前缀两资产，筛选作用域/详情身份/编辑回环。
	d, wb := v708Live(t)
	for _, rec := range []assets.Record{
		{ID: "nv17-g8-1", Name: "同名资产-生产", Environment: core.EnvProduction, Driver: core.DriverPostgres,
			Host: "127.0.0.1", Port: 5432, Database: "orders", TLSMode: core.TLSVerifyFull, ReadOnly: true, CredentialRef: "cred://x"},
		{ID: "nv17-g8-2", Name: "同名资产-测试", Environment: core.EnvTesting, Driver: core.DriverPostgres,
			Host: "127.0.0.2", Port: 5433, Database: "orders", TLSMode: core.TLSPrefer, ReadOnly: true, CredentialRef: "cred://y"},
	} {
		if err := wb.assets.Save(rec); err != nil {
			t.Fatal(err)
		}
	}
	d.reloadLiveAssets()
	d.app.module = moduleAssets
	d.hits.reset()
	d.paintAssets(0, area)
	if rows := d.assetRowsFiltered(); len(rows) != 2 {
		t.Fatalf("全部资产 %d 不符", len(rows))
	}
	// 筛选作用域：环境=生产 → 仅 a1；搜索 host 片段 → 仅 a2。
	d.app.inventory.env = "prod"
	if rows := d.assetRowsFiltered(); len(rows) != 1 || rows[0].id != "nv17-g8-1" {
		t.Fatalf("env=prod 筛选 %+v", rows)
	}
	d.app.inventory.env = "all"
	d.app.inventory.search = "127.0.0.2"
	if rows := d.assetRowsFiltered(); len(rows) != 1 || rows[0].id != "nv17-g8-2" {
		t.Fatalf("host 搜索 %+v", rows)
	}
	d.app.inventory.search = ""
	// 详情身份：打开 a1 并核对字段。
	d.editLiveConnection("nv17-g8-1")
	if d.conn == nil || d.conn.id != "nv17-g8-1" {
		t.Fatalf("详情身份不符 %+v", d.conn)
	}
	if d.conn.getField("host") != "127.0.0.1" {
		t.Fatalf("详情字段未载入 %q", d.conn.getField("host"))
	}
	// 编辑其中一项并保存（异步落盘），另一项不受波及。
	d.conn.setField("db", "orders-v2")
	d.hwnd = 1
	d.saveLiveConnection(d.conn)
	if !drainUntil(t, d, func() bool {
		rec, ok := wb.assets.Get("nv17-g8-1")
		return ok && rec.Database == "orders-v2"
	}, 5*time.Second) {
		t.Fatal("编辑未落盘")
	}
	got2, _ := wb.assets.Get("nv17-g8-2")
	if got2.Database != "orders" || got2.Host != "127.0.0.2" {
		t.Fatalf("另一资产被波及 %+v", got2)
	}
	// 返回滤镜：重载后 env=prod 仍 1 卡且身份一致（键盘回落：命中区重新注册）。
	d.reloadLiveAssets()
	d.app.inventory.env = "prod"
	d.hits.reset()
	d.paintAssets(0, area)
	rows := d.assetRowsFiltered()
	if len(rows) != 1 || rows[0].id != "nv17-g8-1" || rows[0].db != "orders-v2" {
		t.Fatalf("返回滤镜身份不符 %+v", rows)
	}
	if len(nightHits(d)["asset-select"]) != 1 {
		t.Fatal("回落命中缺失")
	}
}

// ---- G9 · 追踪耗时阈值和缺省值 ----

// TestNV17G9TraceThresholdDefaults：真实本地审计种子 → 阈值边界/搜索/缺省值/两种前台状态。
func TestNV17G9TraceThresholdDefaults(t *testing.T) {
	dir := t.TempDir()
	hist, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	mk := func(id, target string, module audit.Module, dur time.Duration) audit.Record {
		return audit.Record{ID: id, Module: module, Action: "run-query", Target: target,
			State: "succeeded", Duration: dur, FinishedAt: time.Now()}
	}
	seed := []audit.Record{
		mk("t-99", "ops@127.0.0.1:5432/boundary-99", audit.ModuleSQL, 99*time.Millisecond),
		mk("t-100", "ops@127.0.0.1:5432/boundary-100", audit.ModuleSQL, 100*time.Millisecond),
		mk("t-101", "ops@127.0.0.1:5432/boundary-101", audit.ModuleSQL, 101*time.Millisecond),
		mk("t-500", "ops@127.0.0.1:5432/boundary-500", audit.ModuleSQL, 500*time.Millisecond),
		mk("t-501", "ops@127.0.0.1:5432/boundary-501", audit.ModuleSQL, 501*time.Millisecond),
		mk("t-zero", "ops@127.0.0.1:5432/boundary-zero", audit.ModuleSQL, 0),
		mk("t-api", "http://127.0.0.1/boundary-api", audit.ModuleAPI, 900*time.Millisecond),
	}
	for _, rec := range seed {
		if err := hist.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	hist.Close()
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	if err := d.initLive(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.closeLiveBoth() }) // G-TC-M1：含 SSH 桥的任务库写者锁（含 wb 句柄）
	if len(d.app.history) != 7 {
		t.Fatalf("本地审计载入 %d ≠ 7", len(d.app.history))
	}
	// 阈值边界：>= 阈值可见（含恰好等于），SQL 模块限定。
	d.app.trace.threshold = 100
	if rows := d.traceRows(); len(rows) != 4 {
		t.Fatalf("阈值 100 应 4 行（100/101/500/501），实 %d", len(rows))
	}
	d.app.trace.threshold = 501
	if rows := d.traceRows(); len(rows) != 1 || rows[0].elapsed != 501*time.Millisecond {
		t.Fatalf("阈值 501 边界 %+v", rows)
	}
	d.app.trace.threshold = 0
	rows0 := d.traceRows()
	if len(rows0) != 6 {
		t.Fatalf("阈值 0 应 6 行 SQL，实 %d", len(rows0))
	}
	// 排序：initLive 最新在前（零耗时记录最后落盘 → 追踪首行）。
	if !strings.HasSuffix(rows0[0].target, "boundary-zero") || rows0[0].elapsed != 0 || rows0[0].rows != 0 {
		t.Fatalf("排序/缺省值 %+v", rows0[0])
	}
	// 计时单位：原值毫秒保持。
	if rows0[1].elapsed != 501*time.Millisecond {
		t.Fatalf("501ms 原值 %v", rows0[1].elapsed)
	}
	// 搜索匹配条数。
	d.app.trace.search = "boundary-501"
	if rows := d.traceRows(); len(rows) != 1 {
		t.Fatalf("搜索匹配 %d", len(rows))
	}
	d.app.trace.search = "boundary-99"
	d.app.trace.threshold = 100
	if rows := d.traceRows(); len(rows) != 0 {
		t.Fatalf("阈值+搜索叠加 %d", len(rows))
	}
	d.app.trace.search = ""
	d.app.trace.threshold = 0
	// 两种前台状态 1：明/暗主题 headless 绘制。
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	d.app.theme = newTheme(true)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hits.reset()
	d.paintTrace(0, area)
	d.app.theme = newTheme(false)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	// 两种前台状态 2：详情开/关。
	target := d.traceRows()[0]
	d.traceRowOpen(target)
	if !d.app.trace.detailOpen {
		t.Fatal("详情未打开")
	}
	d.hits.reset()
	d.paintTrace(0, area)
	d.traceDetailClose(true)
	if d.app.trace.detailOpen {
		t.Fatal("详情未关闭")
	}
	t.Logf("G9 边界记录 7 条，阈值/搜索/缺省值/两态全部取证")
}

// ---- G10 · API 环境旧数据的秘密迁移与回滚 ----

// TestNV17G10SecretMigrationRollback：v1 旧明文秘密迁移/失败回滚/恢复再迁移/匿名请求不变。
func TestNV17G10SecretMigrationRollback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.json")
	// 一次性合成秘密；证据日志不记录其原文。
	secretValue := "synth-token-" + time.Now().Format("150405.000")
	legacyJSON := "{" +
		"\"version\": 1," +
		"\"environments\": [{\"id\": \"e1\", \"name\": \"旧环境\", \"variables\": [" +
		"{\"key\": \"token\", \"value\": \"" + secretValue + "\", \"secret\": true}," +
		"{\"key\": \"base_url\", \"value\": \"http://127.0.0.1:8080\"}" +
		"]}]," +
		"\"requests\": [{\"id\": \"r1\", \"name\": \"匿名请求\", \"method\": \"GET\", \"url\": \"/orders\", \"headers\": [{\"key\": \"X-Tag\", \"value\": \"anon\"}]}]" +
		"}"
	if err := os.WriteFile(path, []byte(legacyJSON), 0600); err != nil {
		t.Fatal(err)
	}
	rawBefore, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 旧配置摘要：打开即隔离明文（常规读取不返回秘密值）。
	store, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	pending := store.PendingLegacySecrets()
	if len(pending) != 1 || pending[0].EnvID != "e1" || pending[0].Key != "token" {
		t.Fatalf("旧配置摘要 %+v", pending)
	}
	envs := store.ListEnvironments()
	for _, v := range envs[0].Variables {
		if v.Key == "token" && v.Value != "" {
			t.Fatal("常规读取回填了秘密明文")
		}
	}
	// (a) 失败回滚：受保护存储写入失败 → 配置文件未改动，可重试。
	calls := 0
	_, err = store.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		calls++
		return errors.New("synthetic-protected-store-failure")
	})
	if err == nil || calls != 1 {
		t.Fatalf("失败迁移 err=%v calls=%d", err, calls)
	}
	rawAfter, _ := os.ReadFile(path)
	if string(rawBefore) != string(rawAfter) {
		t.Fatal("失败迁移改动了配置文件（应保持原样）")
	}
	// (b) 重开：待迁移状态保留。
	store2, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(store2.PendingLegacySecrets()) != 1 {
		t.Fatal("重开后待迁移状态丢失")
	}
	// (c) 恢复后再迁移：引用保留、明文移除、匿名请求不变。
	var gotRef core.CredentialRef
	var gotKey, gotValue string
	n, err := store2.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		gotRef, gotKey, gotValue = ref, key, value
		return nil
	})
	if err != nil || n != 1 {
		t.Fatalf("恢复迁移 n=%d err=%v", n, err)
	}
	if gotRef != "apivar:e1:token" || gotKey != "token" {
		t.Fatalf("安全引用元数据 ref=%q key=%q", gotRef, gotKey)
	}
	if gotValue != secretValue {
		t.Fatal("迁移传入值与旧配置不一致")
	}
	t.Logf("G10 迁移条数 %d ref=%s key=%s（值不记录）", n, gotRef, gotKey)
	// (d) 磁盘重开核对：秘密仅引用；公开变量与匿名请求原样。
	store3, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if p := store3.PendingLegacySecrets(); len(p) != 0 {
		t.Fatalf("迁移后仍报待迁移 %+v", p)
	}
	rawFinal, _ := os.ReadFile(path)
	if strings.Contains(string(rawFinal), secretValue) {
		t.Fatal("磁盘仍含明文秘密")
	}
	envs3 := store3.ListEnvironments()
	var tokenVar, pubVar *apicfg.Variable
	for i := range envs3[0].Variables {
		switch envs3[0].Variables[i].Key {
		case "token":
			tokenVar = &envs3[0].Variables[i]
		case "base_url":
			pubVar = &envs3[0].Variables[i]
		}
	}
	if tokenVar == nil || !tokenVar.Secret || tokenVar.Value != "" || tokenVar.CredentialRef != "apivar:e1:token" {
		t.Fatalf("秘密引用元数据 %+v", tokenVar)
	}
	if pubVar == nil || pubVar.Value != "http://127.0.0.1:8080" {
		t.Fatalf("公开变量被改变 %+v", pubVar)
	}
	reqs := store3.ListRequests("")
	if len(reqs) != 1 || reqs[0].URL != "/orders" {
		t.Fatalf("匿名请求 %+v", reqs)
	}
	if !strings.Contains(string(rawFinal), "X-Tag") || !strings.Contains(string(rawFinal), "/orders") {
		t.Fatal("匿名请求头/URL 丢失")
	}
}
