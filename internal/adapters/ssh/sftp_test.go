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
	"opstool/internal/core/audit"
	"opstool/internal/core/sshcfg"
)

// sftpFixture 组装带 SFTP 子系统的受控服务与管理器。
func sftpFixture(t *testing.T) (*testSSHServer, *TransferManager, *core.Dispatcher, string) {
	t.Helper()
	srv := newSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	host, port := splitAddr(srv.Addr())
	if err := store.Confirm(host, port, "ssh-ed25519", srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	m := NewTransferManager(store, events)
	t.Cleanup(m.Close)
	return srv, m, events, root
}

func ftpTarget(srv *testSSHServer) core.Target {
	host, port := splitAddr(srv.Addr())
	return core.Target{
		AssetID: core.NewAssetID(), Driver: core.DriverSFTP,
		Host: host, Port: port,
		CredentialRef: "cred-sftp-1",
	}
}

func waitForTransfer(t *testing.T, mu *sync.Mutex, got func() []core.Event, id string, timeout time.Duration) core.Event {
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
	t.Fatalf("传输 %s 未在期限内到达终态: %+v", id, got())
	return core.Event{}
}

func TestListDirWithChineseAndDirs(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	client := New(m.trust)
	sc, err := client.OpenSFTP(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"})
	if err != nil {
		t.Fatalf("打开 SFTP 失败: %v", err)
	}
	defer sc.Close()

	// 准备中文文件名与子目录。
	if err := os.WriteFile(filepath.Join(root, "服务器清单.txt"), []byte("内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "日志目录"), 0o700); err != nil {
		t.Fatal(err)
	}
	entries, err := sc.ListDir(".")
	if err != nil {
		t.Fatalf("列目录失败: %#v", err)
	}
	found := map[string]bool{}
	for _, e := range entries {
		found[e.Name] = true
		if e.Name == "日志目录" && !e.IsDir {
			t.Fatal("目录标志错误")
		}
	}
	if !found["服务器清单.txt"] || !found["日志目录"] {
		t.Fatalf("缺少中文条目: %+v", entries)
	}
	// 刷新语义：重复调用结果一致。
	entries2, err := sc.ListDir(".")
	if err != nil || len(entries2) != len(entries) {
		t.Fatalf("刷新结果不一致: %v", err)
	}
	// 不存在的目录返回 not-found。
	if _, err := sc.ListDir("不存在"); !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("缺失目录应分类 not-found: %v", err)
	}
}

func TestDownloadSuccessAndTempCleanup(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	_ = root
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	content := strings.Repeat("中文内容ABC\n", 100)
	remote := "配置文件.json" // 测试服务端以 sftpRoot 为工作目录
	if err := os.WriteFile(filepath.Join(root, remote), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "out.json")

	started := time.Now()
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"},
		remote, local, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForTransfer(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 5*time.Second)
	if terminal.State != "succeeded" {
		t.Fatalf("应成功: %+v", terminal)
	}
	data, err := os.ReadFile(local)
	if err != nil || string(data) != content {
		t.Fatalf("内容不匹配: %v", err)
	}
	// 临时文件清理。
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sftpdl-*") || strings.Contains(e.Name(), "sftpdl") {
			t.Fatalf("临时文件未清理: %s", e.Name())
		}
	}
	// 审计接线：事件映射为记录且字节数一致。
	rec, ok := audit.RecordForSFTP(terminal, "ops@127.0.0.1:22/"+remote, started)
	if !ok || rec.State != "succeeded" || rec.Counts["bytes"] != int64(len(content)) {
		t.Fatalf("审计记录错误: %+v ok=%v", rec, ok)
	}
}

func TestDownloadProgressAndCancel(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	_ = root
	var mu sync.Mutex
	var got []core.Event
	var lastBytes int64
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		if p, ok := ev.Payload.(*TransferProgress); ok && p.Bytes > lastBytes {
			lastBytes = p.Bytes
		}
		mu.Unlock()
	})
	// 8MB 文件，1MiB 进度粒度。
	big := make([]byte, 8<<20)
	for i := range big {
		big[i] = byte(i % 251)
	}
	remote := "big.bin"
	if err := os.WriteFile(filepath.Join(root, remote), big, 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "big.bin")
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"},
		remote, local, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 等进度超过 1MiB 后取消。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		last := lastBytes
		mu.Unlock()
		if last > 1<<20 {
			m.Cancel(id)
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	terminal := waitForTransfer(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 5*time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("应取消: %+v", terminal)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("取消后不应有目标文件")
	}
	entries, _ := os.ReadDir(filepath.Dir(local))
	for _, e := range entries {
		if strings.Contains(e.Name(), "sftpdl") {
			t.Fatalf("临时文件未清理: %s", e.Name())
		}
	}
}

func TestDownloadMissingFileFailsClean(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	_ = root
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	local := filepath.Join(t.TempDir(), "out.bin")
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"},
		"不存在.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForTransfer(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 5*time.Second)
	if terminal.State != "failed" || terminal.Err == nil || terminal.Err.Kind != core.ErrNotFound {
		t.Fatalf("缺失文件应 failed/not-found: %+v", terminal)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("失败后不应有目标文件")
	}
}

func TestTwoConcurrentDownloads(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	_ = root
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	dir := t.TempDir()
	// 两个文件（其一为中文路径）。
	remoteA := "文件甲.bin"
	remoteB := "file-b.bin"
	contentA := "甲内容"
	contentB := strings.Repeat("B", 5000)
	if err := os.WriteFile(filepath.Join(root, remoteA), []byte(contentA), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, remoteB), []byte(contentB), 0o600); err != nil {
		t.Fatal(err)
	}
	localA := filepath.Join(dir, "a.bin")
	localB := filepath.Join(dir, "b.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	idA, err := m.Download(context.Background(), ftpTarget(srv), secrets, remoteA, localA, nil)
	if err != nil {
		t.Fatal(err)
	}
	idB, err := m.Download(context.Background(), ftpTarget(srv), secrets, remoteB, localB, nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
	termA := waitForTransfer(t, &mu, snapshot, string(idA), 10*time.Second)
	termB := waitForTransfer(t, &mu, snapshot, string(idB), 10*time.Second)
	if termA.State != "succeeded" || termB.State != "succeeded" {
		t.Fatalf("并发下载应都成功: %s / %s", termA.State, termB.State)
	}
	dataA, err1 := os.ReadFile(localA)
	dataB, err2 := os.ReadFile(localB)
	if err1 != nil || string(dataA) != contentA {
		t.Fatalf("A 内容错误: %v", err1)
	}
	if err2 != nil || string(dataB) != contentB {
		t.Fatalf("B 内容错误: %v", err2)
	}
}

func TestAuthFailureOnDownload(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	remote := "x.bin"
	if err := os.WriteFile(filepath.Join(root, "x.bin"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "x.bin")
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "WRONG"},
		remote, local, nil)
	if err != nil {
		t.Fatalf("异步发起不应直接报错: %v", err)
	}
	terminal := waitForTransfer(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 5*time.Second)
	if terminal.Err == nil || terminal.Err.Kind != core.ErrAuth {
		t.Fatalf("认证失败应分类 auth: %+v", terminal.Err)
	}
	m.Close()
}
