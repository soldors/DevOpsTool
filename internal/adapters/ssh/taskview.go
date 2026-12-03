package ssh

// G-TC-M2 · 下载任务中心只读 DTO（脱敏；桌面经 TaskViews/TaskView 读
// 取，零拨号——冷重开后的内存登记即磁盘登记，查询不触发任何网络或
// 重试）。列表与详情共用；无凭据、无原始连接串。

import (
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"opstool/internal/core"
)

// TaskAttemptView 是一次尝试的脱敏只读摘要（对齐持久化的尝试终态摘要）。
type TaskAttemptView struct {
	TransferID   string    `json:"transferId"`
	Index        int       `json:"index"`
	State        TaskState `json:"state"`
	StartedAt    time.Time `json:"startedAt"`
	FinishedAt   time.Time `json:"finishedAt,omitempty"`
	Bytes        int64     `json:"bytes,omitempty"`
	ErrKind      string    `json:"errKind,omitempty"`
	ErrMessage   string    `json:"errMessage,omitempty"`
	AuditWritten bool      `json:"auditWritten"`
}

// TaskView 是单个下载任务的脱敏只读视图（终态由最近尝试决定；结束
// 原因经 LastErr 文案呈现，不含凭据）。
type TaskView struct {
	TaskID       string            `json:"taskId"`
	Seq          int64             `json:"seq"`
	AssetID      core.AssetID      `json:"assetId,omitempty"`
	HostDisplay  string            `json:"hostDisplay"` // user@host:port（脱敏摘要）
	RemotePath   string            `json:"remotePath"`
	LocalPath    string            `json:"localPath"`
	FileName     string            `json:"fileName"` // 远端源文件名
	Overwrite    bool              `json:"overwrite"`
	Environment  core.Environment  `json:"environment,omitempty"` // 登记时冻结（G-TC-FIX3）
	State        TaskState         `json:"state"`
	StateText    string            `json:"stateText"` // 中文状态说明
	LastErr      string            `json:"lastErr,omitempty"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"` // 最近尝试结束时间（无尝试 = 登记时间）
	Attempts     []TaskAttemptView `json:"attempts"`
	InFlight     core.TransferID   `json:"inFlight,omitempty"` // 当前在途尝试（取消用）
	TempEvidence bool              `json:"tempEvidence,omitempty"`
}

// taskStateText 是任务状态的中文说明（列表与详情一致）。
func taskStateText(s TaskState) string {
	switch s {
	case TaskIdle:
		return "已登记"
	case TaskInFlight:
		return "下载中"
	case TaskSucceeded:
		return "已交付"
	case TaskCanceled:
		return "已取消"
	case TaskConflict:
		return "目标冲突（需重新确认覆盖）"
	case TaskCommitUnknown:
		return "提交状态未知（请先核对本地文件）"
	default:
		return "失败"
	}
}

// taskViewOf 从内存任务登记构造脱敏只读视图（调用方持有 m.mu）。
func (m *TransferManager) taskViewOf(rec *taskRecord) TaskView {
	v := TaskView{
		TaskID:       rec.spec.TaskID,
		Seq:          rec.seq,
		AssetID:      rec.spec.AssetID,
		RemotePath:   rec.spec.RemotePath,
		LocalPath:    rec.spec.LocalPath,
		FileName:     filepath.Base(rec.spec.RemotePath),
		Overwrite:    rec.spec.Overwrite,
		Environment:  rec.spec.Environment,
		State:        rec.state,
		StateText:    taskStateText(rec.state),
		CreatedAt:    rec.spec.CreatedAt,
		TempEvidence: rec.tempSHA256 != "",
	}
	t := rec.spec.Target
	host := t.Host
	if t.Port > 0 {
		host = fmt.Sprintf("%s:%d", t.Host, t.Port)
	}
	v.HostDisplay = host
	if t.ConnectUser != "" {
		v.HostDisplay = t.ConnectUser + "@" + v.HostDisplay
	}
	if rec.lastErr != nil {
		v.LastErr = rec.lastErr.Message
	}
	v.UpdatedAt = rec.spec.CreatedAt
	v.Attempts = make([]TaskAttemptView, 0, len(rec.attemptSummaries))
	for i := range rec.attemptSummaries {
		s := rec.attemptSummaries[i]
		v.Attempts = append(v.Attempts, TaskAttemptView{
			TransferID:   s.TransferID,
			Index:        s.Index,
			State:        s.State,
			StartedAt:    s.StartedAt,
			FinishedAt:   s.FinishedAt,
			Bytes:        s.Bytes,
			ErrKind:      s.ErrKind,
			ErrMessage:   s.ErrMessage,
			AuditWritten: s.AuditWritten,
		})
		if s.FinishedAt.After(v.UpdatedAt) {
			v.UpdatedAt = s.FinishedAt
		}
	}
	// 当前在途尝试：最后一次尝试仍在途（取消按钮作用于它）。
	if n := len(rec.attempts); n > 0 && len(v.Attempts) == n &&
		v.Attempts[n-1].State == TaskInFlight {
		v.InFlight = rec.attempts[n-1]
	}
	return v
}

// TaskView 返回单个任务的脱敏只读视图（零拨号）。
func (m *TransferManager) TaskView(taskID string) (TaskView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.taskRecords[taskID]
	if !ok {
		return TaskView{}, false
	}
	return m.taskViewOf(rec), true
}

// TaskViews 返回全部任务的脱敏只读视图（按登记序号升序；冷重开后与
// 磁盘登记一致）。
func (m *TransferManager) TaskViews() []TaskView {
	m.mu.Lock()
	defer m.mu.Unlock()
	views := make([]TaskView, 0, len(m.taskRecords))
	for _, rec := range m.taskRecords {
		views = append(views, m.taskViewOf(rec))
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Seq < views[j].Seq })
	return views
}
