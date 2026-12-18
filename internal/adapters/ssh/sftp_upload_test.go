package ssh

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

// sftpUploadEvents 收集事件并按 ID 等待终态（上传进度/终态共用）。
func sftpUploadEvents(events *core.Dispatcher) (*sync.Mutex, *[]core.Event) {
	var mu sync.Mutex
	got := []core.Event{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	return &mu, &got
}

func TestSFTPUploadStreamsAndCommits(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	mu, got := sftpUploadEvents(events)
	local := filepath.Join(t.TempDir(), "release.txt")
	content := strings.Repeat("ops-tool-upload-", 4096)
	if err := os.WriteFile(local, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var progressCalls int
	var muProg sync.Mutex
	id, err := m.Upload(context.Background(), ftpTarget(srv),
		core.Secrets{"username": "ops", "password": "pw-secret"}, local, "release.txt", UploadOpts{},
		func(p TransferProgress) {
			muProg.Lock()
			progressCalls++
			if !p.Upload {
				t.Errorf("进度事件未标记上传方向")
			}
			muProg.Unlock()
		})
	if err != nil {
		t.Fatalf("上传启动失败: %v", err)
	}
	ev := waitForTransfer(t, mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), *got...)
	}, string(id), 8*time.Second)
	if ev.State != "succeeded" {
		t.Fatalf("上传终态=%s err=%v", ev.State, ev.Err)
	}
	out, ok := ev.Payload.(*TransferOutcome)
	if !ok || out == nil || !out.Upload || out.Bytes != int64(len(content)) {
		t.Fatalf("上传终态载荷不正确: %#v", ev.Payload)
	}
	if out.AuditDirection() != "upload" {
		t.Fatalf("审计方向=%q", out.AuditDirection())
	}
	muProg.Lock()
	calls := progressCalls
	muProg.Unlock()
	if calls == 0 {
		t.Fatal("未收到上传进度回调")
	}
	data, err := os.ReadFile(filepath.Join(root, "release.txt"))
	if err != nil || string(data) != content {
		t.Fatalf("远端文件内容不符: err=%v len=%d", err, len(data))
	}
	// 临时文件不得残留。
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("上传成功后残留临时文件: %s", e.Name())
		}
	}
}

func TestSFTPUploadRefusesExistingUnlessOverwrite(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	mu, got := sftpUploadEvents(events)
	if err := os.WriteFile(filepath.Join(root, "report.txt"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(local, []byte("new-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := m.Upload(context.Background(), ftpTarget(srv),
		core.Secrets{"username": "ops", "password": "pw-secret"}, local, "report.txt", UploadOpts{}, nil)
	if err != nil {
		t.Fatalf("上传启动失败: %v", err)
	}
	ev := waitForTransfer(t, mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), *got...)
	}, string(id), 8*time.Second)
	if ev.State != "failed" || !IsUploadTargetExists(ev.Err) {
		t.Fatalf("目标存在应返回可识别拒绝错误: state=%s err=%v", ev.State, ev.Err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "report.txt")); string(data) != "old" {
		t.Fatalf("默认拒绝覆盖时改动了原文件: %q", data)
	}
	mu.Lock()
	*got = nil
	mu.Unlock()
	id, err = m.Upload(context.Background(), ftpTarget(srv),
		core.Secrets{"username": "ops", "password": "pw-secret"}, local, "report.txt", UploadOpts{Overwrite: true}, nil)
	if err != nil {
		t.Fatalf("覆盖上传启动失败: %v", err)
	}
	ev = waitForTransfer(t, mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), *got...)
	}, string(id), 8*time.Second)
	if ev.State != "succeeded" {
		t.Fatalf("确认覆盖后上传失败: %s %v", ev.State, ev.Err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "report.txt")); string(data) != "new-content" {
		t.Fatalf("覆盖后内容不符: %q", data)
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("覆盖上传后残留临时文件: %s", e.Name())
		}
	}
}

func TestSFTPUploadCancelCleansTemp(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	mu, got := sftpUploadEvents(events)
	local := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(local, make([]byte, 4<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	id, err := m.Upload(context.Background(), ftpTarget(srv),
		core.Secrets{"username": "ops", "password": "pw-secret"}, local, "big.bin", UploadOpts{},
		func(p TransferProgress) {
			if p.Bytes > 0 {
				select {
				case started <- struct{}{}:
				default:
				}
				<-release
			}
		})
	if err != nil {
		t.Fatalf("上传启动失败: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("未等到首个上传进度")
	}
	m.Cancel(id)
	close(release)
	ev := waitForTransfer(t, mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), *got...)
	}, string(id), 8*time.Second)
	if out, ok := ev.Payload.(*TransferOutcome); !ok || out.Bytes != 32*1024 {
		t.Fatalf("取消后已传字节不符: %+v", ev.Payload)
	}
	if ev.State != "canceled" {
		t.Fatalf("取消后终态=%s err=%v", ev.State, ev.Err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "big.bin")); !os.IsNotExist(statErr) {
		t.Fatalf("取消上传后不应留下目标文件: %v", statErr)
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		t.Fatalf("取消上传后残留临时文件: %s", e.Name())
	}
}

func TestSFTPUploadConcurrentTarget(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	mu, got := sftpUploadEvents(events)
	local := filepath.Join(t.TempDir(), "new.txt")
	if err := os.WriteFile(local, []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "new.txt")
	id, err := m.Upload(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, local, "new.txt", UploadOpts{}, func(p TransferProgress) {
		if p.Bytes > 0 {
			if err := os.WriteFile(target, []byte("other"), 0600); err != nil {
				t.Error(err)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := waitForTransfer(t, mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), *got...)
	}, string(id), 8*time.Second)
	if ev.State != "failed" || !IsUploadTargetExists(ev.Err) {
		t.Fatalf("unexpected state: %v", ev)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "other" {
		t.Fatalf("target lost: %q %v", data, err)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 1 {
		t.Fatalf("temp file leak: %v %v", files, err)
	}
}

func TestSFTPUploadCancelStalledSubsystem(t *testing.T) {
	srv, m, events, _ := sftpFixture(t)
	srv.SetStallSFTP(true)
	mu, got := sftpUploadEvents(events)
	id, err := m.Upload(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "local.txt", "remote.txt", UploadOpts{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for srv.SFTPRequests() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if srv.SFTPRequests() == 0 {
		t.Fatal("SFTP 子系统未收到请求")
	}
	m.Cancel(id)
	ev := waitForTransfer(t, mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), *got...)
	}, string(id), 5*time.Second)
	if ev.State != "canceled" {
		t.Fatalf("取消卡住的握手后状态错误: %v", ev)
	}
}
