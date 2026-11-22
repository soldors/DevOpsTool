package ssh

// G41 · 传输总量/节流进度/取消/晚到网络读与断线闭环。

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

func bigRemoteFile(t *testing.T, root, name string, sizeMB int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(strings.Repeat("B", sizeMB<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSameNameDoubleTasksDistinctIDs(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	bigRemoteFile(t, root, "same.bin", 8)
	localA := filepath.Join(t.TempDir(), "a-same.bin")
	localB := filepath.Join(t.TempDir(), "b-same.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
	idA, err := m.Download(context.Background(), ftpTarget(srv), secrets, "same.bin", localA, nil)
	if err != nil {
		t.Fatal(err)
	}
	idB, err := m.Download(context.Background(), ftpTarget(srv), secrets, "same.bin", localB, nil)
	if err != nil {
		t.Fatal(err)
	}
	if idA == idB {
		t.Fatal("同名双任务 ID 必须不同")
	}
	termA := waitTransferEvent(t, &mu, snapshot, string(idA), 30*time.Second)
	termB := waitTransferEvent(t, &mu, snapshot, string(idB), 30*time.Second)
	if termA.State != "succeeded" || termB.State != "succeeded" {
		t.Fatalf("双任务应都成功: %s / %s", termA.State, termB.State)
	}
	// 各自目标内容一致。
	for _, p := range []string{localA, localB} {
		data, err := os.ReadFile(p)
		if err != nil || len(data) != 8<<20 {
			t.Fatalf("内容不完整 %s: %v", p, err)
		}
	}
	// 事件不串扰：A 的进度只归属 A。
	for _, ev := range snapshot() {
		if p, ok := ev.Payload.(*TransferProgress); ok {
			if ev.ID == string(idA) && p.TransferID != idA {
				t.Fatal("进度归属串扰")
			}
			if ev.ID == string(idB) && p.TransferID != idB {
				t.Fatal("进度归属串扰")
			}
		}
	}
}

func TestProgressThrottled(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	bigRemoteFile(t, root, "th.bin", 8) // 8MiB → 预期 ≤9 个进度事件
	local := filepath.Join(t.TempDir(), "th.bin")
	var mu sync.Mutex
	var eventLog []core.Event
	progressEvents := 0
	monotonic := true
	last := int64(-1)
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		defer mu.Unlock()
		eventLog = append(eventLog, ev)
		if p, ok := ev.Payload.(*TransferProgress); ok {
			progressEvents++
			if p.Bytes <= last {
				monotonic = false
			}
			last = p.Bytes
		}
	})
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "th.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), eventLog...)
	}
	waitTransferEvent(t, &mu, snapshot, string(id), 60*time.Second)
	if !monotonic {
		t.Fatal("进度字节数应单调递增")
	}
	if progressEvents > 12 { // 8MiB / 1MiB = 8 + 余量
		t.Fatalf("进度事件未节流: %d", progressEvents)
	}
}

func TestDisconnectInterruptsWait(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	bigRemoteFile(t, root, "drop.bin", 32) // 32MiB：拉长传输
	local := filepath.Join(t.TempDir(), "drop.bin")
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "drop.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 等进度出现后突然断开服务端监听（模拟网络断线）。
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		progressing := false
		for _, ev := range got {
			if p, ok := ev.Payload.(*TransferProgress); ok && p.Bytes > 1<<20 {
				progressing = true
			}
		}
		mu.Unlock()
		if progressing {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	srv.CloseConns() // 断开：未完成的读取被打断
	terminal := waitTransferEvent(t, &mu, snapshot, string(id), 15*time.Second)
	if terminal.State != "failed" && terminal.State != "canceled" {
		t.Fatalf("断线应有可判定终态: %+v", terminal)
	}
	// 临时文件清理、目标不存在。
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("断线后不应有目标文件")
	}
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatalf("断线后临时文件残留: %s", e.Name())
		}
	}
}

func TestRepeatedCancelAndConcurrentClose(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	bigRemoteFile(t, root, "cc.bin", 32)
	local := filepath.Join(t.TempDir(), "cc.bin")
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "cc.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 重复取消 + 并发关闭。
	go m.Cancel(id)
	go m.Cancel(id)
	m.Cancel(id)
	m.Close()
	terminal := waitTransferEvent(t, &mu, snapshot, string(id), 10*time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("应取消: %+v", terminal)
	}
	// 终态唯一。
	count := 0
	for _, ev := range snapshot() {
		if ev.ID == string(id) && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("终态数 %d ≠ 1", count)
	}
	// 无临时残留、目标不存在。
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("取消后不应有目标文件")
	}
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatalf("并发关闭后临时文件残留: %s", e.Name())
		}
	}
}
