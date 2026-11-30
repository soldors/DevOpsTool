package ssh

// G-SFTP-M1 · 持久任务存储与冷重开服务回归。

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

// taskStoreFixture 打开持久化任务存储 + 管理器（冷重开辅助）。
func taskStoreFixture(t *testing.T, dir string) (*TaskStore, *TransferManager) {
	t.Helper()
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	m, err := NewTransferManagerWithStore(nil, core.NewDispatcher(), store)
	if err != nil {
		t.Fatal(err)
	}
	return store, m
}

// persistentFixture 组合真实回环服务、信任存储与持久化管理器。
func persistentFixture(t *testing.T, storeDir string, trust *sshcfg.Store) (*testSSHServer, *TransferManager, *core.Dispatcher, string, *TaskStore) {
	t.Helper()
	srv := newSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if trust == nil {
		var err error
		trust, err = sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
		if err != nil {
			t.Fatal(err)
		}
	}
	host, port := splitAddr(srv.Addr())
	if err := trust.Confirm(host, port, "ssh-ed25519", srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	store, err := OpenTaskStore(storeDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	events := core.NewDispatcher()
	m, err := NewTransferManagerWithStore(trust, events, store)
	if err != nil {
		t.Fatal(err)
	}
	return srv, m, events, root, store
}

// TestTaskStoreRegisterLoadSequence：登记/读取往返、顺序稳定、同 ID 拒绝。
func TestTaskStoreRegisterLoadSequence(t *testing.T) {
	store, _ := taskStoreFixture(t, t.TempDir())
	spec1 := NewTransferTaskSpec(core.NewAssetID(), core.Target{Host: "h1", Port: 22}, "a.bin", "C:/a.bin", false)
	spec2 := NewTransferTaskSpec(core.NewAssetID(), core.Target{Host: "h2", Port: 22}, "b.bin", "C:/b.bin", true)
	if _, err := store.RegisterTask(spec1, "h1:22 a.bin"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RegisterTask(spec2, "h2:22 b.bin"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RegisterTask(spec1, "dup"); err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("同 ID 重复登记应拒绝: %v", err)
	}
	rec1, err := store.LoadTask(spec1.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if rec1.Spec.TaskID != spec1.TaskID || rec1.State != TaskIdle || rec1.Seq != 1 {
		t.Fatalf("记录往返不符: %+v", rec1)
	}
	list, err := store.ListTasks()
	if err != nil || len(list) != 2 || list[0].Spec.TaskID != spec1.TaskID || list[1].Seq != 2 {
		t.Fatalf("列表顺序应稳定: %+v err=%v", list, err)
	}
}

// TestTaskStoreSingleWriterLock：同一存储只允许一个活跃写者；正常关闭
// 与强制释放（模拟进程退出）都可重新接管。
func TestTaskStoreSingleWriterLock(t *testing.T) {
	dir := t.TempDir()
	store1, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenTaskStore(dir); err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("第二个写者应被拒绝: %v", err)
	}
	if err := store1.Close(); err != nil {
		t.Fatal(err)
	}
	// 正常关闭 → 接管。
	store2, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟进程退出：句柄直接释放（锁文件保留），仍可接管。
	store2.lock.release()
	store3, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatalf("进程退出后应可接管: %v", err)
	}
	if err := store3.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestTaskStoreCorruptAndUnknownVersion：损坏/未知版本记录保留原文并
// 返回分类错误；列表跳过但不重写。
func TestTaskStoreCorruptAndUnknownVersion(t *testing.T) {
	dir := t.TempDir()
	store, _ := taskStoreFixture(t, dir)
	spec := NewTransferTaskSpec(core.NewAssetID(), core.Target{Host: "h", Port: 22}, "a", "C:/a", false)
	if _, err := store.RegisterTask(spec, "d"); err != nil {
		t.Fatal(err)
	}
	file := store.taskFile(spec.TaskID)
	good, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// 损坏。
	if err := os.WriteFile(file, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadTask(spec.TaskID); err == nil || !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("损坏记录应返回 ErrStorage: %v", err)
	}
	// 未知版本。
	if err := os.WriteFile(file, []byte(`{"v":99,"seq":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadTask(spec.TaskID); err == nil || !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("未知版本应返回 ErrStorage: %v", err)
	}
	// 原文保留。
	after, _ := os.ReadFile(file)
	if string(after) != `{"v":99,"seq":1}` {
		t.Fatalf("损坏/未知版本记录被改动: %s", after)
	}
	// 恢复正常后仍可用。
	if err := os.WriteFile(file, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadTask(spec.TaskID); err != nil {
		t.Fatal(err)
	}
}

// TestPersistentManagerColdReopen：真实回环完成一次下载 → 关闭管理器 →
// 冷重开（不联网）：任务原 ID/顺序/尝试保留；显式重试（新服务）接续
// 原链；磁盘上无凭据。
func TestPersistentManagerColdReopen(t *testing.T) {
	storeDir := t.TempDir()
	trust, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv, m, _, root, store := persistentFixture(t, storeDir, trust)
	defer func() { store.Close(); m.Close() }()
	src := filepath.Join(root, "cold.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("C", 64<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "cold.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "cold.bin", local, false)
	if _, err := m.DownloadTask(context.Background(), spec,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
		_, _, lastErr := m.TaskState(spec.TaskID)
		t.Fatalf("首次尝试应成功: state=%s err=%v", st, lastErr)
	}

	// 同会话提交一个注定失败的任务（远端缺失）。
	failSpec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "missing.bin", filepath.Join(t.TempDir(), "missing.bin"), false)
	if _, err := m.DownloadTask(context.Background(), failSpec,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, failSpec.TaskID, 30*time.Second); st != TaskFailed {
		t.Fatalf("远端缺失应失败: %s", st)
	}
	store.Close()
	m.Close()

	// 冷重开 #1（不联网）：查询稳定，原 ID/顺序/尝试保留；零网络；无凭据。
	requestsBefore := srv.SFTPRequests()
	store2, m2, err := reopenPersistent(t, storeDir, trust)
	if err != nil {
		t.Fatal(err)
	}
	state, attemptCount, lastErr := m2.TaskState(spec.TaskID)
	if state != TaskSucceeded || attemptCount != 1 || lastErr != nil {
		t.Fatalf("冷重开状态不符: %s/%d/%v", state, attemptCount, lastErr)
	}
	if got := m2.TaskAttempts(spec.TaskID); len(got) != 1 {
		t.Fatalf("尝试链不符: %v", got)
	}
	if _, ok := m2.TaskSpec(spec.TaskID); !ok {
		t.Fatal("冻结任务应可读")
	}
	if srv.SFTPRequests() != requestsBefore {
		t.Fatalf("冷重开查询不应联网: %d -> %d", requestsBefore, srv.SFTPRequests())
	}
	data, err := os.ReadFile(filepath.Join(storeDir, "tasks", spec.TaskID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "pw-secret") {
		t.Fatal("任务记录落盘包含凭据")
	}
	if _, err := m2.RetryTask(context.Background(), spec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err == nil ||
		!core.IsKind(err, core.ErrState) {
		t.Fatalf("已成功任务应拒绝重试: %v", err)
	}
	if got := m2.TaskAttempts(failSpec.TaskID); len(got) != 1 {
		t.Fatalf("失败任务冷重开应保留原尝试: %v", got)
	}
	m2.Close()
	store2.Close()

	// 冷重开 #2：显式重试接续原链（冻结目标不变——重试写回原服务器；
	// 新 TransferID + 尝试递增）。
	if err := os.WriteFile(filepath.Join(root, "missing.bin"), []byte("retry-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	store3, m3, err := reopenPersistent(t, storeDir, trust)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := m3.RetryTask(context.Background(), failSpec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m3, failSpec.TaskID, 30*time.Second); st != TaskSucceeded {
		_, _, lastErr3 := m3.TaskState(failSpec.TaskID)
		t.Fatalf("显式重试应成功: state=%s err=%v", st, lastErr3)
	}
	all := m3.TaskAttempts(failSpec.TaskID)
	if len(all) != 2 || all[1] != id2 || all[0] == all[1] {
		t.Fatalf("重试应接续原链: %v", all)
	}
	if sha256OfFile(t, failSpec.LocalPath) != sha256OfFile(t, filepath.Join(root, "missing.bin")) {
		t.Fatal("重试交付后目标 SHA256 应与远端一致")
	}
	store3.Close()
	m3.Close()
}

// reopenPersistent 重开持久化管理器（测试辅助）。
func reopenPersistent(t *testing.T, dir string, trust *sshcfg.Store) (*TaskStore, *TransferManager, error) {
	t.Helper()
	store, err := OpenTaskStore(dir)
	if err != nil {
		return nil, nil, err
	}
	t.Cleanup(func() { store.Close() })
	m, err := NewTransferManagerWithStore(trust, core.NewDispatcher(), store)
	if err != nil {
		store.Close()
		return nil, nil, err
	}
	return store, m, nil
}
