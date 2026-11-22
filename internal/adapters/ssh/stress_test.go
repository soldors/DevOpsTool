package ssh

// G44 · 协议任务快速创建/取消/断开的压测与资源回收测量。
//
// 并发检测说明：本项目 CGO_ENABLED=0，Go 竞态检测器（-race）不可用；
// 以重复运行与终态唯一性断言作为实际可用的并发检查手段（见 PROGRESS.md）。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestStressSessionCycles(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	m := NewManager(store, core.NewDispatcher())
	defer m.Close()

	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	const cycles = 20
	started := time.Now()
	for i := 0; i < cycles; i++ {
		id, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
		if err != nil {
			t.Fatalf("周期 %d 启动失败: %v", i, err)
		}
		if sess.Generation != 1 {
			t.Fatalf("周期 %d 代次错误: %d", i, sess.Generation)
		}
		if err := sess.Close(); err != nil {
			t.Fatalf("周期 %d 关闭失败: %v", i, err)
		}
		if _, ok := m.Get(id); ok {
			t.Fatalf("周期 %d 会话未从管理器移除", i)
		}
	}
	elapsed := time.Since(started)
	// 资源回落。
	if m.Count() != 0 {
		t.Fatalf("会话残留: %d", m.Count())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && (srv.ActiveSessions() != 0 || srv.ConnCount() != 0) {
		time.Sleep(20 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 {
		t.Fatalf("服务端会话残留: %d", srv.ActiveSessions())
	}
	if srv.ConnCount() != 0 {
		t.Fatalf("连接残留: %d", srv.ConnCount())
	}
	t.Logf("G44 会话压测：%d 次快速创建/关闭耗时 %v（均 %v/次）", cycles, elapsed, elapsed/cycles)
}

func TestStressDownloadCancelCycles(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	bigRemoteFile(t, root, "stress.bin", 32)
	localDir := t.TempDir()
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	const cycles = 8
	var mu sync.Mutex
	terminals := map[string][]string{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled" {
			terminals[ev.ID] = append(terminals[ev.ID], ev.State)
		}
		mu.Unlock()
	})
	started := time.Now()
	ids := make([]core.TransferID, cycles)
	for i := 0; i < cycles; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		id, err := m.Download(ctx, ftpTarget(srv), secrets, "stress.bin",
			filepath.Join(localDir, fmt.Sprintf("out-%d.bin", i)), func(TransferProgress) { cancel() })
		if err != nil {
			t.Fatalf("周期 %d 发起失败: %v", i, err)
		}
		ids[i] = id
	}
	// 全部到达 canceled 终态（唯一）。
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := 0
		for _, id := range ids {
			if states, ok := terminals[string(id)]; ok && len(states) == 1 && states[0] == "canceled" {
				done++
			}
		}
		mu.Unlock()
		if done == cycles {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.Close()
	elapsed := time.Since(started)

	mu.Lock()
	defer mu.Unlock()
	for _, id := range ids {
		states, ok := terminals[string(id)]
		if !ok || len(states) != 1 || states[0] != "canceled" {
			t.Fatalf("周期 %s 终态异常: %v", id, states)
		}
	}
	// 临时文件与目标回落。
	entries, _ := os.ReadDir(localDir)
	tempLeft, targetLeft := 0, 0
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			tempLeft++
		} else {
			targetLeft++
		}
	}
	if tempLeft != 0 || targetLeft != 0 {
		t.Fatalf("临时/目标文件残留: temp=%d target=%d", tempLeft, targetLeft)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && srv.ConnCount() != 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if srv.ConnCount() != 0 {
		t.Fatalf("连接残留: %d", srv.ConnCount())
	}
	t.Logf("G44 传输压测：%d 个 32MiB 下载的快速取消周期耗时 %v；临时残留 0、目标残留 0、连接 0", cycles, elapsed)
}

func TestStressBrowseCycles(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	for i := 0; i < 2000; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("s%05d", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	const cycles = 10
	started := time.Now()
	for i := 0; i < cycles; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		id, err := m.ListDir(ctx, ftpTarget(srv), secrets, ".")
		if err != nil {
			t.Fatalf("周期 %d 发起失败: %v", i, err)
		}
		time.Sleep(10 * time.Millisecond)
		cancel()
		waitBrowse(t, rec, id, 10*time.Second)
	}
	elapsed := time.Since(started)
	if m.Active() != 0 {
		t.Fatalf("浏览残留: %d", m.Active())
	}
	t.Logf("G44 浏览压测：%d 次快速发起/取消耗时 %v（均 %v/次）", cycles, elapsed, elapsed/cycles)
}
