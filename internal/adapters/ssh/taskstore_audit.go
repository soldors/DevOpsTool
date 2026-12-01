package ssh

// G-SFTP-M3 · 持久任务与审计对账（RefID=TransferID、CorrID=TaskID、
// AttemptIndex 为尝试序号）。
//
// 契约：
//   - 终态先进入可读任务状态（M1 语义），再写审计；审计写入方经
//     TaskAuditWriteFunc 回调注入（解耦 adapters/ssh ↔ core/audit 的
//     导入环——调用方通常包装 audit.Service.RecordOnce）；
//   - **回调在管理器锁外执行**（G112）：回调返回后加锁重读最新记录，
//     按 TransferID 单向合并 AuditWritten=true 并同步内存——阻塞回调
//     期间 TaskState 与 RetryTask 仍可调用；
//   - 跨存储分步写入可恢复：任务记录持久化每次尝试的 AuditWritten；
//     审计不可用时不影响任务与文件提交结果，待对账状态持久保留，
//     ReconcileAudit 冷重开补写（幂等）；
//   - 提交状态未知（commit-unknown）的尝试不产生审计记录——不编造
//     成功或失败终态，保持可识别；
//   - 回调收到的 TaskAuditRequest 只含脱敏字段（无凭据与原始连接串）。

import (
	"time"

	"opstool/internal/core"
)

// TaskAuditRequest 是审计回调收到的脱敏请求（无凭据与原始连接串；
// G-SFTP-FIX：导出为外部包可调用的类型）。
type TaskAuditRequest struct {
	TransferID string
	TaskID     string
	Attempt    int
	State      string // succeeded / failed / canceled
	Bytes      int64
	Elapsed    time.Duration
	ErrKind    string
	ErrMessage string
	Target     string // 脱敏显示摘要
	RemotePath string
	LocalPath  string
	StartedAt  time.Time
	FinishedAt time.Time
}

// TaskAuditWriteFunc 是审计写入的回调签名（调用方注入，通常包装
// audit.Service.RecordOnce + audit.RecordForSFTPCorrelated）。返回是
// 否实际写入（幂等去重后可能 false）。
type TaskAuditWriteFunc func(req TaskAuditRequest) (written bool, err error)

// AttachAudit 为持久化管理器附加审计写入回调（M3：终态即时写入 + 冷
// 重开补记共用）。可传 nil 关闭即时写入。
func (m *TransferManager) AttachAudit(fn TaskAuditWriteFunc) {
	m.mu.Lock()
	m.auditWrite = fn
	m.mu.Unlock()
}

// taskAuditRequest / taskAuditWriteFunc 是导出类型的包内别名。
type taskAuditRequest = TaskAuditRequest
type taskAuditWriteFunc = TaskAuditWriteFunc

// writeAttemptAuditF 通用的审计写入入口（由回调完成实际写入；未知状
// 态不编造终态）。不持有 m.mu——回调在管理器锁外执行（G112）。
func writeAttemptAuditF(fn TaskAuditWriteFunc, rec *storedTaskV1, att storedAttempt) (written bool, reconcilable bool, err error) {
	switch att.State {
	case TaskSucceeded:
	case TaskFailed, TaskCanceled:
	default:
		return false, false, nil // commit-unknown / in-flight：不编造
	}
	target := rec.TargetDisplay
	if target == "" {
		target = rec.Spec.Target.Host
	}
	elapsed := att.FinishedAt.Sub(att.StartedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	state := "failed"
	switch att.State {
	case TaskSucceeded:
		state = "succeeded"
	case TaskCanceled:
		state = "canceled"
	}
	req := TaskAuditRequest{
		TransferID: att.TransferID,
		TaskID:     rec.Spec.TaskID,
		Attempt:    att.Index,
		State:      state,
		Bytes:      att.Bytes,
		Elapsed:    elapsed,
		ErrKind:    att.ErrKind,
		ErrMessage: att.ErrMessage,
		Target:     target,
		RemotePath: rec.Spec.RemotePath,
		LocalPath:  rec.Spec.LocalPath,
		StartedAt:  att.StartedAt,
		FinishedAt: att.FinishedAt,
	}
	written, err = fn(req)
	return written, true, err
}

// reconcileTaskAuditF 补写单条任务的待对账尝试（幂等）。
// G112：回调在管理器锁外执行——回调返回后加锁重读最新记录，按
// TransferID 单向合并 AuditWritten=true 并同步内存，不覆盖并发产生
// 的新尝试与新终态。
func (m *TransferManager) reconcileTaskAuditF(fn TaskAuditWriteFunc, rec *storedTaskV1) (int, error) {
	written := 0
	writtenIDs := map[string]bool{}
	var firstErr error
	// G112：回调在锁外执行（不持有 m.mu）。
	for i := range rec.Attempts {
		att := &rec.Attempts[i]
		if att.AuditWritten || att.State == TaskInFlight || att.State == TaskCommitUnknown {
			continue
		}
		ok, reconcilable, err := writeAttemptAuditF(fn, rec, *att)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if ok {
			written++
		}
		if reconcilable {
			att.AuditWritten = true
			writtenIDs[att.TransferID] = true
		}
	}
	if len(writtenIDs) > 0 {
		// G112：回调返回后加锁重读最新记录，按 TransferID 单向合并
		// AuditWritten=true 并同步内存。
		m.mu.Lock()
		current, loadErr := m.store.LoadTask(rec.Spec.TaskID)
		if loadErr != nil {
			m.mu.Unlock()
			return written, loadErr
		}
		for i := range current.Attempts {
			if writtenIDs[current.Attempts[i].TransferID] {
				current.Attempts[i].AuditWritten = true
			}
		}
		if err := m.store.SaveTask(rec.Spec.TaskID, current); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
		if inRec, ok := m.taskRecords[rec.Spec.TaskID]; ok {
			for j := range inRec.attemptSummaries {
				if writtenIDs[inRec.attemptSummaries[j].TransferID] {
					inRec.attemptSummaries[j].AuditWritten = true
				}
			}
		}
		m.mu.Unlock()
	}
	return written, firstErr
}

// ReconcileAudit 冷重开对账入口（幂等补写全部待对账尝试）。
// G112：回调在管理器锁外执行（不取 m.mu）。
func (m *TransferManager) ReconcileAudit(fn TaskAuditWriteFunc) (int, error) {
	if fn == nil {
		return 0, core.NewError(core.ErrInvalid, "sftp.task", "缺少审计写入回调", nil)
	}
	tasks, err := m.store.ListTasks()
	if err != nil {
		return 0, err
	}
	written := 0
	var firstErr error
	for i := range tasks {
		n, err := m.reconcileTaskAuditF(fn, &tasks[i])
		written += n
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return written, firstErr
}

// writeTerminalAuditNow 在终态落盘后即时写审计（M3）。
// G112：回调在管理器锁外执行——调用方 markTaskTerminal 在调用前
// 解锁 m.mu，调用后由调用方重读+合并（见 markTaskTerminal 实现）。
func (m *TransferManager) writeTerminalAuditNow(rec *storedTaskV1) {
	if m.auditWrite == nil {
		return
	}
	m.reconcileTaskAuditF(m.auditWrite, rec)
}
