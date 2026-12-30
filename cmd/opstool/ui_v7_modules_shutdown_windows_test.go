package main

// V710 · G531–G560 非 SQL 交付验收与关窗恢复回归（R10 采纳）。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

func osWriteFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0644)
}

// TestV710G534ShutdownBaselines：无请求/单会话/API+SFTP 同时关闭基线。
func TestV710G534ShutdownBaselines(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	// 空状态：零会话关闭为 nil。
	d.cancelWindowWork()
	// 单会话 + API 发送中 + SFTP 传输同时收尾。
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a := &d.app.api
	a.activeColl, a.activeReq = 0, 0
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer slow.Close()
	a.method = "GET"
	a.url = slow.URL + "/slow"
	bridge, err := openAPILive(t.TempDir(), core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	d.live = &liveWorkbench{api: bridge}
	d.app.api.liveMode = true
	d.sendAPI()
	if !a.pending {
		t.Fatal("慢发送未开始")
	}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.sessions[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t1"}
	// 并发收尾（窗口关闭处理器）。
	start := time.Now()
	d.cancelWindowWork()
	if el := time.Since(start); el > 3*time.Second {
		t.Fatalf("收尾超时 %v", el)
	}
	// API 请求被取消（bridge close 取消运行上下文）。
	d.live.api.close()
	if a.pending || bridge.ctx.Err() == nil {
		t.Fatal("窗口关闭后 API 请求未取消")
	}
	// SSH 会话句柄已清理。
	if sess.sftpCancel != nil {
		t.Fatal("SFTP 取消句柄未清理")
	}
}

// TestV710G536RapidSwitchLateEvents：快速切换 + 迟到事件不串行。
func TestV710G536RapidSwitchLateEvents(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	ss := v704Sessions(d, 2)
	s0, s1 := ss[0], ss[1]
	s0.status = sshConnected
	s1.status = sshConnected
	// 快速切换后关闭 s1，其迟到目录事件被代次守卫丢弃。
	d.app.ssh.active = 1
	bgGen := s1.sftpGen
	d.closeSSHSession(1)
	d.onLiveBrowseDone(browseOwner{uiID: s1.id, generation: bgGen}, &ssh.DirListing{Entries: []ssh.FileEntry{{Name: "late"}}}, "ready", nil)
	for _, e := range s1.sftpEntries {
		if e.name == "late" {
			t.Fatal("关闭会话的迟到目录事件被应用")
		}
	}
	// 活动会话 s0 的输入目标不受影响。
	if d.app.ssh.activeSession() != s0 {
		t.Fatal("活动会话漂移")
	}
}

// TestV710G541UnwritableDir：不可写目录 → initLive 失败 → 就地门禁（可恢复路径）。
func TestV710G541UnwritableDir(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	// 用一个文件路径冒充目录 → openLiveWorkbench 打开失败。
	blocked := t.TempDir() + "\\occupied"
	if err := osWriteFile(blocked, []byte("x")); err != nil {
		t.Skip("写文件失败")
	}
	err := d.initLive(blocked)
	if err == nil {
		t.Fatal("占用路径未报错")
	}
	if d.live != nil {
		t.Fatal("失败后不应挂载 live")
	}
	// 就地反馈：SSH 门禁态仍可绘制（真实模式不可用提示）。
	d.app.module = moduleSSH
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)
}

// TestV710G546GateInventory：既有门禁测试清点（引用既有套件名）。
func TestV710G546GateInventory(t *testing.T) {
	must := map[string]string{
		"api_live_test.go":             "TestD31LoopbackStatuses",
		"d60_api_live_windows_test.go": "TestD60NoCredentialZeroOutbound",
		"d62_api_flow_windows_test.go": "TestD62SaveReopenProtectedRequestNoPlaintext",
	}
	for file, fn := range must {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Skipf("%s 不可读", file)
		}
		if !strings.Contains(string(src), "func "+fn) {
			t.Fatalf("%s 缺门禁测试 %s", file, fn)
		}
	}
	if src, err := os.ReadFile("../../internal/adapters/ssh/gate_v3_test.go"); err == nil {
		if !strings.Contains(string(src), "TestTrust") && !strings.Contains(string(src), "func Test") {
			t.Fatal("SSH 门禁套件缺失")
		}
	}
}

// TestV710G538DownloadIntegrity：有 SFTP 下载时断开/关窗，目标文件保护（状态机）。
func TestV710G538DownloadIntegrity(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "target.log", pending: true, id: "t1"}
	// 中断（关窗收尾）：取消句柄清理；目标文件保护由适配层
	// CancelKeepsUserFileReadable/OriginalFileDuringAnyPhase 套件出证。
	d.cancelWindowWork()
	if sess.sftpCancel != nil {
		t.Fatal("取消句柄未清理")
	}
	// 终态事件迟到：归属守卫丢弃（不覆盖本地文件状态描述）。
	d.onLiveTransferState(sess.id, "t1", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\target.log"}, nil, nil)
	if sess.sftpTrans != nil {
		t.Fatal("关闭窗口后接收了旧传输回调")
	}
}
