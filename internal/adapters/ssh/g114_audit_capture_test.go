package ssh

// G114 · 即时审计锁内捕获 + 审计标记诚实性回归。
//
//   - markTaskTerminal 在 m.mu 内捕获 TaskAuditWriteFunc 副本，解锁后
//     调用捕获副本——捕获后、调用前替换回调：本次终态使用捕获副本，
//     下一次终态使用替换回调；
//   - 未写审计不设置 AuditWritten=true：崩溃路径（空阶段/downloading/
//     commit-prepared 目标缺失）为真实失败终态，对账如实补写失败审计；
//     commit-unknown 不产生审计、不标记；
//   - 五类阶段（空阶段/downloading/commit-prepared/published/
//     commit-unknown）冷重开 + 重复对账：实际审计记录与 AuditWritten
//     标记逐项一致。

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

// g114WaitAuditMark 轮询等待任务记录落盘 AuditWritten=true（合并异步）。
func g114WaitAuditMark(t *testing.T, dir, taskID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		stored, err := storeLoad(t, dir, taskID)
		if err == nil && len(stored.Attempts) > 0 && stored.Attempts[0].AuditWritten {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 AuditWritten 标记超时: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestSFTPG114CapturedCallbackCurrentAndReplacementForNext：捕获后、
// 调用前替换回调——本次终态使用捕获副本（替换不产生额外调用），
// 下一次终态使用替换回调。
func TestSFTPG114CapturedCallbackCurrentAndReplacementForNext(t *testing.T) {
	storeDir := t.TempDir()
	srv, m, _, root, store := persistentFixture(t, storeDir, nil)
	defer func() { store.Close(); m.Close() }()
	for _, name := range []string{"g114-a.bin", "g114-b.bin"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("payload-"+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	var blockedCalls, replCalls int32
	blocked := func(req TaskAuditRequest) (bool, error) {
		atomic.AddInt32(&blockedCalls, 1)
		close(entered)
		<-release
		return true, nil
	}
	m.AttachAudit(blocked)

	// 任务 A：终态触发阻塞回调（捕获副本 = blocked）。
	specA := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "g114-a.bin",
		filepath.Join(t.TempDir(), "g114-a.bin"), false)
	if _, err := m.DownloadTask(context.Background(), specA,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, specA.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("任务 A 应成功: %s", st)
	}
	<-entered

	// 捕获后、调用前替换回调。
	replacement := func(req TaskAuditRequest) (bool, error) {
		atomic.AddInt32(&replCalls, 1)
		return true, nil
	}
	m.AttachAudit(replacement)
	close(release) // 本次审计继续使用捕获副本
	g114WaitAuditMark(t, storeDir, specA.TaskID)

	if atomic.LoadInt32(&blockedCalls) != 1 {
		t.Fatalf("本次终态应恰调用捕获副本 1 次: %d", atomic.LoadInt32(&blockedCalls))
	}
	if atomic.LoadInt32(&replCalls) != 0 {
		t.Fatalf("替换不应影响已捕获的本次审计: %d", atomic.LoadInt32(&replCalls))
	}

	// 下一次终态（任务 B）使用替换回调。
	specB := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "g114-b.bin",
		filepath.Join(t.TempDir(), "g114-b.bin"), false)
	if _, err := m.DownloadTask(context.Background(), specB,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, specB.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("任务 B 应成功: %s", st)
	}
	g114WaitAuditMark(t, storeDir, specB.TaskID)

	if atomic.LoadInt32(&replCalls) != 1 {
		t.Fatalf("下一次终态应使用替换回调恰 1 次: %d", atomic.LoadInt32(&replCalls))
	}
	if atomic.LoadInt32(&blockedCalls) != 1 {
		t.Fatalf("替换后捕获副本不应再被调用: %d", atomic.LoadInt32(&blockedCalls))
	}
	// 两次终态的审计标记均与实际写入一致。
	for _, id := range []string{specA.TaskID, specB.TaskID} {
		stored, err := storeLoad(t, storeDir, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(stored.Attempts) != 1 || !stored.Attempts[0].AuditWritten {
			t.Fatalf("任务 %s 审计应已写入并标记", id)
		}
	}
}

// g114PhaseScene 描述五类阶段冷重开场景及对账期望。
type g114PhaseScene struct {
	name         string
	sceneID      string
	phase        string // m2Scene 阶段覆写（缺省 commit-prepared）
	clearPhase   bool   // 空阶段：写盘后清空 Phase/PhaseXfer
	tempData     []byte
	targetNow    []byte
	wantState    TaskState
	wantAttempt  TaskState
	wantWritten  int    // 首次对账写入条数
	wantRecords  int    // 审计记录总数
	wantRecState string // 恰一条时的记录终态
	wantErrKind  string // 恰一条时的记录错误类别
	wantMark     bool   // 对账后 AuditWritten
}

// TestSFTPG114FivePhaseReopenReconcileConsistency：空阶段/downloading/
// commit-prepared/published/commit-unknown 五类阶段——冷重开判定、
// 重复对账幂等，实际审计记录与 AuditWritten 标记逐项一致。
func TestSFTPG114FivePhaseReopenReconcileConsistency(t *testing.T) {
	scenes := []g114PhaseScene{
		{
			name: "空阶段", sceneID: "g114-empty", clearPhase: true,
			tempData: []byte("residual-digest"), targetNow: []byte("residual-digest"),
			wantState: TaskFailed, wantAttempt: TaskFailed,
			wantWritten: 1, wantRecords: 1,
			wantRecState: "failed", wantErrKind: "storage", wantMark: true,
		},
		{
			name: "downloading", sceneID: "g114-downloading", phase: "downloading",
			wantState: TaskFailed, wantAttempt: TaskFailed,
			wantWritten: 1, wantRecords: 1,
			wantRecState: "failed", wantErrKind: "storage", wantMark: true,
		},
		{
			name: "commit-prepared", sceneID: "g114-prepared", // 目标不存在 → 中断未发布
			tempData:  []byte("prepared-payload"),
			wantState: TaskFailed, wantAttempt: TaskFailed,
			wantWritten: 1, wantRecords: 1,
			wantRecState: "failed", wantErrKind: "storage", wantMark: true,
		},
		{
			name: "published", sceneID: "g114-published", phase: "published",
			tempData: []byte("published-payload"), targetNow: []byte("published-payload"),
			wantState: TaskSucceeded, wantAttempt: TaskSucceeded,
			wantWritten: 1, wantRecords: 1,
			wantRecState: "succeeded", wantMark: true,
		},
		{
			name: "commit-unknown", sceneID: "g114-unknown", // 目标内容与预备摘要不一致
			tempData: []byte("prepared"), targetNow: []byte("externally-replaced"),
			wantState: TaskCommitUnknown, wantAttempt: TaskCommitUnknown,
			wantWritten: 0, wantRecords: 0, wantMark: false,
		},
	}
	for _, sc := range scenes {
		t.Run(sc.name, func(t *testing.T) {
			dir := t.TempDir()
			auditDir := t.TempDir()
			temp := filepath.Join(dir, strings.Replace(tempPatternFor(core.TransferID(sc.sceneID)), "*", "0001", 1))
			writeM2Scene(t, dir, m2Scene{
				attemptID: sc.sceneID,
				target:    filepath.Join(dir, "out"),
				temp:      temp,
				tempData:  sc.tempData,
				targetNow: sc.targetNow,
				phase:     sc.phase,
			})
			id := taskIDOfScene(t, dir)
			store, err := OpenTaskStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			if sc.clearPhase {
				rec, err := store.LoadTask(id)
				if err != nil {
					t.Fatal(err)
				}
				rec.Phase = ""
				rec.PhaseXfer = ""
				if err := store.SaveTask(id, rec); err != nil {
					t.Fatal(err)
				}
			}
			mgr, err := NewTransferManagerWithStore(nil, nil, store)
			if err != nil {
				t.Fatal(err)
			}
			// 冷重开判定：聚合状态与尝试状态。
			state, _, _ := mgr.TaskState(id)
			persisted, err := store.LoadTask(id)
			if err != nil {
				t.Fatal(err)
			}
			if state != sc.wantState || persisted.State != sc.wantState {
				t.Fatalf("聚合状态不符: manager=%s disk=%s want=%s", state, persisted.State, sc.wantState)
			}
			if len(persisted.Attempts) != 1 || persisted.Attempts[0].State != sc.wantAttempt {
				t.Fatalf("尝试状态不符: %v want=%s", persisted.Attempts, sc.wantAttempt)
			}
			// G114：对账前未写审计不得预置标记。
			if persisted.Attempts[0].AuditWritten {
				t.Fatal("对账前不得预置 AuditWritten=true")
			}
			store.Close()
			mgr.Close()

			// 冷重开 + 对账（补写失败/成功终态；未知不编造）。
			store2, mgr2, err := reopenPersistent(t, dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			auditStore, err := audit.OpenWithOptions(filepath.Join(auditDir, "audit.jsonl"), audit.Options{})
			if err != nil {
				t.Fatal(err)
			}
			auditSvc := audit.NewService(auditStore)
			n, err := mgr2.ReconcileAudit(m3AuditWriteFunc(auditSvc))
			if err != nil || n != sc.wantWritten {
				t.Fatalf("首次对账写入不符: n=%d want=%d err=%v", n, sc.wantWritten, err)
			}
			recs, total, _ := auditStore.Query(audit.Filter{CorrIDs: []string{id}}, audit.QueryPage{Limit: 10})
			if total != sc.wantRecords || len(recs) != sc.wantRecords {
				t.Fatalf("审计记录数不符: %d want=%d", total, sc.wantRecords)
			}
			if sc.wantRecords == 1 {
				if recs[0].State != sc.wantRecState || recs[0].RefID != sc.sceneID {
					t.Fatalf("审计记录不符: state=%s refID=%s", recs[0].State, recs[0].RefID)
				}
				if sc.wantErrKind != "" && string(recs[0].ErrorKind) != sc.wantErrKind {
					t.Fatalf("审计错误类别不符: %s want=%s", recs[0].ErrorKind, sc.wantErrKind)
				}
			}
			// 标记与实际记录一致。
			stored, err := store2.LoadTask(id)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Attempts[0].AuditWritten != sc.wantMark {
				t.Fatalf("AuditWritten 标记不符: %v want=%v", stored.Attempts[0].AuditWritten, sc.wantMark)
			}
			// 重复对账幂等：零新增，记录与标记不再变化。
			n2, err := mgr2.ReconcileAudit(m3AuditWriteFunc(auditSvc))
			if err != nil || n2 != 0 {
				t.Fatalf("重复对账应零写入: n=%d err=%v", n2, err)
			}
			_, total2, _ := auditStore.Query(audit.Filter{CorrIDs: []string{id}}, audit.QueryPage{Limit: 10})
			if total2 != sc.wantRecords {
				t.Fatalf("重复对账后记录数漂移: %d want=%d", total2, sc.wantRecords)
			}
			// 再次冷重开 + 重复对账仍一致（判定不重跑——任务已终态）。
			store2.Close()
			mgr2.Close()
			auditStore.Close()
			store3, mgr3, err := reopenPersistent(t, dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			auditStore3, err := audit.OpenWithOptions(filepath.Join(auditDir, "audit.jsonl"), audit.Options{})
			if err != nil {
				t.Fatal(err)
			}
			auditSvc3 := audit.NewService(auditStore3)
			n3, err := mgr3.ReconcileAudit(m3AuditWriteFunc(auditSvc3))
			if err != nil || n3 != 0 {
				t.Fatalf("三次冷重开后对账应零写入: n=%d err=%v", n3, err)
			}
			_, total3, _ := auditStore3.Query(audit.Filter{CorrIDs: []string{id}}, audit.QueryPage{Limit: 10})
			if total3 != sc.wantRecords {
				t.Fatalf("三次冷重开后记录数漂移: %d want=%d", total3, sc.wantRecords)
			}
			stored3, err := store3.LoadTask(id)
			if err != nil {
				t.Fatal(err)
			}
			if stored3.Attempts[0].AuditWritten != sc.wantMark || stored3.State != sc.wantState {
				t.Fatalf("三次冷重开后状态/标记漂移: state=%s mark=%v", stored3.State, stored3.Attempts[0].AuditWritten)
			}
			auditStore3.Close()
			store3.Close()
			mgr3.Close()
		})
	}
}
