package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

func TestNV19G8CancelLateResponseIsolation(t *testing.T) {
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			started <- struct{}{}
			select {
			case <-r.Context().Done():
				canceled <- struct{}{}
			case <-release:
			}
			return
		}
		_, _ = w.Write([]byte("second response"))
	}))
	defer server.Close()
	defer close(release)
	d, bridge, _ := newLiveSendWindow(t)
	d.app.api.collections = []apiCollection{{id: "g8", reqs: []apiRequestSpec{
		{id: "first", method: "GET", url: server.URL + "/slow"},
		{id: "second", method: "GET", url: server.URL + "/fast"},
	}}}
	d.app.api.activeColl, d.app.api.activeReq = -1, -1

	d.selectAPIRequest("g8", "first")
	d.sendAPI()
	firstID := d.app.api.activeSendID
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first request did not reach the server")
	}
	d.cancelAPI()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not reach the active request")
	}
	d.selectAPIRequest("g8", "second")
	bridge.wg.Wait()
	d.drainPending()
	if d.app.api.response != nil || d.app.api.pending {
		t.Fatal("first completion reached the second view")
	}

	d.sendAPI()
	bridge.wg.Wait()
	d.drainPending()
	second := d.app.api.response
	if second == nil || second.reqID == firstID || second.body != "second response" {
		t.Fatalf("unexpected second response: %+v", second)
	}
	d.onLiveAPIResult(firstID, nil, core.NewError(core.ErrCanceled, "test", "synthetic late result", nil))
	if d.app.api.response != second {
		t.Fatal("late canceled response replaced the second response")
	}
}

func TestNV19G9SSHBridgeInitFailureRecovery(t *testing.T) {
	server := fxtest.NewSSHServer(t, "ops", "secret")
	defer server.Close()
	host, port := server.HostPort()
	dir := t.TempDir()
	trust := filepath.Join(dir, "ssh_trust.json")
	if err := os.WriteFile(trust, []byte("{broken-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	hosts := filepath.Join(dir, "ssh_hosts.json")
	if err := os.WriteFile(hosts, []byte(fmt.Sprintf(`[{"id":"h1","name":"worker","host":%q,"port":%q,"user":"ops","credRef":"cred://ssh/test","env":"test"}]`, host, itoa(port))), 0o600); err != nil {
		t.Fatal(err)
	}
	useSSHPage := func() *nativeWindow {
		t.Helper()
		d := makeAnchorWindow()
		d.hwnd = 1
		t.Cleanup(func() { p17ReleaseWindowGDI(d) })
		d.paintHover = &hoverState{}
		d.app.module = moduleSSH
		if err := d.initLive(dir); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := useSSHPage()
	if d.sshLive != nil {
		d.sshLive.close()
		d.closeLiveBoth()
		t.Fatal("corrupt trust file unexpectedly initialized the SSH bridge")
	}
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)
	d.app.module = moduleAssets
	d.hits.reset()
	d.paintAssets(0, area)
	if len(nightHits(d)) == 0 {
		t.Fatal("asset module unavailable after SSH bridge initialization failed")
	}
	d.app.module = moduleSSH
	d.hits.reset()
	d.paintSSH(0, area)
	d.closeLiveBoth()
	if len(nightHits(d)["ssh-host"]) != 0 || len(nightHits(d)["ssh-toggle"]) != 0 {
		t.Fatal("live window without a bridge exposed SSH actions")
	}
	if err := os.WriteFile(trust, []byte(`{"version":1,"records":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reopened := useSSHPage()
	t.Cleanup(reopened.live.close)
	if reopened.sshLive == nil {
		t.Fatal("SSH bridge did not recover after replacing the corrupt fixture")
	}
	t.Cleanup(reopened.sshLive.close)
	reopened.paintSSH(0, area)
	if len(nightHits(reopened)["ssh-host"]) == 0 {
		t.Fatal("saved host was not available after restart")
	}
	if err := reopened.sshLive.trust.Confirm(host, port, server.KeyAlgorithm(), server.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	if err := reopened.live.creds.Put("cred://ssh/test", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	session := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}
	reopened.app.ssh.sessions = []*sshSession{session}
	reopened.connectSSH(session)
	if !drainUntil(t, reopened, func() bool { return session.status == sshConnected }, 5*time.Second) {
		t.Fatalf("reopened window did not connect to the fixture: status=%v", session.status)
	}

}

func TestNV19G4LiveSSHFailureRecovery(t *testing.T) {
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
	if srv2.AuthAttempts() != 0 {
		t.Fatal("rejecting an unknown host must prevent authentication")
	}
}

func TestNV19G10SameNameAcrossDirs(t *testing.T) {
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
	bA, err := os.ReadFile(targetA)
	if err != nil {
		t.Fatal(err)
	}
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
	d.onLiveBrowseDone(browseOwner{uiID: sess.id, generation: sess.sftpGen - 1}, nil, "failed", nil)
	if len(sess.sftpEntries) != 1 || sess.sftpEntries[0].name != "same.log" {
		t.Fatal("stale directory result changed the current listing")
	}
	// 目录 B 下载同名 same.log。
	targetB := filepath.Join(t.TempDir(), "from-B.log")
	d.downloadDialogTarget = func(title, def string) string { return targetB }
	d.startDownload("same.log")
	if !drainUntil(t, d, func() bool { return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == "" }, 15*time.Second) {
		t.Fatalf("B 下载未完成 %+v", sess.sftpTrans)
	}
	bB, err := os.ReadFile(targetB)
	if err != nil {
		t.Fatal(err)
	}
	if string(bB) != "dir-B-content" {
		t.Fatalf("B 内容 %q（归属被迟到列表污染）", bB)
	}
	if sess.sftpTrans.id == idA {
		t.Fatal("传输 ID 未独立")
	}
	t.Log("G10 双目录同名下载：路径/内容/传输 ID 归属全部正确")
}
