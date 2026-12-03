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
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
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
	// TargetFingerprint 是覆盖授权绑定的目标内容指纹（G81，SHA256 hex；
	// "" = 授权时目标不存在）。空值在首次提交时按当前目标状态自动绑定；
	// 其后每次尝试与提交都复核，外部新建/替换即冲突拒绝。
	TargetFingerprint string    `json:"targetFingerprint,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	// Environment 是登记时冻结的审计环境归属（G-TC-FIX3）：即时审计与
	// 冷重开补写均依据该归属，不随主机清单编辑改写历史。
	Environment core.Environment `json:"environment,omitempty"`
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
	// TaskCommitUnknown 是 M2 新增的可识别状态：文件发布与终态登记之间
	// 进程退出且证据不足，无法判定已提交或未提交（保留文件与恢复材料，
	// 允许显式重试从头下载）。
	TaskCommitUnknown TaskState = "commit-unknown"
)

// Terminal 报告任务是否处于终态（commit-unknown 可显式重试，视为终态）。
func (s TaskState) Terminal() bool {
	switch s {
	case TaskSucceeded, TaskCanceled, TaskConflict, TaskFailed, TaskCommitUnknown:
		return true
	}
	return false
}

type taskRecord struct {
	spec             TransferTaskSpec
	targetBound      bool // G81：覆盖授权是否已绑定目标内容指纹
	attempts         []core.TransferID
	state            TaskState
	lastErr          *core.Error
	seq              int64           // G-SFTP-M1：登记序号（顺序稳定）
	targetDisplay    string          // G-SFTP-M1：脱敏显示摘要（无凭据）
	attemptSummaries []storedAttempt // G-SFTP-M1：尝试终态摘要（与 attempts 对齐）
	// M2/G110-FIX：提交阶段证据——发布与终态登记之间中断时，依据"目
	// 标 SHA256 == 预备阶段记录的临时文件 SHA256"判定结果。证据绑定
	// 到本次 TransferID（phaseTransferID），新尝试初始化自己的证据。
	phase           string
	phaseTransferID string
	tempPath        string
	tempSHA256      string
	tempBytes       int64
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
	rec := &taskRecord{spec: spec, state: TaskIdle}
	if m.store != nil {
		// G-SFTP-M1：登记持久化失败时明确失败——调用方不会先启动后台
		// 传输再丢失任务身份。
		seq, err := m.store.RegisterTask(spec, targetDisplayOf(spec))
		if err != nil {
			m.mu.Unlock()
			return "", err
		}
		rec.seq = seq
		rec.targetDisplay = targetDisplayOf(spec)
		if err := m.persistRecordLocked(rec); err != nil {
			delete(m.taskRecords, spec.TaskID)
			m.mu.Unlock()
			return "", err
		}
	}
	m.taskRecords[spec.TaskID] = rec
	m.mu.Unlock()
	return m.submitAttempt(parent, spec, s, onProgress)
}

// targetDisplayOf 生成脱敏显示摘要（用户@主机:端口 远端路径；无凭据、
// 无原始连接串——凭据解析在调用方，Secrets 永不入库）。
func targetDisplayOf(spec TransferTaskSpec) string {
	t := spec.Target.Host
	if spec.Target.Port > 0 {
		t = fmt.Sprintf("%s:%d", spec.Target.Host, spec.Target.Port)
	}
	if spec.Target.ConnectUser != "" {
		t = spec.Target.ConnectUser + "@" + t
	}
	return fmt.Sprintf("%s %s", t, spec.RemotePath)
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
	//   - 目标存在且无覆盖授权 → 冲突拒绝；
	//   - 有覆盖授权 → 绑定（首次）或复核（重试）目标内容指纹（G81）：
	//     授权后目标被外部新建/替换 → 冲突拒绝，保留现有文件。
	actual, fpErr := fingerprintTarget(spec.LocalPath)
	if fpErr != nil {
		// G-TC-M1：目标不可读（如被其他程序独占占用）→ 拒绝尝试并保留
		// 原文件；文案沿用既有承诺（桌面直接呈现 Message）。
		return "", core.NewError(core.ErrStorage, "sftp.task",
			"无法读取目标文件状态，已阻止下载，原文件未改动", fpErr)
	}
	var boundFingerprint string
	m.mu.Lock()
	rec, ok := m.taskRecords[spec.TaskID]
	if !ok {
		m.mu.Unlock()
		return "", core.NewError(core.ErrNotFound, "sftp.task", "任务不存在", nil)
	}
	if rec.state == TaskInFlight {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "任务仍在途，不能重复提交", nil)
	}
	if actual != "" && !spec.Overwrite {
		rec.state = TaskConflict
		rec.lastErr = errTargetConflict()
		m.mu.Unlock()
		return "", errTargetConflict()
	}
	prevState, prevErr := rec.state, rec.lastErr
	if spec.Overwrite {
		if !rec.targetBound {
			// 首次提交：把覆盖授权绑定到当前目标状态（存在→内容；不存在→空）。
			// G-TC-FIX2：桌面确认流程在弹框前已读取指纹并写入 spec——提交前
			// 复核目标仍与确认时一致才放行；变化即冲突拒绝（保留现有文件）。
			if spec.TargetFingerprint != "" {
				if actual != spec.TargetFingerprint {
					rec.state = TaskConflict
					rec.lastErr = errTargetReplaced()
					m.mu.Unlock()
					return "", core.NewError(core.ErrState, "sftp.task",
						"目标文件在确认后已变化，授权未生效，请重新确认覆盖", nil)
				}
				rec.spec.TargetFingerprint = spec.TargetFingerprint
			} else {
				rec.spec.TargetFingerprint = actual
			}
			rec.targetBound = true
		} else if actual != rec.spec.TargetFingerprint {
			rec.state = TaskConflict
			rec.lastErr = errTargetReplaced()
			if m.store != nil {
				if err := m.persistRecordLocked(rec); err != nil {
					rec.state, rec.lastErr = prevState, prevErr
				}
			}
			m.mu.Unlock()
			return "", errTargetReplaced()
		}
		boundFingerprint = rec.spec.TargetFingerprint
	}
	spec = rec.spec // 重试链共用绑定后的冻结任务

	if m.closed {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.task", "管理器已关闭", nil)
	}
	id := core.NewTransferID()
	meta := attemptMeta{taskID: spec.TaskID, attemptIndex: len(rec.attempts) + 1, targetFingerprint: boundFingerprint}
	rec.attempts = append(rec.attempts, id)
	rec.state = TaskInFlight
	rec.lastErr = nil
	if m.store != nil {
		// G110-FIX：新尝试初始化自己的阶段证据——不继承上次尝试的
		// 发布状态（防止误报成功）。
		rec.phase = ""
		rec.phaseTransferID = string(id)
		rec.tempPath = ""
		rec.tempSHA256 = ""
		rec.tempBytes = 0
		rec.attemptSummaries = append(rec.attemptSummaries, storedAttempt{
			TransferID: string(id), Index: meta.attemptIndex, State: TaskInFlight,
			StartedAt: time.Now(), TargetFingerprint: boundFingerprint,
		})
		// G-SFTP-M1：尝试身份与状态先落盘再启动传输；失败 → 回滚内存
		// 登记并明确失败（不产生无身份的后台传输）。
		if err := m.persistRecordLocked(rec); err != nil {
			rec.attempts = rec.attempts[:len(rec.attempts)-1]
			rec.attemptSummaries = rec.attemptSummaries[:len(rec.attemptSummaries)-1]
			rec.state = prevState
			rec.lastErr = prevErr
			m.mu.Unlock()
			return "", err
		}
	}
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

// markTaskTerminal 在终态事件发布之前把任务聚合状态落为终态（G80）。
// 终态回调内立即调用 TaskState / RetryTask 因此可行；旧尝试此后不再
// 改写任务状态（清理只回收运行身份），不会覆盖回调中已提交的新尝试。
// G112/G114：审计回调在管理器锁外执行——m.mu 内捕获回调副本与终态
// 现场，解锁后调用捕获副本（writeTerminalAuditWith）。
func (m *TransferManager) markTaskTerminal(taskID string, outcome *TransferOutcome, err *core.Error) {
	if taskID == "" {
		return
	}
	m.mu.Lock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		m.mu.Unlock()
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
	var pendingAudit *storedTaskV1
	var capturedAuditFn TaskAuditWriteFunc
	if m.store != nil {
		// G-SFTP-M1：终态摘要落盘（失败不改变内存语义；内存仍是本会话
		// 的权威状态，后续成功的持久化会补写）。
		if n := len(rec.attemptSummaries); n > 0 && rec.attemptSummaries[n-1].TransferID == string(rec.attempts[n-1]) {
			rec.attemptSummaries[n-1].State = rec.state
			rec.attemptSummaries[n-1].FinishedAt = time.Now()
			if outcome != nil {
				rec.attemptSummaries[n-1].Bytes = outcome.Bytes
			}
			if err != nil {
				rec.attemptSummaries[n-1].ErrKind = string(err.Kind)
				rec.attemptSummaries[n-1].ErrMessage = err.Message
			}
		}
		if persistErr := m.persistRecordLocked(rec); persistErr == nil {
			// G114：在 m.mu 内捕获审计回调副本——解锁后调用捕获副本，
			// 不读共享字段（防止 AttachAudit 替换导致锁外读不安全）。
			if m.auditWrite != nil {
				capturedAuditFn = m.auditWrite
				stored, loadErr := m.store.LoadTask(taskID)
				if loadErr == nil {
					pendingAudit = &stored
				}
			}
		}
	}
	m.mu.Unlock()
	// G114：审计回调在管理器锁外执行（使用锁内捕获的函数副本）。
	if pendingAudit != nil && capturedAuditFn != nil {
		m.writeTerminalAuditWith(capturedAuditFn, pendingAudit)
	}
}

// ReconfirmOverwrite 在原任务链内重新确认覆盖授权（G81 接线口）：
// 把授权重新绑定到目标当前内容（不存在则绑定空指纹），随后
// RetryTask 即可完整提交。仅允许从终态调用（在途拒绝）。
// 注意：本入口按"调用此刻"的内容绑定——桌面确认流程应使用
// ReconfirmOverwriteConfirmed（绑定用户确认时看到的文件）。
func (m *TransferManager) ReconfirmOverwrite(taskID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return core.NewError(core.ErrNotFound, "sftp.task", "任务不存在", nil)
	}
	if m.closed {
		return core.NewError(core.ErrState, "sftp.task", "管理器已关闭", nil)
	}
	if rec.state == TaskInFlight {
		return core.NewError(core.ErrState, "sftp.task", "任务仍在途，不能重新确认", nil)
	}
	actual, err := fingerprintTarget(rec.spec.LocalPath)
	if err != nil {
		return core.NewError(core.ErrStorage, "sftp.task", "无法读取目标文件状态", err)
	}
	prevSpec := rec.spec
	prevBound := rec.targetBound
	rec.spec.Overwrite = true
	rec.spec.TargetFingerprint = actual
	rec.targetBound = true
	if m.store != nil {
		if err := m.persistRecordLocked(rec); err != nil {
			rec.spec, rec.targetBound = prevSpec, prevBound
			return err
		}
	}
	return nil
}

// ReconfirmOverwriteConfirmed 是桌面确认流程的条件式重绑入口（G-TC-FIX2）：
// confirmedFingerprint 必须是用户确认弹框时读取的指纹。内核先复核目标
// 当前内容仍与确认时一致，一致才绑定并落盘授权；不一致（内容变化/被替
// 换/由无到有）或无法核验时保留原授权与现有文件，返回明确错误提示重新
// 确认——绝不把确认返回后的任意内容绑定为新授权。仅允许从终态调用。
func (m *TransferManager) ReconfirmOverwriteConfirmed(taskID, confirmedFingerprint string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return core.NewError(core.ErrNotFound, "sftp.task", "任务不存在", nil)
	}
	if m.closed {
		return core.NewError(core.ErrState, "sftp.task", "管理器已关闭", nil)
	}
	if rec.state == TaskInFlight {
		return core.NewError(core.ErrState, "sftp.task", "任务仍在途，不能重新确认", nil)
	}
	actual, err := fingerprintTarget(rec.spec.LocalPath)
	if err != nil {
		return core.NewError(core.ErrStorage, "sftp.task",
			"无法核验目标文件状态，授权未更新，请稍后重新确认", err)
	}
	if actual != confirmedFingerprint {
		return core.NewError(core.ErrState, "sftp.task",
			"目标文件在确认期间已变化，授权未更新，请重新确认覆盖", nil)
	}
	prevSpec := rec.spec
	prevBound := rec.targetBound
	rec.spec.Overwrite = true
	rec.spec.TargetFingerprint = confirmedFingerprint
	rec.targetBound = true
	if m.store != nil {
		if err := m.persistRecordLocked(rec); err != nil {
			rec.spec, rec.targetBound = prevSpec, prevBound
			return err
		}
	}
	return nil
}

// FingerprintTarget 计算目标文件当前内容指纹（SHA256 hex，与提交/复核
// 同一算法），供桌面在覆盖确认弹框之前读取"确认时看到的文件"。
func FingerprintTarget(path string) (string, error) {
	return fingerprintTarget(path)
}

// updateStoredPhase 在持久化记录上登记提交阶段证据（M2/G-SFTP-FIX）。
// 在传输 goroutine 中调用（与 markTaskTerminal 同一把 m.mu 顺序化）；
// 持久化失败返回错误——调用方必须中止后续发布（不留无预备证据的文件）。
func (m *TransferManager) updateStoredPhase(taskID, phase, tempPath, tempSHA256 string, tempBytes int64) error {
	return m.updateStoredPhaseFor(taskID, "", phase, tempPath, tempSHA256, tempBytes)
}

// updateStoredPhaseFor 绑定阶段证据到指定 TransferID（G110-FIX）。
func (m *TransferManager) updateStoredPhaseFor(taskID, phaseTransferID, phase, tempPath, tempSHA256 string, tempBytes int64) error {
	if m.store == nil || taskID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return nil
	}
	if phaseTransferID != "" {
		rec.phaseTransferID = phaseTransferID
	}
	if phase != "" {
		rec.phase = phase
	}
	if tempPath != "" {
		rec.tempPath = tempPath
	}
	if tempSHA256 != "" {
		rec.tempSHA256 = tempSHA256
	}
	if tempBytes > 0 {
		rec.tempBytes = tempBytes
	}
	err := m.persistRecordLocked(rec)
	if probe := m.phaseProbeFor(phase); probe != nil {
		probe() // M4 注入点：阶段证据落盘后触发（真实子进程中断验收）
	}
	return err
}

// persistRecordLocked 把内存任务记录同步到持久存储（调用方须持有
// m.mu；持久化内部使用 store 自己的互斥量）。
func (m *TransferManager) persistRecordLocked(rec *taskRecord) error {
	if m.store == nil {
		return nil
	}
	stored := storedTaskV1{
		Seq:           rec.seq,
		Spec:          rec.spec,
		TargetDisplay: rec.targetDisplay,
		State:         rec.state,
		LastErr:       storedErrorOf(rec.lastErr),
		TargetBound:   rec.targetBound,
		Phase:         rec.phase,
		PhaseXfer:     rec.phaseTransferID,
		TempPath:      rec.tempPath,
		TempSHA256:    rec.tempSHA256,
		TempBytes:     rec.tempBytes,
		CreatedAt:     rec.spec.CreatedAt,
	}
	for i, id := range rec.attempts {
		sa := storedAttempt{TransferID: string(id), Index: i + 1}
		if i < len(rec.attemptSummaries) {
			sa = rec.attemptSummaries[i]
		}
		if sa.TransferID == "" {
			sa.TransferID = string(id)
		}
		if sa.Index == 0 {
			sa.Index = i + 1
		}
		if sa.State == "" {
			if i == len(rec.attempts)-1 && rec.state == TaskInFlight {
				sa.State = TaskInFlight
			} else {
				sa.State = rec.state
			}
		}
		sa.TargetFingerprint = rec.spec.TargetFingerprint
		stored.Attempts = append(stored.Attempts, sa)
	}
	return m.store.SaveTask(rec.spec.TaskID, stored)
}

// fingerprintTarget 计算目标文件当前内容指纹（SHA256 hex）；
// 目标不存在返回 ("", nil)。
func fingerprintTarget(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// isTargetConflictError 识别目标覆盖冲突（提交检查与提交竞态共用文案）。
func isTargetConflictError(err *core.Error) bool {
	return err != nil && core.IsKind(err, core.ErrState) &&
		(strings.Contains(err.Message, "目标文件已存在") ||
			strings.Contains(err.Message, "目标文件已变化") ||
			strings.Contains(err.Message, "目标已被其他程序创建"))
}
