package ssh

// G78 · SFTP 下载任务恢复接口。
//
// 契约：
//   - 任务 = 冻结的资产/远端源/本地目标/覆盖授权（TransferTaskSpec）；
//     每次尝试拥有独立 TransferID，可经 TaskID 关联同链全部尝试；
//   - 重试采用从头重试交付（无续传）：临时文件 + 原子提交语义不变；
//   - 每次提交前检查目标变化并按原有确认规则处置：目标存在且无覆盖
//     授权 → 目标冲突拒绝（原文件保留）；有授权 → 允许覆盖提交；
//   - 状态至少覆盖 在途/取消/断连(失败)/目标冲突/成功；
//   - 失败、取消、关闭后临时文件清空、任务占用释放；并发任务与事件
//     彼此隔离（事件载荷携带 TaskID 与尝试序号）。

import (
	"context"
	"os"
	"strings"
	"time"

	"opstool/internal/core"
)

// TransferTaskSpec 冻结一次下载任务的资产与授权（重试链共用，不可变）。
type TransferTaskSpec struct {
	TaskID     string       `json:"taskId"`     // 逻辑任务身份（task-…）
	AssetID    core.AssetID `json:"assetId"`    // 发起资产（可为空）
	Target     core.Target  `json:"target"`     // 冻结连接目标（地址/端口/驱动）
	RemotePath string       `json:"remotePath"` // 冻结远端源
	LocalPath  string       `json:"localPath"`  // 冻结本地目标
	Overwrite  bool         `json:"overwrite"`  // 冻结覆盖授权
	CreatedAt  time.Time    `json:"createdAt"`
}

// NewTransferTaskSpec 生成带身份的冻结任务描述。
func NewTransferTaskSpec(assetID core.AssetID, t core.Target, remotePath, localPath string, overwrite bool) TransferTaskSpec {
	return TransferTaskSpec{
		TaskID:     core.NewID("task"),
		AssetID:    assetID,
		Target:     t,
		RemotePath: remotePath,
		LocalPath:  localPath,
		Overwrite:  overwrite,
		CreatedAt:  time.Now(),
	}
}

// TaskState 是任务级聚合状态（由最近一次尝试的终态决定）。
type TaskState string

const (
	TaskIdle      TaskState = "idle"            // 已登记，尚无尝试
	TaskInFlight  TaskState = "in-flight"       // 尝试进行中
	TaskSucceeded TaskState = "succeeded"       // 最近尝试成功
	TaskCanceled  TaskState = "canceled"        // 最近尝试被取消
	TaskConflict  TaskState = "target-conflict" // 目标冲突（需重新确认覆盖授权）
	TaskFailed    TaskState = "failed"          // 最近尝试失败（断连、远端缺失等）
)

// Terminal 报告任务是否处于终态。
func (s TaskState) Terminal() bool {
	switch s {
	case TaskSucceeded, TaskCanceled, TaskConflict, TaskFailed:
		return true
	}
	return false
}

type taskRecord struct {
	spec      TransferTaskSpec
	attempts  []core.TransferID
	state     TaskState
	lastErr   *core.Error
}

// DownloadTask 提交下载任务（G78）：冻结资产/远端/目标/覆盖授权，
// 立即发起第 1 次尝试。目标存在且无覆盖授权时同步拒绝（ErrState，
// 原文件保留，任务置为 target-conflict），不产生尝试。
func (m *TransferManager) DownloadTask(parent context.Context, spec TransferTaskSpec,
	s core.Secrets, onProgress func(TransferProgress)) (core.TransferID, error) {

	if spec.TaskID == "" {
		return "", core.NewError(core.ErrInvalid, "sftp.task", "缺少任务身份", nil)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "管理器已关闭", nil)
	}
	if _, dup := m.taskRecords[spec.TaskID]; dup {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "任务身份已存在", nil)
	}
	m.taskRecords[spec.TaskID] = &taskRecord{spec: spec, state: TaskIdle}
	m.mu.Unlock()
	return m.submitAttempt(parent, spec, s, onProgress)
}

// RetryTask 用同一冻结任务发起新尝试（从头重试交付）。
// 新 TransferID 独立生成，经 TaskID + 尝试序号与上次尝试关联。
// 仅允许从失败/取消/冲突终态重试；在途或已成功任务拒绝重复提交。
func (m *TransferManager) RetryTask(parent context.Context, taskID string,
	s core.Secrets, onProgress func(TransferProgress)) (core.TransferID, error) {

	m.mu.Lock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		m.mu.Unlock()
		return "", core.NewError(core.ErrNotFound, "sftp.task", "任务不存在", nil)
	}
	if m.closed {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "管理器已关闭", nil)
	}
	if rec.state == TaskInFlight {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "任务仍在途，不能重复提交", nil)
	}
	if rec.state == TaskSucceeded {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "任务已成功交付，无需重试", nil)
	}
	spec := rec.spec
	m.mu.Unlock()
	return m.submitAttempt(parent, spec, s, onProgress)
}

// submitAttempt 登记并启动一次尝试；提交前做目标变化检查。
func (m *TransferManager) submitAttempt(parent context.Context, spec TransferTaskSpec,
	s core.Secrets, onProgress func(TransferProgress)) (core.TransferID, error) {

	if err := parent.Err(); err != nil {
		return "", core.NewError(core.ErrCanceled, "sftp.task", "任务已取消", err)
	}
	// 目标变化检查（按原有确认规则处置）：
	// 目标存在且无覆盖授权 → 冲突拒绝；有授权 → 允许（提交前仍原子覆盖）。
	if _, statErr := os.Stat(spec.LocalPath); statErr == nil && !spec.Overwrite {
		m.mu.Lock()
		if rec, ok := m.taskRecords[spec.TaskID]; ok {
			rec.state = TaskConflict
			rec.lastErr = errTargetConflict()
		}
		m.mu.Unlock()
		return "", errTargetConflict()
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "管理器已关闭", nil)
	}
	rec := m.taskRecords[spec.TaskID]
	if rec == nil {
		m.mu.Unlock()
		return "", core.NewError(core.ErrNotFound, "sftp.task", "任务不存在", nil)
	}
	if rec.state == TaskInFlight {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "任务仍在途，不能重复提交", nil)
	}
	id := core.NewTransferID()
	meta := attemptMeta{taskID: spec.TaskID, attemptIndex: len(rec.attempts) + 1}
	rec.attempts = append(rec.attempts, id)
	rec.state = TaskInFlight
	rec.lastErr = nil
	ctx, cancel := context.WithCancel(parent)
	m.tasks[id] = &transferTask{id: id, cancel: cancel, taskID: spec.TaskID, attemptIndex: meta.attemptIndex}
	m.wg.Add(1)
	m.mu.Unlock()

	go m.run(ctx, id, m.targetOf(spec), s, spec.RemotePath, spec.LocalPath,
		DownloadOptions{Overwrite: spec.Overwrite}, onProgress, cancel, meta)
	return id, nil
}

// targetOf 返回冻结的连接目标（资产→凭据解析由调用方完成，
// 本接口接受已冻结的直连目标）。
func (m *TransferManager) targetOf(spec TransferTaskSpec) core.Target {
	return spec.Target
}

// TaskState 返回任务当前聚合状态、尝试次数与最近错误。
func (m *TransferManager) TaskState(taskID string) (TaskState, int, *core.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return "", 0, core.NewError(core.ErrNotFound, "sftp.task", "任务不存在", nil)
	}
	return rec.state, len(rec.attempts), rec.lastErr
}

// TaskAttempts 返回任务链上的全部尝试身份（按提交顺序）。
func (m *TransferManager) TaskAttempts(taskID string) []core.TransferID {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return nil
	}
	return append([]core.TransferID(nil), rec.attempts...)
}

// TaskSpec 返回任务的冻结描述副本。
func (m *TransferManager) TaskSpec(taskID string) (TransferTaskSpec, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return TransferTaskSpec{}, false
	}
	return rec.spec, true
}

// finishTask 由 run 在尝试终态后回调，聚合任务状态。
func (m *TransferManager) finishTask(taskID string, outcome *TransferOutcome, err *core.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return
	}
	switch {
	case outcome != nil:
		rec.state = TaskSucceeded
		rec.lastErr = nil
	case err != nil && core.IsKind(err, core.ErrCanceled):
		rec.state = TaskCanceled
		rec.lastErr = err
	case err != nil && isTargetConflictError(err):
		rec.state = TaskConflict
		rec.lastErr = err
	default:
		rec.state = TaskFailed
		rec.lastErr = err
	}
}

// isTargetConflictError 识别目标覆盖冲突（提交检查与提交竞态共用文案）。
func isTargetConflictError(err *core.Error) bool {
	return err != nil && core.IsKind(err, core.ErrState) &&
		strings.Contains(err.Message, "目标文件已存在")
}
