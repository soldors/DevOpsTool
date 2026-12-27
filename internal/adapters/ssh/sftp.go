package ssh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// FileEntry 是目录列表项。IsSymlink 表示条目本身是符号链接（ReadDir 按 Lstat
// 上报）；指向目录的软链经探测后同时置 IsDir。
type FileEntry struct {
	Name      string      `json:"name"`
	Size      int64       `json:"size"`
	IsDir     bool        `json:"isDir"`
	IsSymlink bool        `json:"isSymlink,omitempty"`
	Mode      os.FileMode `json:"mode"`
	ModTime   time.Time   `json:"modTime"`
}

// fileEntryFromInfo 把 SFTP 上报的文件属性映射为目录条目。
func fileEntryFromInfo(info os.FileInfo) FileEntry {
	return FileEntry{
		Name: info.Name(), Size: info.Size(), IsDir: info.IsDir(),
		IsSymlink: info.Mode()&os.ModeSymlink != 0,
		Mode:      info.Mode(), ModTime: info.ModTime(),
	}
}

// SFTPClient 是一条 SFTP 会话（基于独立 SSH 连接）。
type SFTPClient struct {
	closeOnce sync.Once
	conn      *Conn
	client    *sftp.Client
	audit     SFTPAuditHook
}

// OpenSFTP 建立连接并打开 SFTP 子系统。
func (c *Client) OpenSFTP(ctx context.Context, t core.Target, s core.Secrets) (*SFTPClient, error) {
	conn, _, err := c.dialWithAuth(ctx, t, s)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	client, err := sftp.NewClient(conn.Client)
	if !stop() || ctx.Err() != nil {
		_ = conn.Close()
		if client != nil {
			_ = client.Close()
		}
		return nil, ctx.Err()
	}
	if err != nil {
		conn.Close()
		return nil, core.NewError(core.ErrInternal, "sftp.open", "SFTP 子系统不可用", err)
	}
	return &SFTPClient{conn: conn, client: client}, nil
}

// ListDir 列出目录内容（中文与特殊字符路径由 SFTP 协议 UTF-8 承载）。
func (sc *SFTPClient) ListDir(path string) ([]FileEntry, error) {
	infos, err := sc.client.ReadDir(path)
	if err != nil {
		return nil, classifySFTP("sftp.readdir", err, nil)
	}
	out := make([]FileEntry, 0, len(infos))
	for _, info := range infos {
		out = append(out, fileEntryFromInfo(info))
	}
	return out, nil
}

// Close 释放 SFTP 会话与底层连接。
func (sc *SFTPClient) Close() {
	sc.closeOnce.Do(func() {
		if sc.conn != nil {
			_ = sc.conn.Close()
		}
		if sc.client != nil {
			_ = sc.client.Close()
		}
	})
}

// StatFile 返回远端路径的修改时间与权限，供编辑器写回后刷新冲突基线。
func (sc *SFTPClient) StatFile(ctx context.Context, p string) (time.Time, os.FileMode, error) {
	if err := ctx.Err(); err != nil {
		return time.Time{}, 0, core.NewError(core.ErrCanceled, "sftp.stat", "操作已取消", err)
	}
	info, err := sc.client.Stat(p)
	if err != nil {
		return time.Time{}, 0, classifySFTP("sftp.stat", err, nil)
	}
	return info.ModTime(), info.Mode(), nil
}

// TransferProgress 是下载进行中事件的载荷。
// UploadOpts 是 SFTP 上传策略。
type UploadOpts struct {
	// Overwrite：true = 允许以远端临时文件重命名替换已存在目标；
	// false（默认）= 目标已存在时返回可识别错误（IsUploadTargetExists），
	// 由界面确认覆盖后以 Overwrite: true 重新上传。
	Overwrite bool
}

// UploadProgress 是上传进度事件载荷。
type UploadProgress struct {
	TransferID core.TransferID
	RemotePath string
	LocalPath  string
	Bytes      int64
	Total      int64
	Upload     bool
}

// opUploadTargetExists 是「远端目标已存在」的可识别操作名。
const opUploadTargetExists = "sftp.upload.exists"

// IsUploadTargetExists 报告错误是否表示远端目标已存在（需要用户确认覆盖）。
func IsUploadTargetExists(err error) bool {
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce.Op == opUploadTargetExists
	}
	return false
}

// sftpNotExist 判断 SFTP 侧 Lstat 的错误是否表示目标不存在。
func sftpNotExist(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var statusErr *sftp.StatusError
	if errors.As(err, &statusErr) {
		return uint32(statusErr.Code) == uint32(sftp.ErrSshFxNoSuchFile)
	}
	return false
}

// Upload 流式上传本地文件到远端。
//
// 安全策略：先写入远端同目录临时文件，成功后重命名替换目标；取消/失败时
// 尽力删除临时文件，不破坏远端已有文件。默认 Overwrite=false 时若目标
// 已存在立即返回 IsUploadTargetExists 可识别错误，界面确认后再传 true。
// ctx 取消会让当前读写退出并清理临时文件。进度通过 onProgress 回调。
func (sc *SFTPClient) Upload(ctx context.Context, localPath, remotePath string, opts UploadOpts, onProgress func(UploadProgress)) (bytesSent int64, result error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sc == nil || sc.client == nil {
		return 0, core.NewError(core.ErrState, "sftp.upload", "SFTP 会话未打开", nil)
	}
	if strings.TrimSpace(localPath) == "" || strings.TrimSpace(remotePath) == "" {
		return 0, core.NewError(core.ErrInvalid, "sftp.upload", "缺少本地或远端路径", nil)
	}
	local, err := os.Open(localPath)
	if err != nil {
		return 0, core.NewError(core.ErrStorage, "sftp.upload", "无法读取本地文件", err)
	}
	defer local.Close()
	info, err := local.Stat()
	if err != nil {
		return 0, core.NewError(core.ErrStorage, "sftp.upload", "无法读取本地文件信息", err)
	}
	if !info.Mode().IsRegular() {
		return 0, core.NewError(core.ErrInvalid, "sftp.upload", "暂仅支持上传文件，不支持目录", nil)
	}
	// 目标存在检测（默认拒绝覆盖）。
	if existing, lerr := sc.client.Lstat(remotePath); lerr == nil {
		if !existing.Mode().IsRegular() {
			return 0, core.NewError(core.ErrInvalid, "sftp.upload", "目标不是普通文件，无法覆盖", nil)
		}
		if !opts.Overwrite {
			return 0, core.NewError(core.ErrState, opUploadTargetExists, "远端目标已存在", nil)
		}
	} else if !sftpNotExist(lerr) {
		return 0, classifySFTP("sftp.upload", lerr, nil)
	}
	// 临时文件落在远端同目录，保证重命名原子性。
	dir := path.Dir(remotePath)
	if dir == "" {
		dir = "."
	}
	temp := path.Join(dir, fmt.Sprintf(".%s.%s.tmp", path.Base(remotePath), core.NewID("up")))
	remote, err := sc.client.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return 0, classifySFTP("sftp.upload", err, nil)
	}
	// Only remove a temp we successfully created. A broken transport can leave
	// the remote object behind, so preserve both the error kind and its identity.
	closed := false
	defer func() {
		if !closed {
			_ = remote.Close()
		}
		if result == nil {
			return
		}
		if err := sc.client.Remove(temp); err != nil && !sftpNotExist(err) {
			ce := classifySFTP("sftp.upload", result, nil)
			result = core.NewError(ce.Kind, ce.Op, ce.Message+"；远端临时文件清理未确认，请核对 "+path.Base(temp), result)
		}
	}()
	total := info.Size()
	var written int64
	if onProgress != nil {
		onProgress(UploadProgress{RemotePath: remotePath, LocalPath: localPath, Bytes: 0, Total: total, Upload: true})
	}
	buf := make([]byte, 32*1024)
	for {
		if cerr := ctx.Err(); cerr != nil {
			return written, classifySFTP("sftp.upload", context.Canceled, nil)
		}
		n, rerr := local.Read(buf)
		if n > 0 {
			if cerr := ctx.Err(); cerr != nil {
				return written, classifySFTP("sftp.upload", context.Canceled, nil)
			}
			wn, werr := remote.Write(buf[:n])
			written += int64(wn)
			if werr != nil {
				return written, classifySFTP("sftp.write", werr, nil)
			}
			if wn != n {
				return written, core.NewError(core.ErrStorage, "sftp.upload", "远端写入不完整", io.ErrShortWrite)
			}
			if onProgress != nil {
				onProgress(UploadProgress{RemotePath: remotePath, LocalPath: localPath, Bytes: written, Total: total, Upload: true})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return written, core.NewError(core.ErrStorage, "sftp.upload", "读取本地文件失败", rerr)
		}
	}
	if cerr := ctx.Err(); cerr != nil {
		return written, classifySFTP("sftp.upload", context.Canceled, nil)
	}
	closed = true
	if err := remote.Close(); err != nil {
		return written, classifySFTP("sftp.upload", err, nil)
	}
	// 提交：非覆盖模式下先复核目标仍不存在，避免临时文件覆盖他人文件。
	if !opts.Overwrite {
		if _, lerr := sc.client.Lstat(remotePath); lerr == nil {
			return written, core.NewError(core.ErrState, opUploadTargetExists, "远端目标已存在", nil)
		} else if !sftpNotExist(lerr) {
			return written, classifySFTP("sftp.upload", lerr, nil)
		}
	}
	// SFTP v3 Rename 拒绝已存在目标。只有明确授权时才允许原子替换。
	if ctx.Err() != nil {
		return written, classifySFTP("sftp.upload", context.Canceled, nil)
	}
	if opts.Overwrite {
		err = sc.client.PosixRename(temp, remotePath)
	} else {
		err = sc.client.Rename(temp, remotePath)
	}
	if err != nil {
		if !opts.Overwrite {
			if _, statErr := sc.client.Lstat(remotePath); statErr == nil {
				return written, core.NewError(core.ErrState, opUploadTargetExists, "远端目标已存在", nil)
			}
		}
		return written, classifySFTP("sftp.rename", err, nil)
	}
	return written, nil
}

// TransferProgress 是下载/上传进行中事件的载荷。
type TransferProgress struct {
	TransferID   core.TransferID `json:"transferId"`
	RemotePath   string          `json:"remotePath"`
	Bytes        int64           `json:"bytes"`
	Total        int64           `json:"total"`
	Upload       bool            `json:"upload,omitempty"`       // true = 上传方向
	TaskID       string          `json:"taskId,omitempty"`       // 任务恢复链：逻辑任务身份
	AttemptIndex int             `json:"attemptIndex,omitempty"` // 任务恢复链：尝试序号（1 起）
}

// TransferOutcome 是下载/上传终态事件的载荷（成功时）。
type TransferOutcome struct {
	TransferID   core.TransferID `json:"transferId"`
	RemotePath   string          `json:"remotePath"`
	LocalPath    string          `json:"localPath"`
	Bytes        int64           `json:"bytes"`
	Elapsed      time.Duration   `json:"elapsedNanos"`
	CompletedAt  time.Time       `json:"completedAt"`
	Upload       bool            `json:"upload,omitempty"`       // true = 上传方向
	TaskID       string          `json:"taskId,omitempty"`       // 任务恢复链：逻辑任务身份
	AttemptIndex int             `json:"attemptIndex,omitempty"` // 任务恢复链：尝试序号（1 起）
}

// AuditDirection 声明传输方向：upload / download（审计按方向区分 Action）。
func (o *TransferOutcome) AuditDirection() string {
	if o.Upload {
		return "upload"
	}
	return "download"
}

// AuditStats 供审计服务解耦读取计数与耗时。
func (o *TransferOutcome) AuditStats() (int64, time.Duration) { return o.Bytes, o.Elapsed }

// AuditCorrelation 声明任务恢复链的归属（审计对账 G79）；
// 独立下载（无任务链）返回空 CorrID，审计侧跳过。
func (o *TransferOutcome) AuditCorrelation() core.AttemptInfo {
	return core.AttemptInfo{CorrID: o.TaskID, Attempt: o.AttemptIndex}
}

// TransferManager 编排 SFTP 下载任务。
type TransferManager struct {
	trust  *sshcfg.Store
	events *core.Dispatcher
	// store 是可选的任务持久化存储（G-SFTP-M1；nil = 进程内模式，行为
	// 与既有 API 完全一致）。启用后任务登记、尝试身份与终态摘要落盘，
	// 冷重开可查询并接续原链。
	store *TaskStore
	// auditWrite 是可选的审计写入回调（G-SFTP-M3：终态即时写入 + 冷
	// 重开补记；审计不可用时不影响任务与文件提交结果）。经接口解耦避
	// 免 adapters/ssh ↔ core/audit 的测试导入环。
	auditWrite TaskAuditWriteFunc

	mu    sync.Mutex
	tasks map[core.TransferID]*transferTask
	// taskRecords 是任务恢复链登记表（G78；键为 TransferTaskSpec.TaskID）。
	taskRecords map[string]*taskRecord
	// commitGates 按"归一化目标路径"串行化最终核验与提交（G82）：
	// 同路径互斥、不同路径并行；下载过程不经过门控。
	commitMu    sync.Mutex
	commitGates map[string]*sync.Mutex
	// preCommitProbeFn 是测试注入点（G83）：最终核验之后、提交执行之前
	// 调用，用于确定性复现"核验后目标被外部抢先创建"。
	preCommitProbeFn func()
	// phaseProbes 是 M4 的阶段注入点（阶段证据落盘后触发）。
	phaseProbes map[string]func()
	wg          sync.WaitGroup
	closed      bool
	// progressEvery 每多少字节发布一次进度。
	progressEvery int64
	// replaceFile 供测试注入提交失败；生产实现为 os.Rename。
	replaceFile func(from, to string) error
}

type transferTask struct {
	id           core.TransferID
	cancel       context.CancelFunc
	taskID       string // 任务恢复链：空 = 独立下载（Download/DownloadOpts 直发）
	attemptIndex int
}

func NewTransferManager(trust *sshcfg.Store, events *core.Dispatcher) *TransferManager {
	return &TransferManager{
		trust:         trust,
		events:        events,
		tasks:         make(map[core.TransferID]*transferTask),
		taskRecords:   make(map[string]*taskRecord),
		commitGates:   make(map[string]*sync.Mutex),
		progressEvery: 1 << 20, // 1MiB
		replaceFile:   os.Rename,
	}
}

// NewTransferManagerWithStore 打开带持久化的管理器（G-SFTP-M1）：从
// store 冷重开任务登记（原 TaskID、顺序与历史尝试保留），查询不联网、
// 不触发旧任务传输；显式重试才发起新尝试。加载时把中断的在途任务标
// 记为失败（M2 按阶段证据细化）。
func NewTransferManagerWithStore(trust *sshcfg.Store, events *core.Dispatcher,
	store *TaskStore) (*TransferManager, error) {

	m := NewTransferManager(trust, events)
	m.store = store
	if store == nil {
		return m, nil
	}
	tasks, err := store.ListTasks()
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		rec := &tasks[i]
		state := rec.State
		lastErr := rec.LastErr.toError()
		if state == TaskInFlight || len(rec.Attempts) == 0 && state == TaskIdle {
			// 进程中断的在途任务：标记为失败（可重试），不再自动传输。
			state = TaskFailed
			lastErr = core.NewError(core.ErrStorage, "sftp.task",
				"进程中断，下载未完成（任务由冷重开恢复，可显式重试）", nil)
		}
		attempts := make([]core.TransferID, 0, len(rec.Attempts))
		for _, a := range rec.Attempts {
			attempts = append(attempts, core.TransferID(a.TransferID))
		}
		m.taskRecords[rec.Spec.TaskID] = &taskRecord{
			spec:             rec.Spec,
			targetBound:      rec.TargetBound,
			attempts:         attempts,
			state:            state,
			lastErr:          lastErr,
			seq:              rec.Seq,
			targetDisplay:    rec.TargetDisplay,
			attemptSummaries: append([]storedAttempt(nil), rec.Attempts...),
		}
	}
	if len(tasks) > 0 {
		m.store.seq = tasks[len(tasks)-1].Seq // 后续登记序号接续
	}
	// G-SFTP-M2：冷重开提交状态判定——只针对崩溃时仍在途的任务（终态
	// 未登记；Phase ∈ {commit-prepared, published}），依据预备阶段记录
	// 的临时文件 SHA256 与目标实际内容对比，绝不以"目标存在或大小相
	// 同"宣告成功。已有终态的任务不重判。
	for i := range tasks {
		if tasks[i].State == TaskInFlight {
			if err := m.determineCommitOutcome(&tasks[i]); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}

// determineCommitOutcome 依据持久化阶段证据判定发布与终态登记之间中
// 断的任务（M2）。判定结果写回存储并同步内存登记：
//   - 目标存在且 SHA256 == 预备摘要 → 已提交（补记成功终态，清理本尝
//     试临时文件）；
//   - 目标不存在 → 中断（未发布；尝试标记失败，清理本尝试临时文件）；
//   - 目标存在但 SHA 不一致，或无法核验 → 提交状态未知（保留目标与恢
//     复材料原样，可显式重试从头下载）。
//
// 无 WAL（旧格式）或无阶段证据的任务不判定（保持加载时状态）。
func (m *TransferManager) determineCommitOutcome(rec *storedTaskV1) error {
	// G112/G114：无传输阶段（登记后拨号前中断）→ 聚合状态 failed。
	// 尝试为真实失败终态（进程中断），AuditWritten 不预置——对账如实
	// 补写失败审计（G114：未写审计不设置 AuditWritten=true）。
	if rec.Phase == "" {
		rec.State = TaskFailed
		rec.LastErr = storedErrorOf(core.NewError(core.ErrStorage, "sftp.task",
			"进程中断，下载未完成（可显式重试从头下载）", nil))
		if len(rec.Attempts) > 0 {
			rec.Attempts[len(rec.Attempts)-1].State = TaskFailed
			rec.Attempts[len(rec.Attempts)-1].ErrKind = "storage"
			rec.Attempts[len(rec.Attempts)-1].ErrMessage = "进程中断，下载未完成"
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr
		}
		return nil
	}
	if rec.Phase == "downloading" {
		// 下载途中中断：目标不可能由本次尝试发布（未到提交边界）→
		// 尝试为真实失败终态（进程中断）；目标保持原样；
		// 清理本尝试可证明归属的临时文件。
		rec.State = TaskFailed
		message := "进程中断，下载未完成（可显式重试从头下载）"
		if rec.TempPath != "" && rec.TempSHA256 == "" {
			// A crash before the commit digest cannot prove ownership after restart.
			message += "；临时文件未经校验，不自动删除，请核对下载目录：" + filepath.Base(rec.TempPath)
		}
		rec.LastErr = storedErrorOf(core.NewError(core.ErrStorage, "sftp.task", message, nil))
		if n := len(rec.Attempts); n > 0 {
			last := &rec.Attempts[n-1]
			last.State = TaskFailed
			last.ErrKind = "storage"
			last.ErrMessage = message
			if last.FinishedAt.IsZero() {
				last.FinishedAt = time.Now()
			}
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr
		}
		m.cleanupOwnedTemp(rec)
		return nil
	}
	if rec.Phase == "published" || rec.TempSHA256 != "" {
		// commit-prepared/published：按预备摘要判定。
	} else {
		return nil
	}
	actual, fpErr := fingerprintTarget(rec.Spec.LocalPath)
	switch {
	case fpErr != nil:
		// 无法核验目标状态（访问拒绝/共享冲突等）→ 未知并明确提示。
		// G112：同步 attempt state → TaskCommitUnknown。
		rec.State = TaskCommitUnknown
		rec.LastErr = storedErrorOf(core.NewError(core.ErrStorage, "sftp.task",
			"提交状态未知：无法核验目标文件，已保留目标与恢复材料", fpErr))
		if len(rec.Attempts) > 0 {
			rec.Attempts[len(rec.Attempts)-1].State = TaskCommitUnknown
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr
		}
		return nil
	case actual != "" && actual == rec.TempSHA256 && rec.Phase == "published" && rec.phaseXferMatchesLast():
		// 已提交：发布证据（published 阶段 + 绑定本次 TransferID）已
		// 落盘 → 补记成功。仅有 SHA 一致不足以判定（可能是预先存在的
		// 同内容文件——G110-FIX）。
		rec.State = TaskSucceeded
		rec.LastErr = nil
		if len(rec.Attempts) > 0 {
			rec.Attempts[len(rec.Attempts)-1].State = TaskSucceeded
			rec.Attempts[len(rec.Attempts)-1].FinishedAt = time.Now()
			rec.Attempts[len(rec.Attempts)-1].Bytes = rec.TempBytes
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr // G112-FIX：写回失败 → 保留恢复材料
		}
		m.cleanupOwnedTemp(rec)
		return nil
	case actual != "" && actual == rec.TempSHA256:
		// 内容一致但无发布证据（commit-prepared 阶段退出）→ 提交状态
		// 未知：内容可能本来就一致，也可能已发布但证据不足（G110-FIX）。
		rec.State = TaskCommitUnknown
		rec.LastErr = storedErrorOf(core.NewError(core.ErrStorage, "sftp.task",
			"提交状态未知：目标内容与预备摘要一致但缺少本次尝试的发布证据，已保留目标与恢复材料", nil))
		if len(rec.Attempts) > 0 {
			rec.Attempts[len(rec.Attempts)-1].State = TaskCommitUnknown
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr // G112-FIX：写回失败 → 保留恢复材料
		}
		return nil
	case actual == "" && rec.Phase == "published":
		// G111：published 证据已落盘但目标随后缺失（被外部删除）→
		// 提交状态未知（不降级为中断，不编造失败终态）。
		rec.State = TaskCommitUnknown
		rec.LastErr = storedErrorOf(core.NewError(core.ErrStorage, "sftp.task",
			"提交状态未知：发布证据存在但目标文件缺失，已保留恢复材料", nil))
		if len(rec.Attempts) > 0 {
			rec.Attempts[len(rec.Attempts)-1].State = TaskCommitUnknown
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr // G112-FIX
		}
		return nil
	case actual == "":
		// 目标不存在 → 未发布（中断）：尝试为真实失败终态（进程中断，
		// 未发布）；AuditWritten 不预置——对账如实补写失败审计（G114）。
		rec.Phase = "commit-prepared"
		rec.State = TaskFailed
		rec.LastErr = storedErrorOf(core.NewError(core.ErrStorage, "sftp.task",
			"进程中断，下载未发布（可显式重试从头下载）", nil))
		if len(rec.Attempts) > 0 {
			rec.Attempts[len(rec.Attempts)-1].State = TaskFailed
			rec.Attempts[len(rec.Attempts)-1].ErrKind = "storage"
			rec.Attempts[len(rec.Attempts)-1].ErrMessage = "进程中断，下载未发布"
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr
		}
		m.cleanupOwnedTemp(rec)
		return nil
	default:
		// 目标存在但内容与预备摘要不一致 → 提交状态未知（保留现场）。
		rec.State = TaskCommitUnknown
		rec.LastErr = storedErrorOf(core.NewError(core.ErrStorage, "sftp.task",
			"提交状态未知：目标内容与预备证据不一致，已保留目标与恢复材料", nil))
		if len(rec.Attempts) > 0 {
			rec.Attempts[len(rec.Attempts)-1].State = TaskCommitUnknown
		}
		if syncErr := m.syncLoadedRecord(rec); syncErr != nil {
			return syncErr
		}
		return nil
	}
}

// phaseXferMatchesLast 报告阶段证据是否绑定到最后一次尝试的 TransferID。
func (rec *storedTaskV1) phaseXferMatchesLast() bool {
	if len(rec.Attempts) == 0 {
		return rec.PhaseXfer == ""
	}
	return rec.PhaseXfer == rec.Attempts[len(rec.Attempts)-1].TransferID
}

// syncLoadedRecord 把冷重开判定结果写回存储，并同步内存登记（判定后
// 内存与磁盘一致；写回失败时保留内存判定，磁盘原样）。
func (m *TransferManager) syncLoadedRecord(rec *storedTaskV1) error {
	if inRec, ok := m.taskRecords[rec.Spec.TaskID]; ok {
		inRec.state = rec.State
		inRec.lastErr = rec.LastErr.toError()
		inRec.phase = rec.Phase
		inRec.tempPath = rec.TempPath
		inRec.tempSHA256 = rec.TempSHA256
		inRec.tempBytes = rec.TempBytes
		if n := len(inRec.attemptSummaries); n > 0 && n <= len(rec.Attempts) {
			for j := 0; j < n && j < len(rec.Attempts); j++ {
				inRec.attemptSummaries[j].State = rec.Attempts[j].State
				inRec.attemptSummaries[j].FinishedAt = rec.Attempts[j].FinishedAt
				inRec.attemptSummaries[j].Bytes = rec.Attempts[j].Bytes
				inRec.attemptSummaries[j].ErrKind = rec.Attempts[j].ErrKind
				inRec.attemptSummaries[j].ErrMessage = rec.Attempts[j].ErrMessage
				// G111：传播 AuditWritten 标记（防止 ReconfirmOverwrite 丢失）。
				inRec.attemptSummaries[j].AuditWritten = rec.Attempts[j].AuditWritten
			}
		}
	}
	if m.store == nil {
		return nil
	}
	if err := m.store.SaveTask(rec.Spec.TaskID, *rec); err != nil {
		// G112-FIX：写回失败向上传递 ErrStorage——调用方保留恢复材料。
		return core.NewError(core.ErrStorage, "sftp.task",
			"无法持久化冷重开判定结果，已保留任务记录与恢复材料", err)
	}
	return nil
}

// cleanupOwnedTemp 清理可证明属于本尝试的临时文件（M2/G-SFTP-FIX）：
// 路径必须与记录一致、位于目标同目录、名称携带尝试 TransferID，且
// SHA256 与预备摘要一致（文件被同名替换时保留现场）。预备摘要缺失或
// SHA 不匹配 → 不清理。
func (m *TransferManager) cleanupOwnedTemp(rec *storedTaskV1) {
	if rec.TempPath == "" || len(rec.Attempts) == 0 || rec.TempSHA256 == "" {
		return // 无预备证据 → 保留
	}
	want := tempPatternFor(core.TransferID(rec.Attempts[len(rec.Attempts)-1].TransferID))
	prefix := strings.TrimSuffix(want, "*")
	dir := filepath.Dir(rec.Spec.LocalPath)
	if filepath.Dir(rec.TempPath) != dir || !strings.HasPrefix(filepath.Base(rec.TempPath), prefix) {
		return // 归属无法核验：保留现场
	}
	fi, err := os.Lstat(rec.TempPath)
	if err != nil || !fi.Mode().IsRegular() {
		return // 缺失或非普通文件 → 保留
	}
	actual, err := fileSHA256Hex(rec.TempPath)
	if err != nil || actual != rec.TempSHA256 {
		return // 文件被替换或 SHA 不匹配 → 保留现场
	}
	_ = os.Remove(rec.TempPath)
}

// SetReplaceFileForTest 供测试注入提交失败（G71）。
func (m *TransferManager) SetReplaceFileForTest(fn func(from, to string) error) {
	m.replaceFile = fn
}

// DownloadOptions 是下载的本地落盘策略（G71）。
type DownloadOptions struct {
	// Overwrite：true = 目标已存在时原子覆盖；false（默认）= 目标存在时
	// 失败（ErrState），保护用户已有文件。
	Overwrite bool
}

// Download 异步下载远端文件到本地目标路径（覆盖策略：已存在时覆盖，兼容基线）。
// 写入临时文件，成功后原子重命名；取消或失败清理临时文件。
// 事件：running → succeeded/failed/canceled（EventSFTP）。
func (m *TransferManager) Download(parent context.Context, t core.Target, s core.Secrets,
	remotePath, localPath string, onProgress func(TransferProgress)) (core.TransferID, error) {
	return m.DownloadOpts(parent, t, s, remotePath, localPath, DownloadOptions{Overwrite: true}, onProgress)
}

// DownloadOpts 带覆盖策略的下载（G71）。
func (m *TransferManager) DownloadOpts(parent context.Context, t core.Target, s core.Secrets,
	remotePath, localPath string, opts DownloadOptions, onProgress func(TransferProgress)) (core.TransferID, error) {

	if remotePath == "" || localPath == "" {
		return "", core.NewError(core.ErrInvalid, "sftp.download", "缺少远端或本地路径", nil)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.download", "管理器已关闭", nil)
	}
	if err := parent.Err(); err != nil {
		m.mu.Unlock()
		return "", core.NewError(core.ErrCanceled, "sftp.download", "下载已取消", err)
	}
	id := core.NewTransferID()
	ctx, cancel := context.WithCancel(parent)
	m.tasks[id] = &transferTask{id: id, cancel: cancel}
	m.wg.Add(1)
	m.mu.Unlock()

	go m.run(ctx, id, t, s, remotePath, localPath, opts, onProgress, cancel, attemptMeta{})
	return id, nil
}

// Upload 异步上传本地文件到远端。
//
// 事件：running → succeeded/failed/canceled（EventSFTP；Payload 的
// *TransferOutcome/TransferProgress 带 Upload=true，审计据此写 sftp-upload）。
// 默认 Overwrite=false，目标已存在时终态事件以 IsUploadTargetExists 可识别
// 错误结束，供界面确认后以 Overwrite=true 重新发起。
func (m *TransferManager) Upload(parent context.Context, t core.Target, s core.Secrets,
	localPath, remotePath string, opts UploadOpts, onProgress func(TransferProgress)) (core.TransferID, error) {
	if strings.TrimSpace(localPath) == "" || strings.TrimSpace(remotePath) == "" {
		return "", core.NewError(core.ErrInvalid, "sftp.upload", "缺少本地或远端路径", nil)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.upload", "管理器已关闭", nil)
	}
	if err := parent.Err(); err != nil {
		m.mu.Unlock()
		return "", core.NewError(core.ErrCanceled, "sftp.upload", "上传已取消", err)
	}
	id := core.NewTransferID()
	ctx, cancel := context.WithCancel(parent)
	m.tasks[id] = &transferTask{id: id, cancel: cancel}
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		m.executeUpload(ctx, id, t, s, localPath, remotePath, opts, onProgress)
		m.mu.Lock()
		delete(m.tasks, id)
		m.mu.Unlock()
		cancel()
	}()
	return id, nil
}

// executeUpload 在独立连接上执行流式上传并发布进度/终态事件。
func (m *TransferManager) executeUpload(ctx context.Context, id core.TransferID, t core.Target,
	s core.Secrets, localPath, remotePath string, opts UploadOpts, onProgress func(TransferProgress)) {
	m.publish(id, "running", remotePath, nil, nil, "", 0)
	started := time.Now()
	var written int64
	terminalErr := func(err *core.Error) {
		state := "failed"
		warning := ""
		if i := strings.Index(err.Message, "；远端临时文件清理未确认"); i >= 0 {
			warning = err.Message[i:]
		}
		if ctx.Err() == context.DeadlineExceeded {
			err = core.NewError(core.ErrTimeout, "sftp.upload", "上传超时"+warning, ctx.Err())
		} else if ctx.Err() != nil || core.IsKind(err, core.ErrCanceled) {
			state = "canceled"
			err = core.NewError(core.ErrCanceled, "sftp.upload", "上传已取消"+warning, ctx.Err())
		}
		out := &TransferOutcome{TransferID: id, RemotePath: remotePath, LocalPath: localPath,
			Bytes: written, Upload: true, Elapsed: time.Since(started), CompletedAt: time.Now()}
		m.publish(id, state, remotePath, out, err, "", 0)
	}
	client := New(m.trust)
	conn, _, dialErr := client.dialWithAuth(ctx, t, s)
	if dialErr != nil {
		var ce *core.Error
		if errors.As(dialErr, &ce) {
			terminalErr(ce)
		} else {
			terminalErr(classifyDial(dialErr))
		}
		return
	}
	defer conn.Close()
	// 给正常取消留出清理时间；服务器卡住时中断专属连接，包括子系统握手和 Close。
	done := make(chan struct{})
	defer close(done)
	stop := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			_ = conn.Close()
		}
	})
	defer stop()
	sftpClient, err := sftp.NewClient(conn.Client)
	if err != nil {
		terminalErr(core.NewError(core.ErrInternal, "sftp.open", "SFTP 子系统不可用", err))
		return
	}
	sc := &SFTPClient{conn: conn, client: sftpClient}
	defer sc.Close()
	progress := func(p UploadProgress) {
		tp := TransferProgress{TransferID: id, RemotePath: remotePath, Bytes: p.Bytes, Total: p.Total, Upload: true}
		if onProgress != nil {
			onProgress(tp)
		}
		if p.Bytes%m.progressEvery == 0 {
			cp := tp
			m.publish(id, "running", remotePath, &cp, nil, "", 0)
		}
	}
	written, upErr := sc.Upload(ctx, localPath, remotePath, opts, progress)
	if upErr != nil {
		var ce *core.Error
		if errors.As(upErr, &ce) {
			terminalErr(ce)
		} else {
			terminalErr(classifySFTP("sftp.upload", upErr, s))
		}
		return
	}
	out := &TransferOutcome{TransferID: id, RemotePath: remotePath, LocalPath: localPath,
		Bytes: written, Elapsed: time.Since(started), CompletedAt: time.Now(), Upload: true}
	m.publish(id, "succeeded", remotePath, out, nil, "", 0)
}

// attemptMeta 携带任务恢复链元数据（独立下载为零值）。
type attemptMeta struct {
	taskID            string
	attemptIndex      int
	targetFingerprint string // G81：覆盖授权绑定的目标内容指纹（"" = 授权时目标不存在）
}

func (m *TransferManager) run(ctx context.Context, id core.TransferID, t core.Target, s core.Secrets,
	remotePath, localPath string, opts DownloadOptions, onProgress func(TransferProgress), cancel context.CancelFunc, meta attemptMeta) {

	defer m.wg.Done()
	_, _ = m.execute(ctx, id, t, s, remotePath, localPath, opts, onProgress, meta)
	m.mu.Lock()
	delete(m.tasks, id)
	m.mu.Unlock()
	cancel()
	// 任务状态已在终态发布前标记（G80）；此处仅回收运行身份占用。
}

func (m *TransferManager) execute(ctx context.Context, id core.TransferID, t core.Target, s core.Secrets,
	remotePath, localPath string, opts DownloadOptions, onProgress func(TransferProgress), meta attemptMeta) (*TransferOutcome, *core.Error) {

	m.publish(id, "running", remotePath, nil, nil, meta.taskID, meta.attemptIndex)
	started := time.Now()

	client := New(m.trust)
	conn, _, dialErr := client.dialWithAuth(ctx, t, s)
	if dialErr != nil {
		var ce *core.Error
		if errors.As(dialErr, &ce) {
			return nil, m.fail(ctx, id, remotePath, ce, meta)
		}
		return nil, m.fail(ctx, id, remotePath, classifyDial(dialErr), meta)
	}
	defer conn.Close()
	stopCancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopCancel()
	sftpClient, err := sftp.NewClient(conn.Client)
	if err != nil {
		return nil, m.fail(ctx, id, remotePath, core.NewError(core.ErrInternal, "sftp.open", "SFTP 子系统不可用", err), meta)
	}
	defer sftpClient.Close()

	remote, err := sftpClient.Open(remotePath)
	if err != nil {
		return nil, m.fail(ctx, id, remotePath, classifySFTP("sftp.open", err, s), meta)
	}
	defer remote.Close()
	info, err := remote.Stat()
	if err != nil {
		return nil, m.fail(ctx, id, remotePath, classifySFTP("sftp.stat", err, s), meta)
	}
	total := info.Size()

	// 本地临时文件（同目录，保证重命名原子性）。
	dir := filepath.Dir(localPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, m.fail(ctx, id, remotePath, core.NewError(core.ErrStorage, "sftp.download", "无法创建本地目录", err), meta)
	}
	temp, err := os.CreateTemp(dir, tempPatternFor(id)) // 临时文件落点：与目标同目录，保证重命名原子性；名称含尝试身份（M2 归属可证明）
	if err != nil {
		return nil, m.fail(ctx, id, remotePath, core.NewError(core.ErrStorage, "sftp.download", "无法创建临时文件", err), meta)
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }
	// M2/G-SFTP-FIX：登记 downloading 阶段与本尝试临时路径（归属可证
	// 明的清理依据）；落盘失败 → 中止（不留无身份的传输）。
	if phaseErr := m.updateStoredPhaseFor(meta.taskID, string(id), "downloading", tempName, "", 0); phaseErr != nil {
		temp.Close()
		cleanup()
		return nil, m.fail(ctx, id, remotePath,
			core.NewError(core.ErrStorage, "sftp.task", "无法持久化下载阶段", phaseErr), meta)
	}

	written, xferErr := copyWithProgress(ctx, temp, remote, total,
		func(current int64) {
			if onProgress != nil {
				onProgress(withAttemptMeta(TransferProgress{TransferID: id, RemotePath: remotePath, Bytes: current, Total: total}, meta))
			}
			if current%m.progressEvery == 0 {
				p := withAttemptMeta(TransferProgress{TransferID: id, RemotePath: remotePath, Bytes: current, Total: total}, meta)
				m.publish(id, "running", remotePath, &p, nil, meta.taskID, meta.attemptIndex) // 载荷保持指针（消费方类型断言契约）
			}
		})
	// 提交前落盘（G40：目标文件提交的持久性保障）。
	if xferErr == nil {
		if syncErr := temp.Sync(); syncErr != nil {
			xferErr = core.NewError(core.ErrStorage, "sftp.download", "临时文件落盘失败", syncErr)
		}
	}
	closeErr := temp.Close()
	if xferErr == nil && closeErr != nil {
		xferErr = core.NewError(core.ErrStorage, "sftp.download", "临时文件关闭失败", closeErr)
	}
	if xferErr != nil {
		cleanup()
		return nil, m.fail(ctx, id, remotePath, xferErr, meta)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		cleanup()
		return nil, m.fail(ctx, id, remotePath, nil, meta)
	}
	// M2/G-SFTP-FIX：登记 commit-prepared 阶段与临时文件摘要；落盘失
	// 败 → 中止发布（原文件保留），不留无预备证据的发布。
	preparedSHA, shaErr := fileSHA256Hex(tempName)
	if shaErr != nil {
		cleanup()
		return nil, m.fail(ctx, id, remotePath,
			core.NewError(core.ErrStorage, "sftp.download", "预备摘要计算失败，原文件未改动", shaErr), meta)
	}
	if phaseErr := m.updateStoredPhaseFor(meta.taskID, string(id), "commit-prepared", "", preparedSHA, written); phaseErr != nil {
		cleanup()
		return nil, m.fail(ctx, id, remotePath,
			core.NewError(core.ErrStorage, "sftp.task", "无法持久化预备证据，已中止发布，原文件未改动", phaseErr), meta)
	}
	// G82：同一管理器内按目标路径串行化"最终指纹核验 + 文件提交"，
	// 下载过程仍并行；不同目标互不阻塞。目标在授权时不存在（空指纹）
	// 的拒绝沿用同一核验路径（提交前一刻拒绝并保留现有文件）。
	// 并发保证（如实说明）：本边界保证 同路径提交互斥 + 授权后内容
	// 变化即不提交 + rename 原子性（要么完整替换要么不动原文件）；
	// 与外部进程竞争时只保证 rename 原子性与提交前一刻的核验，
	// 不承诺拦截外部写者在核验之后的写入。
	gate := m.commitGateFor(localPath)
	gate.Lock()
	committedOverwrite := false
	commitErr := func() *core.Error {
		// G83：仅当"授权时目标确已存在（绑定非空指纹）且当前指纹仍匹配"
		// 才允许覆盖提交；授权时目标不存在（空指纹）的任务即使持有
		// Overwrite=true 也走 commitNewFile 原子拒绝覆盖路径——核验通过
		// 后到提交前被其他写者抢先创建的目标会被明确拒绝，绝不覆盖。
		authorizedReplace := false
		if opts.Overwrite {
			actual, fpErr := fingerprintTarget(localPath)
			if fpErr != nil {
				// G82：无法核验目标状态（访问拒绝/共享冲突/读取失败）≠ 不存在：
				// 提交前终止本次尝试，保留原文件。
				return errTargetUnverifiable(fpErr)
			}
			if meta.taskID != "" {
				if actual != meta.targetFingerprint {
					return errTargetReplaced()
				}
				authorizedReplace = meta.targetFingerprint != ""
			} else {
				authorizedReplace = true // 直发下载（无任务链）沿用覆盖语义
			}
		}
		if probe := m.preCommitProbe(); probe != nil {
			probe() // 测试注入点：最终核验之后、提交执行之前（G83 回归）
		}
		commit := commitNewFile
		if authorizedReplace {
			commit = m.replaceFile
		}
		if err := commit(tempName, localPath); err != nil {
			if !authorizedReplace && errors.Is(err, os.ErrExist) {
				if meta.taskID != "" && opts.Overwrite && meta.targetFingerprint == "" {
					return errTargetCreatedExternally()
				}
				return errTargetConflict()
			}
			return core.NewError(core.ErrStorage, "sftp.rename", "写入目标文件失败，原文件未改动", err)
		}
		committedOverwrite = authorizedReplace
		return nil
	}()
	gate.Unlock()
	if commitErr != nil {
		cleanup()
		return nil, m.fail(ctx, id, remotePath, commitErr, meta)
	}
	// G83：以实际选择的提交方式决定是否清理临时名——commitNewFile
	// 成功后目标名已链接/移动，临时名必须移除（非 Windows 硬链接
	// 成功后临时名仍在，尤其如此；Windows MoveFileEx 消费临时名，
	// 多余清理是无害的 no-op）。
	if !committedOverwrite {
		cleanup()
	}
	// M2：发布成功——登记 published 阶段（终态登记紧随其后；之间中断
	// 时冷重开依据预备摘要与目标 SHA256 判定已提交）。
	m.updateStoredPhaseFor(meta.taskID, string(id), "published", "", "", 0)
	outcome := &TransferOutcome{
		TransferID:  id,
		RemotePath:  remotePath,
		LocalPath:   localPath,
		Bytes:       written,
		Elapsed:     time.Since(started),
		CompletedAt: time.Now(),
	}
	m.markTaskTerminal(meta.taskID, outcome, nil) // G80：终态发布前任务状态可读
	m.publish(id, "succeeded", remotePath, withAttemptMetaOutcome(outcome, meta), nil, meta.taskID, meta.attemptIndex)
	return outcome, nil
}

// tempPatternFor 生成含尝试身份的临时文件模式（M2：清理只作用于可
// 证明属于本尝试的临时文件——名称携带 TransferID）。
func tempPatternFor(id core.TransferID) string {
	return ".sftpdl-" + string(id) + "-*"
}

// fileSHA256Hex 计算文件 SHA256 hex（M2 提交预备证据）。
func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// errTargetConflict 是目标覆盖冲突的统一错误（提交检查与任务恢复共用文案）。
func errTargetConflict() *core.Error {
	return core.NewError(core.ErrState, "sftp.rename",
		"目标文件已存在，未获得覆盖确认，原文件保留", nil)
}

// errTargetReplaced 是目标内容超出原覆盖授权的冲突错误（G81）。
func errTargetReplaced() *core.Error {
	return core.NewError(core.ErrState, "sftp.rename",
		"目标文件已变化，超出原覆盖授权，需重新确认覆盖，原文件保留", nil)
}

// errTargetUnverifiable 是目标状态无法核验（访问拒绝/共享冲突/读取失败）
// 的存储错误（G82）：与"目标不存在"（合法空指纹）明确区分。
// 文案沿用既有承诺"原文件未改动"（覆盖失败两类路径共同保证）。
func errTargetUnverifiable(err error) *core.Error {
	return core.NewError(core.ErrStorage, "sftp.rename",
		"无法验证目标文件状态，已中止覆盖提交，原文件未改动", err)
}

// errTargetCreatedExternally 是"授权时目标不存在、提交时已被其他写者
// 创建"的冲突错误（G83）：对方文件保留，可在原链内重新确认覆盖。
func errTargetCreatedExternally() *core.Error {
	return core.NewError(core.ErrState, "sftp.rename",
		"目标已被其他程序创建，超出本次授权（授权时目标不存在），需重新确认覆盖，对方文件保留", nil)
}

// withAttemptMeta / withAttemptMetaOutcome 把任务恢复链元数据并入事件载荷。
func withAttemptMeta(p TransferProgress, meta attemptMeta) TransferProgress {
	if meta.taskID == "" {
		return p
	}
	p.TaskID = meta.taskID
	p.AttemptIndex = meta.attemptIndex
	return p
}

func withAttemptMetaOutcome(o *TransferOutcome, meta attemptMeta) *TransferOutcome {
	if meta.taskID == "" {
		return o
	}
	o.TaskID = meta.taskID
	o.AttemptIndex = meta.attemptIndex
	return o
}

// copyWithProgress 带 ctx 取消与进度回调的拷贝。
func copyWithProgress(ctx context.Context, dst io.Writer, src io.Reader, total int64, onTick func(int64)) (int64, *core.Error) {
	buf := make([]byte, 64*1024)
	var current int64
	for {
		if err := ctx.Err(); err != nil {
			return current, core.NewError(core.ErrCanceled, "sftp.download", "下载已取消", err)
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			written, writeErr := dst.Write(buf[:n])
			current += int64(written)
			if writeErr != nil {
				return current, core.NewError(core.ErrStorage, "sftp.download", "本地写入失败", writeErr)
			}
			if written != n {
				return current, core.NewError(core.ErrStorage, "sftp.download", "本地短写入，文件不完整", io.ErrShortWrite)
			}
			onTick(current)
		}
		if readErr == io.EOF {
			if current < total {
				return current, core.NewError(core.ErrStorage, "sftp.download", "远端文件提前结束，下载不完整", io.ErrUnexpectedEOF)
			}
			return current, nil
		}
		if readErr != nil {
			return current, classifySFTP("sftp.read", readErr, nil)
		}
	}
}

// fail 发布失败/取消终态并返回已发布的分类错误。
// 任务聚合状态在终态事件发布前标记（G80：订阅者在终态回调内调用
// TaskState 必须已读到终态；回调内的立即重试因此可行）。
func (m *TransferManager) fail(ctx context.Context, id core.TransferID, remotePath string, err *core.Error, meta attemptMeta) *core.Error {
	switch ctx.Err() {
	case context.Canceled:
		err = core.NewError(core.ErrCanceled, "sftp.download", "下载已取消", ctx.Err())
	case context.DeadlineExceeded:
		err = core.NewError(core.ErrTimeout, "sftp.download", "下载超时", ctx.Err())
	}
	state := "failed"
	if core.IsKind(err, core.ErrCanceled) {
		state = "canceled"
	}
	m.markTaskTerminal(meta.taskID, nil, err)
	m.publish(id, state, remotePath, nil, err, meta.taskID, meta.attemptIndex)
	return err
}

func (m *TransferManager) publish(id core.TransferID, state, remotePath string, payload any, err *core.Error, corrID string, attempt int) {
	m.events.Publish(core.Event{
		Kind:    core.EventSFTP,
		ID:      string(id),
		State:   state,
		Payload: payload,
		Err:     err,
		CorrID:  corrID,
		Attempt: attempt,
	})
}

// Cancel 取消下载或上传。
func (m *TransferManager) Cancel(id core.TransferID) {
	m.mu.Lock()
	task, ok := m.tasks[id]
	m.mu.Unlock()
	if ok {
		task.cancel()
	}
}

// Close 取消未完成的下载并等待资源释放。
func (m *TransferManager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, task := range m.tasks {
		task.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
}

// preCommitProbe 返回当前测试注入回调（无则 nil）。
func (m *TransferManager) preCommitProbe() func() {
	m.commitMu.Lock()
	defer m.commitMu.Unlock()
	return m.preCommitProbeFn
}

// SetPreCommitProbeForTest 设置最终核验后、提交前的注入回调（G83 回归用）。
// 传 nil 清除。生产路径为 nil。
func (m *TransferManager) SetPreCommitProbeForTest(fn func()) {
	m.commitMu.Lock()
	m.preCommitProbeFn = fn
	m.commitMu.Unlock()
}

// commitGateFor 返回按归一化目标路径的提交门控（G82）。
func (m *TransferManager) commitGateFor(localPath string) *sync.Mutex {
	key := normalizeCommitPath(localPath)
	m.commitMu.Lock()
	gate, ok := m.commitGates[key]
	if !ok {
		gate = &sync.Mutex{}
		m.commitGates[key] = gate
	}
	m.commitMu.Unlock()
	return gate
}

// phaseProbeFor 返回指定阶段的测试注入回调（M4；生产路径为 nil）。
func (m *TransferManager) phaseProbeFor(phase string) func() {
	m.commitMu.Lock()
	defer m.commitMu.Unlock()
	return m.phaseProbes[phase]
}

// SetPhaseProbeForTest 设置指定阶段证据落盘后的注入回调（M4 真实中断
// 验收：回调中 os.Exit 可复现任意中断点）。传 nil 清除。
func (m *TransferManager) SetPhaseProbeForTest(phase string, fn func()) {
	m.commitMu.Lock()
	if m.phaseProbes == nil {
		m.phaseProbes = map[string]func(){}
	}
	if fn == nil {
		delete(m.phaseProbes, phase)
	} else {
		m.phaseProbes[phase] = fn
	}
	m.commitMu.Unlock()
}

// normalizeCommitPath 归一化 Windows 路径等价形式（分隔符与大小写）。
func normalizeCommitPath(p string) string {
	return strings.ToLower(filepath.Clean(p))
}

// classifySFTP 把 SFTP 状态与网络错误映射为分类错误（文案已脱敏）。
func classifySFTP(op string, err error, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce
	}
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, op, "操作已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, op, "操作超时", err)
	}
	// pkg/sftp 会把部分状态码归一化为标准错误（如 os.ErrNotExist）。
	if errors.Is(err, os.ErrNotExist) {
		return core.NewError(core.ErrNotFound, op, "远端文件或目录不存在", err)
	}
	var statusErr *sftp.StatusError
	if errors.As(err, &statusErr) {
		switch uint32(statusErr.Code) {
		case uint32(sftp.ErrSshFxPermissionDenied):
			return core.NewError(core.ErrPermission, op, "服务器拒绝访问（权限不足）", err)
		case uint32(sftp.ErrSshFxNoSuchFile):
			return core.NewError(core.ErrNotFound, op, "远端文件或目录不存在", err)
		}
		return core.NewError(core.ErrInternal, op, core.Scrub("SFTP 服务器错误: "+err.Error(), secrets), err)
	}
	msg := err.Error()
	switch {
	case containsAny(msg, []string{"no such host", "connection refused", "connection reset", "connection lost", "broken pipe", "eof", "timed out", "i/o timeout"}):
		return core.NewError(core.ErrAddress, op, "连接已断开或不可达", core.ScrubError(err, secrets))
	}
	return core.NewError(core.ErrInternal, op, core.Scrub(msg, secrets), err)
}
