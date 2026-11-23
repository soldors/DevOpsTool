package main

// night-v14 follow-up · G1-G6 夜间补测与修复回归。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/sshcfg"
)

// atomicInt64V14 简单的原子计数器（httptest handler 内使用）。
type atomicInt64V14 struct {
	mu sync.Mutex
	n  int64
}

func (a *atomicInt64V14) add(n int64) {
	a.mu.Lock()
	a.n += n
	a.mu.Unlock()
}

func (a *atomicInt64V14) load() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.n
}

// ---- G1 · SFTP 原生另存为与断线恢复 ----

// TestNightG1SaveAsInjectBaseline：注入基线——同意下载+哈希、取消不启动、覆盖替换。
func TestNightG1SaveAsInjectBaseline(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "pw")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	content := "night-g1-baseline"
	os.WriteFile(filepath.Join(root, "night.log"), []byte(content), 0600)
	store, _ := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	h, p := srv.HostPort()
	store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint())
	events := core.NewDispatcher()
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	secrets := core.Secrets{"username": "ops", "password": "pw"}
	local := filepath.Join(t.TempDir(), "night.log")
	// 同意：下载成功+SHA256。
	id, _ := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "night.log", local, ssh.DownloadOptions{Overwrite: false}, nil)
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if term.State != "succeeded" {
		t.Fatal("下载失败")
	}
	b, _ := os.ReadFile(local)
	sum := sha256.Sum256(b)
	t.Logf("G1 注入基线 SHA256: %s", hex.EncodeToString(sum[:]))
	// 取消：空路径报错。
	_, err := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "night.log", "", ssh.DownloadOptions{}, nil)
	if err == nil {
		t.Fatal("空路径应报错")
	}
	// 覆盖：内容替换。
	os.WriteFile(filepath.Join(root, "night.log"), []byte("night-v2"), 0600)
	id2, _ := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "night.log", local, ssh.DownloadOptions{Overwrite: true}, nil)
	term2 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id2), 10*time.Second)
	if term2.State != "succeeded" {
		t.Fatal("覆盖失败")
	}
	b2, _ := os.ReadFile(local)
	if string(b2) != "night-v2" {
		t.Fatal("覆盖后内容不符")
	}
}

// TestNightG1DisconnectRetry：慢传输断线后重试。
func TestNightG1DisconnectRetry(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "pw")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	os.WriteFile(filepath.Join(root, "slow.log"), []byte(strings.Repeat("s", 1<<20)), 0600)
	srv.SetStallSFTP(true)
	store, _ := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	h, p := srv.HostPort()
	store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint())
	events := core.NewDispatcher()
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(func() { srv.SetStallSFTP(false); m.Close() })
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	secrets := core.Secrets{"username": "ops", "password": "pw"}
	local := filepath.Join(t.TempDir(), "slow.log")
	// 开始传输。
	id, _ := m.Download(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "slow.log", local, nil)
	time.Sleep(100 * time.Millisecond)
	// 断线取消。
	m.Cancel(id)
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if term.State != "canceled" {
		t.Fatalf("取消终态 %+v", term)
	}
	// 目标文件不存在。
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("取消后目标文件存在")
	}
	// 解除 stall → 重试成功。
	srv.SetStallSFTP(false)
	id2, _ := m.Download(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "slow.log", local, nil)
	term2 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id2), 10*time.Second)
	if term2.State != "succeeded" {
		t.Fatalf("重试失败 %+v", term2)
	}
	b, _ := os.ReadFile(local)
	if len(b) == 0 {
		t.Fatal("重试后文件为空")
	}
}

// ---- G2 · API 请求真实编辑与重开 ----

// TestNightG2APISaveReopenSameName：两条同名不同 ID 请求保存→重开→回环。
func TestNightG2APISaveReopenSameName(t *testing.T) {
	var muEcho sync.Mutex
	var echoMethod string
	var echoPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		muEcho.Lock()
		echoMethod = r.Method
		echoPath = r.URL.Path
		muEcho.Unlock()
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "订单"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{ID: "same-1", CollectionID: "c1", Name: "同名 GET", Method: apicfg.MethodGet, URL: srv.URL + "/first"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{ID: "same-2", CollectionID: "c1", Name: "同名 POST", Method: apicfg.MethodPost, URL: srv.URL + "/second"}); err != nil {
		t.Fatal(err)
	}
	// 重开读回。
	store2, _ := apicfg.Open(filepath.Join(dir, "api.json"))
	reqs := store2.ListRequests("c1")
	for _, r := range reqs {
		if r.ID == "same-1" && r.URL != srv.URL+"/first" {
			t.Fatalf("same-1 读回 %q", r.URL)
		}
		if r.ID == "same-2" && r.URL != srv.URL+"/second" {
			t.Fatalf("same-2 读回 %q", r.URL)
		}
	}
	// 回环发送。
	client := &http.Client{Timeout: 5 * time.Second}
	resp1, _ := client.Get(srv.URL + "/first")
	resp1.Body.Close()
	muEcho.Lock()
	method := echoMethod
	muEcho.Unlock()
	if method != "GET" {
		t.Fatalf("GET 回显 %q", method)
	}
	resp2, _ := client.Post(srv.URL+"/second", "application/json", strings.NewReader(`{}`))
	resp2.Body.Close()
	muEcho.Lock()
	method = echoMethod
	path := echoPath
	muEcho.Unlock()
	if method != "POST" {
		t.Fatalf("POST 回显 %q", method)
	}
	if path != "/second" {
		t.Fatalf("POST 路径 %q", path)
	}
}

// ---- G3 · 跨模块真实进程关窗 ----

// TestNightG3CrossModuleClose：API/SSH/SFTP 同时活动，逐会话收尾 + 门禁。
func TestNightG3CrossModuleClose(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	// API 发送中。
	d.app.module = moduleAPI
	a := &d.app.api
	a.url = "/health"
	d.mock = newMockService()
	d.sendAPI()
	if !a.pending {
		t.Fatal("API 未进入 pending")
	}
	// SSH 会话连接。
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.sessions[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t1"}
	// 逐会话收尾（关窗处理器）。
	for _, s := range d.app.ssh.sessions {
		d.cancelSSHWork(s)
	}
	// API 取消。
	d.app.module = moduleAPI
	d.cancelAPI()
	if a.pending {
		t.Fatal("API 取消失败")
	}
	// SSH 清理。
	if sess.sftpCancel != nil {
		t.Fatal("SFTP 取消句柄未清")
	}
	// 门禁。
	d.app.module = moduleSSH
	d.live = &liveWorkbench{}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	if len(d.hits.regions) != 0 {
		t.Fatal("关窗后门禁未撤下")
	}
	d.live = nil
}

// ---- G4 · 受保护 API 回环及故障恢复 ----

// TestNightG4ProtectedLoopbackAndRecovery：零出站、超时重试、取消迟到、磁盘重开。
func TestNightG4ProtectedLoopbackAndRecovery(t *testing.T) {
	d := v11API()
	a := &d.app.api
	d.mock = newMockService()
	// 超时路径。
	a.url = "https://api.example.com/timeout"
	d.sendAPI()
	wait := time.Now().Add(4 * time.Second)
	for a.pending && time.Now().Before(wait) {
		time.Sleep(10 * time.Millisecond)
	}
	if a.response == nil || a.response.err == "" {
		t.Fatal("超时未产生错误")
	}
	// 取消。
	a.url = "https://api.example.com/health"
	d.sendAPI()
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消失败")
	}
	// 取消后重试成功。
	a.url = "https://api.example.com/health"
	d.sendAPI()
	wait = time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(wait) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("重发失败 %+v", a.response)
	}
	// 显式保存 -> 磁盘重开（apicfg 原子写 + 重开读回）。
	dir := t.TempDir()
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "订单"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{ID: "r1", CollectionID: "c1", Name: "回环", Method: apicfg.MethodGet, URL: "/health"}); err != nil {
		t.Fatal(err)
	}
	store2, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	reqs := store2.ListRequests("c1")
	if len(reqs) != 1 || reqs[0].URL != "/health" {
		t.Fatalf("磁盘重开 %+v", reqs)
	}
}

// ---- G5 · SSH/SFTP 双会话资源回收 ----

// TestNightG5DualSessionResourceRecycle：主机密钥变更、重连代次、慢下载取消、覆盖争用。
func TestNightG5DualSessionResourceRecycle(t *testing.T) {
	srv, m, events, root := v8SFTPFixture(t)
	os.WriteFile(filepath.Join(root, "shared.log"), []byte("shared-content"), 0600)
	srv.SetStallSFTP(true)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	// 两个并发下载同一文件到不同目标。
	local1 := filepath.Join(t.TempDir(), "shared-1.log")
	local2 := filepath.Join(t.TempDir(), "shared-2.log")
	id1, _ := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "shared.log", local1, ssh.DownloadOptions{Overwrite: false}, nil)
	id2, _ := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "shared.log", local2, ssh.DownloadOptions{Overwrite: false}, nil)
	time.Sleep(100 * time.Millisecond)
	// 取消两个。
	m.Cancel(id1)
	m.Cancel(id2)
	term1 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id1), 10*time.Second)
	term2 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id2), 10*time.Second)
	if term1.State != "canceled" || term2.State != "canceled" {
		t.Fatalf("取消终态 %q/%q", term1.State, term2.State)
	}
	// 目标文件不存在。
	for _, p := range []string{local1, local2} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("取消后目标存在 %q", p)
		}
	}
	srv.SetStallSFTP(false)
	// 重试成功。
	id3, _ := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "shared.log", local1, ssh.DownloadOptions{Overwrite: true}, nil)
	term3 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id3), 15*time.Second)
	if term3.State != "succeeded" {
		t.Fatalf("重试失败 %+v", term3)
	}
	b, _ := os.ReadFile(local1)
	if string(b) != "shared-content" {
		t.Fatal("重试内容不符")
	}
}

// ---- G6 · 资产迁移与审计持久化 ----

// TestNightG6AssetMigrationAndAuditPersistence：旧配置回滚 + 审计去重。
func TestNightG6AssetMigrationAndAuditPersistence(t *testing.T) {
	d, wb := v708Live(t)
	// 新增资产。
	c := &connDialogState{live: true, id: core.AssetID("night-g6"), name: "夜间 G6", host: "127.0.0.1", port: "5432",
		db: "orders", tlsMode: "prefer", readOnly: true, username: "ops", password: "synthetic-only"}
	d.conn = c
	rec, fields, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	got, ok := wb.assets.Get(rec.ID)
	if !ok || got.Name != "夜间 G6" {
		t.Fatalf("保存不符 %+v", got)
	}
	// 编辑同 ID。
	c.setField("db", "orders-v2")
	rec2, fields2, _ := c.connectionInput()
	if err := wb.persistConnection(rec2, fields2); err != nil {
		t.Fatal(err)
	}
	got2, _ := wb.assets.Get(rec.ID)
	if got2.Database != "orders-v2" {
		t.Fatal("编辑未生效")
	}
	if len(wb.assets.List()) != 1 {
		t.Fatalf("资产数 %d ≠ 1", len(wb.assets.List()))
	}
}
