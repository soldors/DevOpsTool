package ssh

// G42 · SSH/SFTP 组合门禁：回环真实协议覆盖完整用户旅程。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// TestFullJourneyGate 组合门禁：指纹确认 → 终端 → 列目录 → 下载 → 取消 →
// 指纹变更拒绝 → 断开回收。
func TestFullJourneyGate(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	store := trustFixture(t)
	events := core.NewDispatcher()
	rec := newEventRecorder()
	rec.subs = events
	rec.subscribe()
	sshMgr := NewManager(store, events)
	sftpMgr := NewTransferManager(store, events)
	browseMgr := NewBrowseManager(store, events)
	defer func() { sshMgr.Close(); sftpMgr.Close(); browseMgr.Close() }()

	host, port := splitAddr(srv.Addr())
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	sshTarget := target(host, port)
	sftpTarget := ftpTarget(srv)
	ctx := context.Background()

	// 1. 首次探查 → unknown → 待确认令牌 → 确认。
	client := New(store)
	info, state, err := client.InspectHostKey(ctx, host, port)
	if !core.IsKind(err, core.ErrHostKey) || state != sshcfg.TrustUnknown || info.Fingerprint == "" {
		t.Fatalf("首次探查: %v %s", err, state)
	}
	pending, err := client.BeginHostKeyConfirmation(host, port, info)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfirmPending(pending.Token); err != nil {
		t.Fatal(err)
	}

	// 2. 开终端：写入并回显（中文）。
	col := newCollector()
	id, sess, err := sshMgr.Start(ctx, sshTarget, secrets, WindowSize{Cols: 100, Rows: 30}, col.onOutput, nil)
	if err != nil {
		t.Fatalf("开终端失败: %v", err)
	}
	waitForContent(t, col, id, "echo ready", 3*time.Second)
	if _, err := sess.Write([]byte("终端测试-中文\n")); err != nil {
		t.Fatal(err)
	}
	waitForContent(t, col, id, "终端测试-中文", 3*time.Second)

	// 3. 列目录（中文文件）。
	if err := os.WriteFile(filepath.Join(root, "巡检报告.txt"), []byte("内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	browseID, err := browseMgr.ListDir(ctx, sftpTarget, secrets, ".")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var listing *DirListing
	for time.Now().Before(deadline) && listing == nil {
		for _, ev := range rec.snapshot() {
			if ev.ID == string(browseID) && ev.State == "ready" {
				listing, _ = ev.Payload.(*DirListing)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if listing == nil {
		t.Fatal("列目录未完成")
	}
	found := false
	for _, e := range listing.Entries {
		if e.Name == "巡检报告.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("中文条目缺失: %+v", listing.Entries)
	}

	// 4. 下载（进度 + 成功）。
	if err := os.WriteFile(filepath.Join(root, "下载样例.bin"), []byte(strings.Repeat("D", 3<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "下载样例.bin")
	transferID, err := sftpMgr.Download(ctx, sftpTarget, secrets, "下载样例.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	timedOut := false
	deadline = time.Now().Add(20 * time.Second)
	var termState string
	for time.Now().Before(deadline) {
		mu := rec.mu
		mu.Lock()
		for _, ev := range rec.log {
			if ev.ID == string(transferID) && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
				termState = ev.State
			}
		}
		mu.Unlock()
		if termState != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = timedOut
	if termState != "succeeded" {
		t.Fatalf("下载终态: %s", termState)
	}
	data, err := os.ReadFile(local)
	if err != nil || len(data) != 3<<20 {
		t.Fatalf("下载内容: %v %d", err, len(data))
	}

	// 5. 取消：第二个大文件下载中途取消。
	if err := os.WriteFile(filepath.Join(root, "大文件.bin"), []byte(strings.Repeat("X", 24<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	local2 := filepath.Join(t.TempDir(), "大文件.bin")
	transfer2, err := sftpMgr.Download(ctx, sftpTarget, secrets, "大文件.bin", local2, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(10 * time.Second)
	progressed := false
	for time.Now().Before(deadline) && !progressed {
		rec.mu.Lock()
		for _, ev := range rec.log {
			if p, ok := ev.Payload.(*TransferProgress); ok && p.TransferID == transfer2 && p.Bytes > 1<<20 {
				progressed = true
			}
		}
		rec.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	sftpMgr.Cancel(transfer2)
	deadline = time.Now().Add(10 * time.Second)
	cancelState := ""
	for time.Now().Before(deadline) && cancelState == "" {
		rec.mu.Lock()
		for _, ev := range rec.log {
			if ev.ID == string(transfer2) && (ev.State == "canceled" || ev.State == "succeeded") {
				cancelState = ev.State
			}
		}
		rec.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	if cancelState != "canceled" {
		t.Fatalf("取消终态: %s", cancelState)
	}
	if _, err := os.Stat(local2); !os.IsNotExist(err) {
		t.Fatal("取消后不应有目标文件")
	}

	// 6. 指纹变更：轮换密钥后连接被阻断。
	if err := srv.RotateKey(); err != nil {
		t.Fatal(err)
	}
	_, state, err = client.InspectHostKey(ctx, host, port)
	if !core.IsKind(err, core.ErrHostKey) || state != sshcfg.TrustChanged {
		t.Fatalf("变更指纹应阻断: %v %s", err, state)
	}
	_, _, err = sshMgr.Start(ctx, sshTarget, secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("变更后开终端应阻断: %v", err)
	}

	// 7. 断开回收：终端会话关闭，服务端会话归零。
	if err := sess.Close(); err != nil {
		t.Fatalf("断开: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && srv.ActiveSessions() != 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 {
		t.Fatalf("服务端会话未回收: %d", srv.ActiveSessions())
	}
}
