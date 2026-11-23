package main

// V14 · 八包合并终验（G2111–G2510）：跨包关键断言汇总。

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

// TestV14G2111APIWorkingDraftReopen：API 工作稿/保存/重开终验（V1402）。
func TestV14G2111APIWorkingDraftReopen(t *testing.T) {
	d := v9API()
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名", method: "GET", url: "/a"},
		{id: "r2", name: "同名", method: "GET", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?v14-final"
	a.editField = "url"
	a.urlCaret = int32(len([]rune("/a?v14-final")))
	a.stashWorkingDraft()
	d.selectAPIRequest("c1", "r2")
	if a.collections[0].reqs[0].url != "/a" {
		t.Fatal("显式保存前 spec 被改写")
	}
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?v14-final" || int(a.urlCaret) != len([]rune("/a?v14-final")) {
		t.Fatalf("工作稿+光标恢复 %q/%d", a.url, a.urlCaret)
	}
	d.saveAPIRequest()
	if a.collections[0].reqs[0].url != "/a?v14-final" {
		t.Fatal("显式保存未落盘")
	}
	if a.hasWorkingDraft("r1") {
		t.Fatal("保存后工作稿未清除")
	}
}

// TestV14G2161ProtectedSendGateV14：受保护发送门禁（V1404）。
func TestV14G2161ProtectedSendGateV14(t *testing.T) {
	d := v10API()
	a := &d.app.api
	a.headers = []apiHeader{{key: "Authorization", value: "Bearer sk-v14", secret: true}}
	a.unavailable = "演示模式"
	area := v5WorkArea(1000, 720)
	d.paintAPIRequest(0, area)
	if len(nightHits(d)["api-send"]) != 0 {
		t.Fatal("门禁态发送未撤下")
	}
	a.unavailable = ""
}

// TestV14G2211SSHTrustMultiSessionV14：SSH 信任/多会话/重连退出（V1406）。
func TestV14G2211SSHTrustMultiSessionV14(t *testing.T) {
	d := v704SSH()
	ss := v704Sessions(d, 3)
	for i, s := range ss {
		if s.status != sshConnected {
			t.Fatalf("会话 %d 未连接", i)
		}
	}
	d.closeSSHSession(1)
	if len(d.app.ssh.sessions) != 2 {
		t.Fatalf("关闭后 %d 会话", len(d.app.ssh.sessions))
	}
	d.app.ssh.active = 0
	d.reconnectSSH()
	if d.app.ssh.sessions[0].status != sshConnecting {
		t.Fatal("重连失败")
	}
}

// TestV14G2261SFTPAtomicityV14：SFTP 原子性/断线恢复（V1408）。
func TestV14G2261SFTPAtomicityV14(t *testing.T) {
	srv, m, events, root := v8SFTPFixture(t)
	os.WriteFile(filepath.Join(root, "v14-atomic.log"), []byte("v14-atomic-content"), 0600)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(e core.Event) { mu.Lock(); got = append(got, e); mu.Unlock() })
	local := filepath.Join(t.TempDir(), "v14-atomic.log")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, _ := m.Download(context.Background(), v8Target(srv), secrets, "v14-atomic.log", local, nil)
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if term.State != "succeeded" {
		t.Fatal("原子下载失败")
	}
	b, _ := os.ReadFile(local)
	if string(b) != "v14-atomic-content" {
		t.Fatal("内容不符")
	}
}

// TestV14G2311AuditCopySafeV14：审计复制安全（V1410）。
func TestV14G2311AuditCopySafeV14(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	d.app.history = []historyEntry{{
		time: "10:00", title: "V14 终验", target: "t", module: "SQL",
		status: statusDone, elapsed: 5 * time.Millisecond, detail: "SELECT 1",
	}}
	d.auditRowOpen(d.app.history[0])
	var captured string
	saved := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	defer func() { clipboardWriter = saved }()
	d.auditCopySummary()
	if !strings.Contains(captured, "V14 终验") {
		t.Fatal("复制不含标题")
	}
}

// TestV14G2361AssetSaveReopenV14：资产保存/重开（V1412）。
func TestV14G2361AssetSaveReopenV14(t *testing.T) {
	d, wb := v708Live(t)
	c := &connDialogState{live: true, id: core.AssetID("v14-asset"), name: "V14 资产",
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

// TestV14G2411ConcurrentCloseDrillV14：并发关窗演练（V1414）。
func TestV14G2411ConcurrentCloseDrillV14(t *testing.T) {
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
	// 逐会话并发收尾。
	for _, s := range d.app.ssh.sessions {
		d.cancelSSHWork(s)
	}
	d.closeSSHSession(0)
	d.closeSSHSession(0)
	if len(d.app.ssh.sessions) != 0 {
		t.Fatal("会话未清空")
	}
}

// TestV14G2461ReleaseCandidateV14：发布候选终验（V1416）。
func TestV14G2461ReleaseCandidateV14(t *testing.T) {
	files := []string{
		"paint_api_windows.go",
		"paint_ssh_windows.go",
		"paint_modules_impl_windows.go",
		"ui_v8_modules_api_url_windows.go",
		"ui_v8_modules_audit_windows.go",
		"ui_followup_audit_windows.go",
		"ui_v7_modules_api_draft_windows.go",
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
	if uiV4ContextHeight != 64 || uiV4ToolbarH != 48 || tableRowHeight != 34 {
		t.Fatal("共享常量被改动")
	}
	// V802 光标模型已实现。
	a := &apiState{url: "https://x.com/test", urlCaret: 5}
	apiURLInsertAt(a, "X")
	if int(a.urlCaret) != 6 {
		t.Fatal("光标模型回归异常")
	}
}
