package ssh

// G40 · 下载临时文件落点、目标文件提交、占用与覆盖策略。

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

func TestDownloadOverwriteExistingTarget(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	remote := "over.bin"
	content := "new-download-content-881"
	if err := os.WriteFile(filepath.Join(root, remote), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "target.bin")
	if err := os.WriteFile(local, []byte("old-user-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, remote, local, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitTransferEvent(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	if terminal.State != "succeeded" {
		t.Fatalf("应成功: %+v", terminal)
	}
	data, err := os.ReadFile(local)
	if err != nil || string(data) != content {
		t.Fatalf("覆盖后内容不匹配: %v %q", err, data)
	}
	// 无临时残留。
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatalf("提交后临时文件残留: %s", e.Name())
		}
	}
}

func TestCancelKeepsUserFileReadable(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	big := strings.Repeat("z", 8<<20)
	if err := os.WriteFile(filepath.Join(root, "big2.bin"), []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "user-file.bin")
	const oldContent = "user-keeps-this-content"
	if err := os.WriteFile(local, []byte(oldContent), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "big2.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 等待进度后取消。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		progressing := false
		for _, ev := range got {
			if ev.ID == string(id) && ev.State == "running" {
				if p, ok := ev.Payload.(*TransferProgress); ok && p.Bytes > 1<<20 {
					progressing = true
				}
			}
		}
		mu.Unlock()
		if progressing {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.Cancel(id)
	terminal := waitTransferEvent(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("应取消: %+v", terminal)
	}
	// 用户已有文件仍可读且内容不变。
	data, err := os.ReadFile(local)
	if err != nil {
		t.Fatalf("用户文件应可读: %v", err)
	}
	if string(data) != oldContent {
		t.Fatalf("用户文件被改动: %q", data[:20])
	}
	// 临时文件清理。
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatalf("取消后临时文件残留: %s", e.Name())
		}
	}
}

func TestOccupiedTargetFileFailsClean(t *testing.T) {
	if os.Getenv("OPSTOOL_SKIP_OCCUPIED") == "1" {
		t.Skip("非 Windows 语义差异")
	}
	srv, m, events, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "occ.bin"), []byte("remote-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "occupied.bin")
	if err := os.WriteFile(local, []byte("old-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 占用目标文件（Windows：重命名到被占用文件失败）。
	locker, err := os.OpenFile(local, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Close()

	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "occ.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitTransferEvent(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	if terminal.State != "failed" {
		t.Fatalf("占用目标应失败: %+v", terminal)
	}
	// 旧内容完好、可读；临时文件清理。
	data, err := os.ReadFile(local)
	if err != nil || string(data) != "old-content" {
		t.Fatalf("占用失败后旧文件损坏: %v %q", err, data)
	}
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatalf("失败后临时文件残留: %s", e.Name())
		}
	}
}

func waitTransferEvent(t *testing.T, mu *sync.Mutex, got func() []core.Event, id string, timeout time.Duration) core.Event {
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
	t.Fatalf("传输 %s 未在期限内到达终态", id)
	return core.Event{}
}
