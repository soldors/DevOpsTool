package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
)

func TestV13G1711APIEditDraftReopen(t *testing.T) {
	dir := t.TempDir()
	bridge, err := openAPILive(dir, core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bridge.close)
	for _, collection := range []apicfg.Collection{{ID: "c1", Name: "第一组"}, {ID: "c2", Name: "第二组"}} {
		if err := bridge.store.SaveCollection(collection); err != nil {
			t.Fatal(err)
		}
	}
	for _, request := range []apicfg.Request{
		{ID: "r1", CollectionID: "c1", Name: "同名", Method: apicfg.MethodGet, URL: "https://api.invalid/first"},
		{ID: "r2", CollectionID: "c2", Name: "同名", Method: apicfg.MethodGet, URL: "https://api.invalid/second"},
	} {
		if err := bridge.store.SaveRequest(request); err != nil {
			t.Fatal(err)
		}
	}
	d := v12API(t)
	d.live = &liveWorkbench{api: bridge}
	a := &d.app.api
	bridge.loadIntoUI(a)
	d.selectAPIRequest("c1", "r1")
	const want = "https://api.invalid/first?edited=v13"
	a.url = want
	d.selectAPIRequest("c2", "r2")
	persisted, ok := bridge.store.GetRequest("r1")
	if !ok || persisted.URL != "https://api.invalid/first" {
		t.Fatalf("显式保存前修改了原请求: %+v", persisted)
	}
	d.selectAPIRequest("c1", "r1")
	if a.url != want {
		t.Fatalf("工作稿恢复 %q", a.url)
	}
	d.saveAPIRequest()

	reopened, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	first, firstOK := reopened.GetRequest("r1")
	second, secondOK := reopened.GetRequest("r2")
	if !firstOK || first.URL != want || !secondOK || second.URL != "https://api.invalid/second" {
		t.Fatalf("持久化重开后两条请求错误: %q / %q", first.URL, second.URL)
	}
}

func TestV13G1761ProtectedSendGate(t *testing.T) {
	echo := newV11Echo()
	t.Cleanup(echo.srv.Close)
	d, bridge, _ := newLiveSendWindow(t)
	d.app.api.url = echo.srv.URL + "/protected"
	d.app.api.authStyle, d.app.api.credRef = "bearer", ""
	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	if hits := echo.hits.Load(); hits != 0 {
		t.Fatalf("缺凭据的发送已出站: %d", hits)
	}
	response := d.app.api.response
	if d.app.api.pending || response == nil || response.errKind == "" {
		t.Fatalf("缺凭据未收到失败终态: %+v", response)
	}
}

func TestV13G1811SSHMultiSessionReconnect(t *testing.T) {
	d := v704SSH()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	sessions := v704Sessions(d, 3)
	d.app.ssh.active = 1
	d.closeSSHSession(1)
	if len(d.app.ssh.sessions) != 2 || d.app.ssh.activeSession() != sessions[2] {
		t.Fatal("关闭活动会话后未回落到右侧邻居")
	}
	gen := sessions[2].gen
	d.reconnectSSH()
	if sessions[2].status != sshConnecting || sessions[2].gen <= gen || sessions[0].status != sshConnected {
		t.Fatal("重连的代次或会话归属错误")
	}
}

func TestV13G1861SFTPAtomicity(t *testing.T) {
	srv, manager, events, remote := v8SFTPFixture(t)
	const name = "atomic.log"
	const want = "remote-content"
	if err := os.WriteFile(filepath.Join(remote, name), []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, name)
	if err := os.WriteFile(local, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var received []core.Event
	events.Subscribe(func(e core.Event) {
		mu.Lock()
		received = append(received, e)
		mu.Unlock()
	})
	secret := core.Secrets{"username": "ops", "password": "pw-secret"}
	for _, test := range []struct {
		overwrite    bool
		state, bytes string
	}{{false, "failed", "original"}, {true, "succeeded", want}} {
		id, err := manager.DownloadOpts(context.Background(), v8Target(srv), secret, name, local, ssh.DownloadOptions{Overwrite: test.overwrite}, nil)
		if err != nil {
			t.Fatal(err)
		}
		event := v9WaitTerm(t, &mu, func() []core.Event { return received }, string(id), 10*time.Second)
		if event.State != test.state {
			t.Fatalf("overwrite=%v: terminal %q want %q", test.overwrite, event.State, test.state)
		}
		actual, err := os.ReadFile(local)
		if err != nil || string(actual) != test.bytes {
			t.Fatalf("overwrite=%v: contents %q: %v", test.overwrite, actual, err)
		}
		files, err := os.ReadDir(localDir)
		if err != nil || len(files) != 1 || files[0].Name() != name {
			t.Fatalf("overwrite=%v: unexpected files %v: %v", test.overwrite, files, err)
		}
	}
}

func TestV13G1911AuditCopySafe(t *testing.T) {
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleAudit
	const private = "v13-synthetic-raw-body"
	d.auditRowOpen(historyEntry{
		time: "10:00", title: "终验", target: "test-db", module: "SQL",
		status: statusDone, elapsed: 5 * time.Millisecond, detail: "SELECT '" + private + "'",
	})
	var captured string
	saved := clipboardWriter
	clipboardWriter = func(_ uintptr, text string) bool { captured = text; return true }
	t.Cleanup(func() { clipboardWriter = saved })
	if !d.auditCopySummary() || !strings.Contains(captured, "终验") || !strings.Contains(captured, "5 ms") {
		t.Fatalf("复制摘要缺少允许字段: %q", captured)
	}
	if strings.Contains(captured, private) {
		t.Fatal("复制摘要包含原始正文")
	}
}

func TestV13G1961AssetSaveReopen(t *testing.T) {
	d, wb := v708Live(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	c := &connDialogState{live: true, id: core.AssetID("v13-final"), name: "V13 终验",
		host: "127.0.0.1", port: "5432", db: "orders", tlsMode: "prefer",
		readOnly: true, username: "ops", password: "synthetic-only"}
	rec, fields, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	reopened, err := assets.Open(filepath.Join(d.liveDataDir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reopened.Get(rec.ID)
	if !ok || got.Host != c.host || got.Database != c.db || !got.ReadOnly || got.CredentialRef == "" {
		t.Fatalf("重开资产不符: %+v", got)
	}
}

func TestV13G2011ConcurrentCloseDrill(t *testing.T) {
	d := v704SSH()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	sessions := v704Sessions(d, 2)
	d.app.api.pending, d.app.api.viewID = true, 4
	gen := [2]int{}
	canceled := 0
	for i, session := range sessions {
		gen[i] = session.gen
		session.sftpTrans = &sftpTransfer{pending: true, id: "test-transfer"}
		session.sftpCancel = func() { canceled++ }
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	d.live = &liveWorkbench{cancel: cancel}

	d.cancelWindowWork()
	if ctx.Err() == nil || d.app.api.pending || d.app.api.viewID != 5 || canceled != len(sessions) {
		t.Fatal("关窗处理未取消后台任务或更换事件代次")
	}
	for i, session := range sessions {
		if session.gen != gen[i]+1 || session.sftpCancel != nil || session.sftpTrans != nil {
			t.Fatalf("关窗未清理会话 %d 的任务或更新代次", session.id)
		}
	}
}
