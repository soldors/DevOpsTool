package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core/credentials"
)

func TestNV20G8CredentialBindFailureRecovery(t *testing.T) {
	var hits atomic.Int32
	var authorized atomic.Bool
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		authorized.Store(r.Header.Get("Authorization") == "Bearer g8-synth-key")
		w.WriteHeader(http.StatusOK)
	}))
	defer echo.Close()
	d, bridge, mp := newLiveSendWindow(t)
	if err := mp.Put("cred://g8/ok", credentials.KindAPIKey, map[string]string{"apiKey": "g8-synth-key"}); err != nil {
		t.Fatal(err)
	}
	a := &d.app.api
	a.url = echo.URL + "/day20-g8"
	a.authStyle = "bearer"
	send := func(ref string) {
		a.credRef = ref
		d.sendAPI()
		bridge.wg.Wait()
		d.drainPending()
	}
	// (a) 引用不存在 → 零出站 + 错误可见（kind 非空）。
	send("cred://g8/missing")
	if a.response == nil || a.response.errKind == "" || hits.Load() != 0 || strings.Contains(a.response.err, "g8-synth-key") {
		t.Fatalf("缺失引用未报错 %+v", a.response)
	}
	t.Logf("G8 缺失引用 kind=%q msg=%q", a.response.errKind, a.response.err)
	// (b) 字段不符（KindUserPass 但无 password 解析）→ 零出站 + 错误。
	if err := mp.Put("cred://g8/wrong", credentials.KindUserPass, map[string]string{"username": "ops"}); err != nil {
		t.Fatal(err)
	}
	send("cred://g8/wrong")
	if a.response == nil || a.response.errKind == "" || hits.Load() != 0 || strings.Contains(a.response.err, "g8-synth-key") {
		t.Fatalf("字段不符未报错 %+v", a.response)
	}
	t.Logf("G8 字段不符 kind=%q msg=%q", a.response.errKind, a.response.err)
	// (c) 恢复合法引用 → 发送成功（回环收到）。
	send("cred://g8/ok")
	if a.response == nil || a.response.code != http.StatusOK || hits.Load() != 1 || !authorized.Load() {
		t.Fatalf("恢复发送失败 %+v", a.response)
	}

}

// ---- G9 · 选择下载路径时会话改变 ----

// TestNV20G9SelectorSessionChanged：注入选址后会话断开/代次变化 → 失效传输被阻止；恢复后独立目录再下载。
func TestNV20G9SelectorSessionChanged(t *testing.T) {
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
	genBefore := sess.gen
	called := false
	d.downloadDialogTarget = func(_, _ string) string {
		called = true
		d.disconnectSSH(sess)
		return target
	}
	d.startDownload("g9.log")
	if !called || sess.gen == genBefore || sess.status != sshDisconnected || sess.sftpTrans != nil {
		t.Fatal("disconnection during path selection did not prevent the stale download")
	}

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("失效选择不应创建目标文件")
	}
	t.Logf("G9 会话改变（gen %d→%d）→ 失效传输被阻止、零残留", genBefore, sess.gen)
	// 恢复：重连（信任已确认）→ 独立目录再下载。
	d.connectSSH(sess)
	if !drainUntil(t, d, func() bool { return sess.status == sshConnected }, 5*time.Second) {
		t.Fatal("恢复连接失败")
	}
	sess.sftpPath = "."
	d.downloadDialogTarget = func(_, _ string) string { return target }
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
