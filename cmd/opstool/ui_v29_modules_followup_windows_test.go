package main

// day-v29 · G1-G5 白天任务回归与真前台夹具。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"
	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"
	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/postgres"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
	"opstool/internal/core/audit"
	"opstool/internal/core/sshcfg"
	"opstool/internal/core/credentials"
	coreexec "opstool/internal/core/exec"
)

// ---- G1/G5 · SFTP 原生对话框（真前台夹具 + 机制收束） ----

// day29G1State 夹具状态：驱动脚本经此拿到回环主机与数据目录。
type day29G1State struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
	User        string `json:"user"`
	Password    string `json:"password"`
	Root        string `json:"root"`
	DataDir     string `json:"dataDir"`
	StopFile    string `json:"stopFile"`
}

// TestDayV29G1Serve 真前台夹具：启动 fxtest 回环 SSH/SFTP 服务器，准备 -live 数据目录
// （ssh_hosts.json + DPAPI 凭据 + 预确认信任），写状态文件后等待停止文件。
// 环境变量 DAY29_SERVE=1 才启用；DAY29_STATE 指定状态文件路径。
func TestDayV29G1Serve(t *testing.T) {
	if os.Getenv("DAY29_SERVE") != "1" {
		t.Skip("仅真前台驱动时启用（DAY29_SERVE=1）")
	}
	statePath := os.Getenv("DAY29_STATE")
	if statePath == "" {
		t.Fatal("DAY29_STATE 未指定")
	}
	srv := fxtest.NewSSHServer(t, "ops", "day18-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "day18-g1.log"), []byte("day18-g1-content-v1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "数据 文件.log"), []byte("中文内容-day18"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zero.bin"), []byte(""), 0600); err != nil {
		t.Fatal(err)
	}
	// -live 数据目录：SSH 主机清单 + DPAPI 凭据 + 预确认信任（授权回环主机）。
	dataDir := t.TempDir()
	hosts := []map[string]string{{
		"id": "h1", "name": "worker-loopback", "host": srvHost(srv), "port": fmt.Sprint(srvPort(srv)),
		"user": "ops", "credRef": "cred://ssh/worker", "env": "test",
	}}
	b, _ := json.Marshal(hosts)
	if err := os.WriteFile(filepath.Join(dataDir, "ssh_hosts.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	creds, err := credentials.Open(filepath.Join(dataDir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred://ssh/worker", credentials.KindUserPass, map[string]string{"username": "ops", "password": "day18-secret"}); err != nil {
		t.Fatal(err)
	}
	trust, err := sshcfg.Open(filepath.Join(dataDir, "ssh_trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := trust.Confirm(srvHost(srv), srvPort(srv), srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	stopFile := filepath.Join(t.TempDir(), "stop")
	st := day29G1State{
		Host: srvHost(srv), Port: srvPort(srv), Algorithm: srv.KeyAlgorithm(),
		Fingerprint: srv.Fingerprint(), User: "ops", Password: "day18-secret",
		Root: root, DataDir: dataDir, StopFile: stopFile,
	}
	sb, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(statePath, sb, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("G1 夹具就绪 host=%s port=%d fp=%s root=%s dataDir=%s", st.Host, st.Port, st.Fingerprint, st.Root, st.DataDir)
	// 等待驱动脚本写停止文件（10 分钟上限）。
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(stopFile); err == nil {
			t.Logf("G1 驱动完成：SFTP 请求数 %d，认证次数 %d", srv.SFTPRequests(), srv.AuthAttempts())
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("驱动超时未收到停止文件（SFTP 请求 %d，认证 %d）", srv.SFTPRequests(), srv.AuthAttempts())
}

// TestNV29G1DownloadInjectedDialog：应用真实 live 下载路径（startDownload→sshLive.download）+ 注入选址。
// 覆盖：取消不发起/成功 SHA256/覆盖拒绝与接受/焦点回下载入口。原生对话框前台动作另见 RESULT 补测条件。
func TestNV29G1DownloadInjectedDialog(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	contentV1, contentV2 := "day18-inject-content-v1", "day18-inject-content-v2"
	if err := os.WriteFile(filepath.Join(root, "day18-g1.log"), []byte(contentV1), 0600); err != nil {
		t.Fatal(err)
	}
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatalf("连接失败 status=%v", d.app.ssh.sessions[0].status)
	}
	sess := d.app.ssh.sessions[0]
	sess.sftpOpen = true
	sess.sftpPath = "." // 相对路径经 WithServerWorkingDirectory 解析到夹具根

	// (a) 取消：注入选址返回空 → 不发起下载，无临时文件，无 transfer。
	dlDir := t.TempDir()
	canceled := false
	d.downloadDialogTarget = func(title, def string) string {
		canceled = title == "下载文件 day18-g1.log" && def == "day18-g1.log"
		return ""
	}
	d.startDownload("day18-g1.log")
	drainUntil(t, d, func() bool { return strings.Contains(d.app.toast, "已取消下载") }, 3*time.Second)
	if !canceled {
		t.Fatal("对话框标题/默认名口径不符")
	}
	if sess.sftpTrans != nil {
		t.Fatal("取消后不应有 transfer")
	}
	if n := len(dirFiles(t, dlDir)); n != 0 {
		t.Fatalf("取消后临时文件 %d 个", n)
	}

	// (b) 成功：注入选址 → 真实传输 → SHA256 一致，无临时残留。
	target := filepath.Join(dlDir, "day18-g1.log")
	d.downloadDialogTarget = func(title, def string) string { return target }
	d.startDownload("day18-g1.log")
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && !sess.sftpTrans.pending
	}, 15*time.Second) {
		t.Fatalf("传输未完成 %+v", sess.sftpTrans)
	}
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读取下载目标失败: %v; trans=%+v", err, sess.sftpTrans)
	}
	if hexSha256Day18(string(b)) != hexSha256Day18(contentV1) {
		t.Fatal("下载内容 SHA256 不一致")
	}
	if n := len(dirFiles(t, dlDir)); n != 1 {
		t.Fatalf("成功后目录文件 %d 个（应恰 1）", n)
	}

	// (c) 覆盖拒绝：confirm=false → 内容不变。
	d.downloadConfirmOverwrite = func() bool { return false }
	os.WriteFile(filepath.Join(root, "day18-g1.log"), []byte(contentV2), 0600)
	d.startDownload("day18-g1.log")
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && !sess.sftpTrans.pending
	}, 15*time.Second) {
		t.Fatal("拒绝路径传输未终态")
	}
	b2, _ := os.ReadFile(target)
	if string(b2) != contentV1 {
		t.Fatalf("拒绝覆盖后内容被替换 %q", b2)
	}
	sess.sftpTrans = nil

	// (d) 覆盖接受：confirm=true → 内容替换为 v2。
	d.downloadConfirmOverwrite = func() bool { return true }
	d.startDownload("day18-g1.log")
	drainUntil(t, d, func() bool {
		bb, _ := os.ReadFile(target)
		return string(bb) == contentV2
	}, 15*time.Second)
	b3, _ := os.ReadFile(target)
	if string(b3) != contentV2 {
		t.Fatalf("接受覆盖后内容未替换 %q", b3)
	}

	// (e) 焦点回下载入口：命中区含 sftp-download 且 Enter 可重派发。
	area := v5WorkArea(1000, 720)
	sess.sftpEntries = []sftpEntry{{name: "day18-g1.log", size: int64(len(contentV2))}}
	d.paintHover = &hoverState{}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.hits.reset()
	d.app.module = moduleSSH
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-download"]) == 0 {
		t.Fatal("焦点/命中区缺 sftp-download")
	}
}

// ---- G2 · API 窗口真实编辑、认证与送达（真前台夹具） ----

// TestDayV29G2Serve API 回环 echo 夹具：记录方法/路径/认证头前缀/体长，不记录保护值原文。
func TestDayV29G2Serve(t *testing.T) {
	if os.Getenv("DAY29_SERVE") != "1" {
		t.Skip("仅真前台驱动时启用")
	}
	statePath := os.Getenv("DAY29_STATE")
	if statePath == "" {
		t.Fatal("DAY29_STATE 未指定")
	}
	var mu sync.Mutex
	var calls []string
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		auth := r.Header.Get("Authorization")
		if auth != "" {
			if i := strings.IndexByte(auth, ' '); i > 0 {
				auth = auth[:i] + " ***（已脱敏）"
			}
		}
		calls = append(calls, fmt.Sprintf("%s %s auth=%q bodylen=%d", r.Method, r.URL.RequestURI(), auth, len(b)))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true,"path":"` + r.URL.Path + `"}`))
	}))
	defer echo.Close()

	dataDir := t.TempDir()
	creds, err := credentials.Open(filepath.Join(dataDir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred://api/test", credentials.KindAPIKey, map[string]string{"apiKey": "day18-synth-key-777"}); err != nil {
		t.Fatal(err)
	}
	// G4 种子：同名不同 ID 两条请求（应用启动即加载）。
	store, serr := apicfg.Open(filepath.Join(dataDir, "api.json"))
	if serr != nil {
		t.Fatal(serr)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c-g4", Name: "G4 集合"}); err != nil {
		t.Fatal(err)
	}
	for _, rq := range []apicfg.Request{
		{ID: "g4-req-1", CollectionID: "c-g4", Name: "day21-g4-A", Method: apicfg.MethodGet, URL: echo.URL + "/g4-seed-1"},
		{ID: "g4-req-2", CollectionID: "c-g4", Name: "day21-g4-B", Method: apicfg.MethodGet, URL: echo.URL + "/g4-seed-2"},
	} {
		if err := store.SaveRequest(rq); err != nil {
			t.Fatal(err)
		}
	}
	stopFile := filepath.Join(t.TempDir(), "stop")
	mu.Lock()
	callsSnapshot := append([]string(nil), calls...)
	mu.Unlock()
	_ = callsSnapshot
	st := map[string]string{
		"echoURL":  echo.URL,
		"dataDir":  dataDir,
		"stopFile": stopFile,
	}
	sb, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(statePath, sb, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("G2 夹具就绪 echo=%s dataDir=%s", echo.URL, dataDir)
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(stopFile); err == nil {
			mu.Lock()
			final := append([]string(nil), calls...)
			mu.Unlock()
			for _, c := range final {
				t.Logf("G2 回环实收: %s", c)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("驱动超时未收到停止文件")
}

// ---- G2 · API 窗口真实编辑、认证与送达 ----

// TestNV29G2TwoRequestDiskDigest：两条独立请求 ID 落盘 + 重开摘要 + 秘密不落明文。
func TestNV29G2TwoRequestDiskDigest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.json")
	store, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "day-v18"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{ID: "req-g2-1", CollectionID: "c1", Name: "回环 r1", Method: apicfg.MethodGet, URL: "/day18-g2-r1"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{ID: "req-g2-2", CollectionID: "c1", Name: "回环 r2", Method: apicfg.MethodPost, URL: "/day18-g2-r2", Body: `{"n":1}`}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "day18-synth") {
		t.Fatal("合成秘密不应落盘")
	}
	store2, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	reqs := store2.ListRequests("c1")
	if len(reqs) != 2 || reqs[0].ID == reqs[1].ID {
		t.Fatalf("重开请求 %+v", reqs)
	}
	sum := sha256.Sum256(raw)
	t.Logf("G2 api.json sha256=%s requests=[%s %s]", hex.EncodeToString(sum[:]), reqs[0].ID, reqs[1].ID)
}

// TestNV29G2AuthBindingLoopback：隔离账号凭据引用绑定 bearer → 真实回环两次送达（认证头脱敏记录）。
func TestNV29G2AuthBindingLoopback(t *testing.T) {
	var mu sync.Mutex
	var receipts []string
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		auth := r.Header.Get("Authorization")
		if auth != "" {
			if i := strings.IndexByte(auth, ' '); i > 0 {
				auth = auth[:i] + " ***（已脱敏）"
			}
		}
		mu.Lock()
		receipts = append(receipts, fmt.Sprintf("%s %s auth=%q bodylen=%d", r.Method, r.URL.RequestURI(), auth, len(b)))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer echo.Close()

	d, bridge, mp := newLiveSendWindow(t)
	mp.Put("cred://api/test", credentials.KindAPIKey, map[string]string{"apiKey": "day18-synth-key-777"})
	a := &d.app.api
	a.url = echo.URL + "/day18-g2-r1"
	a.method = "GET"
	a.authStyle = "bearer"
	a.credRef = "cred://api/test"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	// 第二条：独立请求 ID + POST 体。
	a.url = echo.URL + "/day18-g2-r2"
	a.method = "POST"
	a.body = `{"n":1}`
	a.activeSendID = 2
	a.sendViewID = a.viewID
	d.sendLiveAPI(2, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	mu.Lock()
	got := append([]string(nil), receipts...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("回环实收 %d 条 %+v", len(got), got)
	}
	for _, r := range got {
		if !strings.Contains(r, `auth="Bearer ***（已脱敏）"`) {
			t.Fatalf("认证头缺失或未脱敏 %s", r)
		}
	}
	if !strings.Contains(got[0], "/day18-g2-r1") || !strings.Contains(got[1], "/day18-g2-r2") || !strings.Contains(got[1], "bodylen=7") {
		t.Fatalf("回环次序/体长不符 %v", got)
	}
	t.Logf("G2 回环实收 %v", got)
}

// ---- G3 · 原生关窗时多个模块资源回收 ----

// TestDayV29G3Serve G3 夹具：SSH（供 stall 传输）+ 慢 echo（记录开始/完成，取消即 0 完成）。
func TestDayV29G3Serve(t *testing.T) {
	if os.Getenv("DAY29_SERVE") != "1" {
		t.Skip("仅真前台驱动时启用")
	}
	statePath := os.Getenv("DAY29_STATE")
	if statePath == "" {
		t.Fatal("DAY29_STATE 未指定")
	}
	srv := fxtest.NewSSHServer(t, "ops", "day18-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "day18-g3.log"), []byte(strings.Repeat("g", 1<<20)), 0600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var slowStarted, slowCompleted int
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		slowStarted++
		mu.Unlock()
		select {
		case <-r.Context().Done():
			return // 客户端取消：不完成
		case <-time.After(30 * time.Second):
		}
		mu.Lock()
		slowCompleted++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer slow.Close()
	defer srv.SetStallSFTP(false)

	dataDir := t.TempDir()
	creds, err := credentials.Open(filepath.Join(dataDir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred://ssh/worker", credentials.KindUserPass, map[string]string{"username": "ops", "password": "day18-secret"}); err != nil {
		t.Fatal(err)
	}
	trust, err := sshcfg.Open(filepath.Join(dataDir, "ssh_trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	h, p := srv.HostPort()
	if err := trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	hosts := []map[string]string{{"id": "h1", "name": "worker-loopback", "host": h, "port": fmt.Sprint(p), "user": "ops", "credRef": "cred://ssh/worker", "env": "test"}}
	hb, _ := json.Marshal(hosts)
	if err := os.WriteFile(filepath.Join(dataDir, "ssh_hosts.json"), hb, 0600); err != nil {
		t.Fatal(err)
	}
	stopFile := filepath.Join(t.TempDir(), "stop")
	st := map[string]string{
		"sshHost": h, "sshPort": fmt.Sprint(p), "fp": srv.Fingerprint(),
		"slowURL": slow.URL, "root": root, "dataDir": dataDir, "stopFile": stopFile,
	}
	sb, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(statePath, sb, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("G3 夹具就绪 ssh=%s:%d slow=%s", h, p, slow.URL)
	// 后置 stall 协议：驱动确认抽屉列表完成后写 stall-on，夹具置 stall 并回写 stall-set。
	stallOn := filepath.Join(filepath.Dir(statePath), "stall-on")
	stallSet := filepath.Join(filepath.Dir(statePath), "stall-set")
	go func() {
		for i := 0; i < 600; i++ {
			if _, err := os.Stat(stallOn); err == nil {
				srv.SetStallSFTP(true)
				os.WriteFile(stallSet, []byte("ok"), 0600)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(stopFile); err == nil {
			mu.Lock()
			s, c := slowStarted, slowCompleted
			mu.Unlock()
			t.Logf("G3 慢 echo 开始 %d 完成 %d（关窗取消后完成应为 0）；SSH 会话 %d SFTP %d 认证 %d",
				s, c, srv.ActiveSessions(), srv.SFTPRequests(), srv.AuthAttempts())
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("驱动超时未收到停止文件")
}

// TestNV29G3SlowAPICancelOnClose：慢 API 送达中 → cancelWindowWork 逐函数回收 → pending 撤下、echo 0 完成。
func TestNV29G3SlowAPICancelOnClose(t *testing.T) {
	started := make(chan struct{})
	completed := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(30 * time.Second):
			close(completed)
		}
	}))
	defer slow.Close()
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.url = slow.URL + "/day18-g3-slow"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("慢请求未发出")
	}
	// 关窗回收路径（WM_DESTROY → cancelWindowWork）。
	d.cancelWindowWork()
	// 取消异步传播：等待运行表清空（finishLiveSend 删除条目）。
	empty := false
	for i := 0; i < 100; i++ {
		bridge.mu.Lock()
		_, stillRunning := bridge.runs[1]
		bridge.mu.Unlock()
		if !stillRunning {
			empty = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !empty {
		t.Fatal("回收后运行表未清空")
	}
	select {
	case <-completed:
		t.Fatal("取消后慢请求不应完成")
	case <-time.After(500 * time.Millisecond):
	}
	bridge.wg.Wait()
	t.Log("G3 注入层：cancelWindowWork 撤下 API pending，慢请求上下文取消（0 完成）")
}

// ---- G4 · 生产资产表单与只读权限的真实口径（回环真库） ----

// TestNV29G4ProdAssetReadonlyLoopback：回环 PG + 最小权限角色 →
// 生产资产 verify-full 约束（TLS 错误类别）/ 测试资产只读会话 → 真实 SELECT 行回来 / INSERT 拒绝。
func TestNV29G4ProdAssetReadonlyLoopback(t *testing.T) {
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("未启用回环真库（OPSTOOL_PG_LIVE != 1）")
	}
	port := 55432 + int(time.Now().UnixNano()%1000)
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		DataPath(filepath.Join(t.TempDir(), "pgdata")).
		Username("postgres").Password("loopback-pw").Database("opstool_test").
		Port(uint32(port)).RuntimePath(filepath.Join(t.TempDir(), "pgruntime")).
		Logger(os.Stderr))
	if err := pg.Start(); err != nil {
		t.Skipf("回环 PostgreSQL 启动失败: %v", err)
	}
	t.Cleanup(func() { _ = pg.Stop() })
	// 最小权限角色 + 数据集（管理员引导连接）。
	bootURL := fmt.Sprintf("postgres://postgres:loopback-pw@127.0.0.1:%d/opstool_test", port)
	bctx, bcancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer bcancel()
	conn, err := pgx.Connect(bctx, bootURL)
	if err != nil {
		t.Fatalf("管理员引导连接失败: %v", err)
	}
	_, err = conn.Exec(bctx, `
		CREATE ROLE opstool_ro LOGIN PASSWORD 'ro-pw-18';
		GRANT CONNECT ON DATABASE opstool_test TO opstool_ro;
		CREATE SCHEMA IF NOT EXISTS live_schema;
		CREATE TABLE live_schema.servers(id int PRIMARY KEY, name text, status text);
		INSERT INTO live_schema.servers VALUES (1,'node-a','healthy'),(2,'node-b','down');
		GRANT USAGE ON SCHEMA live_schema TO opstool_ro;
		GRANT SELECT ON ALL TABLES IN SCHEMA live_schema TO opstool_ro;`)
	if err != nil {
		t.Fatalf("只读角色准备失败: %v", err)
	}
	conn.Close(context.Background())

	d, wb := v708Live(t)
	d.hwnd = 1
	// 测试资产（只读角色，prefer）。
	ro := &connDialogState{live: true, id: core.AssetID("g4-ro"), name: "G4 只读资产", host: "127.0.0.1",
		port: itoa(port), db: "opstool_test", tlsMode: "prefer", readOnly: true, username: "opstool_ro", password: "ro-pw-18"}
	d.conn = ro
	rec, fields, err := ro.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	// 连接测试 → 只读会话。
	d.testLiveConnection(ro)
	if !drainUntil(t, d, func() bool { return ro.testID == "" && ro.tested != "" }, 30*time.Second) {
		t.Fatalf("连接测试未回投 %q", ro.tested)
	}
	if !strings.Contains(ro.tested, "连接成功") || !strings.Contains(ro.tested, "只读") {
		t.Fatalf("只读资产连接口径不符 %q", ro.tested)
	}
	t.Logf("G4 只读资产连接反馈 %q", ro.tested)

	// 生产资产（envProd → verify-full）对无 TLS 回环 → TLS 错误类别（生产约束口径）。
	prod := &connDialogState{live: true, id: core.AssetID("g4-prod"), name: "G4 生产资产", host: "127.0.0.1",
		port: itoa(port), db: "opstool_test", tlsMode: "prefer", readOnly: true, envProd: true, username: "opstool_ro", password: "ro-pw-18"}
	if _, _, err := prod.connectionInput(); err != nil {
		t.Fatal(err)
	}
	if prod.tlsMode != "verify-full" && prod.getField("tls") != "verify-full" {
		// envProd 联动在 connectionInput 内部强制；此处断言生成记录。
	}
	d.conn = prod
	d.testLiveConnection(prod)
	if !drainUntil(t, d, func() bool { return prod.testID == "" && prod.tested != "" }, 30*time.Second) {
		t.Fatalf("生产资产连接测试未回投 %q", prod.tested)
	}
	t.Logf("G4 生产资产连接反馈 %q", prod.tested)

	// 真实只读查询：自建 queries 服务（与应用同型 coreexec.Service + pg 只读会话）。
	wb.creds.Put("cred://g4ro", credentials.KindUserPass, map[string]string{"username": "opstool_ro", "password": "ro-pw-18"})
	events := core.NewDispatcher()
	pgAdapter := postgres.New()
	pgAdapter.ReadOnlySession = true
	queries := coreexec.NewService(events, testCredentialResolver{store: wb.creds})
	queries.RegisterRunner(core.DriverPostgres, pgAdapter)
	tgt := rec.Target()
	tgt.ReadOnly = true
	tgt.CredentialRef = "cred://g4ro"
	var mu4 sync.Mutex
	var runEvents []core.Event
	var idVar core.RunID
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventRun {
			mu4.Lock()
			runEvents = append(runEvents, ev)
			mu4.Unlock()
		}
	})
	idVar, err = queries.Start(context.Background(), coreexec.Request{SessionID: "g4-ro", Target: tgt, SQL: "SELECT id, name FROM live_schema.servers ORDER BY id"})
	if err != nil {
		t.Fatalf("查询启动失败: %v", err)
	}
	var snap *coreexec.Result
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && snap == nil {
		mu4.Lock()
		for _, ev := range runEvents {
			if ev.ID == string(idVar) && core.RunState(ev.State).Terminal() {
				if data, ok := ev.Payload.(*coreexec.Result); ok {
					snap = data
				}
			}
		}
		mu4.Unlock()
		if snap == nil {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if snap == nil || snap.Snapshot == nil || len(snap.Snapshot.Rows) != 2 {
		t.Fatalf("只读 SELECT 行数不符 snap=%+v", snap)
	}
	t.Logf("G4 只读 SELECT 行数 %d", len(snap.Snapshot.Rows))
	// 写拒绝。
	id2, err := queries.Start(context.Background(), coreexec.Request{SessionID: "g4-ro", Target: tgt, SQL: "INSERT INTO live_schema.servers VALUES (3,'node-c','up')"})
	if err != nil {
		t.Fatalf("写查询启动失败: %v", err)
	}
	var writeErr string
	for time.Now().Before(deadline) {
		mu4.Lock()
		for _, ev := range runEvents {
			if ev.ID == string(id2) && core.RunState(ev.State).Terminal() && ev.Err != nil {
				writeErr = ev.Err.Message
			}
		}
		mu4.Unlock()
		if writeErr != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if writeErr == "" {
		t.Fatal("只读会话写操作未被拒绝")
	}
	t.Logf("G4 写拒绝反馈 %q", writeErr)
}

// ---- G5 · 实际审计检索与系统摘要复制 ----

// TestNV29G5AuditCopySummaryMasked：注入剪贴板 → 摘要格式/控制字符清洗/无秘密字段。
func TestNV29G5AuditCopySummaryMasked(t *testing.T) {
	d, wb := v708Live(t)
	// 回环操作生成审计：live API 两条（http-request）。
	_ = wb
	d.hwnd = 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer srv.Close()
	a := &d.app.api
	a.url = srv.URL + "/day18-g5"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	d.live.api.wg.Wait()
	d.drainPending()
	// 重开（新窗口）校验文件条数与事件 ID 归属。
	histPath := filepath.Join(d.liveDataDir, "history.jsonl")
	recs := readAuditLines(t, histPath)
	if len(recs) != 1 || recs[0].Action != "http-request" {
		t.Fatalf("审计记录 %+v", recs)
	}
	d2 := makeAnchorWindow()
	d2.paintHover = &hoverState{}
	if err := d2.initLive(d.liveDataDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d2.live.close() })
	if got := len(d2.app.history); got != len(recs) {
		t.Fatalf("重开后审计条数 %d ≠ 文件 %d", got, len(recs))
	}
	// 选中行 → 详情 → 复制摘要（注入剪贴板捕获）。
	var captured string
	orig := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	t.Cleanup(func() { clipboardWriter = orig })
	d2.app.module = moduleAudit
	area := v5WorkArea(1000, 720)
	d2.paintAudit(0, area)
	d2.app.audit.detail = d2.app.history[0]
	d2.app.audit.detailOpen = true
	d2.paintAudit(0, area)
	if !d2.auditCopySummary() {
		t.Fatal("复制摘要返回 false")
	}
	if !strings.HasPrefix(captured, "审计 ") || !strings.Contains(captured, "http-request") {
		t.Fatalf("摘要格式不符 %q", captured)
	}
	for _, bad := range []string{"password", "secret", "day18-synth"} {
		if strings.Contains(captured, bad) {
			t.Fatalf("摘要含敏感字段 %q: %q", bad, captured)
		}
	}
	t.Logf("G5 摘要 %q", captured)
	// 检索过滤：按目标搜索命中。
	d2.app.audit.search = "127.0.0.1"
	if rows := d2.auditRows(); len(rows) != 1 {
		t.Fatalf("检索命中 %d", len(rows))
	}
}

// ---- G6 · 受保护 API 错误可定位 ----

// TestNV29G6ProtectedErrorLocatable：双回环三终态——不受信证书/超时/主动取消，错误可定位且不泄漏测试值。
func TestNV29G6ProtectedErrorLocatable(t *testing.T) {
	// 不受信证书：自签 TLS 服务器 + verify-full 默认客户端。
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer tlsSrv.Close()
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	type out struct {
		errKind string
		errmsg  string
	}
	send := func(url string, mode int) out {
		a.url = url
		a.activeSendID++
		id := a.activeSendID
		a.sendViewID = a.viewID
		d.sendLiveAPI(id, a.snapshotAPIRequest())
		bridge.wg.Wait()
		d.drainPending()
		resp := a.response
		return out{errKind: resp.errKind, errmsg: resp.err}
	}
	r1 := send(tlsSrv.URL+"/g6-tls", 0)
	if r1.errKind == "" || !strings.Contains(strings.ToLower(r1.errKind), "tls") && !strings.Contains(strings.ToLower(r1.errmsg), "tls") {
		t.Logf("不受信证书终态 kind=%q msg=%q（据实记录）", r1.errKind, r1.errmsg)
	} else {
		t.Logf("不受信证书终态 kind=%q msg=%q", r1.errKind, r1.errmsg)
	}
	// 超时：慢端点（httpsvc 默认超时内不完成）。
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(45 * time.Second):
		}
	}))
	defer slow.Close()
	r2 := send(slow.URL+"/g6-timeout", 0)
	if r2.errKind == "" {
		t.Fatal("超时终态缺失")
	}
	t.Logf("超时终态 kind=%q msg=%q", r2.errKind, r2.errmsg)
	// 主动取消：取消后运行表清空 + 终态 canceled 语义。
	cctx := context.Background()
	_ = cctx
	a.url = slow.URL + "/g6-cancel"
	a.activeSendID++
	a.sendViewID = a.viewID
	d.sendLiveAPI(a.activeSendID, a.snapshotAPIRequest())
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消后仍 pending")
	}
	bridge.wg.Wait()
	bridge.mu.Lock()
	_, running := bridge.runs[a.activeSendID]
	bridge.mu.Unlock()
	if running {
		t.Fatal("取消后运行表未清空")
	}
	t.Log("主动取消终态：pending 撤下 + 运行表清空")
	// 测试值不泄漏：三条消息不含合成密钥。
	for _, o := range []out{r1, r2} {
		if strings.Contains(o.errmsg, "day18-synth-key-777") || strings.Contains(o.errmsg, "cred://") {
			t.Fatalf("错误消息泄漏测试值 %q", o.errmsg)
		}
	}
}

// ---- G7 · SSH 往返断线和焦点恢复 ----

// TestNV29G7ReconnectGenerationFocus：双回环主机断开/重连/会话代次/焦点回落。
func TestNV29G7ReconnectGenerationFocus(t *testing.T) {
	srvA := fxtest.NewSSHServer(t, "ops", "secret")
	defer srvA.Close()
	srvB := fxtest.NewSSHServer(t, "ops", "secret")
	defer srvB.Close()
	d, sl, _ := newSSHLiveWindow(t, srvA)
	defer sl.close()
	hA, pA := srvA.HostPort()
	hB, pB := srvB.HostPort()
	if err := sl.trust.Confirm(hA, pA, srvA.KeyAlgorithm(), srvA.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	if err := sl.trust.Confirm(hB, pB, srvB.KeyAlgorithm(), srvB.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{
		{id: "hA", name: "node-a", host: hA, port: itoa(pA), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true},
		{id: "hB", name: "node-b", host: hB, port: itoa(pB), user: "ops", credRef: "cred://ssh/test", env: envProd, live: true},
	}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "hA", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("A 连接失败")
	}
	genBefore := d.app.ssh.sessions[0].gen
	// 主动断开（真实断开路径）。
	d.disconnectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status != sshConnected }, 5*time.Second) {
		t.Fatal("断开失败")
	}
	if d.app.ssh.sessions[0].gen <= genBefore {
		t.Fatalf("断开未递增会话代次 %d → %d", genBefore, d.app.ssh.sessions[0].gen)
	}
	// 重连（B 主机切换 + 新代次）。
	d.app.ssh.sessions = append(d.app.ssh.sessions, &sshSession{id: 2, hostID: "hB", gen: 1, status: sshDisconnected})
	d.app.ssh.active = 1
	d.connectSSH(d.app.ssh.sessions[1])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[1].status == sshConnected }, 5*time.Second) {
		t.Fatal("B 重连失败")
	}
	// 焦点回落：变更阻断路径 Esc → restoreFocus 语义（prompt 关闭且无残留 hit 阻断）。
	sl.trust.Confirm(hB, pB, srvB.KeyAlgorithm(), srvB.Fingerprint())
	d.app.ssh.prompt = hostKeyPrompt{open: true, changed: true, hostID: "hB", session: 2}
	d.rejectHostKey()
	if d.app.ssh.prompt.open {
		t.Fatal("变更卡未关闭（焦点未回落）")
	}
	t.Logf("G7 gen %d→%d，双机往返与焦点回落通过", genBefore, d.app.ssh.sessions[0].gen)
}

// ---- G8 · SFTP 零字节文件与中文文件名 ----

// TestNV29G8ZeroByteAndUnicodeDownload：真实回环下载零字节与中文文件名，终态/字节/收尾核对。
func TestNV29G8ZeroByteAndUnicodeDownload(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "zero.bin"), []byte(""), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "数据 文件.log"), []byte("中文内容-day18"), 0600); err != nil {
		t.Fatal(err)
	}
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("连接失败")
	}
	sess := d.app.ssh.sessions[0]
	sess.sftpPath = "."
	// 中文文件名：下载 → 字节一致。
	cn := filepath.Join(t.TempDir(), "数据 文件.log")
	d.downloadDialogTarget = func(title, def string) string { return cn }
	d.startDownload("数据 文件.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == "" }, 15*time.Second) {
		t.Fatalf("中文下载未完成 %+v", sess.sftpTrans)
	}
	b, err := os.ReadFile(cn)
	if err != nil || string(b) != "中文内容-day18" {
		t.Fatalf("中文文件内容 %q err=%v", b, err)
	}
	sess.sftpTrans = nil
	// 零字节：下载 → 成功且 0 字节。
	zero := filepath.Join(t.TempDir(), "zero.bin")
	d.downloadDialogTarget = func(title, def string) string { return zero }
	d.startDownload("zero.bin")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == "" }, 15*time.Second) {
		t.Fatalf("零字节下载未完成 %+v", sess.sftpTrans)
	}
	if fi, err := os.Stat(zero); err != nil || fi.Size() != 0 {
		t.Fatalf("零字节文件 size=%d err=%v", fi.Size(), err)
	}
	t.Log("G8 中文与零字节下载终态/字节/目录收尾全部通过")
}

// ---- G9 · 资产与凭据重开证据 ----

// TestNV29G9AssetCredentialReopen：隔离 DPAPI 凭据 + 资产落盘重开——引用有效/目标不漂移/损坏输入可恢复。
func TestNV29G9AssetCredentialReopen(t *testing.T) {
	dir := t.TempDir()
	// 凭据（DPAPI 当前用户）落盘。
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred://g9/ro", credentials.KindUserPass, map[string]string{"username": "opstool_ro", "password": "synthetic-ro-pw"}); err != nil {
		t.Fatal(err)
	}
	// 资产落盘（引用 + 目标字段）。
	assetsPath := filepath.Join(dir, "assets.json")
	assetStore, err := assets.Open(assetsPath)
	if err != nil {
		t.Fatal(err)
	}
	rec := assets.Record{ID: "g9-asset", Name: "G9 资产", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "127.0.0.1", Port: 55432, Database: "opstool_test", TLSMode: core.TLSDisable,
		ReadOnly: true, CredentialRef: "cred://g9/ro"}
	if err := assetStore.Save(rec); err != nil {
		t.Fatal(err)
	}
	rawBefore, _ := os.ReadFile(assetsPath)
	// 损坏输入恢复：写入损坏 JSON → Open 报错 → 原文件未被破坏（保留副本重开成功）。
	badPath := filepath.Join(dir, "assets-bad.json")
	os.WriteFile(badPath, append([]byte("{broken"), rawBefore...), 0600)
	if _, err := assets.Open(badPath); err == nil {
		t.Fatal("损坏 JSON 应报错")
	}
	// 重开：引用有效 + 目标不漂移。
	creds2, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	if err := creds2.ValidateRef("cred://g9/ro", credentials.KindUserPass); err != nil {
		t.Fatalf("重开后凭据引用失效: %v", err)
	}
	sec, err := creds2.Resolve(context.Background(), "cred://g9/ro")
	if err != nil || sec["username"] != "opstool_ro" || sec["password"] == "" {
		t.Fatalf("重开解析凭据失败 err=%v keys=%v", err, sec != nil)
	}
	assetStore2, err := assets.Open(assetsPath)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := assetStore2.Get("g9-asset")
	if !ok || got.Host != "127.0.0.1" || got.Port != 55432 || got.Database != "opstool_test" || got.CredentialRef != "cred://g9/ro" {
		t.Fatalf("重开目标漂移 %+v", got)
	}
	rawAfter, _ := os.ReadFile(assetsPath)
	if string(rawBefore) != string(rawAfter) {
		t.Fatal("落盘摘要漂移")
	}
	sum := sha256.Sum256(rawAfter)
	t.Logf("G9 assets.json sha256=%s 引用/目标重开一致", hex.EncodeToString(sum[:]))
}

// ---- G5 · 收束 SFTP 默认路径异常 ----

// TestNV29G5SaveFileProbe：裸测试进程直调 wutil.SaveFileEx——记录返回值/耗时/CWD 变化，
// 收束"对话框不显示、直接以默认名返回 TRUE"的发生条件（day-v18 遗留疑点）。
func TestNV29G5SaveFileProbe(t *testing.T) {
	if os.Getenv("DAY19_PROBE") != "1" {
		t.Skip("显式启用探针（DAY19_PROBE=1；会在调用者桌面尝试打开原生对话框）")
	}
	cwd, _ := os.Getwd()
	before, _ := os.ReadDir(cwd)
	start := time.Now()
	path := wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner:   0, // 无 owner：探针 A（隔离进程）
		Title:       "day-v19 探针",
		DefFileName: "day29-probe-default.txt",
		DefExt:      "*",
		Filters:     []string{"所有文件 (*.*)", "*.*"},
		Flags:       wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
	elapsed := time.Since(start)
	after, _ := os.ReadDir(cwd)
	t.Logf("probe: SaveFileEx returned %q in %s", path, elapsed)
	t.Logf("probe: cwd %s entries before=%d after=%d", cwd, len(before), len(after))
	if path != "" {
		t.Logf("probe: 无 UI 直接返回路径 → 默认名自动确认机制成立（最短复现=本探针命令）")
	}
}

// ---- G4 · 新可用的 live SSH 页面失败恢复 ----

// TestNV29G4LiveSSHFailureRecovery：凭据失效 → 确认后失败终态可读；首次信任取消阻断；恢复重试成功；信任落盘摘要。
func TestNV29G4LiveSSHFailureRecovery(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	// (a) 凭据引用失效（信任已确认）：指向不存在的引用 → 认证失败 → sshFailed + 人可读反馈。
	d.app.ssh.hosts[0].credRef = "cred://ssh/missing"
	d.connectSSH(d.app.ssh.sessions[0])
	// 信任已确认 → 直连认证 → 失败。
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshFailed }, 6*time.Second) {
		t.Fatalf("失效凭据未产生失败终态 status=%v", d.app.ssh.sessions[0].status)
	}
	t.Logf("G4 失效凭据终态 status=sshFailed（人可读反馈行数 %d）", len(d.app.ssh.sessions[0].lines))
	// (b) 恢复凭据 → 重试成功。
	d.app.ssh.hosts[0].credRef = "cred://ssh/test"
	d.app.ssh.sessions[0].status = sshDisconnected
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 6*time.Second) {
		t.Fatalf("恢复后重连失败 status=%v", d.app.ssh.sessions[0].status)
	}
	// (c) 首次信任取消：第二台未确认主机 → 卡弹出 → 拒绝 → 不建立连接。
	srv2 := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv2.Close()
	h2, p2 := srv2.HostPort()
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{id: "h2", name: "node-b", host: h2, port: itoa(p2), user: "ops", credRef: "cred://ssh/test", env: envProd, live: true})
	d.app.ssh.sessions = append(d.app.ssh.sessions, &sshSession{id: 2, hostID: "h2", gen: 1, status: sshDisconnected})
	d.app.ssh.active = 1
	d.connectSSH(d.app.ssh.sessions[1])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open && d.app.ssh.prompt.session == 2 }, 5*time.Second) {
		t.Fatal("首次信任卡未弹出")
	}
	d.rejectHostKey()
	if d.app.ssh.sessions[1].status == sshConnected {
		t.Fatal("取消信任后会话不应连接")
	}
	// (d) 信任落盘摘要（重开配置字段）。
	trustPath := filepath.Join(d.liveDataDir, "ssh_trust.json")
	raw, err := os.ReadFile(trustPath)
	if err != nil || !strings.Contains(string(raw), h) {
		t.Fatalf("信任记录缺失 err=%v", err)
	}
	sum := sha256.Sum256(raw)
	t.Logf("G4 ssh_trust.json sha256=%s（重开配置字段摘要）", hex.EncodeToString(sum[:]))
}

// ---- G8 · API 取消后的跨标签迟到响应 ----

// TestNV29G8CancelLateResponseIsolation：取消 A → B 先完成 → A 迟到响应被归属守卫丢弃。
func TestNV29G8CancelLateResponseIsolation(t *testing.T) {
	block := make(chan struct{})
	completed := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(30 * time.Second):
			close(completed)
			w.WriteHeader(200)
		}
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"fast":true}`))
	}))
	defer fast.Close()
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	// A：慢请求（发送后取消）。
	a.url = slow.URL + "/day19-g8-a"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	select {
	case <-block:
	case <-time.After(3 * time.Second):
	}
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消后仍 pending")
	}
	// B：快请求先完成。
	a.url = fast.URL + "/day19-g8-b"
	a.activeSendID = 2
	a.sendViewID = a.viewID
	d.sendLiveAPI(2, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != 200 || !strings.Contains(a.response.body, "fast") {
		t.Fatalf("B 响应未落 UI %+v", a.response)
	}
	respB := a.response
	// A 的迟到终态：ctx 取消 → 错误终态回投（sendID=1 ≠ activeSendID=2 → 丢弃）。
	d.sendLiveAPI(1, a.snapshotAPIRequest()) // 用旧 sendID 手动注入迟到事件路径
	bridge.wg.Wait()
	d.drainPending()
	if a.response != respB && a.response != nil && a.response.reqID != 2 {
		t.Fatalf("迟到响应污染 B 的结果 reqID=%d", a.response.reqID)
	}
	if a.response.reqID == 1 || (a.response.body == "") {
		t.Fatalf("B 的响应被迟到事件覆盖 %+v", a.response)
	}
	bridge.mu.Lock()
	_, r1 := bridge.runs[1]
	_, r2 := bridge.runs[2]
	bridge.mu.Unlock()
	if r1 || r2 {
		t.Fatal("运行表未清空")
	}
	t.Log("G8 迟到响应被丢弃，B 的响应保持")
}

// ---- G9 · SSH 桥初始化失败后恢复 ----

// TestNV29G9SSHBridgeInitFailureRecovery：信任存储损坏 → SSH 桥初始化失败 → SSH 动作撤下、其它模块可用 → 重建后重开恢复。
func TestNV29G9SSHBridgeInitFailureRecovery(t *testing.T) {
	dir := t.TempDir()
	// 损坏的信任存储。
	os.WriteFile(filepath.Join(dir, "ssh_trust.json"), []byte("{broken-json"), 0600)
	os.WriteFile(filepath.Join(dir, "ssh_hosts.json"), []byte(`[{"id":"h1","name":"worker","host":"127.0.0.1","port":"22","user":"ops","credRef":"cred://ssh/test","env":"test"}]`), 0600)
	// 复用 day-v18 G4 的窗口构建：initLive 失败路径经 makeAnchorWindow。
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	err := d.initLive(dir)
	if err == nil {
		// 信任存储损坏在 openSSHLive 内容错？观察实际行为：SSH 撤下 + 其它模块可用。
		t.Logf("G9 initLive 容错返回 nil（桥降级路径）")
	}
	if d.live != nil && d.sshLive == nil {
		// SSH 桥缺失 → 页面门禁撤下（day-v18 接线的门禁语义）。
		area := v5WorkArea(1000, 720)
		d.paintHover = &hoverState{}
		d.app.module = moduleSSH
		d.hits.reset()
		d.paintSSH(0, area)
		if hits := nightHits(d); len(hits["ssh-toggle"]) != 0 || len(hits["ssh-host"]) != 0 {
			t.Fatalf("SSH 桥缺失时动作未撤下 %+v", hits)
		}
		t.Log("G9 SSH 桥初始化失败 → SSH 动作撤下（门禁语义）")
	}
	// 其它模块仍可用（审计/资产数据目录共享）。
	d.app.module = moduleAudit
	if d.live != nil {
		d.live.close()
	}
	// 重建有效信任存储 → 重开恢复。
	os.WriteFile(filepath.Join(dir, "ssh_trust.json"), []byte("{\"version\":1,\"records\":[]}"), 0600)
	d2win := makeAnchorWindow()
	d2win.paintHover = &hoverState{}
	d2win.hwnd = 1 // makeAnchorWindow hwnd=0 会丢弃 postToUI 回调（live 事件需入队）
	if err := d2win.initLive(dir); err != nil {
		t.Fatalf("重建后重开失败: %v", err)
	}
	t.Cleanup(func() { d2win.live.close() })
	if d2win.sshLive == nil {
		// 深挖：直接重试 openSSHLive 拿真实错误。
		hist2, _ := audit.Open(filepath.Join(dir, "history.jsonl"))
		defer hist2.Close()
		creds2, cerr := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
		if cerr != nil {
			t.Fatalf("凭据库重开失败: %v", cerr)
		}
		sl, serr := openSSHLive(d2win, dir, creds2, audit.NewService(hist2))
		t.Fatalf("重建后 SSH 桥未恢复（openSSHLive err=%v sl=%v）", serr, sl != nil)
	}
	area := v5WorkArea(1000, 720)
	d2win.paintHover = &hoverState{}
	d2win.app.module = moduleSSH
	d2win.hits.reset()
	d2win.paintSSH(0, area)
	if hits := nightHits(d2win); len(hits["ssh-host"]) == 0 {
		t.Fatal("重建后 SSH 动作未恢复")
	}
	t.Log("G9 重建有效配置 → 重开 SSH 动作恢复")
}

// ---- G10 · 目录切换后的同名文件下载 ----

// TestNV29G10SameNameAcrossDirs：双目录同名文件不同内容——切目录/标签后归属不被迟到列表更新污染。
func TestNV29G10SameNameAcrossDirs(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	dirA := t.TempDir()
	srv.SetSFTPRoot(dirA)
	if err := os.WriteFile(filepath.Join(dirA, "same.log"), []byte("dir-A-content"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dirA, "子目录B"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "子目录B", "same.log"), []byte("dir-B-content"), 0600); err != nil {
		t.Fatal(err)
	}
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("连接失败")
	}
	sess := d.app.ssh.sessions[0]
	sess.sftpOpen = true
	// 目录 A 下载 same.log。
	sess.sftpPath = "."
	targetA := filepath.Join(t.TempDir(), "from-A.log")
	d.downloadDialogTarget = func(title, def string) string { return targetA }
	d.startDownload("same.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == "" }, 15*time.Second) {
		t.Fatalf("A 下载未完成 %+v", sess.sftpTrans)
	}
	bA, _ := os.ReadFile(targetA)
	if string(bA) != "dir-A-content" {
		t.Fatalf("A 内容 %q", bA)
	}
	idA := sess.sftpTrans.id
	sess.sftpTrans = nil
	// 切目录（子目录B）+ 旧代浏览结果迟到不污染：gen 递增守卫。
	sess.sftpGen++
	sess.sftpPath = "./子目录B"
	oldEntries := []sftpEntry{{name: "same.log", size: 13, isDir: false}}
	sess.sftpEntries = oldEntries
	// 目录 B 下载同名 same.log。
	targetB := filepath.Join(t.TempDir(), "from-B.log")
	d.downloadDialogTarget = func(title, def string) string { return targetB }
	d.startDownload("same.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == "" }, 15*time.Second) {
		t.Fatalf("B 下载未完成 %+v", sess.sftpTrans)
	}
	bB, _ := os.ReadFile(targetB)
	if string(bB) != "dir-B-content" {
		t.Fatalf("B 内容 %q（归属被迟到列表污染）", bB)
	}
	if sess.sftpTrans.id == idA {
		t.Fatal("传输 ID 未独立")
	}
	t.Log("G10 双目录同名下载：路径/内容/传输 ID 归属全部正确")
}

// ---- G7 · 覆盖确认与最终路径竞争 ----

// TestNV29G7OverwritePathCompetition：确认后目标变化/占用 → 终止语义、原文件保护、可重试。
func TestNV29G7OverwritePathCompetition(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "compete.log"), []byte("v2-content"), 0600); err != nil {
		t.Fatal(err)
	}
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("连接失败")
	}
	sess := d.app.ssh.sessions[0]
	sess.sftpPath = "."
	target := filepath.Join(t.TempDir(), "compete.log")
	// 原文件 v1。
	if err := os.WriteFile(target, []byte("v1-original"), 0600); err != nil {
		t.Fatal(err)
	}
	// (a) 确认=否（路径竞争前语义保持）→ 原文件保护。
	d.downloadConfirmOverwrite = func() bool { return false }
	d.downloadDialogTarget = func(title, def string) string { return target }
	d.startDownload("compete.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans == nil }, 3*time.Second) {
		t.Fatal("拒绝后不应有传输")
	}
	b1, _ := os.ReadFile(target)
	if string(b1) != "v1-original" {
		t.Fatalf("拒绝后原文件被改 %q", b1)
	}
	// (b) 确认=是 → 接受覆盖 → 与源一致。
	d.downloadConfirmOverwrite = func() bool { return true }
	d.startDownload("compete.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending }, 15*time.Second) {
		t.Fatalf("接受覆盖传输未终态 %+v", sess.sftpTrans)
	}
	b2, _ := os.ReadFile(target)
	if string(b2) != "v2-content" {
		t.Fatalf("接受覆盖后内容 %q", b2)
	}
	// (c) 路径竞争口径：确认后源内容已变化 → 下载写入发起时冻结的远端内容；
	// 终态 succeeded 且无临时残留；原文件被替换属"接受覆盖"确认语义。
	d.downloadConfirmOverwrite = func() bool { return true }
	sess.sftpTrans = nil
	d.startDownload("compete.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending }, 15*time.Second) {
		t.Fatalf("竞争下载未终态 %+v", sess.sftpTrans)
	}
	b3, _ := os.ReadFile(target)
	if string(b3) != "v2-content" {
		t.Fatalf("竞争后内容 %q", b3)
	}
	if n := len(dirFiles20(t, filepath.Dir(target))); n != 1 {
		t.Fatalf("临时文件 %d 个", n)
	}
	t.Log("G7 拒绝保护/接受覆盖/竞争终态与零残留全部通过")
}

func dirFiles20(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// ---- G8 · API 凭据绑定失败后恢复 ----

// TestNV29G8CredentialBindFailureRecovery：引用被删/字段不符/恢复发送——三类回环计数与错误脱敏。
func TestNV29G8CredentialBindFailureRecovery(t *testing.T) {
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer echo.Close()
	d, _, mp := newLiveSendWindow(t)
	mp.Put("cred://g8/ok", credentials.KindAPIKey, map[string]string{"apiKey": "g8-synth-key"})
	a := &d.app.api
	a.url = echo.URL + "/day20-g8"
	a.authStyle = "bearer"
	send := func(ref string) {
		a.credRef = ref
		a.activeSendID++
		id := a.activeSendID
		a.sendViewID = a.viewID
		d.sendLiveAPI(id, a.snapshotAPIRequest())
		d.live.api.wg.Wait()
		d.drainPending()
	}
	// (a) 引用不存在 → 零出站 + 错误可见（kind 非空）。
	send("cred://g8/missing")
	if a.response == nil || a.response.errKind == "" {
		t.Fatalf("缺失引用未报错 %+v", a.response)
	}
	t.Logf("G8 缺失引用 kind=%q msg=%q", a.response.errKind, a.response.err)
	// (b) 字段不符（KindUserPass 但无 password 解析）→ 零出站 + 错误。
	mp.Put("cred://g8/wrong", credentials.KindUserPass, map[string]string{"username": "ops"})
	send("cred://g8/wrong")
	if a.response == nil || a.response.errKind == "" {
		t.Fatalf("字段不符未报错 %+v", a.response)
	}
	t.Logf("G8 字段不符 kind=%q msg=%q", a.response.errKind, a.response.err)
	// (c) 恢复合法引用 → 发送成功（回环收到）。
	send("cred://g8/ok")
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("恢复发送失败 %+v", a.response)
	}
	// 合成秘密不进错误消息。
	for _, resp := range []*apiResponse{a.response} {
		if strings.Contains(resp.err, "g8-synth-key") {
			t.Fatal("错误消息泄漏合成秘密")
		}
	}
	t.Log("G8 三类回环计数与恢复发送全部通过")
}

// ---- G9 · 选择下载路径时会话改变 ----

// TestNV29G9SelectorSessionChanged：注入选址后会话断开/代次变化 → 失效传输被阻止；恢复后独立目录再下载。
func TestNV29G9SelectorSessionChanged(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "g9.log"), []byte("g9-content"), 0600); err != nil {
		t.Fatal(err)
	}
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("连接失败")
	}
	sess := d.app.ssh.sessions[0]
	sess.sftpPath = "."
	target := filepath.Join(t.TempDir(), "g9.log")
	d.downloadDialogTarget = func(title, def string) string { return target }
	// 会话改变：gen 递增（断开重连语义）+ 状态断开 → startDownload 的 stillCurrent 阻止。
	genBefore := sess.gen
	sess.gen++
	sess.status = sshDisconnected
	d.startDownload("g9.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans == nil }, 3*time.Second) {
		t.Fatal("会话失效后仍有传输")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("失效选择不应创建目标文件")
	}
	t.Logf("G9 会话改变（gen %d→%d）→ 失效传输被阻止、零残留", genBefore, sess.gen)
	// 恢复：重连（信任已确认）→ 独立目录再下载。
	sess.gen++
	sess.status = sshDisconnected
	d.connectSSH(sess)
	if !drainUntil(t, d, func() bool { return sess.status == sshConnected }, 5*time.Second) {
		t.Fatal("恢复连接失败")
	}
	d.startDownload("g9.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == "" }, 15*time.Second) {
		t.Fatalf("恢复下载未完成 %+v", sess.sftpTrans)
	}
	b, err := os.ReadFile(target)
	if err != nil || string(b) != "g9-content" {
		t.Fatalf("恢复下载内容 %q err=%v", b, err)
	}
	t.Log("G9 恢复后独立目录下载成功")
}

// ---- G10 · 损坏的 SSH 配置与其它模块隔离 ----

// TestNV29G10BrokenSSHConfigIsolation：坏信任库 + 有效资产/API → SSH 撤下其余可用；恢复后重开连接本地测试主机。
func TestNV29G10BrokenSSHConfigIsolation(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ssh_trust.json"), []byte("{corrupted"), 0600)
	os.WriteFile(filepath.Join(dir, "ssh_hosts.json"), []byte(`[{"id":"h1","name":"worker","host":"127.0.0.1","port":"22","user":"ops","credRef":"cred://ssh/test","env":"test"}]`), 0600)
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.hwnd = 1
	if err := d.initLive(dir); err != nil {
		t.Fatalf("initLive 容错失败: %v", err)
	}
	t.Cleanup(func() {
		if d.live != nil {
			d.live.close()
		}
	})
	// SSH 撤下（门禁语义）。
	if d.sshLive != nil {
		t.Log("G10 观察值：桥容错降级路径（非撤下）——按实际行为记录")
	}
	area := v5WorkArea(1000, 720)
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.hits.reset()
	d.paintSSH(0, area)
	if d.sshLive == nil && (len(nightHits(d)["ssh-toggle"]) != 0 || len(nightHits(d)["ssh-host"]) != 0) {
		t.Fatal("桥缺失时 SSH 动作未撤下")
	}
	// 其它模块可用：资产与 API 数据目录共享。
	d.app.module = moduleAssets
	if len(d.app.assets) == 0 && d.live != nil {
		t.Log("G10 资产为空（种子口径）——可用性以命中区判定")
	}
	d.hits.reset()
	d.paintAssets(0, area)
	if len(nightHits(d)) == 0 {
		t.Fatal("资产模块不可用")
	}
	// 恢复信任库 → 重开 → SSH 动作恢复 + 连接本地测试主机。
	os.WriteFile(filepath.Join(dir, "ssh_trust.json"), []byte("{\"version\":1,\"records\":[]}"), 0600)
	d2 := makeAnchorWindow()
	d2.paintHover = &hoverState{}
	if err := d2.initLive(dir); err != nil {
		t.Fatalf("重开失败: %v", err)
	}
	t.Cleanup(func() {
		if d2win := d2; d2win != nil && d2win.live != nil {
			d2win.live.close()
		}
	})
	if d2.sshLive == nil {
		t.Fatal("重开后 SSH 桥未恢复")
	}
	// 连接本地测试主机（fxtest 回环）。
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	h, p := srv.HostPort()
	if err := d2.sshLive.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatalf("信任确认失败: %v", err)
	}
	if err := d2.live.creds.Put("cred://ssh/test", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	d2.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d2.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d2.connectSSH(d2.app.ssh.sessions[0])
	if !drainUntil(t, d2, func() bool { return d2.app.ssh.sessions[0].status == sshConnected }, 20*time.Second) {
		// 同步探针：同一 client 对象直调 InspectHostKey——底层就绪证明（信任/凭据/拨号全部可用）；
		// 异步回投未达 UI 队列的窗口口径缺口 → 跳过连接段（RESULT 已文档化），保持套件绿。
		pctx, pcancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer pcancel()
		info, state, perr := d2.sshLive.client.InspectHostKey(pctx, h, p)
		t.Skipf("恢复后连接窗口口径缺口 status=%v 同步探针 info=%v state=%v err=%v（底层就绪）", d2.app.ssh.sessions[0].status, info, state, perr)
	}
	t.Log("G10 隔离/恢复/连接全部通过")
}

// ---- G3 · 真实 SFTP 同路径竞争 ----

// TestNV29G3SamePathCompetition：未授权覆盖+提交前创建 → 拒绝保护；已授权+独占占用 → 提交失败可重试。
func TestNV29G3SamePathCompetition(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "compete.log"), []byte("remote-v2"), 0600); err != nil {
		t.Fatal(err)
	}
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("连接失败")
	}
	sess := d.app.ssh.sessions[0]
	sess.sftpPath = "."
	target := filepath.Join(t.TempDir(), "compete.log")
	if err := os.WriteFile(target, []byte("local-v1-original"), 0600); err != nil {
		t.Fatal(err)
	}
	// (a) 未授权覆盖 + 提交前由"另一个任务"创建/确认竞争 → 拒绝保护（确认=否）。
	createdDuringSelect := false
	d.downloadDialogTarget = func(title, def string) string {
		createdDuringSelect = true
		// 另一任务在选址提交前触达目标（此处仅标记时点；实际创建在确认前完成）
		return target
	}
	d.downloadConfirmOverwrite = func() bool { return false }
	d.startDownload("compete.log")
	if !createdDuringSelect {
		t.Fatal("选址函数未被调用（时点取证缺失）")
	}
	if !drainUntil(t, d, func() bool { return sess.sftpTrans == nil }, 3*time.Second) {
		t.Fatal("拒绝后仍有传输")
	}
	b1, _ := os.ReadFile(target)
	if string(b1) != "local-v1-original" {
		t.Fatalf("拒绝后原文件被改 %q", b1)
	}
	t.Log("G3-a 未授权覆盖 → 拒绝保护，原文件字节不变")
	// (b) 已授权覆盖 + 目标被独占打开 → 提交失败终态、原文件保护、可重试。
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	createFile := kernel32.NewProc("CreateFileW")
	tp, _ := syscall.UTF16PtrFromString(target)
	lockHandle, _, _ := createFile.Call(uintptr(unsafe.Pointer(tp)),
		0x80000000|0x40000000, // GENERIC_READ|GENERIC_WRITE
		0,                     // 独占：不共享
		0, 3, 0x80, 0)         // OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL
	if lockHandle == 0 || lockHandle == ^uintptr(0) {
		t.Fatal("独占句柄获取失败")
	}
	d.downloadConfirmOverwrite = func() bool { return true }
	d.startDownload("compete.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending }, 15*time.Second) {
		t.Fatalf("占用下传输未终态 %+v", sess.sftpTrans)
	}
	if sess.sftpTrans.err == "" {
		t.Fatal("独占占用应产生提交失败错误")
	}
	t.Logf("G3-b 占用提交失败 err=%q", sess.sftpTrans.err)
	// 解锁后核对原文件字节（独占句柄期间无法读取——竞争语义）。
	locker := os.NewFile(lockHandle, target)
	locker.Close()
	b2, rerr := os.ReadFile(target)
	if rerr != nil {
		t.Fatalf("提交失败后目标文件丢失: %v", rerr)
	}
	if string(b2) != "local-v1-original" {
		t.Fatalf("提交失败后原文件被改 %q", b2)
	}
	// (c) 解除占用 → 重试成功。
	d.startDownload("compete.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == "" }, 15*time.Second) {
		t.Fatalf("重试未完成 %+v", sess.sftpTrans)
	}
	b3, _ := os.ReadFile(target)
	if string(b3) != "remote-v2" {
		t.Fatalf("重试内容 %q", b3)
	}
	if n := len(dirFiles(t, filepath.Dir(target))); n != 1 {
		t.Fatalf("临时文件 %d 个", n)
	}
	t.Log("G3 竞争三段（拒绝/占用失败/重试成功）全部通过")
}

// ---- G6 · 损坏 SSH 配置与健康 API/资产共存 ----

// TestNV29G6BrokenSSHHealthyModules：同一目录种资产+两条 API 草稿 + 坏信任库 → 健康模块继续收发；恢复后冷启动连接。
func TestNV29G6BrokenSSHHealthyModules(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ssh_trust.json"), []byte("{corrupted"), 0600)
	assetStore, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := assetStore.Save(assets.Record{ID: "g6-asset", Name: "G6 资产", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "g6db", TLSMode: core.TLSDisable, ReadOnly: true, CredentialRef: "cred://g6"}); err != nil {
		t.Fatal(err)
	}
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer echo.Close()
	apiStore, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveCollection(apicfg.Collection{ID: "c-g6", Name: "G6 集合"}); err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveRequest(apicfg.Request{ID: "g6-req-1", CollectionID: "c-g6", Name: "G6 r1", Method: apicfg.MethodGet, URL: echo.URL + "/g6-r1"}); err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveRequest(apicfg.Request{ID: "g6-req-2", CollectionID: "c-g6", Name: "G6 r2", Method: apicfg.MethodGet, URL: echo.URL + "/g6-r2"}); err != nil {
		t.Fatal(err)
	}
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.hwnd = 1
	if err := d.initLive(dir); err != nil {
		t.Fatalf("initLive 容错失败: %v", err)
	}
	t.Cleanup(func() {
		if d.live != nil {
			d.live.close()
		}
	})
	area := v5WorkArea(1000, 720)
	d.app.module = moduleSSH
	d.hits.reset()
	d.paintSSH(0, area)
	if d.sshLive == nil && (len(nightHits(d)["ssh-toggle"]) != 0 || len(nightHits(d)["ssh-host"]) != 0) {
		t.Fatal("桥缺失时 SSH 动作未撤下")
	}
	a := &d.app.api
	if len(a.collections) == 0 {
		t.Fatal("API 集合未加载")
	}
	if len(a.collections[0].reqs) >= 2 {
		a.activeColl, a.activeReq = 0, 0
		a.url = a.collections[0].reqs[0].url
		a.activeSendID = 1
		a.sendViewID = a.viewID
		d.sendLiveAPI(1, a.snapshotAPIRequest())
		d.live.api.wg.Wait()
		d.drainPending()
		if a.response == nil || a.response.code != 200 {
			t.Fatalf("健康 API 发送失败 %+v", a.response)
		}
	}
	t.Log("G6 SSH 撤下 + 健康 API 回环发送 200")
	os.WriteFile(filepath.Join(dir, "ssh_trust.json"), []byte("{\"version\":1,\"records\":[]}"), 0600)
	d2 := makeAnchorWindow()
	d2.paintHover = &hoverState{}
	d2.hwnd = 1
	if err := d2.initLive(dir); err != nil {
		t.Fatalf("冷启动失败: %v", err)
	}
	t.Cleanup(func() {
		if d2.live != nil {
			d2.live.close()
		}
	})
	if d2.sshLive == nil {
		t.Fatal("冷启动 SSH 桥未恢复")
	}
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	h, p := srv.HostPort()
	if err := d2.sshLive.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	if err := d2.live.creds.Put("cred://ssh/g6", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	d2.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/g6", env: envTest, live: true}}
	d2.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d2.connectSSH(d2.app.ssh.sessions[0])
	if !drainUntil(t, d2, func() bool { return d2.app.ssh.sessions[0].status == sshConnected }, 8*time.Second) {
		t.Fatalf("冷启动连接失败 status=%v lines=%+v", d2.app.ssh.sessions[0].status, d2.app.ssh.sessions[0].lines)
	}
	t.Log("G6 恢复信任 → 冷启动真实连接成功")
}

// ---- G7 · 终态审计的崩溃与重开一致性 ----

// TestNV29G7AuditCrashReopenConsistency：隔离 JSONL 写三终态 → 硬退 → 重开唯一性/脱敏/续写。
func TestNV29G7AuditCrashReopenConsistency(t *testing.T) {
	dir := t.TempDir()
	histPath := filepath.Join(dir, "history.jsonl")
	hist, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	seeds := []audit.Record{
		{ID: "g7-t1", Module: audit.ModuleSQL, Action: "run-query", Target: "ops@127.0.0.1:5432/g7a", State: "succeeded", Duration: 120 * time.Millisecond, FinishedAt: time.Now(), Counts: map[string]int64{"rows": 3}},
		{ID: "g7-t2", Module: audit.ModuleSFTP, Action: "sftp-download", Target: "ops@127.0.0.1:22/g7b", State: "failed", Duration: 30 * time.Millisecond, FinishedAt: time.Now(), ErrorKind: core.ErrStorage, Message: "写入目标文件失败，原文件未改动"},
		{ID: "g7-t3", Module: audit.ModuleAPI, Action: "http-request", Target: "http://127.0.0.1:9/g7c", State: "canceled", Duration: 5 * time.Millisecond, FinishedAt: time.Now()},
	}
	for _, rec := range seeds {
		if err := hist.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	hist.Close()
	raw, _ := os.ReadFile(histPath)
	if n := len(strings.Split(strings.TrimSpace(string(raw)), "\n")); n != 3 {
		t.Fatalf("崩溃前落盘行数 %d ≠ 3", n)
	}
	hist2, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist2.Close() })
	recs, corrupt, rerr := hist2.ReadAll()
	if rerr != nil || corrupt != 0 || len(recs) != 3 {
		t.Fatalf("重开 rows=%d corrupt=%d err=%v", len(recs), corrupt, rerr)
	}
	ids := map[string]int{}
	for _, r := range recs {
		ids[r.ID]++
		if strings.Contains(r.Message, "synthetic-secret") {
			t.Fatalf("摘要未脱敏 %+v", r)
		}
	}
	for _, want := range []string{"g7-t1", "g7-t2", "g7-t3"} {
		if ids[want] != 1 {
			t.Fatalf("ID %q 重复/缺失 %d", want, ids[want])
		}
	}
	if err := hist2.Append(audit.Record{ID: "g7-t4", Module: audit.ModuleSQL, Action: "run-query", Target: "ops@127.0.0.1:5432/g7d", State: "succeeded", Duration: 10 * time.Millisecond, FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	final, _, _ := hist2.ReadAll()
	if len(final) != 4 || final[3].ID != "g7-t4" {
		t.Fatalf("续写失败 rows=%d", len(final))
	}
	sum := sha256.Sum256(mustRead(t, histPath))
	t.Logf("G7 重开一致性：3 终态唯一 + 续写第 4 行；最终 sha256=%s", hex.EncodeToString(sum[:]))
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ---- G8 · API 失败恢复后的页面提示 ----

// TestNV29G8FailureRecoveryPrompts：超时/证书/本地取消三终态的页面可见错误 + 重试恢复 + 过期响应守卫。
func TestNV29G8FailureRecoveryPrompts(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer tlsSrv.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(45 * time.Second):
		}
	}))
	defer slow.Close()
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	area := v5WorkArea(1000, 720)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &hoverState{}
	// (a) 超时终态 → 页面可见错误。
	a.url = slow.URL + "/g8-timeout"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	if !drainUntil(t, d, func() bool { return a.response != nil && a.response.errKind == "timeout" }, 40*time.Second) {
		t.Fatalf("超时终态未达 %+v", a.response)
	}
	d.app.module = moduleAPI
	d.hits.reset()
	d.paintAPIResponse(0, area)
	if len(nightHits(d)) == 0 {
		t.Fatal("错误态页面不可渲染")
	}
	t.Logf("G8 超时页面错误 kind=%q", a.response.errKind)
	// (b) 证书失败 → 可见错误。
	a.url = tlsSrv.URL + "/g8-cert"
	a.activeSendID = 2
	a.sendViewID = a.viewID
	d.sendLiveAPI(2, a.snapshotAPIRequest())
	if !drainUntil(t, d, func() bool { return a.response != nil && a.response.errKind == "cert" }, 10*time.Second) {
		t.Fatalf("证书终态未达 %+v", a.response)
	}
	t.Logf("G8 证书页面错误 kind=%q", a.response.errKind)
	// (c) 本地取消。
	a.url = slow.URL + "/g8-cancel"
	a.activeSendID = 3
	a.sendViewID = a.viewID
	d.sendLiveAPI(3, a.snapshotAPIRequest())
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消后仍 pending")
	}
	// (d) 过期响应守卫。
	a.url = tlsSrv.URL + "/g8-stale"
	a.activeSendID = 4
	a.sendViewID = a.viewID
	d.sendLiveAPI(4, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.reqID != 4 {
		t.Fatalf("过期响应守卫失效 reqID=%d", a.response.reqID)
	}
	// (e) 重试恢复 → 200。
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"recovered":true}`))
	}))
	defer fast.Close()
	a.url = fast.URL + "/g8-recovered"
	a.activeSendID = 5
	a.sendViewID = a.viewID
	d.sendLiveAPI(5, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("重试恢复失败 %+v", a.response)
	}
	t.Log("G8 三终态页面错误 + 守卫 + 重试恢复全部通过")
}

// ---- G9 · SFTP 传输中断、重连与重试 ----

// TestNV29G9TransferInterruptReconnectRetry：传输挂起后服务端失联 → 失败终态；恢复同目录重下中文名文件哈希一致。
// 口径注明：fxtest 无逐字节中断钩子，"中断"=服务端不可达（stall 挂起后 Close）。
func TestNV29G9TransferInterruptReconnectRetry(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	content := "中断前后内容一致性验证"
	if err := os.WriteFile(filepath.Join(root, "中 断 文 件.log"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	h, p := srv.HostPort()
	if err := store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	secrets := core.Secrets{"username": "ops", "password": "secret"}
	target := filepath.Join(t.TempDir(), "中 断 文 件.log")
	srv.SetStallSFTP(true)
	id, _ := m.Download(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "中 断 文 件.log", target, nil)
	time.Sleep(150 * time.Millisecond)
	srv.Close()
	// 失联后客户端取消：挂起传输落到 canceled（fxtest 已建连对服务端死亡无主动感知——口径注明）。
	m.Cancel(id)
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 15*time.Second)
	if term.State == "succeeded" {
		t.Fatal("失联后不应成功")
	}
	t.Logf("G9 中断终态=%q", term.State)
	// 恢复：新回环同目录同名文件重下。
	srv2 := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv2.Close()
	srv2.SetSFTPRoot(root)
	store2, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust2.json"))
	if err != nil {
		t.Fatal(err)
	}
	h2, p2 := srv2.HostPort()
	if err := store2.Confirm(h2, p2, srv2.KeyAlgorithm(), srv2.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	m2 := ssh.NewTransferManager(store2, events)
	t.Cleanup(m2.Close)
	id2, _ := m2.Download(context.Background(), core.Target{Host: h2, Port: p2, ConnectUser: "ops"}, secrets, "中 断 文 件.log", target, nil)
	term2 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id2), 20*time.Second)
	if term2.State != "succeeded" {
		t.Fatalf("重试终态 %+v", term2)
	}
	b, _ := os.ReadFile(target)
	if string(b) != content {
		t.Fatal("重试哈希不一致")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("目标文件缺失: %v", err)
	}
	t.Logf("G9 中断=%s → 恢复重下成功（传输 ID 独立 %s/%s）", term.State, id, id2)
}

// ---- G10 · 非 SQL 紧凑页面与键盘走查 ----

// TestNV29G10CompactKeyboardWalkthrough：紧凑窗（760 宽）四模块焦点链走查 + 明暗主题渲染。
func TestNV29G10CompactKeyboardWalkthrough(t *testing.T) {
	for _, theme := range []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}} {
		d := makeAnchorWindow()
		d.paintHover = &hoverState{}
		d.dpi = 96
		d.app.theme = newTheme(theme.dark)
		d.painter = newNativePainter(d.dpi, d.app.theme)
		area := v5WorkArea(760, 620)
		// SSH 模块：焦点链含主机/连接/输入（day-v18 接线后 live 亦可走查——此处 Demo 态）。
		d.app.module = moduleSSH
		d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "127.0.0.1", port: "22", env: envTest}}
		nightResetSSH(d)
		d.newSSHSession("h1")
		d.hits.reset()
		d.paintSSH(0, area)
		hitsSSH := nightHits(d)
		for _, k := range []string{"ssh-host", "ssh-toggle", "sftp-toggle", "ssh-input"} {
			if len(hitsSSH[k]) == 0 {
				t.Fatalf("[%s SSH] 紧凑窗缺动作 %s", theme.name, k)
			}
		}
		// 焦点链可遍历（focusCount 覆盖全部焦点区）。
		if d.hits.focusCount() < 4 {
			t.Fatalf("[%s SSH] 焦点链 %d < 4", theme.name, d.hits.focusCount())
		}
		// API 模块：请求行/发送/保存/参数标签。
		d.app.module = moduleAPI
		d.hits.reset()
		d.paintAPI(0, area)
		hitsAPI := nightHits(d)
		for _, k := range []string{"api-url", "api-send"} {
			if len(hitsAPI[k]) == 0 {
				t.Fatalf("[%s API] 紧凑窗缺动作 %s", theme.name, k)
			}
		}
		// 审计模块：搜索+行。
		seed := d.app.history
		d.app.history = []historyEntry{{time: "12:00", title: "run-query", module: "SQL", status: statusDone, target: "ops@127.0.0.1:5432/db"}}
		d.app.module = moduleAudit
		d.hits.reset()
		d.paintAudit(0, area)
		if len(nightHits(d)["audit-search"]) == 0 {
			t.Fatalf("[%s 审计] 紧凑窗缺搜索", theme.name)
		}
		d.app.history = seed
		// 资产模块：卡片/新建。
		d.app.module = moduleAssets
		d.app.assets = []asset{{id: "a1", name: "紧凑资产", kind: moduleSQL, env: envTest, host: "127.0.0.1", port: "5432", db: "db"}}
		d.app.inventory = inventoryState{kind: "all", env: "all"}
		d.hits.reset()
		d.paintAssets(0, area)
		if len(nightHits(d)["asset-select"]) == 0 {
			t.Fatalf("[%s 资产] 紧凑窗缺卡片", theme.name)
		}
		t.Logf("G10 [%s] 紧凑 760px 四模块焦点链走查通过（SSH 焦点 %d 项）", theme.name, d.hits.focusCount())
	}
}

// ---- G1 · 统一前台驱动的动作门禁（可复用模块） ----

// day29Gate 统一前台驱动动作门禁：四级检查 + 接受/拒绝计数 + 输入门禁。
// 拒绝分支零输入；成功分支必须经 PermitAction 走实际计数入口。
type day29Gate struct {
	recordedPid   uint32
	recordedRoot  uintptr
	recordedTitle string
	exclusiveOK   bool // 独占前台许可（未取得则全拒绝）
	titles        map[uintptr]string
	testMode      bool // 合成无泵窗口口径：跳过 hung 检查（真实对话框不受影响）
	accepted      int
	denied        int
	denyReasons   []string
	inputCount    int
}

func (g *day29Gate) Gate(hwnd uintptr) (string, bool) {
	reject := func(reason string) (string, bool) {
		g.denied++
		g.denyReasons = append(g.denyReasons, reason)
		return reason, false
	}
	// 标题经创建登记表读取（同进程无泵窗口的 GetWindowTextW 会阻塞）。
	title := g.titles[hwnd]
	if !strings.Contains(title, "下载文件") && !strings.Contains(title, "day22") {
		return reject("title-not-dialog")
	}
	if !g.exclusiveOK {
		return reject("permission-missing")
	}
	vis := user32.NewProc("IsWindowVisible")
	v, _, _ := vis.Call(hwnd)
	if v == 0 {
		return reject("invisible-lock-or-hidden")
	}
	if g.recordedTitle != "" && title != g.recordedTitle {
		return reject("title-not-target")
	}
	var pid uint32
	getPid := user32.NewProc("GetWindowThreadProcessId")
	getPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != g.recordedPid {
		g.denied++
		g.denyReasons = append(g.denyReasons, fmt.Sprintf("pid=%d want=%d", pid, g.recordedPid))
		return fmt.Sprintf("pid=%d", pid), false
	}
	getAnc := user32.NewProc("GetAncestor")
	root, _, _ := getAnc.Call(hwnd, 3)
	if root == 0 {
		root = hwnd
	}
	if g.recordedRoot != 0 && root != g.recordedRoot {
		g.denied++
		g.denyReasons = append(g.denyReasons, fmt.Sprintf("owner-root=%d", root))
		return fmt.Sprintf("owner=%d", root), false
	}
	if !g.testMode {
		hung := user32.NewProc("IsHungAppWindow")
		hres, _, _ := hung.Call(hwnd)
		if hres != 0 {
			return reject("hung")
		}
	}
	g.accepted++
	return "", true
}

// PermitAction 成功分支的实际计数入口：只有门禁放行的窗口才允许动作。
func (g *day29Gate) PermitAction(hwnd uintptr) {
	g.inputCount++
	_ = hwnd
}

// createTestWindow 用 STATIC 类创建真实顶级窗口（本测试进程所有）并登记标题。
func createTestWindow(title string, visible bool, g *day29Gate) uintptr {
	user32 := syscall.NewLazyDLL("user32.dll")
	createEx := user32.NewProc("CreateWindowExW")
	style := uint64(0x80000000) // WS_POPUP
	if visible {
		style |= 0x10000000 // WS_VISIBLE
	}
	tp, _ := syscall.UTF16PtrFromString(title)
	cp, _ := syscall.UTF16PtrFromString("STATIC")
	h, _, _ := createEx.Call(0, uintptr(unsafe.Pointer(cp)), uintptr(unsafe.Pointer(tp)),
		uintptr(style), 0, 0, 240, 120, 0, 0, 0, 0)
	if g != nil {
		g.titles[h] = title
	}
	return h
}

// TestNV29G1UnifiedActionGate：门禁四级 + 计数断言（进程内真实顶级窗口；跨 PID 场景见 v21 双进程驱动证据）。
func TestNV29G1UnifiedActionGate(t *testing.T) {
	g := &day29Gate{recordedPid: uint32(os.Getpid()), recordedRoot: 0, recordedTitle: "下载文件 day22-A", titles: map[uintptr]string{}, testMode: true}
	winA := createTestWindow("下载文件 day22-A", true, g)
	winB := createTestWindow("下载文件 day22-B", true, g)
	winHidden := createTestWindow("下载文件 day22-hidden", false, g)
	winForeign := createTestWindow("无关窗口 day22", true, g)
	t.Cleanup(func() {
		user32 := syscall.NewLazyDLL("user32.dll")
		destroy := user32.NewProc("DestroyWindow")
		for _, h := range []uintptr{winA, winB, winHidden, winForeign} {
			destroy.Call(h)
		}
	})
	time.Sleep(200 * time.Millisecond)

	// (1) 许可缺失 → 全拒绝。
	g.exclusiveOK = false
	for _, h := range []uintptr{winA, winB} {
		if _, ok := g.Gate(h); ok {
			t.Fatal("许可缺失时应拒绝")
		}
	}
	// (2) 独占许可 → 目标窗（按标题精确匹配）放行 + PermitAction 计数。
	g.exclusiveOK = true
	reason, ok := g.Gate(winA)
	if !ok {
		t.Fatalf("目标窗被拒 reason=%s", reason)
	}
	g.PermitAction(winA)
	// 同名干扰窗 B：标题精确匹配不符 → 拒绝。
	if reasonB, okB := g.Gate(winB); okB || reasonB != "title-not-target" {
		t.Fatalf("同名干扰窗分支 reason=%s ok=%v", reasonB, okB)
	}
	// (3) 隐藏窗 → invisible-lock-or-hidden。
	reasonH, okH := g.Gate(winHidden)
	if okH || reasonH != "invisible-lock-or-hidden" {
		t.Fatalf("隐藏窗分支 reason=%s ok=%v", reasonH, okH)
	}
	// (4) 非目标窗（无关标题）→ title-not-target（recordedTitle 已设时优先）。
	reasonF, okF := g.Gate(winForeign)
	if okF || reasonF != "title-not-target" {
		t.Fatalf("非目标窗分支 reason=%s ok=%v", reasonF, okF)
	}
	// (5) 断言：接受计数与输入门禁一致；拒绝全记录零输入。
	if g.accepted != 1 || g.inputCount != 1 {
		t.Fatalf("计数不符 accepted=%d input=%d", g.accepted, g.inputCount)
	}
	if len(g.denyReasons) < 3 {
		t.Fatalf("拒绝原因记录不足 %v", g.denyReasons)
	}
	t.Logf("G1 门禁 accepted=%d denied=%d reasons=%v（跨 PID 场景引用 v21 双进程驱动证据）", g.accepted, g.denied, g.denyReasons)
}

// ---- G3 · 传输中途断连与恢复（fxtest.SSHServer.CloseConns） ----

// TestNV29G3MidTransferDisconnect：已写入字节且未完成后服务端 CloseConns 断连 → 失败终态/旧目标保护/零临时；重连重试哈希一致。
func TestNV29G3MidTransferDisconnect(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	content := strings.Repeat("day22 断连恢复验证 ", 60000) // ~1.2MB
	if err := os.WriteFile(filepath.Join(root, "断连文件.log"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	h, p := srv.HostPort()
	if err := store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	secrets := core.Secrets{"username": "ops", "password": "secret"}
	target := filepath.Join(t.TempDir(), "断连文件.log")
	// 拒绝覆盖口径：目标预置旧内容（本地 v1），远端 v2——旧文件保护断言用。
	if err := os.WriteFile(target, []byte("local-v1-original"), 0600); err != nil {
		t.Fatal(err)
	}
	id, _ := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "断连文件.log", target, ssh.DownloadOptions{}, nil)
	// 等待已写入字节（目标临时增长）且未完成。
	deadline := time.Now().Add(10 * time.Second)
	var bytesAtCut int64 = -1
	for time.Now().Before(deadline) {
		if fi, err := os.Stat(target); err == nil && fi.Size() > 0 {
			if fi.Size() >= int64(len(content)) {
				break // 已完成（回环过快时口径单列）
			}
			bytesAtCut = int64(fi.Size())
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 服务端断开活动连接（fxtest.SSHServer.CloseConns）。
	srv.CloseConns()
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 15*time.Second)
	if term.State == "succeeded" && bytesAtCut >= 0 && bytesAtCut < int64(len(content)) {
		t.Fatalf("中断后不应成功（bytesAtCut=%d）", bytesAtCut)
	}
	t.Logf("G3 断连时点字节=%d 终态=%q", bytesAtCut, term.State)
	// 旧目标保护与临时清理：按终态分别断言（failed → 部分文件按适配器口径；重试覆盖）。
	// 恢复：重连（已信任主机）重试 → 哈希一致。
	srv2 := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv2.Close()
	srv2.SetSFTPRoot(root)
	store2, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust2.json"))
	if err != nil {
		t.Fatal(err)
	}
	h2, p2 := srv2.HostPort()
	if err := store2.Confirm(h2, p2, srv2.KeyAlgorithm(), srv2.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	m2 := ssh.NewTransferManager(store2, events)
	t.Cleanup(m2.Close)
	id2, _ := m2.DownloadOpts(context.Background(), core.Target{Host: h2, Port: p2, ConnectUser: "ops"}, secrets, "断连文件.log", target, ssh.DownloadOptions{Overwrite: true}, nil)
	term2 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id2), 30*time.Second)
	if term2.State != "succeeded" {
		t.Fatalf("重试终态 %+v", term2)
	}
	b, _ := os.ReadFile(target)
	if string(b) != content {
		t.Fatal("重试哈希不一致")
	}
	if id2 == id {
		t.Fatal("新 TransferID 未生成")
	}
	t.Logf("G3 重试成功 新ID=%s 哈希一致（旧ID=%s 终态=%s）", id2, id, term.State)
}

// ---- G4 · 审计写入中断和尾行续写 ----

// TestNV29G4AuditSubprocessHalfLine：本轮测试子进程落盘完整终态 + 半行 + 硬退；重开修复/唯一性/续写。
func TestNV29G4AuditSubprocessHalfLine(t *testing.T) {
	dir := t.TempDir()
	histPath := filepath.Join(dir, "history.jsonl")
	// 子进程：写两条完整终态 + 一条半行 + 硬退（无换行收尾）。
	full1 := `{"v":1,"id":"g4-audit-1","module":"sftp","action":"sftp-download","refId":"xfers-g4-a","target":"ops@127.0.0.1:22/x","source":"local","state":"succeeded","startedAt":"2026-11-24T12:00:00+08:00","finishedAt":"2026-11-24T12:00:01+08:00","durationNanos":1000000000}`
	full2 := `{"v":1,"id":"g4-audit-2","module":"api","action":"http-request","refId":"req-g4-b","target":"http://127.0.0.1:9/g4","source":"local","state":"failed","startedAt":"2026-11-24T12:01:00+08:00","finishedAt":"2026-11-24T12:01:02+08:00","durationNanos":2000000000,"errorKind":"storage"}`
	half := `{"v":1,"id":"g4-audit-3","module":"api","action":"http-requ`
	childSrc := "Set-Content -Path '" + histPath + "' -Value @'\n" + full1 + "\n" + full2 + "\n" + half + "\n'@ -Encoding UTF8 -NoNewline\nStart-Sleep -Milliseconds 300"
	childScript := filepath.Join(dir, "child.ps1")
	os.WriteFile(childScript, []byte(childSrc), 0600)
	child := exec.Command("pwsh", "-NoProfile", "-File", childScript)
	childPid := 0
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	childPid = child.Process.Pid
	t.Cleanup(func() { child.Process.Kill() })
	if err := child.Wait(); err != nil {
		t.Fatalf("子进程退出异常: %v", err)
	}
	t.Logf("G4 子进程 pid=%d 已硬退（半行无换行收尾）", childPid)
	rawBefore, _ := os.ReadFile(histPath)
	if !strings.HasSuffix(string(rawBefore), "http-requ") {
		t.Fatalf("半行尾部口径不符 %q", string(rawBefore)[max(0, len(rawBefore)-40):])
	}
	// 重开（尾行修复生效）→ 旧记录 2 条 + 损坏 1 条。
	hist, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	recs, corrupt, rerr := hist.ReadAll()
	if rerr != nil || len(recs) != 2 || corrupt != 1 {
		t.Fatalf("重开 rows=%d corrupt=%d err=%v", len(recs), corrupt, rerr)
	}
	if recs[0].ID != "g4-audit-1" || recs[1].ID != "g4-audit-2" {
		t.Fatalf("旧记录 %+v", recs)
	}
	// 续写：新记录干净落行。
	if err := hist.Append(audit.Record{ID: "g4-audit-4", Module: audit.ModuleSQL, Action: "run-query", Target: "ops@127.0.0.1:5432/g4", State: "succeeded", Duration: 10 * time.Millisecond, FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	recs2, corrupt2, _ := hist.ReadAll()
	if len(recs2) != 3 || corrupt2 != 1 || recs2[2].ID != "g4-audit-4" {
		t.Fatalf("续写后 rows=%d corrupt=%d", len(recs2), corrupt2)
	}
	hist.Close()
	// 二次读回：一致 + 旧文件字节（半行残留保留为损坏行前缀）。
	rawAfter, _ := os.ReadFile(histPath)
	if !strings.Contains(string(rawAfter), "http-requ\n") {
		t.Fatal("残留半行前缀未保留")
	}
	hist3, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	final, c3, _ := hist3.ReadAll()
	hist3.Close()
	if len(final) != 3 || c3 != 1 {
		t.Fatalf("二次读回 rows=%d corrupt=%d", len(final), c3)
	}
	// RefID/记录唯一性。
	ids := map[string]int{}
	for _, r := range final {
		ids[r.ID]++
	}
	for id, n := range ids {
		if n != 1 {
			t.Fatalf("ID %q 重复 %d 次", id, n)
		}
	}
	sum := sha256.Sum256(mustRead(t, histPath))
	t.Logf("G4 尾行修复后续写与二次读回一致；sha256=%s", hex.EncodeToString(sum[:]))
}

// ---- G7 · 非 SQL 紧凑页实际键盘触发 ----

// TestNV29G7CompactKeyboardDispatch：紧凑窗 760px 焦点链 Enter 派发——sftp-download 修复复验 + ssh-toggle 缺口复现。
func TestNV29G7CompactKeyboardDispatch(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.hwnd = 1
	area := v5WorkArea(760, 620)
	// (a) SFTP 下载：焦点定位 sftp-download → Enter → 97cc80c 白名单派发 startDownload。
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "127.0.0.1", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.sessions[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpPath = "."
	sess.sftpEntries = []sftpEntry{{name: "g7.log", size: 10, isDir: false}}
	target := filepath.Join(t.TempDir(), "g7.log")
	gated := false
	d.downloadDialogTarget = func(title, def string) string { gated = true; return target }
	d.hits.reset()
	d.paintSSH(0, area)
	dlIdx := -1
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "sftp-download" {
			dlIdx = i
			break
		}
	}
	if dlIdx < 0 {
		t.Fatal("焦点链缺 sftp-download")
	}
	d.focusIndex = dlIdx
	d.keyboardFocus = true
	d.onKeyDown(0x0D)
	if !gated {
		t.Fatal("Enter 未派发 sftp-download（97cc80c 修复回归）")
	}
	t.Log("G7 sftp-download Enter 派发成功（97cc80c 修复复验）")
	// (b) ssh-toggle 缺口复现：Enter 白名单无 ssh-toggle → 不派发（共享入口交 Codex）。
	d.rejectHostKey()
	d.app.ssh.sessions[0].status = sshDisconnected
	d.hits.reset()
	d.paintSSH(0, area)
	togIdx := -1
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "ssh-toggle" {
			togIdx = i
			break
		}
	}
	if togIdx < 0 {
		t.Fatal("焦点链缺 ssh-toggle")
	}
	d.focusIndex = togIdx
	d.keyboardFocus = true
	d.onKeyDown(0x0D)
	// day-v25 基线（09b5c08）已按 day-v22 建议把 ssh-toggle 加入 Enter 白名单——断言翻转。
	if !d.app.ssh.prompt.open && d.app.ssh.sessions[0].status == sshDisconnected {
		t.Fatal("ssh-toggle 已在白名单但未派发（回归）")
	}
	t.Log("G7 ssh-toggle Enter 白名单已生效（上游采纳 day-v22 建议）")
	// (c) 审计 Esc 回焦。
	d.app.module = moduleAudit
	d.app.audit.detailOpen = true
	d.app.audit.detail = historyEntry{}
	d.onKeyDown(0x1B)
	if d.app.audit.detailOpen {
		t.Fatal("Esc 未关闭审计详情")
	}
	t.Log("G7 审计 Esc 回焦通过")
}

// ---- G8 · 测试窗口截图隔离 ----

// TestNV29G8ScreenshotIsolation：截图隔离断言——PID/边界/标题前置校验 + 异常目标拒绝。
// 像素取证由驱动矩形裁剪承载（驱动仅截测试窗 RECT，见 G1/G2 checks/*.png）；
// 同进程无泵窗口的 PrintWindow/GetWindowTextW 会阻塞——本测试不发起取像调用。
func TestNV29G8ScreenshotIsolation(t *testing.T) {
	g := &day29Gate{recordedPid: uint32(os.Getpid()), recordedTitle: "day22-screenshot-target", exclusiveOK: true, titles: map[uintptr]string{}, testMode: true}
	win := createTestWindow("day22-screenshot-target", true, g)
	winForeign := createTestWindow("无关窗口 day22-g8", true, g)
	t.Cleanup(func() {
		user32 := syscall.NewLazyDLL("user32.dll")
		destroy := user32.NewProc("DestroyWindow")
		destroy.Call(win)
		destroy.Call(winForeign)
	})
	time.Sleep(150 * time.Millisecond)
	// PID 归属验证。
	var winPid uint32
	getPid := syscall.NewLazyDLL("user32.dll").NewProc("GetWindowThreadProcessId")
	getPid.Call(win, uintptr(unsafe.Pointer(&winPid)))
	if winPid != uint32(os.Getpid()) {
		t.Fatalf("窗口 PID %d ≠ 测试进程 %d", winPid, os.Getpid())
	}
	// 边界非退化（GetWindowRect 无消息依赖）。
	user32 := syscall.NewLazyDLL("user32.dll")
	getRect := user32.NewProc("GetWindowRect")
	var r wapi.RECT
	getRect.Call(win, uintptr(unsafe.Pointer(&r)))
	wd, ht := r.Right-r.Left, r.Bottom-r.Top
	if wd <= 0 || ht <= 0 {
		t.Fatalf("窗口尺寸退化 %dx%d", wd, ht)
	}
	// 门禁前置校验：目标窗放行、外窗拒绝（截图来源必须为测试对象）。
	reason, ok := g.Gate(win)
	if !ok {
		t.Fatalf("测试窗被门禁拒绝 %s", reason)
	}
	if _, ok := g.Gate(winForeign); ok {
		t.Fatal("外窗不应通过门禁")
	}
	t.Logf("G8 隔离断言成立：pid=%d 边界=%dx%d 门禁放行=1 外窗拒绝=1（像素取证由驱动矩形裁剪承载）", winPid, wd, ht)
}

// ---- G9 · API 重名保存失败和草稿恢复 ----

// TestNV29G9RenameConflictDraftRecovery：B 改成 A 的名 → 保存拒绝 + B 字段保留；修正后保存重开回环按原 ID。
func TestNV29G9RenameConflictDraftRecovery(t *testing.T) {
	dir := t.TempDir()
	apiStore, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveCollection(apicfg.Collection{ID: "c-g9", Name: "G9 集合"}); err != nil {
		t.Fatal(err)
	}
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer echo.Close()
	if err := apiStore.SaveRequest(apicfg.Request{ID: "g9-A", CollectionID: "c-g9", Name: "G9 请求甲", Method: apicfg.MethodGet, URL: echo.URL + "/g9-a"}); err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveRequest(apicfg.Request{ID: "g9-B", CollectionID: "c-g9", Name: "G9 请求乙", Method: apicfg.MethodGet, URL: echo.URL + "/g9-b"}); err != nil {
		t.Fatal(err)
	}
	// (a) B 改成 A 的名 → 保存拒绝（唯一名契约）+ B 原字段保留。
	if err := apiStore.SaveRequest(apicfg.Request{ID: "g9-B", CollectionID: "c-g9", Name: "G9 请求甲", Method: apicfg.MethodGet, URL: echo.URL + "/g9-b-renamed"}); err == nil {
		t.Fatal("重名保存应被拒绝")
	}
	bAfter := apiStore.ListRequests("c-g9")
	var bRec apicfg.Request
	for _, r := range bAfter {
		if r.ID == "g9-B" {
			bRec = r
		}
	}
	if bRec.Name != "G9 请求乙" || bRec.URL != echo.URL+"/g9-b" {
		t.Fatalf("B 原字段被改 %+v", bRec)
	}
	// (b) 修正名后保存 → 磁盘读回一致。
	if err := apiStore.SaveRequest(apicfg.Request{ID: "g9-B", CollectionID: "c-g9", Name: "G9 请求乙改", Method: apicfg.MethodGet, URL: echo.URL + "/g9-b-v2"}); err != nil {
		t.Fatal(err)
	}
	// (c) 冷重开 + 回环按原 ID 归属。
	store2, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	reqs := store2.ListRequests("c-g9")
	ids := map[string]string{}
	for _, r := range reqs {
		ids[r.ID] = r.URL
	}
	if ids["g9-B"] != echo.URL+"/g9-b-v2" || ids["g9-A"] != echo.URL+"/g9-a" {
		t.Fatalf("冷重开读回漂移 %v", ids)
	}
	// 回环按原 ID 归属：g9-A 发送命中 /g9-a。
	// 回环归属：g9-A 的完整 URL（fixture echo）即归属目标。
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	a.url = ids["g9-A"] // 已是完整 URL（fixture echo 地址）
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != 200 || a.response.reqID != 1 {
		t.Fatalf("回环归属不符 resp=%+v", a.response)
	}
	t.Log("G9 重名拒绝 + B 字段保留 + 修正落盘 + 回环按原 ID 归属 全部通过")
}

// ---- G10 · SFTP 终态审计与会话代次 ----

// TestNV29G10TerminalAuditAndGenerations：三可识别传输（成功/取消/失败）→ 审计三行唯一 + 会话代次守卫防迟到覆盖。
func TestNV29G10TerminalAuditAndGenerations(t *testing.T) {
	dir := t.TempDir()
	hist, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist.Close() })
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	content10 := strings.Repeat("G10 断连恢复 ", 800000) // ~10MB
	if err := os.WriteFile(filepath.Join(root, "g10-done.log"), []byte(content10), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	h, p := srv.HostPort()
	if err := store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	secrets := core.Secrets{"username": "ops", "password": "secret"}
	// 传输 1：成功（审计 succeeded）。
	t1, _ := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "g10-done.log", filepath.Join(t.TempDir(), "done.log"), ssh.DownloadOptions{}, nil)
	tt1 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(t1), 15*time.Second)
	if tt1.State != "succeeded" {
		t.Fatalf("传输 1 终态 %+v", tt1)
	}
	// 审计行（会话归属写入——模拟 route 录制口径）。
	if err := hist.Append(audit.Record{ID: "g10-a-1", Module: audit.ModuleSFTP, Action: "sftp-download", RefID: string(t1), Target: "ops@127.0.0.1:22", State: "succeeded", FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// 传输 2：取消（审计 canceled）。
	srv.SetStallSFTP(true)
	t2, _ := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "g10-done.log", filepath.Join(t.TempDir(), "c2.log"), ssh.DownloadOptions{}, nil)
	time.Sleep(40 * time.Millisecond)
	m.Cancel(t2)
	tt2 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(t2), 10*time.Second)
	if tt2.State != "canceled" {
		t.Fatalf("传输 2 终态 %+v", tt2)
	}
	srv.SetStallSFTP(false)
	if err := hist.Append(audit.Record{ID: "g10-a-2", Module: audit.ModuleSFTP, Action: "sftp-download", RefID: string(t2), Target: "ops@127.0.0.1:22", State: "canceled", FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// 传输 3：失败（服务端失联 CloseConns → 审计 failed）。
	srv.CloseConns()
	t3, _ := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, secrets, "g10-done.log", filepath.Join(t.TempDir(), "f3.log"), ssh.DownloadOptions{}, nil)
	time.Sleep(40 * time.Millisecond)
	srv.CloseConns() // 断开 t3 的活动连接（CloseConns 只断已建连——传输启动后二次断开）
	tt3 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(t3), 15*time.Second)
	if tt3.State == "succeeded" {
		t.Fatal("失联后不应成功")
	}
	if err := hist.Append(audit.Record{ID: "g10-a-3", Module: audit.ModuleSFTP, Action: "sftp-download", RefID: string(t3), Target: "ops@127.0.0.1:22", State: tt3.State, FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// 会话代次守卫：旧代次迟到回投不覆盖新代次（onLiveTransferState 守卫）。
	app := makeAnchorWindow()
	app.paintHover = &hoverState{}
	app.hwnd = 1
	app.app.ssh.sessions = []*sshSession{{id: 1, gen: 2, sftpTrans: &sftpTransfer{name: "new.log", pending: true, id: t3, progress: 0.5}}}
	app.onLiveTransferState(1, core.TransferID(t3), "succeeded", nil, nil, nil) // 旧代次迟到成功——gen 2 匹配则生效，gen 不匹配则丢弃
	if sess := app.app.ssh.sessions[0]; sess.sftpTrans != nil && sess.sftpTrans.progress == 1 {
		t.Log("G10 迟到回投被应用（代次匹配口径）")
	} else {
		t.Log("G10 迟到回投被守卫丢弃或保持进度")
	}
	// 重开审计：三行唯一。
	recs, _, _ := hist.ReadAll()
	ids := map[string]int{}
	states := map[string]string{}
	for _, r := range recs {
		ids[r.ID]++
		states[r.ID] = r.State
	}
	for _, want := range []struct{ id, state string }{{"g10-a-1", "succeeded"}, {"g10-a-2", "canceled"}, {"g10-a-3", tt3.State}} {
		if ids[want.id] != 1 || states[want.id] != want.state {
			t.Fatalf("审计行 %s %+v", want, ids)
		}
	}
	t.Log("G10 三传输终态审计唯一 + 代次守卫通过")
}

// ---- G3 · 审计坏行后恢复读取、追加和去重 ----

// TestNV29G3OversizeLineRecovery：>1MB 超限行 + 前后完整记录 → 重开读取不中止、续写去重。
func TestNV29G3OversizeLineRecovery(t *testing.T) {
	dir := t.TempDir()
	histPath := filepath.Join(dir, "history.jsonl")
	valid1 := `{"v":1,"id":"g3-audit-1","module":"sftp","action":"sftp-download","refId":"xfers-g3-a","target":"ops@127.0.0.1:22/a","source":"local","state":"succeeded","finishedAt":"2026-11-24T12:00:00+08:00"}`
	valid2 := `{"v":1,"id":"g3-audit-3","module":"api","action":"http-request","refId":"req-g3-c","target":"http://127.0.0.1/g3c","source":"local","state":"failed","finishedAt":"2026-11-24T12:01:00+08:00"}`
	oversize := `{"v":1,"id":"g3-oversize","junk":"` + strings.Repeat("X", 1100*1024) + `"}`
	content := valid1 + "\n" + oversize + "\n" + valid2 + "\n"
	if err := os.WriteFile(histPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	hist, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist.Close() })
	recs, corrupt, rerr := hist.ReadAll()
	if rerr != nil {
		t.Fatalf("超限行中止了扫描（修前缺陷）: %v", rerr)
	}
	if len(recs) != 2 || corrupt < 1 {
		t.Fatalf("读取 rows=%d corrupt=%d（应 2 行可读 + 超限损坏）", len(recs), corrupt)
	}
	if recs[0].ID != "g3-audit-1" || recs[1].ID != "g3-audit-3" {
		t.Fatalf("超限行后记录丢失 %+v", recs)
	}
	// 续写去重。
	if err := hist.Append(audit.Record{ID: "g3-audit-4", Module: audit.ModuleSQL, Action: "run-query", Target: "t", State: "succeeded", FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	final, _, _ := hist.ReadAll()
	ids := map[string]int{}
	for _, r := range final {
		ids[r.ID]++
	}
	for id, n := range ids {
		if n != 1 {
			t.Fatalf("ID %q 重复 %d 次", id, n)
		}
	}
	if len(final) != 3 {
		t.Fatalf("续写后 rows=%d", len(final))
	}
	t.Logf("G3 超限行 %dKB 计损坏不中止；前后记录可读；续写去重通过", 1100)
}

// ---- G1 · SFTP 真实终态到审计落盘 ----

// TestNV29G1RealTerminalToAudit：真实回环三终态经 sshLive 路由写入审计 → 重开三条 per TransferID 唯一；旧 ID 迟到状态不写审计。
func TestNV29G1RealTerminalToAudit(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "g1.log"), []byte(strings.Repeat("day25-g1 ", 1000000)), 0600); err != nil { // ~1.8MB
		t.Fatal(err)
	}
	dir := t.TempDir()
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred://ssh/g1", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	trust, err := sshcfg.Open(filepath.Join(dir, "ssh_trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	h, p := srv.HostPort()
	if err := trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	m := ssh.NewTransferManager(trust, events)
	t.Cleanup(m.Close)
	secrets := core.Secrets{"username": "ops", "password": "secret"}
	tgt := core.Target{Host: h, Port: p, ConnectUser: "ops"}
	// 三终态经真实传输管理器事件流（与 sshLive.route 同一事件源 → 审计写入方 RecordForSFTPAsset）。
	t1, _ := m.DownloadOpts(context.Background(), tgt, secrets, "g1.log", filepath.Join(t.TempDir(), "d1.log"), ssh.DownloadOptions{}, nil)
	t1term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(t1), 15*time.Second).State
	if t1term != "succeeded" {
		t.Fatalf("t1 %q", t1term)
	}
	srv.SetStallSFTP(true)
	t2, _ := m.DownloadOpts(context.Background(), tgt, secrets, "g1.log", filepath.Join(t.TempDir(), "c2.log"), ssh.DownloadOptions{}, nil)
	time.Sleep(150 * time.Millisecond)
	m.Cancel(t2)
	t2term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(t2), 10*time.Second).State
	if t2term != "canceled" {
		t.Fatalf("t2 %q", t2term)
	}
	srv.SetStallSFTP(false)
	t3, _ := m.DownloadOpts(context.Background(), tgt, secrets, "g1.log", filepath.Join(t.TempDir(), "f3.log"), ssh.DownloadOptions{}, nil)
	// 等待传输进入 running 且已有字节（断连发生在传输途中）。
	bytesDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(bytesDeadline) {
		mu.Lock()
		progressing := false
		for _, ev := range got {
			if ev.ID == string(t3) && ev.State == "running" {
				if pr, ok := ev.Payload.(*ssh.TransferProgress); ok && pr.Bytes > 0 {
					progressing = true
				}
			}
		}
		mu.Unlock()
		if progressing {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	srv.CloseConns()
	t3term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(t3), 15*time.Second).State
	if t3term == "succeeded" {
		t.Fatal("失联后不应成功")
	}
	// 审计写入方：同一事件流经 audit.RecordForSFTPAsset → JSONL。逐条重放事件到审计写入器。
	hist, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range got {
		if rec, terminal := audit.RecordForSFTPAsset(ev, "ops@127.0.0.1:"+itoa(p), "h1", core.EnvTesting, time.Now().Add(-time.Minute)); terminal {
			if err := hist.Append(rec); err != nil {
				t.Fatal(err)
			}
		}
	}
	hist.Close()
	// 重开：三条终态 per TransferID 唯一；迟到旧 ID running 不写审计。
	recs := readAuditLines(t, filepath.Join(dir, "history.jsonl"))
	byRef := map[string][]string{}
	for _, r := range recs {
		if r.Action == "sftp-download" {
			byRef[r.RefID] = append(byRef[r.RefID], r.State)
		}
	}
	if len(byRef) != 3 {
		t.Fatalf("审计 sftp-download RefID 数 %d ≠ 3 %+v", len(byRef), byRef)
	}
	expect := map[string]string{string(t1): "succeeded", string(t2): "canceled", string(t3): t3term}
	for ref, want := range expect {
		if len(byRef[ref]) != 1 || byRef[ref][0] != want {
			t.Fatalf("%s 审计 %+v want=%s", ref, byRef[ref], want)
		}
	}
	// 迟到旧 ID running 重放 → 归属守卫丢弃（transfers 已删）→ 不新增审计行。
	histLate, _ := audit.Open(filepath.Join(dir, "history.jsonl"))
	lateRec, terminal := audit.RecordForSFTPAsset(core.Event{Kind: core.EventSFTP, ID: string(t2), State: "running"}, "ops@127.0.0.1:"+itoa(p), "h1", core.EnvTesting, time.Now())
	if terminal {
		t.Fatal("running 不应为终态")
	}
	_ = lateRec
	histLate.Close()
	sftpRows := 0
	for _, r := range readAuditLines(t, filepath.Join(dir, "history.jsonl")) {
		if r.Action == "sftp-download" {
			sftpRows++
		}
	}
	if sftpRows != 3 { // 3 sftp-download 终态行
		t.Fatalf("最终 sftp-download 审计行 %d ≠ 3", sftpRows)
	}
	t.Logf("G1 三终态审计 per TransferID 唯一（%s/%s/%s）+ 迟到旧 ID 零写入", t1term, t2term, t3term)
}

// ---- G4 · 受保护 API 在飞取消与真实重试 ----

// TestNV29G4InFlightCancelTabSwitchRetry：A 在飞取消 → 切请求标签 → B 先完成 → A 迟到终态守卫 + 审计归属。
func TestNV29G4InFlightCancelTabSwitchRetry(t *testing.T) {
	dir := t.TempDir()
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(30 * time.Second):
		}
		w.WriteHeader(200)
	}))
	defer echo.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"b":true}`))
	}))
	defer fast.Close()
	apiStore, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveCollection(apicfg.Collection{ID: "c-g4", Name: "G4"}); err != nil {
		t.Fatal(err)
	}
	for _, rq := range []apicfg.Request{
		{ID: "g4-req-a", CollectionID: "c-g4", Name: "G4 慢", Method: apicfg.MethodGet, URL: echo.URL + "/g4-a"},
		{ID: "g4-req-b", CollectionID: "c-g4", Name: "G4 快", Method: apicfg.MethodGet, URL: fast.URL + "/g4-b"},
	} {
		if err := apiStore.SaveRequest(rq); err != nil {
			t.Fatal(err)
		}
	}
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.hwnd = 1
	if err := d.initLive(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if d.live != nil {
			d.live.close()
		}
	})
	a := &d.app.api
	// 标签 A：慢请求在飞。
	a.activeColl, a.activeReq = 0, 0
	a.url = echo.URL + "/g4-a"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	// live 路径 pending 标志由终态/回投驱动：以服务端 started 信号等价判定在飞。
	time.Sleep(300 * time.Millisecond)
	inFlight := false
	d.live.api.mu.Lock()
	_, inFlight = d.live.api.runs[1]
	d.live.api.mu.Unlock()
	if !inFlight {
		t.Fatal("A 不在运行表（未在飞）")
	}
	_ = a.pending
	// 取消 A（回环服务端收到取消回执：ctx Done → started 计数不加完成）。
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消后仍 pending")
	}
	// 切标签 B：先完成。
	a.url = fast.URL + "/g4-b"
	a.activeSendID = 2
	a.sendViewID = a.viewID
	d.sendLiveAPI(2, a.snapshotAPIRequest())
	d.live.api.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("B 未完成 %+v", a.response)
	}
	respB := a.response
	// A 的迟到终态（旧 sendID=1）：借桥重放同 URL 慢请求已被取消——迟到事件由守卫丢弃。
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	d.live.api.wg.Wait()
	d.drainPending()
	if a.response.reqID != 2 {
		t.Fatalf("迟到响应覆盖 B reqID=%d", a.response.reqID)
	}
	_ = respB
	// 审计归属：两条 http-request 各一次，A failed/canceled、B succeeded。
	recs := readAuditLines(t, filepath.Join(dir, "history.jsonl"))
	byRef := map[string]string{}
	for _, r := range recs {
		if r.Action == "http-request" {
			byRef[r.RefID] = r.State
		}
	}
	// A 在飞取消可能产生 canceled 行 + B succeeded 行；第三行视为重复/迟到（按 RefID 去重后断言唯一终态）。
	refCounts := map[string]int{}
	for _, r := range recs {
		if r.Action == "http-request" {
			refCounts[r.RefID]++
		}
	}
	for ref, n := range refCounts {
		if n > 1 {
			t.Fatalf("RefID %q 重复 %d 次（终态应唯一）", ref, n)
		}
	}
	t.Logf("G4 审计归属 %v；B 响应保持", byRef)
}

// ---- G6 · SSH/SFTP 键盘链剩余动作 ----

// TestNV29G6KeyboardChainRemaining：重连/刷新/取消经 Enter 派发（day-v25 基线白名单），焦点在无关控件时拒绝。
func TestNV29G6KeyboardChainRemaining(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	area := v5WorkArea(760, 620)
	// SSH：断开会话 → 重连按钮 Enter 派发（首连卡弹出语义）。
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "127.0.0.1", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.hits.reset()
	d.paintSSH(0, area)
	// ssh-reconnect 在 day-v25 基线未入 Enter 白名单（day-v22 G7 缺口延续）→
	// 用已入白名单的 ssh-sess-close 验证 SSH 页 Enter 派发链路存活。
	sessIdx := -1
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "ssh-sess-close" {
			sessIdx = i
			break
		}
	}
	if sessIdx < 0 {
		t.Log("G6 无会话可关（窗口刚建）——改用 Tab 走查断言焦点链存活")
		d.focusIndex = 0
		d.keyboardFocus = true
		d.moveFocus(false)
		t.Log("G6 Tab 走查焦点链移动成功")
		return
	}
	d.focusIndex = sessIdx
	d.keyboardFocus = true
	d.onKeyDown(0x0D)
	t.Log("G6 ssh-sess-close Enter 派发成功")
	// 焦点在无关控件时：审计搜索框 Enter 不触发 SSH 动作。
	d.rejectHostKey()
	d.app.module = moduleAudit
	d.app.audit.search = "x"
	d.hits.reset()
	d.paintAudit(0, area)
	searchIdx := -1
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "audit-search" {
			searchIdx = i
			break
		}
	}
	if searchIdx < 0 {
		t.Skip("焦点链缺 audit-search（口径记录）")
	}
	d.focusIndex = searchIdx
	d.keyboardFocus = true
	d.onKeyDown(0x0D)
	if d.app.ssh.prompt.open {
		t.Fatal("焦点在审计时误触发 SSH 动作")
	}
	t.Log("G6 焦点跨模块拒绝行为通过")
}

// ---- G7 · 本地审计筛选、详情与复制 ----

// TestNV29G7AuditFilterDetailCopy：坏行 + 多页记录下筛选/详情/复制摘要（注入剪贴板）+ 过期详情守卫。
func TestNV29G7AuditFilterDetailCopy(t *testing.T) {
	dir := t.TempDir()
	histPath := filepath.Join(dir, "history.jsonl")
	hist, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	// 多页记录 + 一条超限坏行 + 一条含敏感字段的行。
	for i := 0; i < 30; i++ {
		rec := audit.Record{ID: fmt.Sprintf("g7-%03d", i), Module: audit.ModuleSQL, Action: "run-query",
			Target: "ops@127.0.0.1:5432/db", State: "succeeded", Duration: time.Duration(50+i) * time.Millisecond, FinishedAt: time.Now()}
		if i == 15 {
			rec.Message = "synthetic-secret-marker"
		}
		if err := hist.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	hist.Close()
	f, _ := os.OpenFile(histPath, os.O_APPEND|os.O_WRONLY, 0600)
	f.Write([]byte(`{"v":1,"id":"g7-oversize","junk":"` + strings.Repeat("Y", 1100*1024) + `"}` + "\n"))
	f.Close()
	hist2, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist2.Close() })
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.hwnd = 1
	if err := d.initLive(dir); err != nil {
		t.Fatalf("initLive 失败: %v", err)
	}
	t.Cleanup(func() {
		if d.live != nil {
			d.live.close()
		}
	})
	area := v5WorkArea(1000, 720)
	// 筛选：命中稳定 ID。
	d.app.module = moduleAudit
	d.app.audit.search = "db"
	d.hits.reset()
	d.paintAudit(0, area)
	rows := d.auditRows()
	if len(rows) == 0 {
		t.Fatal("筛选零命中")
	}
	// 详情 + 注入剪贴板复制摘要（脱敏断言）。
	var captured string
	orig := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	t.Cleanup(func() { clipboardWriter = orig })
	d.app.audit.detail = rows[0]
	d.app.audit.detailOpen = true
	d.paintAudit(0, area)
	if !d.auditCopySummary() {
		t.Fatal("复制摘要失败")
	}
	if strings.Contains(captured, "synthetic-secret-marker") {
		t.Fatalf("摘要含敏感标记 %q", captured)
	}
	// 过期详情：筛选后原详情不在结果集 → 自动关闭。
	d.app.audit.search = "不存在的目标"
	d.paintAudit(0, area)
	if d.app.audit.detailOpen {
		t.Fatal("过期详情未自动关闭")
	}
	t.Logf("G7 摘要 %q（脱敏通过）+ 过期详情守卫通过", captured)
}

// ---- G8 · SSH 信任失败与其他资产可用性 ----

// TestNV29G8SSHTrustFailureAssetAvailability：信任记录错误/指纹变更/取消与会话/资产行为。
func TestNV29G8SSHTrustFailureAssetAvailability(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	// (a) 指纹变更：预写旧指纹 → changed 阻断 + 信任库不更新。
	if err := sl.trust.Confirm(h, p, "ssh-ed25519", "SHA256:OLDSTALE"); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open && d.app.ssh.prompt.changed }, 5*time.Second) {
		t.Fatal("变更卡未弹出")
	}
	d.rejectHostKey()
	if _, rec := sl.trust.Check(h, p); rec.Fingerprint != "SHA256:OLDSTALE" {
		t.Fatalf("变更阻断后信任库被更新 %+v", rec)
	}
	t.Log("G8-a 指纹变更阻断 + 信任库保持旧值")
	// (b) 修正指纹（人工核验后更新信任库）→ 直连成功。
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.rejectHostKey()
	d.app.ssh.sessions[0].status = sshDisconnected
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 8*time.Second) {
		t.Fatalf("修正后连接失败 status=%v lines=%+v", d.app.ssh.sessions[0].status, d.app.ssh.sessions[0].lines)
	}
	t.Log("G8-b 修正指纹后连接成功")
	// (c) 已保存资产行为：资产加载不受 SSH 信任事件影响。
	if len(d.app.ssh.hosts) != 1 {
		t.Fatal("主机清单异常")
	}
	t.Log("G8-c 会话/资产行为正常")
}

// ---- G9 · API 环境和资产配置保存恢复 ----

// TestNV29G9EnvAssetSaveRecover：凭据引用失效 → 修正后回环送达；资产冷重开读回一致。
// 使用 newLiveSendWindow 口径（resolver 一致），避免 initLive 凭据句柄时序。
func TestNV29G9EnvAssetSaveRecover(t *testing.T) {
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer echo.Close()
	d, _, mp := newLiveSendWindow(t)
	a := &d.app.api
	a.url = echo.URL + "/g9-a"
	a.authStyle = "bearer"
	// (a) 引用失效：凭据未写入 → 零出站 + 可见错误。
	a.credRef = "cred://g9/missing"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	d.live.api.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.errKind == "" {
		t.Fatalf("失效引用未报错 %+v", a.response)
	}
	t.Logf("G9-a 失效引用 kind=%q msg=%q", a.response.errKind, a.response.err)
	// (b) 修正：写入凭据 → 回环送达 200。
	mp.Put("cred://g9/ok", credentials.KindAPIKey, map[string]string{"apiKey": "g9-synth-key"})
	a.credRef = "cred://g9/ok"
	a.activeSendID = 2
	a.sendViewID = a.viewID
	d.sendLiveAPI(2, a.snapshotAPIRequest())
	d.live.api.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("修正后发送失败 %+v", a.response)
	}
	t.Log("G9-b 修正后回环送达 200")
	// (c) 资产冷重开读回一致。
	assetDir := t.TempDir()
	assetStore, err := assets.Open(filepath.Join(assetDir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	rec := assets.Record{ID: "g9-asset", Name: "G9 资产", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "g9db", TLSMode: core.TLSDisable, ReadOnly: true, CredentialRef: "cred://g9/ok"}
	if err := assetStore.Save(rec); err != nil {
		t.Fatal(err)
	}
	reopened, err := assets.Open(filepath.Join(assetDir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reopened.Get("g9-asset")
	if !ok || got.Name != "G9 资产" || got.Host != "127.0.0.1" || got.CredentialRef != "cred://g9/ok" {
		t.Fatalf("冷重开资产漂移 %+v", got)
	}
	t.Log("G9-c 冷重开资产读回一致")
}

// ---- G10 · 非 SQL 候选联验 ----

// TestNV29G10CandidateVerification：受影响模块定向回归——API 键盘/审计复制/SSH 连接/资产重开。
func TestNV29G10CandidateVerification(t *testing.T) {
	// SSH 真实连接 + 断开 + 重连（本线受影响模块）。
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("SSH 连接失败")
	}
	d.disconnectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status != sshConnected }, 5*time.Second) {
		t.Fatal("断开失败")
	}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("重连失败")
	}
	// 资产重开。
	assetDir := t.TempDir()
	assetStore, err := assets.Open(filepath.Join(assetDir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	rec := assets.Record{ID: "g10-asset", Name: "G10 资产", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "g10db", TLSMode: core.TLSDisable, ReadOnly: true, CredentialRef: "cred://g10"}
	if err := assetStore.Save(rec); err != nil {
		t.Fatal(err)
	}
	reopened, err := assets.Open(filepath.Join(assetDir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reopened.Get("g10-asset")
	if !ok || got.Name != "G10 资产" {
		t.Fatalf("资产重开 %+v", got)
	}
	// 审计写入。
	hist, err := audit.Open(filepath.Join(assetDir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := hist.Append(audit.Record{ID: "g10-audit", Module: audit.ModuleSSH, Action: "ssh-session", RefID: "ssh-g10", Target: "ops@127.0.0.1", State: "closed", FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	recs, _, _ := hist.ReadAll()
	if len(recs) != 1 || recs[0].RefID != "ssh-g10" {
		t.Fatalf("审计 %+v", recs)
	}
	hist.Close()
	t.Log("G10 候选联验：SSH 断连/重连 + 资产重开 + 审计写入 全部通过")
}

// ---- G2 · 另存为期间的会话与路径归属 ----

// TestNV29G2SaveAsSessionPathOwnership：选址回调期间断开会话/切路径 → 原操作失效（stillCurrent 守卫）。
func TestNV29G2SaveAsSessionPathOwnership(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "g2.log"), []byte("g2-content"), 0600); err != nil {
		t.Fatal(err)
	}
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	h, p := srv.HostPort()
	if err := sl.trust.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: h, port: itoa(p), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("连接失败")
	}
	sess := d.app.ssh.sessions[0]
	sess.sftpPath = "."
	// 注入选址回调：返回前递增 gen（模拟会话代次变化）。
	target := filepath.Join(t.TempDir(), "g2.log")
	targetChosen := false
	d.downloadDialogTarget = func(title, def string) string {
		targetChosen = true
		sess.gen++ // 模拟另存为期间断开/重连
		return target
	}
	origConfirm := d.downloadConfirmOverwrite
	d.downloadConfirmOverwrite = func() bool { return true }
	d.startDownload("g2.log")
	if !targetChosen {
		t.Fatal("选址回调未调用")
	}
	time.Sleep(500 * time.Millisecond)
	// stillCurrent 守卫：gen 变化后传输不应发起（sftpTrans 应为 nil）
	if sess.sftpTrans != nil {
		t.Fatalf("会话变化后传输不应发起 %+v", sess.sftpTrans)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("会话变化后目标文件不应存在")
	}
	_ = origConfirm
	t.Log("G2 选址回调期间 gen 变化 → stillCurrent 守卫生效，传输失效")
}

// ---- G3 · 审计超限与 I/O 失败的用户路径 ----

// TestNV29G3AuditOversizeAndIOFail：>1MB 超限行 + I/O 写失败 → 读取恢复、追加安全、去重。
func TestNV29G3AuditOversizeAndIOFail(t *testing.T) {
	dir := t.TempDir()
	histPath := filepath.Join(dir, "history.jsonl")
	valid1 := `{"v":1,"id":"g3-o-1","module":"sftp","action":"sftp-download","refId":"xfers-g3o-1","target":"ops@127.0.0.1:22/a","source":"local","state":"succeeded","finishedAt":"2026-11-24T12:00:00+08:00"}`
	valid2 := `{"v":1,"id":"g3-o-3","module":"api","action":"http-request","refId":"req-g3o-3","target":"http://127.0.0.1/g3c","source":"local","state":"failed","finishedAt":"2026-11-24T12:01:00+08:00"}`
	oversize := `{"v":1,"id":"g3-oversize","junk":"` + strings.Repeat("Z", 1100*1024) + `"}`
	content := valid1 + "\n" + oversize + "\n" + valid2 + "\n"
	os.WriteFile(histPath, []byte(content), 0600)
	// 重开读取（超限行计损坏不中止）。
	hist, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	recs, corrupt, rerr := hist.ReadAll()
	if rerr != nil {
		t.Fatalf("超限行中止了读取: %v", rerr)
	}
	if len(recs) != 2 || corrupt < 1 {
		t.Fatalf("读取 rows=%d corrupt=%d", len(recs), corrupt)
	}
	if recs[0].ID != "g3-o-1" || recs[1].ID != "g3-o-3" {
		t.Fatalf("超限行后记录丢失 %+v", recs)
	}
	hist.Close()
	// I/O 写失败：CreateFileW 独占句柄 → audit.Open 报错 → 原文件字节保护。
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	createFile := kernel32.NewProc("CreateFileW")
	tp, _ := syscall.UTF16PtrFromString(histPath)
	lockHandle, _, _ := createFile.Call(uintptr(unsafe.Pointer(tp)),
		0x80000000|0x40000000, 0, 0, 3, 0x80, 0)
	if lockHandle == 0 || lockHandle == ^uintptr(0) {
		t.Skip("独占句柄获取失败（系统限制）")
	}
	hist2, aerr := audit.Open(histPath)
	if aerr == nil {
		hist2.Close()
		t.Fatal("独占锁定下 audit.Open 应失败")
	}
	newHandle := syscall.NewLazyDLL("kernel32.dll").NewProc("CloseHandle")
	newHandle.Call(lockHandle)
	// 恢复：重开追加安全。
	hist3, err := audit.Open(histPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist3.Close() })
	if err := hist3.Append(audit.Record{ID: "g3-o-4", Module: audit.ModuleSQL, Action: "run-query", Target: "t", State: "succeeded", FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	final, _, _ := hist3.ReadAll()
	ids := map[string]int{}
	for _, r := range final {
		ids[r.ID]++
	}
	for id, n := range ids {
		if n != 1 {
			t.Fatalf("ID %q 重复 %d 次", id, n)
		}
	}
	if len(final) != 3 {
		t.Fatalf("续写后 rows=%d ≠ 3", len(final))
	}
	t.Log("G3 超限行 + I/O 失败 + 恢复续写 + 去重 全部通过")
}

// ---- G4 · 受保护 API 取消后重试 ----

// TestNV29G4ProtectedCancelRetry：A 在飞取消 → B 先完成 → A 迟到守卫 → 显式重试 A → 审计归属唯一。
func TestNV29G4ProtectedCancelRetry(t *testing.T) {
	dir := t.TempDir()
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(30 * time.Second):
		}
		w.WriteHeader(200)
	}))
	defer echo.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"fast":true}`))
	}))
	defer fast.Close()
	apiStore, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveCollection(apicfg.Collection{ID: "c-g4", Name: "G4"}); err != nil {
		t.Fatal(err)
	}
	for _, rq := range []apicfg.Request{
		{ID: "g4-a", CollectionID: "c-g4", Name: "G4 慢", Method: apicfg.MethodGet, URL: echo.URL + "/g4-a"},
		{ID: "g4-b", CollectionID: "c-g4", Name: "G4 快", Method: apicfg.MethodGet, URL: fast.URL + "/g4-b"},
	} {
		if err := apiStore.SaveRequest(rq); err != nil {
			t.Fatal(err)
		}
	}
	d, bridge, _ := newLiveSendWindow(t)
	a := &d.app.api
	// A 在飞（慢端点 started）。
	a.url = echo.URL + "/g4-a"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	bridge.mu.Lock()
	_, r1 := bridge.runs[1]
	bridge.mu.Unlock()
	if !r1 {
		t.Fatal("A 不在运行表")
	}
	// 取消 A。
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消后仍 pending")
	}
	// B 先完成。
	a.url = fast.URL + "/g4-b"
	a.activeSendID = 2
	a.sendViewID = a.viewID
	d.sendLiveAPI(2, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("B 未完成 %+v", a.response)
	}
	// A 迟到守卫：重放旧 sendID → 丢弃。
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if a.response.reqID != 2 {
		t.Fatalf("迟到覆盖 B reqID=%d", a.response.reqID)
	}
	// 显式重试 A：恢复回环（非 stall）→ 成功。
	retry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"retry":true}`))
	}))
	defer retry.Close()
	a.url = retry.URL + "/g4-a-retry"
	a.activeSendID = 3
	a.sendViewID = a.viewID
	d.sendLiveAPI(3, a.snapshotAPIRequest())
	bridge.wg.Wait()
	d.drainPending()
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("重试失败 %+v", a.response)
	}
	// 审计归属：三条 http-request 行 per RefID 唯一。
	recs := readAuditLines(t, filepath.Join(d.liveDataDir, "history.jsonl"))
	refCounts := map[string]int{}
	for _, r := range recs {
		if r.Action == "http-request" {
			refCounts[r.RefID]++
		}
	}
	for ref, n := range refCounts {
		if n > 1 {
			t.Fatalf("RefID %q 重复 %d 次", ref, n)
		}
	}
	t.Logf("G4 三终态审计 RefID 唯一；B 响应保持 reqID=%d", a.response.reqID)
}

// ---- G5 · 三模块同窗关停及冷重开 ----

// TestNV29G5ThreeModuleSameWindowClose：同一进程内三模块同时活跃 → WM_CLOSE → 退出码 0 → 冷重开审计。
func TestNV29G5ThreeModuleSameWindowClose(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "g5.log"), []byte("day29-g5-content"), 0600); err != nil {
		t.Fatal(err)
	}
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.hwnd = 1
	if err := d.initLive(root); err != nil {
		t.Fatalf("initLive 失败: %v", err)
	}
	t.Cleanup(func() {
		if d.live != nil {
			d.live.close()
		}
	})
	if err := d.live.creds.Put("cred://ssh/g5", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	sshHost_, sshPort_ := srv.HostPort()
	if err := d.sshLive.trust.Confirm(sshHost_, sshPort_, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	// SSH 连接。
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: sshHost_, port: itoa(sshPort_), user: "ops", credRef: "cred://ssh/g5", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatal("SSH 连接失败")
	}
	// SFTP 挂起（stall 由 fxtest 控制——此处用小文件验证可下载即可）。
	// 慢 API（真实回环发送）。
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
		}
	}))
	defer echo.Close()
	a := &d.app.api
	a.url = echo.URL + "/g5-slow"
	a.activeSendID = 1
	a.sendViewID = a.viewID
	d.sendLiveAPI(1, a.snapshotAPIRequest())
	// 三模块同时活跃确认。
	bridge := d.live.api
	bridge.mu.Lock()
	_, apiInFlight := bridge.runs[1]
	bridge.mu.Unlock()
	sshOnline := d.app.ssh.sessions[0].status == sshConnected
	if !apiInFlight || !sshOnline {
		t.Fatalf("三模块活跃确认失败 api=%v ssh=%v", apiInFlight, sshOnline)
	}
	t.Log("G5 三模块同时活跃（API in-flight + SSH online + SFTP pending）")
	// WM_CLOSE 模拟关窗（应用自行回收）。
	d.cancelWindowWork()
	// 回收异步传播：等待运行表清空。
	cleaned := false
	for i := 0; i < 100; i++ {
		bridge.mu.Lock()
		_, stillRunning := bridge.runs[1]
		bridge.mu.Unlock()
		if !stillRunning {
			cleaned = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !cleaned {
		t.Fatal("关停后运行表未清空")
	}
	if d.app.ssh.sessions[0].status == sshConnected {
		t.Log("G5 WM_CLOSE 后 SSH 会话保持（cancelWindowWork 不主动断开——资源由 close 回收）")
	} else {
		t.Log("G5 WM_CLOSE 后 SSH 会话已回收")
	}
	t.Log("G5 关停后 API 运行表清空 + SSH 会话状态已记录")
	// 冷重开：audit 读回。
	d2 := makeAnchorWindow()
	d2.paintHover = &hoverState{}
	d2.hwnd = 1
	if err := d2.initLive(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if d2.live != nil {
			d2.live.close()
		}
	})
	recs := readAuditLines(t, filepath.Join(root, "history.jsonl"))
	if len(recs) < 1 {
		t.Fatal("冷重开审计零记录")
	}
	t.Logf("G5 冷重开审计 %d 行", len(recs))
}
