package ssh

// G71 · 下载覆盖策略、同目标并发、占用与磁盘失败（Windows 语义报告）。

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

func waitTerminal71(t *testing.T, mu *sync.Mutex, got func() []core.Event, id string, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, ev := range got() {
			if ev.ID == id && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
				return ev
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("传输 %s 未到终态", id)
	return core.Event{}
}

func TestNoConfirmationProtectsExistingFile(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "data.bin"), []byte("remote-new"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "existing.bin")
	if err := os.WriteFile(local, []byte("user-original"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	// 无覆盖确认（Overwrite=false）→ 目标存在时失败。
	id, err := m.DownloadOpts(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"},
		"data.bin", local, DownloadOptions{Overwrite: false}, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	if terminal.State != "failed" || terminal.Err == nil || terminal.Err.Kind != core.ErrState {
		t.Fatalf("未确认覆盖应 failed/state: %+v", terminal)
	}
	data, _ := os.ReadFile(local)
	if string(data) != "user-original" {
		t.Fatalf("用户文件被改动: %q", data)
	}
	// 临时清理。
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatal("临时文件残留")
		}
	}
	// 覆盖确认 → 成功替换。
	id2, err := m.DownloadOpts(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"},
		"data.bin", local, DownloadOptions{Overwrite: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal2 := waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id2), 10*time.Second)
	if terminal2.State != "succeeded" {
		t.Fatalf("确认覆盖应成功: %+v", terminal2)
	}
	data, _ = os.ReadFile(local)
	if string(data) != "remote-new" {
		t.Fatalf("覆盖后内容: %q", data)
	}
}

func TestSameTargetConcurrentAtomicCommit(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	// 两个不同远端内容，同本地目标并发。
	if err := os.WriteFile(filepath.Join(root, "c1.bin"), []byte(strings.Repeat("A", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "c2.bin"), []byte(strings.Repeat("B", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "shared.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	var wg sync.WaitGroup
	ids := make([]core.TransferID, 2)
	for i, remote := range []string{"c1.bin", "c2.bin"} {
		wg.Add(1)
		go func(n int, rp string) {
			defer wg.Done()
			id, err := m.DownloadOpts(context.Background(), ftpTarget(srv), secrets, rp, local,
				DownloadOptions{Overwrite: true}, nil)
			if err == nil {
				ids[n] = id
			}
		}(i, remote)
	}
	wg.Wait() // 仅等待发起；等待两个终态后再关闭
	waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(ids[0]), 30*time.Second)
	waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(ids[1]), 30*time.Second)
	m.Close()
	mu.Lock()
	for _, ev := range got {
		t.Logf("event %s %s err=%v", ev.ID, ev.State, ev.Err)
	}
	mu.Unlock()
	// 原子提交：最终内容是 A* 或 B* 的完整串（无混合）。
	data, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 2<<20 {
		t.Fatalf("长度异常: %d", len(data))
	}
	if !allSame(data, 'A') && !allSame(data, 'B') {
		t.Fatal("提交出现混合内容（非原子）")
	}
	// 无临时残留。
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatal("临时残留")
		}
	}
}

func allSame(data []byte, ch byte) bool {
	for _, b := range data {
		if b != ch {
			return false
		}
	}
	return true
}

func TestDiskFailureKeepsOriginal(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "df.bin"), []byte("remote-df"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "disk.bin")
	if err := os.WriteFile(local, []byte("original-df"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	// 注入提交失败（模拟磁盘错误）。
	m.SetReplaceFileForTest(func(from, to string) error {
		return os.ErrPermission
	})
	id, err := m.DownloadOpts(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"},
		"df.bin", local, DownloadOptions{Overwrite: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	if terminal.State != "failed" {
		t.Fatalf("磁盘失败应 failed: %+v", terminal)
	}
	data, _ := os.ReadFile(local)
	if string(data) != "original-df" {
		t.Fatalf("原文件被改动: %q", data)
	}
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatal("临时残留")
		}
	}
}
