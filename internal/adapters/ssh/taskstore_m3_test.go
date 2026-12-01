package ssh

// G-SFTP-M3 · 持久任务与审计对账回归：RefID=TransferID、CorrID=TaskID、
// AttemptIndex 尝试序号；终态先可读再写审计；冷重开补记幂等；未知提交
// 状态不编造终态；审计落盘无凭据。

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/sshcfg"
)

// m3Fixture 组合持久化管理器 + 审计服务（回环服务独立起停）。
// m3AuditWriteFunc 把 audit.Service 包装为 TaskAuditWriteFunc 回调。
func m3AuditWriteFunc(svc *audit.Service) TaskAuditWriteFunc {
	return func(req TaskAuditRequest) (bool, error) {
		ev := core.Event{
			Kind: core.EventSFTP, ID: req.TransferID, State: req.State,
			CorrID: req.TaskID, Attempt: req.Attempt,
		}
		if req.ErrKind != "" {
			ev.Err = &core.Error{Kind: core.ErrorKind(req.ErrKind), Op: "sftp.download", Message: req.ErrMessage}
		}
		outcome := &TransferOutcome{
			TransferID: core.TransferID(req.TransferID), RemotePath: req.RemotePath,
			LocalPath: req.LocalPath, Bytes: req.Bytes, Elapsed: req.Elapsed,
			CompletedAt: req.FinishedAt, TaskID: req.TaskID, AttemptIndex: req.Attempt,
		}
		ev.Payload = outcome
		rec, ok := audit.RecordForSFTPCorrelated(ev, req.Target, req.TaskID, req.StartedAt)
		if !ok {
			return false, nil
		}
		return svc.RecordOnce(rec)
	}
}

func m3Fixture(t *testing.T, storeDir string, auditDir string, maxAuditBytes int64) (*testSSHServer, *TransferManager, *audit.Store, *audit.Service, string, *TaskStore) {
	t.Helper()
	srv := newSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	trust, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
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
	auditOpts := audit.Options{}
	if maxAuditBytes > 0 {
		auditOpts.MaxBytes = maxAuditBytes
	}
	auditStore, err := audit.OpenWithOptions(filepath.Join(auditDir, "history.jsonl"), auditOpts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { auditStore.Close() })
	auditSvc := audit.NewService(auditStore)
	m, err := NewTransferManagerWithStore(trust, core.NewDispatcher(), store)
	if err != nil {
		t.Fatal(err)
	}
	m.AttachAudit(m3AuditWriteFunc(auditSvc))
	return srv, m, auditStore, auditSvc, root, store
}

// TestM3AuditImmediateReconciliation：下载成功 → 任务状态可读后审计
// 即时写入；RefID=TransferID、CorrID=TaskID、Attempt=1；记录无凭据。
func TestM3AuditImmediateReconciliation(t *testing.T) {
	storeDir := t.TempDir()
	auditDir := t.TempDir()
	srv, m, auditStore, _, root, _ := m3Fixture(t, storeDir, auditDir, 0)
	src := filepath.Join(root, "m3.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("M", 50<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "m3.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "m3.bin", local, false)
	if _, err := m.DownloadTask(context.Background(), spec,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("下载应成功: %s", st)
	}
	// 按 CorrID 查询。终态先可读 → 再写审计（M3 契约）：即时审计在
	// 终态发布后的解锁阶段落盘，查询需有界轮询等待写入完成。
	var recs []audit.Record
	var total int
	auditDeadline := time.Now().Add(5 * time.Second)
	for {
		var err error
		recs, total, err = auditStore.Query(audit.Filter{CorrIDs: []string{spec.TaskID}}, audit.QueryPage{Limit: 10})
		if err == nil && total == 1 && len(recs) == 1 {
			break
		}
		if time.Now().After(auditDeadline) {
			t.Fatalf("审计应恰一条: total=%d err=%v", total, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	rec := recs[0]
	if rec.RefID != string(m.TaskAttempts(spec.TaskID)[0]) {
		t.Fatalf("RefID 应为 TransferID: %s", rec.RefID)
	}
	if rec.CorrID != spec.TaskID {
		t.Fatalf("CorrID 应为 TaskID: %s", rec.CorrID)
	}
	if rec.Counts["attempt"] != 1 {
		t.Fatalf("attempt 应为 1: %v", rec.Counts)
	}
	if rec.State != "succeeded" {
		t.Fatalf("终态不符: %s", rec.State)
	}
	// 无凭据。
	if strings.Contains(rec.Target, "pw-secret") || strings.Contains(rec.Message, "pw-secret") {
		t.Fatal("审计记录包含凭据")
	}
	// 任务记录中审计已标记写入。
	stored, err := storeLoad(t, storeDir, spec.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Attempts) != 1 || !stored.Attempts[0].AuditWritten {
		t.Fatal("任务记录应标记审计已写入")
	}
}

func storeLoad(t *testing.T, dir, taskID string) (storedTaskV1, error) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "tasks", taskID+".json"))
	if err != nil {
		return storedTaskV1{}, err
	}
	var rec storedTaskV1
	if err := json.Unmarshal(data, &rec); err != nil {
		return storedTaskV1{}, err
	}
	return rec, nil
}

// TestM3AuditDeferredReconciliation：审计后挂（管理器未附加审计）→
// 任务与文件结果保留；冷重开 + ReconcileAudit 幂等补写；重复对账不
// 重复写。
func TestM3AuditDeferredReconciliation(t *testing.T) {
	storeDir := t.TempDir()
	auditDir := t.TempDir()
	srv, m, auditStore, _, root, taskStore := m3Fixture(t, storeDir, auditDir, 0)
	// 不附加审计（m3Fixture 已附加，这里覆盖为 nil）。
	m.AttachAudit(nil)
	_ = auditStore
	src := filepath.Join(root, "deferred.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("D", 8<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "deferred.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "deferred.bin", local, false)
	if _, err := m.DownloadTask(context.Background(), spec,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("下载应成功: %s", st)
	}
	// 审计无记录（未附加审计）；先关闭夹具审计存储再独立打开。
	auditStore.Close()
	auditStoreL := auditStoreQuery(t, auditDir)
	recs, total, _ := auditStoreL.Query(audit.Filter{CorrIDs: []string{spec.TaskID}}, audit.QueryPage{Limit: 10})
	if total != 0 || len(recs) != 0 {
		t.Fatalf("未附加审计不应有记录: %d", total)
	}
	// 任务记录保持待对账。
	stored, err := storeLoad(t, storeDir, spec.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Attempts[0].AuditWritten {
		t.Fatal("待对账状态应保留")
	}
	// 冷重开 + 补记（先释放任务存储写者锁）。
	m.Close()
	taskStore.Close()
	store2, m2, err := reopenPersistent(t, storeDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	defer m2.Close()
	auditSvc2 := audit.NewService(auditStoreL)
	n, err := m2.ReconcileAudit(m3AuditWriteFunc(auditSvc2))
	if err != nil {
		t.Fatalf("补记失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("补写条数应为 1: %d", n)
	}
	_, total, err = auditStoreL.Query(audit.Filter{CorrIDs: []string{spec.TaskID}}, audit.QueryPage{Limit: 10})
	if err != nil || total != 1 {
		t.Fatalf("补记后应恰一条: %d err=%v", total, err)
	}
	// 重复对账不重复写。
	n2, err := m2.ReconcileAudit(m3AuditWriteFunc(auditSvc2))
	if err != nil || n2 != 0 {
		t.Fatalf("重复对账应零写入: %d err=%v", n2, err)
	}
	_, total, _ = auditStoreL.Query(audit.Filter{CorrIDs: []string{spec.TaskID}}, audit.QueryPage{Limit: 10})
	if total != 1 {
		t.Fatalf("重复对账后应仍恰一条: %d", total)
	}
}

func auditStoreQuery(t *testing.T, dir string) *audit.Store {
	t.Helper()
	// 单写者锁：审计存储可能仍被上一个实例持有？audit.Store 无写者锁
	// 文件（JSONL 追加），直接打开。
	st, err := audit.OpenWithOptions(filepath.Join(dir, "history.jsonl"), audit.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// TestM3UnknownCommitNoFabricatedAudit：提交状态未知的尝试不写审计
// 终态（不编造成功或失败）。
func TestM3UnknownCommitNoFabricatedAudit(t *testing.T) {
	dir := t.TempDir()
	auditDir := t.TempDir()
	target := filepath.Join(dir, "unknown.bin")
	temp := filepath.Join(dir, strings.Replace(tempPatternFor("xfer-scene-5"), "*", "0001", 1))
	writeM2Scene(t, dir, m2Scene{
		attemptID: "xfer-scene-5",
		target:    target,
		temp:      temp,
		tempData:  []byte("prepared"),
		targetNow: []byte("externally-replaced"),
	})
	_, m, err := reopenPersistent(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	auditStore := auditStoreQuery(t, auditDir)
	auditSvc := audit.NewService(auditStore)
	taskID := taskIDOfScene(t, dir)
	n, err := m.ReconcileAudit(m3AuditWriteFunc(auditSvc))
	if err != nil || n != 0 {
		t.Fatalf("未知状态不应写审计: n=%d err=%v", n, err)
	}
	_, total, _ := auditStore.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10})
	if total != 0 {
		t.Fatalf("未知状态不应有审计终态: %d", total)
	}
}

// TestM3AuditSurvivesRotationAndReopen：审计经轮转与冷重开后仍能按
// CorrID 查齐全部尝试；记录无凭据与未脱敏连接信息。
func TestM3AuditSurvivesRotationAndReopen(t *testing.T) {
	storeDir := t.TempDir()
	auditDir := t.TempDir()
	// 小审计上限 → 多次尝试触发轮转。
	srv, m, auditStoreM, _, root, _ := m3Fixture(t, storeDir, auditDir, 2<<10)
	_ = auditStoreM
	remote := "rotate-m3.bin"
	local := filepath.Join(t.TempDir(), "rotate-m3.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), remote, local, false)
	// 尝试 1：远端缺失 → 失败；尝试 2：显式重试 → 仍失败（两条失败
	// 记录，链内序号递增）。
	if _, err := m.DownloadTask(context.Background(), spec,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskFailed {
		t.Fatalf("远端缺失应失败: %s", st)
	}
	if _, err := m.RetryTask(context.Background(), spec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskFailed {
		t.Fatalf("远端缺失应失败: %s", st)
	}
	// 尝试 3：远端就位 → 成功。
	if err := os.WriteFile(filepath.Join(root, remote), []byte(strings.Repeat("R", 9<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RetryTask(context.Background(), spec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("第三次尝试应成功: %s", st)
	}
	// 冷重开审计存储并按 CorrID 查齐（先关闭夹具实例）。
	m.Close()
	auditStoreM.Close()
	auditStore2 := auditStoreQuery(t, auditDir)
	defer auditStore2.Close()
	recs, total, err := auditStore2.Query(audit.Filter{CorrIDs: []string{spec.TaskID}}, audit.QueryPage{Limit: 10})
	if err != nil || total != 3 || len(recs) != 3 {
		t.Fatalf("轮转+冷重开后应查齐 3 条: total=%d err=%v", total, err)
	}
	// 尝试序号 1..3 齐全，终态序列为失败/失败/成功。
	attemptSeen := map[int64]string{}
	for _, rec := range recs {
		attemptSeen[rec.Counts["attempt"]] = rec.State
		if strings.Contains(rec.Target, "pw-secret") || strings.Contains(rec.Message, "pw-secret") {
			t.Fatal("审计记录包含凭据")
		}
	}
	if attemptSeen[1] != "failed" || attemptSeen[2] != "failed" || attemptSeen[3] != "succeeded" {
		t.Fatalf("终态序列不符: %v", attemptSeen)
	}
}
