package ssh

// G115 · 存储关闭检查与写入共用临界区回归。
//
// SaveTask / RegisterTask 的关闭检查原在 s.mu 之外（TOCTOU）：排队在
// Close 之前的旧写入会在 Close 完成后获锁写入，越过关闭存活到新实例。
// 检查移入与 Close 共用的 s.mu 临界区后，检查与写入原子——Close 先于
// 排队中的保存/登记完成时，旧写入必然返回 ErrState，磁盘字节与登记顺
// 序保持原样。
//
// 确定性构造：测试持有 s.mu → 排队 Close（栈门等待其阻塞）→ 排队旧写
// 入（栈门等待其阻塞）→ 持有两等待者 2ms（超过 1ms 阈值，互斥量进入
// 饥饿模式，解锁按 FIFO 直接让位：Close 先完成整个临界区，旧写入随后
// 获锁时必然看到 closed）→ 解锁。

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// g115WaitStoreWriterQueued 有界轮询 goroutine 堆栈，等待 name 对应的
// TaskStore 方法阻塞在 s.mu 上（排队确立后再继续，保证构造确定性）。
func g115WaitStoreWriterQueued(t *testing.T, name string) {
	t.Helper()
	var buf [256 << 10]byte
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		dump := string(buf[:runtime.Stack(buf[:], true)])
		for _, block := range strings.Split(dump, "\n\n") {
			if strings.Contains(block, "[sync.Mutex.Lock]") && strings.Contains(block, "(*TaskStore)."+name+"(") {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s 从未排队", name)
}

// g115QueueCloseBeforeWriter 持有 s.mu 排队 Close 与 writer（name 为写
// 入方法名，堆栈门匹配用），饥饿模式 FIFO 让位保证 Close 的临界区先于
// writer 完成；返回两者的错误通道。
func g115QueueCloseBeforeWriter(t *testing.T, store *TaskStore, name string, writer func() error) (closing, writing chan error) {
	t.Helper()
	store.mu.Lock()
	closing, writing = make(chan error, 1), make(chan error, 1)
	go func() { closing <- store.Close() }()
	g115WaitStoreWriterQueued(t, "Close")
	go func() { writing <- writer() }()
	g115WaitStoreWriterQueued(t, name)
	// 两个等待者均超过 1ms → 饥饿模式 → 解锁按排队顺序让位。
	time.Sleep(2 * time.Millisecond)
	store.mu.Unlock()
	return closing, writing
}

// TestSFTPG115CloseBeforeQueuedSaveStaleWriteRejected：Close 先于排队中
// 的保存完成 → 旧写入返回 ErrState，新实例读到的记录字节原样。
func TestSFTPG115CloseBeforeQueuedSaveStaleWriteRejected(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	spec := NewTransferTaskSpec(core.NewAssetID(), core.Target{}, "seq-save.bin",
		filepath.Join(dir, "dest"), false)
	if _, err := store.RegisterTask(spec, "original"); err != nil {
		t.Fatal(err)
	}
	id := spec.TaskID
	before, err := os.ReadFile(store.taskFile(id))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := store.LoadTask(id)
	if err != nil {
		t.Fatal(err)
	}
	rec.TargetDisplay = "stale writer"

	closing, saving := g115QueueCloseBeforeWriter(t, store, "SaveTask", func() error {
		return store.SaveTask(id, rec)
	})
	if err := <-closing; err != nil {
		t.Fatal(err)
	}
	if err := <-saving; !core.IsKind(err, core.ErrState) {
		t.Fatalf("排队旧保存应返回 ErrState: %v", err)
	}

	// 新实例接管：记录字节与关闭前逐字节一致（旧写入未存活）。
	fresh, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	after, err := os.ReadFile(fresh.taskFile(id))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("关闭后记录字节被旧写入改写")
	}
	if stored, err := fresh.LoadTask(id); err != nil || stored.TargetDisplay != "original" {
		t.Fatalf("新实例应读到原记录: %q err=%v", stored.TargetDisplay, err)
	}
}

// TestSFTPG115CloseBeforeQueuedRegisterOrderPreserved：Close 先于排队中
// 的登记完成 → 旧登记返回 ErrState；登记顺序保持原样——新实例只见原
// 任务，且以原序号续接重新登记同一身份。
func TestSFTPG115CloseBeforeQueuedRegisterOrderPreserved(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	spec := NewTransferTaskSpec(core.NewAssetID(), core.Target{}, "seq-first.bin",
		filepath.Join(dir, "dest"), false)
	if seq, err := store.RegisterTask(spec, "first"); err != nil || seq != 1 {
		t.Fatalf("首次登记应序号 1: seq=%d err=%v", seq, err)
	}
	stale := NewTransferTaskSpec(core.NewAssetID(), core.Target{}, "seq-second.bin",
		filepath.Join(dir, "dest2"), false)
	stale.TaskID = spec.TaskID + "-two" // 排队登记将占用的任务身份

	closing, registering := g115QueueCloseBeforeWriter(t, store, "RegisterTask", func() error {
		_, err := store.RegisterTask(stale, "stale")
		return err
	})
	if err := <-closing; err != nil {
		t.Fatal(err)
	}
	if err := <-registering; !core.IsKind(err, core.ErrState) {
		t.Fatalf("排队旧登记应返回 ErrState: %v", err)
	}

	// 新实例接管：仅见原任务；同一身份按原顺序续接序号 2。
	fresh, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	tasks, err := fresh.ListTasks()
	if err != nil || len(tasks) != 1 || tasks[0].Spec.TaskID != spec.TaskID {
		t.Fatalf("排队旧登记不应落盘: n=%d err=%v", len(tasks), err)
	}
	seq, err := fresh.RegisterTask(stale, "second")
	if err != nil || seq != 2 {
		t.Fatalf("登记顺序应原样续接: seq=%d err=%v", seq, err)
	}
	tasks, err = fresh.ListTasks()
	if err != nil || len(tasks) != 2 ||
		tasks[0].Spec.TaskID != spec.TaskID || tasks[1].Spec.TaskID != stale.TaskID {
		t.Fatalf("登记顺序不符: %d err=%v", len(tasks), err)
	}
}
