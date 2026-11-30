package ssh

// G-SFTP-M3 · 持久任务与审计对账（RefID=TransferID、CorrID=TaskID、
// AttemptIndex 为尝试序号）。
//
// 契约：
//   - 终态先进入可读任务状态（M1 语义），再写审计；审计经
//     audit.RecordOnce 以 Module+RefID 幂等去重——重复启动或重放不会
//     重复写同一尝试；
//   - 跨存储分步写入可恢复：任务记录持久化每次尝试的 AuditWritten；
//     审计不可用时不影响任务与文件提交结果，待对账状态持久保留，
//     ReconcileAudit 冷重开补写（幂等）；
//   - 提交状态未知（commit-unknown）的尝试不写审计——不编造成功或
//     失败终态，保持可识别；
//   - 记录 Target 为脱敏显示摘要（无凭据与原始连接串）。

import (
	"fmt"

	"opstool/internal/core"
	"opstool/internal/core/audit"
)

// AttachAudit 为持久化管理器附加审计服务（M3：终态即时写入 + 冷重开
// 补记共用该引用）。可传 nil 关闭即时写入（仅保留对账入口）。
func (m *TransferManager) AttachAudit(auditService *audit.Service) {
	m.mu.Lock()
	m.audit = auditService
	m.mu.Unlock()
}

// writeAttemptAudit 把单次尝试的终态写入审计（幂等）。返回是否写入、
// 该尝试是否可对账（未知状态不编造终态）以及错误。
func writeAttemptAudit(auditService *audit.Service, rec *storedTaskV1, att storedAttempt) (written bool, reconcilable bool, err error) {
	switch att.State {
	case TaskSucceeded:
	case TaskFailed, TaskCanceled:
	default:
		// commit-unknown / in-flight：不编造终态，保持可识别。
		return false, false, nil
	}
	target := rec.TargetDisplay
	if target == "" {
		target = fmt.Sprintf("%s %s", rec.Spec.Target.Host, rec.Spec.RemotePath)
	}
	elapsed := att.FinishedAt.Sub(att.StartedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	outcome := &TransferOutcome{
		TransferID:   core.TransferID(att.TransferID),
		RemotePath:   rec.Spec.RemotePath,
		LocalPath:    rec.Spec.LocalPath,
		Bytes:        att.Bytes,
		Elapsed:      elapsed,
		CompletedAt:  att.FinishedAt,
		TaskID:       rec.Spec.TaskID,
		AttemptIndex: att.Index,
	}
	state := "failed"
	switch att.State {
	case TaskSucceeded:
		state = "succeeded"
	case TaskCanceled:
		state = "canceled"
	}
	ev := core.Event{
		Kind:    core.EventSFTP,
		ID:      att.TransferID,
		State:   state,
		Payload: outcome,
		CorrID:  rec.Spec.TaskID,
		Attempt: att.Index,
	}
	if att.ErrKind != "" {
		ev.Err = &core.Error{Kind: core.ErrorKind(att.ErrKind), Op: "sftp.download", Message: att.ErrMessage}
	}
	auditRec, ok := audit.RecordForSFTPCorrelated(ev, target, rec.Spec.TaskID, att.StartedAt)
	if !ok {
		return false, false, nil
	}
	written, err = auditService.RecordOnce(auditRec)
	return written, true, err
}

// reconcileTaskAudit 补写单条任务的待对账尝试（幂等）。返回本次写入
// 的条数；审计不可用时返回错误且状态保持待对账。
func (m *TransferManager) reconcileTaskAudit(auditService *audit.Service, rec *storedTaskV1) (int, error) {
	written := 0
	dirty := false
	var firstErr error
	for i := range rec.Attempts {
		att := &rec.Attempts[i]
		if att.AuditWritten || att.State == TaskInFlight || att.State == TaskCommitUnknown {
			continue
		}
		ok, reconcilable, err := writeAttemptAudit(auditService, rec, *att)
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
			dirty = true
		}
	}
	if dirty {
		if err := m.store.SaveTask(rec.Spec.TaskID, *rec); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return written, firstErr
}

// ReconcileAudit 冷重开对账入口：为全部待对账尝试补写审计记录（幂等）。
// 返回本次补写条数；审计不可用时返回首个错误，任务记录保持待对账状态。
func (m *TransferManager) ReconcileAudit(auditService *audit.Service) (int, error) {
	if auditService == nil {
		return 0, core.NewError(core.ErrInvalid, "sftp.task", "缺少审计服务", nil)
	}
	tasks, err := m.store.ListTasks()
	if err != nil {
		return 0, err
	}
	written := 0
	var firstErr error
	for i := range tasks {
		n, err := m.reconcileTaskAudit(auditService, &tasks[i])
		written += n
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return written, firstErr
}

// writeTerminalAuditNow 在终态落盘后即时写审计（M3；审计不可用时任务
// 记录保持待对账状态）。
func (m *TransferManager) writeTerminalAuditNow(rec *storedTaskV1) {
	if m.audit == nil {
		return
	}
	if _, err := m.reconcileTaskAudit(m.audit, rec); err != nil {
		// 审计不可用：任务与文件提交结果保持原样，待对账状态持久化。
		return
	}
}
