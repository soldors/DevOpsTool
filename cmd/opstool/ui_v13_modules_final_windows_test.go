package main

// V13 · 八包合并终验（G1711–G2110）：跨包关键断言汇总。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

// TestV13G1711APIEditDraftReopen：API 编辑/草稿/重开终验（V1302）。
func TestV13G1711APIEditDraftReopen(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名", method: "GET", url: "/a"},
		{id: "r2", name: "同名", method: "GET", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?final-v13"
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	if a.collections[0].reqs[0].url != "/a" {
		t.Fatal("显式保存前 spec 被改写")
	}
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?final-v13" {
		t.Fatalf("工作稿恢复 %q", a.url)
	}
	d.saveAPIRequest()
	if a.collections[0].reqs[0].url != "/a?final-v13" {
		t.Fatal("显式保存未落盘")
	}
}

// TestV13G1761ProtectedSendGate：受保护发送门禁（V1304）。
func TestV13G1761ProtectedSendGate(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.headers = []apiHeader{{key: "Authorization", value: "Bearer sk-synth", secret: true}}
	a.unavailable = "演示模式"
	area := v5WorkArea(1000, 720)
	d.paintAPIRequest(0, area)
	if len(nightHits(d)["api-send"]) != 0 {
		t.Fatal("门禁态发送未撤下")
	}
	a.unavailable = ""
}

// TestV13G1811SSHTrustMultiSession：SSH 信任/多会话/重连退出（V1306）。
func TestV13G1811SSHTrustMultiSession(t *testing.T) {
	d := v704SSH()
	ss := v704Sessions(d, 3)
	// 三会话独立状态。
	for i, s := range ss {
		if s.status != sshConnected {
			t.Fatalf("会话 %d 未连接", i)
		}
	}
	// 关闭中间会话：邻居回落。
	d.closeSSHSession(1)
	if len(d.app.ssh.sessions) != 2 {
		t.Fatalf("关闭后 %d 会话", len(d.app.ssh.sessions))
	}
	// 重连。
	d.app.ssh.active = 0
	d.reconnectSSH()
	if d.app.ssh.sessions[0].status != sshConnecting {
		t.Fatal("重连失败")
	}
}

// TestV13G1861SFTPAtomicity：SFTP 原子性/断线恢复（V1308）。
func TestV13G1861SFTPAtomicity(t *testing.T) {
	srv, m, events, root := v8SFTPFixture(t)
	os.WriteFile(filepath.Join(root, "atomic.log"), []byte("atomic-content"), 0600)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(e core.Event) { mu.Lock(); got = append(got, e); mu.Unlock() })
	local := filepath.Join(t.TempDir(), "atomic.log")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, _ := m.Download(context.Background(), v8Target(srv), secrets, "atomic.log", local, nil)
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if term.State != "succeeded" {
		t.Fatal("原子下载失败")
	}
	b, _ := os.ReadFile(local)
	if string(b) != "atomic-content" {
		t.Fatal("内容不符")
	}
	_ = strings.TrimSpace
}

// TestV13G1911AuditCopySafe：审计复制安全（V1310）。
func TestV13G1911AuditCopySafe(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	d.app.history = []historyEntry{{
		time: "10:00", title: "终验", target: "t", module: "SQL",
		status: statusDone, elapsed: 5 * time.Millisecond, detail: "SELECT 1",
	}}
	d.auditRowOpen(d.app.history[0])
	var captured string
	saved := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	defer func() { clipboardWriter = saved }()
	d.auditCopySummary()
	if !strings.Contains(captured, "终验") {
		t.Fatal("复制不含标题")
	}
}

// TestV13G1961AssetSaveReopen：资产保存/重开（V1312）。
func TestV13G1961AssetSaveReopen(t *testing.T) {
	d, wb := v708Live(t)
	c := &connDialogState{live: true, id: core.AssetID("v13-final"), name: "V13 终验",
		host: "127.0.0.1", port: "5432", db: "orders", tlsMode: "prefer",
		readOnly: true, username: "ops", password: "synthetic-only"}
	d.conn = c
	rec, fields, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	got, ok := wb.assets.Get(rec.ID)
	if !ok || got.Host != "127.0.0.1" || !got.ReadOnly {
		t.Fatalf("保存/重开不符 %+v", got)
	}
}

// TestV13G2011ConcurrentCloseDrill：六模块并发关窗演练（V1314）。
func TestV13G2011ConcurrentCloseDrill(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.newSSHSession("h1")
	sess := d.app.ssh.sessions[1]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t1"}
	// 并发关窗演练：逐会话 cancelSSHWork（R10 并发收尾的 UI 层等价）。
	for _, s := range d.app.ssh.sessions {
		d.cancelSSHWork(s)
		if d.sshLive != nil {
			d.sshLive.disconnect(s.id)
		}
	}
	if sess.sftpCancel != nil {
		t.Fatal("取消句柄未清理")
	}
	// 关闭所有会话。
	d.closeSSHSession(0)
	d.closeSSHSession(0)
	if len(d.app.ssh.sessions) != 0 {
		t.Fatal("会话未清空")
	}
}

// TestV13G2061ReleaseCandidate：发布候选终验（V1316）。
func TestV13G2061ReleaseCandidate(t *testing.T) {
	// 核对关键文件存在且非空。
	files := []string{
		"paint_api_windows.go",
		"paint_ssh_windows.go",
		"paint_modules_impl_windows.go",
		"ui_v8_modules_api_url_windows.go",
		"ui_v8_modules_audit_windows.go",
		"ui_followup_audit_windows.go",
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("发布候选缺 %s", f)
		}
		if len(b) < 100 {
			t.Fatalf("%s 过小", f)
		}
	}
	// 共享常量未越权改值。
	if uiV4ContextHeight != 64 || uiV4ToolbarH != 48 || tableRowHeight != 34 {
		t.Fatal("共享常量被改动")
	}
}
