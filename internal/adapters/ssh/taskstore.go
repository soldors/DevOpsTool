package ssh

// G-SFTP-M1 · SFTP 下载任务持久化存储（可选启用）。
//
// 契约：
//   - 为选择启用持久化的调用方提供版本化任务存储：每个任务一个版本化
//     JSON 记录（tasks/<taskID>.json，临时文件 + 原子改名发布），保存
//     冻结目标、任务状态、尝试身份、终态摘要与恢复所需最小证据；
//   - 同一存储目录只允许一个活跃写者（句柄独占锁，复用仓库既有语义：
//     持有者进程死亡后操作系统释放句柄 → 立即可接管）；正常关闭与进程
//     退出都可重新接管；
//   - 登记持久化失败时明确失败（ErrStorage），调用方不得先启动后台传
//     输再丢失任务身份；
//   - 记录超限、版本未知、损坏或材料不一致时保留原本证据，返回分类
//     错误（ErrStorage）；
//   - 禁止落盘密码、私钥、口令和原始连接串——记录只含冻结目标（不含
//     凭据）、路径、状态与脱敏摘要；Secrets 永不入库；
//   - 冷重开只读磁盘：提供稳定查询（原 TaskID、顺序、历史尝试），
//     不自动联网、不触发旧任务传输。

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

const (
	taskStoreVersion    = 1
	taskStoreMaxRecords = 1 << 20 // 单条任务记录上限 1MiB（超限保留原文并报错）
	taskStoreLockName   = "tasks.writer"
	taskStoreDirName    = "tasks"
)

// TaskStore 是 SFTP 下载任务的持久化存储（可选启用）。
type TaskStore struct {
	dir    string // 存储根目录（调用方给定的数据子目录）
	mu     sync.Mutex
	lock   *taskStoreLock
	seq    int64 // 任务登记序号（冷重开后从现有记录推导，保证顺序稳定）
	closed bool  // G-SFTP-FIX：Close 后旧实例拒绝写入
}

// checkOpen 返回关闭后的写入错误（G-SFTP-FIX）。
func (s *TaskStore) checkOpen() error {
	if s.closed {
		return core.NewError(core.ErrState, "sftp.taskstore",
			"任务存储已关闭（旧实例），请使用新实例操作", nil)
	}
	return nil
}

// OpenTaskStore 打开（或创建）持久任务存储并获取单写者锁。
// 同目录已有活跃写者 → ErrState；进程退出后锁由操作系统释放，可接管。
func OpenTaskStore(dir string) (*TaskStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, core.NewError(core.ErrInvalid, "sftp.taskstore", "缺少存储目录", nil)
	}
	if err := os.MkdirAll(filepath.Join(dir, taskStoreDirName), 0o700); err != nil {
		return nil, core.NewError(core.ErrStorage, "sftp.taskstore", "无法创建任务存储目录", err)
	}
	lock, err := acquireTaskStoreLock(dir)
	if err != nil {
		return nil, err
	}
	s := &TaskStore{dir: dir, lock: lock}
	// 冷重开：推导登记序号（顺序稳定）。
	seq, err := s.maxSeq()
	if err != nil {
		lock.release()
		return nil, err
	}
	s.seq = seq
	return s, nil
}

// Close 释放单写者锁并关闭存储（幂等；旧实例此后拒绝写入）。
func (s *TaskStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.lock != nil {
		s.lock.release()
		s.lock = nil
	}
	return nil
}

// Dir 返回存储根目录。
func (s *TaskStore) Dir() string { return s.dir }

// taskStoreLock 抽象句柄独占锁（平台实现见 taskstore_lock_*.go）。
type taskStoreLock struct{ impl *storeLockHandle }

func (l *taskStoreLock) release() { l.impl.release() }

// storedError 是可序列化的分类错误摘要（脱敏后文案）。
type storedError struct {
	Kind    core.ErrorKind `json:"kind,omitempty"`
	Op      string         `json:"op,omitempty"`
	Message string         `json:"message,omitempty"`
}

func storedErrorOf(err *core.Error) *storedError {
	if err == nil {
		return nil
	}
	return &storedError{Kind: err.Kind, Op: err.Op, Message: err.Message}
}

func (e *storedError) toError() *core.Error {
	if e == nil {
		return nil
	}
	return core.NewError(e.Kind, e.Op, e.Message, nil)
}

// storedAttempt 是一次尝试的持久身份与终态摘要。
type storedAttempt struct {
	TransferID        string    `json:"transferId"`
	Index             int       `json:"index"`
	State             TaskState `json:"state"` // 尝试终态（中断后冷重开标记为 failed）
	StartedAt         time.Time `json:"startedAt"`
	FinishedAt        time.Time `json:"finishedAt,omitempty"`
	Bytes             int64     `json:"bytes,omitempty"`
	ErrKind           string    `json:"errKind,omitempty"`
	ErrMessage        string    `json:"errMessage,omitempty"`
	TargetFingerprint string    `json:"targetFingerprint,omitempty"` // G81 提交前绑定的指纹
	AuditWritten      bool      `json:"auditWritten,omitempty"`      // M3：审计对账状态
}

// storedTaskV1 是任务记录的 v1 形态（版本化；未知版本保留原文并报错）。
type storedTaskV1 struct {
	Version       int              `json:"v"`
	Seq           int64            `json:"seq"`
	Spec          TransferTaskSpec `json:"spec"`
	TargetDisplay string           `json:"targetDisplay"` // 脱敏显示摘要（无凭据）
	State         TaskState        `json:"state"`
	LastErr       *storedError     `json:"lastErr,omitempty"`
	TargetBound   bool             `json:"targetBound"` // G81 覆盖授权是否已绑定
	Attempts      []storedAttempt  `json:"attempts"`
	Phase         string           `json:"phase,omitempty"`      // M2：提交阶段证据
	PhaseXfer     string           `json:"phaseXfer,omitempty"`  // G110-FIX：证据绑定的 TransferID
	TempPath      string           `json:"tempPath,omitempty"`   // M2：本尝试临时文件
	TempSHA256    string           `json:"tempSha256,omitempty"` // M2：提交前临时文件摘要
	TempBytes     int64            `json:"tempBytes,omitempty"`
	CreatedAt     time.Time        `json:"createdAt"`
}

func (s *TaskStore) taskFile(taskID string) string {
	return filepath.Join(s.dir, taskStoreDirName, taskID+".json")
}

// sanitizeTaskID 校验任务身份仅含安全字符（防路径逃逸）。
func sanitizeTaskID(taskID string) error {
	if taskID == "" || len(taskID) > 128 || strings.ContainsAny(taskID, "/\\") ||
		strings.Contains(taskID, "..") {
		return core.NewError(core.ErrInvalid, "sftp.taskstore", "任务身份非法", nil)
	}
	return nil
}

// maxSeq 扫描现有记录推导登记序号（损坏/未知版本记录跳过并保留原文）。
func (s *TaskStore) maxSeq() (int64, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, taskStoreDirName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, core.NewError(core.ErrStorage, "sftp.taskstore", "无法读取任务目录", err)
	}
	var max int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, taskStoreDirName, e.Name()))
		if err != nil {
			continue
		}
		var rec storedTaskV1
		if json.Unmarshal(data, &rec) != nil || rec.Version != taskStoreVersion {
			continue // 损坏/未知版本：保留原文，不参与推导
		}
		if rec.Seq > max {
			max = rec.Seq
		}
	}
	return max, nil
}

// RegisterTask 在启动任何传输之前把新任务落盘（明确失败语义：失败时
// 调用方不得启动后台传输）。同 ID 重复登记返回 ErrState。
// G115：关闭检查在 s.mu 临界区内——与 Close 共用同一把锁，检查与登记
// 原子；Close 之前排队的旧写入在获锁后必然看到 closed → ErrState。
func (s *TaskStore) RegisterTask(spec TransferTaskSpec, targetDisplay string) (int64, error) {
	if err := sanitizeTaskID(spec.TaskID); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkOpen(); err != nil {
		return 0, err
	}
	file := s.taskFile(spec.TaskID)
	if _, err := os.Lstat(file); err == nil {
		return 0, core.NewError(core.ErrState, "sftp.taskstore", "任务身份已存在", nil)
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, core.NewError(core.ErrStorage, "sftp.taskstore", "无法核验任务记录", err)
	}
	s.seq++
	rec := storedTaskV1{
		Version: taskStoreVersion, Seq: s.seq, Spec: spec,
		TargetDisplay: targetDisplay, State: TaskIdle, CreatedAt: time.Now(),
	}
	if err := s.writeLocked(spec.TaskID, rec); err != nil {
		s.seq-- // 登记失败：序号回退（下次登记复用）
		return 0, err
	}
	return s.seq, nil
}

// SaveTask 原子重写任务记录（临时文件 + 改名发布；单写者锁内调用）。
// G115：关闭检查在 s.mu 临界区内——与 Close 共用同一把锁，检查与写入
// 原子；Close 之前排队的旧写入在获锁后必然看到 closed → ErrState（不
// 会存活到新实例）。
func (s *TaskStore) SaveTask(taskID string, rec storedTaskV1) error {
	if err := sanitizeTaskID(taskID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkOpen(); err != nil {
		return err
	}
	return s.writeLocked(taskID, rec)
}

func (s *TaskStore) writeLocked(taskID string, rec storedTaskV1) error {
	rec.Version = taskStoreVersion
	data, err := json.Marshal(rec)
	if err != nil {
		return core.NewError(core.ErrStorage, "sftp.taskstore", "任务记录序列化失败", err)
	}
	if len(data) > taskStoreMaxRecords {
		return core.NewError(core.ErrStorage, "sftp.taskstore",
			"任务记录超出大小上限，保留原有记录", nil)
	}
	file := s.taskFile(taskID)
	tmp, err := os.CreateTemp(filepath.Dir(file), ".tasktmp-*")
	if err != nil {
		return core.NewError(core.ErrStorage, "sftp.taskstore", "无法创建临时记录", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return core.NewError(core.ErrStorage, "sftp.taskstore", "任务记录写入失败", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return core.NewError(core.ErrStorage, "sftp.taskstore", "任务记录落盘失败", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return core.NewError(core.ErrStorage, "sftp.taskstore", "任务记录关闭失败", err)
	}
	if err := os.Rename(tmpName, file); err != nil {
		os.Remove(tmpName)
		return core.NewError(core.ErrStorage, "sftp.taskstore", "任务记录发布失败", err)
	}
	return nil
}

// LoadTask 读取单条任务记录。损坏/未知版本/超限 → ErrStorage（保留原文）。
func (s *TaskStore) LoadTask(taskID string) (storedTaskV1, error) {
	if err := sanitizeTaskID(taskID); err != nil {
		return storedTaskV1{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(taskID)
}

func (s *TaskStore) loadLocked(taskID string) (storedTaskV1, error) {
	data, err := os.ReadFile(s.taskFile(taskID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return storedTaskV1{}, core.NewError(core.ErrNotFound, "sftp.taskstore", "任务不存在", nil)
		}
		return storedTaskV1{}, core.NewError(core.ErrStorage, "sftp.taskstore", "无法读取任务记录", err)
	}
	var rec storedTaskV1
	if jsonErr := json.Unmarshal(data, &rec); jsonErr != nil {
		return storedTaskV1{}, core.NewError(core.ErrStorage, "sftp.taskstore",
			"任务记录损坏，保留原文", jsonErr)
	}
	if rec.Version != taskStoreVersion {
		return storedTaskV1{}, core.NewError(core.ErrStorage, "sftp.taskstore",
			fmt.Sprintf("任务记录版本未知（v=%d），保留原文", rec.Version), nil)
	}
	if len(data) > taskStoreMaxRecords {
		return storedTaskV1{}, core.NewError(core.ErrStorage, "sftp.taskstore",
			"任务记录超出大小上限，保留原文", nil)
	}
	return rec, nil
}

// ListTasks 按登记顺序返回全部可读任务记录（损坏/未知版本记录跳过并
// 保留原文；不联网、不触发传输）。
func (s *TaskStore) ListTasks() ([]storedTaskV1, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(filepath.Join(s.dir, taskStoreDirName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, core.NewError(core.ErrStorage, "sftp.taskstore", "无法读取任务目录", err)
	}
	var out []storedTaskV1
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, taskStoreDirName, e.Name()))
		if err != nil {
			continue
		}
		var rec storedTaskV1
		if json.Unmarshal(data, &rec) != nil || rec.Version != taskStoreVersion {
			continue // 损坏/未知版本：保留原文（不重写），列表跳过
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Seq != out[j].Seq {
			return out[i].Seq < out[j].Seq
		}
		return out[i].Spec.CreatedAt.Before(out[j].Spec.CreatedAt)
	})
	return out, nil
}
