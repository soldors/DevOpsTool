package ssh

// G74 · 多会话端到端联合测试：浏览、下载、取消、并发与资源回落。
// 事件所有者：EventBrowse 归 BrowseManager（BrowseID），
// EventSFTP 归 TransferManager（TransferID）；桌面经 Dispatcher 订阅轮询。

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

func TestSFTPJointMultiSession(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret-74")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)

	events := core.NewDispatcher()
	browse := NewBrowseManager(store, events)
	transfer := NewTransferManager(store, events)
	defer func() { browse.Close(); transfer.Close() }()

	secrets := core.Secrets{"username": "ops", "password": "pw-secret-74"}
	ctx := context.Background()

	// 准备文件：中文 + 大文件（取消用）+ 常规。
	if err := os.WriteFile(filepath.Join(root, "清单.txt"), []byte("内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cancel.bin"), []byte(strings.Repeat("C", 24<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep1.bin"), []byte(strings.Repeat("K", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep2.bin"), []byte(strings.Repeat("L", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	owners := map[string][]string{} // 事件 ID → 状态序列
	var eventLog []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		owners[ev.ID] = append(owners[ev.ID], ev.State)
		eventLog = append(eventLog, ev)
		mu.Unlock()
	})
	waitState := func(id, state string, timeout time.Duration) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			mu.Lock()
			seq, ok := owners[id]
			mu.Unlock()
			if ok {
				for _, st := range seq {
					if st == state {
						return
					}
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("未等到 %s 的 %s: %+v", id, state, owners[id])
	}

	// 1. 两个浏览会话并行（不同 scope）。
	b1, err := browse.ListDirWithScope(ctx, ftpTarget(srv), secrets, ".", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := browse.ListDirWithScope(ctx, ftpTarget(srv), secrets, ".", "session-2")
	if err != nil {
		t.Fatal(err)
	}
	waitState(string(b1), "ready", 20*time.Second)
	waitState(string(b2), "ready", 20*time.Second)
	// 事件所有者验证：BrowseManager 的浏览事件 ID 前缀 browse-。
	if !strings.HasPrefix(string(b1), "browse-") || !strings.HasPrefix(string(b2), "browse-") {
		t.Fatal("浏览事件所有者 ID 异常")
	}

	// 2. 三个下载并发：两个完成（keep1/keep2），一个中途取消。
	dlDir := t.TempDir()
	idKeep1, err := transfer.Download(ctx, ftpTarget(srv), secrets, "keep1.bin", filepath.Join(dlDir, "keep1.bin"), nil)
	if err != nil {
		t.Fatal(err)
	}
	idKeep2, err := transfer.Download(ctx, ftpTarget(srv), secrets, "keep2.bin", filepath.Join(dlDir, "keep2.bin"), nil)
	if err != nil {
		t.Fatal(err)
	}
	idCancel, err := transfer.Download(ctx, ftpTarget(srv), secrets, "cancel.bin", filepath.Join(dlDir, "cancel.bin"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 事件边界触发取消：cancel 任务的进度 > 1MiB。
	deadline := time.Now().Add(20 * time.Second)
	progressed := false
	for time.Now().Before(deadline) && !progressed {
		mu.Lock()
		for _, ev := range eventLog {
			if ev.ID == string(idCancel) {
				if p, ok := ev.Payload.(*TransferProgress); ok && p.Bytes > 1<<20 {
					progressed = true
				}
			}
		}
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	transfer.Cancel(idCancel)

	waitState(string(idKeep1), "succeeded", 30*time.Second)
	waitState(string(idKeep2), "succeeded", 30*time.Second)
	waitState(string(idCancel), "canceled", 30*time.Second)

	// 传输事件所有者：ID 前缀 xfers-。
	if !strings.HasPrefix(string(idKeep1), "xfers-") {
		t.Fatal("传输事件所有者 ID 异常")
	}

	// 3. 内容校验。
	data1, err := os.ReadFile(filepath.Join(dlDir, "keep1.bin"))
	if err != nil || len(data1) != 2<<20 {
		t.Fatalf("keep1 内容: %v %d", err, len(data1))
	}
	data2, _ := os.ReadFile(filepath.Join(dlDir, "keep2.bin"))
	if len(data2) != 2<<20 {
		t.Fatal("keep2 内容异常")
	}
	if _, err := os.Stat(filepath.Join(dlDir, "cancel.bin")); !os.IsNotExist(err) {
		t.Fatal("取消目标不应存在")
	}

	// 4. 资源回落：浏览/传输管理器清空，服务端会话与连接归零。
	browse.Close()
	transfer.Close()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && (srv.ActiveSessions() != 0 || srv.ConnCount() != 0) {
		time.Sleep(20 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 || srv.ConnCount() != 0 {
		t.Fatalf("资源未回落: sessions=%d conns=%d", srv.ActiveSessions(), srv.ConnCount())
	}

	// 5. 终态唯一性：每个传输 ID 恰一个终态。
	mu.Lock()
	defer mu.Unlock()
	for _, id := range []core.TransferID{idKeep1, idKeep2, idCancel} {
		count := 0
		for _, st := range owners[string(id)] {
			if st == "succeeded" || st == "failed" || st == "canceled" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("传输 %s 终态数 %d ≠ 1", id, count)
		}
	}
}
