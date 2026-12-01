package ssh

// G113 · 空阶段停止恢复、即时审计锁内捕获与回调行为回归。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
)

// TestSFTPG112FixEmptyPhaseStopsRecovery：空阶段按拨号前中断处理，
// 成功写回 failed 后立即返回，残留摘要不能触发第二次判定（G113）。
func TestSFTPG112FixEmptyPhaseStopsRecovery(t *testing.T) {
	dir := t.TempDir()
	data := []byte("existing target")
	writeM2Scene(t, dir, m2Scene{attemptID: "review", target: filepath.Join(dir, "out"), tempData: data, targetNow: data})
	id := taskIDOfScene(t, dir)
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rec, err := store.LoadTask(id)
	if err != nil {
		t.Fatal(err)
	}
	rec.Phase = ""
	rec.PhaseXfer = ""
	if err := store.SaveTask(id, rec); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewTransferManagerWithStore(nil, nil, store)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	state, _, _ := mgr.TaskState(id)
	persisted, err := store.LoadTask(id)
	if err != nil {
		t.Fatal(err)
	}
	if state != TaskFailed || persisted.State != TaskFailed || persisted.Attempts[0].State != TaskFailed {
		t.Fatalf("empty phase with left-over digest: manager=%s disk=%s attempt=%s", state, persisted.State, persisted.Attempts[0].State)
	}
}

// TestSFTPG112EmptyPhaseResidualDigestStopsSecondDetermination：空阶段
// 写回 failed 后立即返回——残留摘要不能触发第二次判定（G113）。
// 连续两次冷重开状态一致；G114：尝试为真实失败终态，对账如实补写
// 失败审计（不预置标记），重复对账幂等。
func TestSFTPG112EmptyPhaseResidualDigestStopsSecondDetermination(t *testing.T) {
	dir := t.TempDir()
	data := []byte("existing target")
	writeM2Scene(t, dir, m2Scene{attemptID: "review", target: filepath.Join(dir, "out"), tempData: data, targetNow: data})
	id := taskIDOfScene(t, dir)
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rec, err := store.LoadTask(id)
	if err != nil {
		t.Fatal(err)
	}
	rec.Phase = ""
	rec.PhaseXfer = ""
	if err := store.SaveTask(id, rec); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewTransferManagerWithStore(nil, nil, store)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	state, _, _ := mgr.TaskState(id)
	persisted, err := store.LoadTask(id)
	if err != nil {
		t.Fatal(err)
	}
	if state != TaskFailed || persisted.State != TaskFailed || persisted.Attempts[0].State != TaskFailed {
		t.Fatalf("empty phase with left-over digest: manager=%s disk=%s attempt=%s", state, persisted.State, persisted.Attempts[0].State)
	}
	// G114：未写审计不得预置标记。
	if persisted.Attempts[0].AuditWritten {
		t.Fatal("对账前不得预置 AuditWritten=true")
	}
	// 连续两次冷重开状态一致。
	store.Close()
	mgr.Close()
	store2, mgr2, err := reopenPersistent(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	defer mgr2.Close()
	state2, _, _ := mgr2.TaskState(id)
	if state2 != TaskFailed {
		t.Fatalf("第二次冷重开应保持 failed: %s", state2)
	}
	// 对账如实补写一条失败审计（真实终态，非编造）。
	auditStore, err := audit.OpenWithOptions(filepath.Join(t.TempDir(), "audit.jsonl"), audit.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer auditStore.Close()
	auditSvc := audit.NewService(auditStore)
	n, err := mgr2.ReconcileAudit(m3AuditWriteFunc(auditSvc))
	if err != nil || n != 1 {
		t.Fatalf("空阶段失败终态应补写 1 条: n=%d err=%v", n, err)
	}
	recs, total, _ := auditStore.Query(audit.Filter{CorrIDs: []string{id}}, audit.QueryPage{Limit: 10})
	if total != 1 || len(recs) != 1 {
		t.Fatalf("空阶段应恰一条失败审计: %d", total)
	}
	if recs[0].State != "failed" || recs[0].ErrorKind != "storage" {
		t.Fatalf("失败审计不符: state=%s errKind=%s", recs[0].State, recs[0].ErrorKind)
	}
	// 标记与实际记录一致：AuditWritten=true。
	stored, err := store2.LoadTask(id)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Attempts[0].AuditWritten {
		t.Fatal("补写后应标记 AuditWritten=true")
	}
	// 重复对账幂等：零新增。
	n2, err := mgr2.ReconcileAudit(m3AuditWriteFunc(auditSvc))
	if err != nil || n2 != 0 {
		t.Fatalf("重复对账应零写入: n=%d err=%v", n2, err)
	}
	_, total, _ = auditStore.Query(audit.Filter{CorrIDs: []string{id}}, audit.QueryPage{Limit: 10})
	if total != 1 {
		t.Fatalf("重复对账后应仍恰一条: %d", total)
	}
}

// TestSFTPG112ImmediateAuditCapturedUnderLock：即时审计回调在 m.mu 内
// 捕获、解锁后调用——阻塞回调期间 TaskState 可查询、RetryTask 可调用、
// 回调替换不影响已进行的审计；按 TransferID 合并审计标记。
func TestSFTPG112ImmediateAuditCapturedUnderLock(t *testing.T) {
	storeDir := t.TempDir()
	srv, m, _, root, store := persistentFixture(t, storeDir, nil)
	defer func() { store.Close(); m.Close() }()
	if err := os.WriteFile(filepath.Join(root, "audit-m3.bin"),
		[]byte(strings.Repeat("A", 8<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "audit-m3.bin",
		filepath.Join(t.TempDir(), "audit-m3.bin"), false)

	// 阻塞回调：验证回调期间 TaskState 可查询、RetryTask 可调用。
	entered := make(chan struct{})
	release := make(chan struct{})
	var callbackCalls int32
	blocked := func(req TaskAuditRequest) (bool, error) {
		atomic.AddInt32(&callbackCalls, 1)
		close(entered)
		<-release
		return true, nil
	}
	m.AttachAudit(blocked)

	if _, err := m.DownloadTask(context.Background(), spec,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("下载应成功: %s", st)
	}
	<-entered

	// 回调期间：TaskState 可查询。
	state, _, _ := m.TaskState(spec.TaskID)
	if state != TaskSucceeded {
		t.Fatalf("回调期间 TaskState 应可读: %s", state)
	}

	// 回调期间：RetryTask 可调用（成功任务应拒绝）。
	if _, err := m.RetryTask(context.Background(), spec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err == nil ||
		!core.IsKind(err, core.ErrState) {
		t.Fatal("回调期间已成功任务应拒绝重试")
	}

	// 替换回调：新回调不影响已进行的审计。
	replacement := func(req TaskAuditRequest) (bool, error) {
		atomic.AddInt32(&callbackCalls, 1)
		return true, nil
	}
	m.AttachAudit(replacement)
	close(release)

	// 等 reconcileTaskAuditF 完成。
	time.Sleep(100 * time.Millisecond)
	// TransferID 合并：AuditWritten 已标记。
	if stored, err := storeLoad(t, storeDir, spec.TaskID); err != nil {
		t.Fatal(err)
	} else if !stored.Attempts[0].AuditWritten {
		t.Fatal("AuditWritten 应已标记")
	}
	// 替换后的回调未被额外调用（只有阻塞回调的 1 次）。
	if atomic.LoadInt32(&callbackCalls) != 1 {
		t.Fatalf("回调替换不应产生额外调用: %d", atomic.LoadInt32(&callbackCalls))
	}
	// 审计记录已写入（JSONL 中 auditWritten 标记）。
	data, err := os.ReadFile(filepath.Join(storeDir, "tasks", spec.TaskID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"auditWritten":true`) {
		t.Fatal("任务记录未标记审计已写入")
	}
}
