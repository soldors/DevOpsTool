package ssh

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/pkg/sftp"
	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// FileEntry 是目录列表项。
type FileEntry struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	IsDir   bool      `json:"isDir"`
	ModTime time.Time `json:"modTime"`
}

// SFTPClient 是一条 SFTP 会话（基于独立 SSH 连接）。
type SFTPClient struct {
	conn   *gossh.Client
	client *sftp.Client
}

// OpenSFTP 建立连接并打开 SFTP 子系统。
func (c *Client) OpenSFTP(ctx context.Context, t core.Target, s core.Secrets) (*SFTPClient, error) {
	conn, _, err := c.dialWithAuth(ctx, t, s)
	if err != nil {
		return nil, err
	}
	client, err := sftp.NewClient(conn)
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
		out = append(out, FileEntry{
			Name:    info.Name(),
			Size:    info.Size(),
			IsDir:   info.IsDir(),
			ModTime: info.ModTime(),
		})
	}
	return out, nil
}

// Close 释放 SFTP 会话与底层连接。
func (sc *SFTPClient) Close() {
	if sc.client != nil {
		sc.client.Close()
	}
	if sc.conn != nil {
		sc.conn.Close()
	}
}

// TransferProgress 是下载进行中事件的载荷。
type TransferProgress struct {
	TransferID   core.TransferID `json:"transferId"`
	RemotePath   string          `json:"remotePath"`
	Bytes        int64           `json:"bytes"`
	Total        int64           `json:"total"`
	TaskID       string          `json:"taskId,omitempty"`       // 任务恢复链：逻辑任务身份
	AttemptIndex int             `json:"attemptIndex,omitempty"` // 任务恢复链：尝试序号（1 起）
}

// TransferOutcome 是下载终态事件的载荷（成功时）。
type TransferOutcome struct {
	TransferID   core.TransferID `json:"transferId"`
	RemotePath   string          `json:"remotePath"`
	LocalPath    string          `json:"localPath"`
	Bytes        int64           `json:"bytes"`
	Elapsed      time.Duration   `json:"elapsedNanos"`
	CompletedAt  time.Time       `json:"completedAt"`
	TaskID       string          `json:"taskId,omitempty"`       // 任务恢复链：逻辑任务身份
	AttemptIndex int             `json:"attemptIndex,omitempty"` // 任务恢复链：尝试序号（1 起）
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

	mu     sync.Mutex
	tasks  map[core.TransferID]*transferTask
	// taskRecords 是任务恢复链登记表（G78；键为 TransferTaskSpec.TaskID）。
	taskRecords map[string]*taskRecord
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
		progressEvery: 1 << 20, // 1MiB
		replaceFile:   os.Rename,
	}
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
	sftpClient, err := sftp.NewClient(conn)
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
	temp, err := os.CreateTemp(dir, ".sftpdl-*") // 临时文件落点：与目标同目录，保证重命名原子性
	if err != nil {
		return nil, m.fail(ctx, id, remotePath, core.NewError(core.ErrStorage, "sftp.download", "无法创建临时文件", err), meta)
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }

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
	// G81：任务链的覆盖授权绑定授权时的目标内容——提交前复核，
	// 外部新建/替换即放弃提交（保留现有文件，返回明确冲突）。
	// 注意：指纹复核与 rename 之间存在 TOCTOU 窗口；提交边界提供的
	// 并发保证是"检测到授权后内容变化即不提交"+"rename 原子性
	// （提交要么完整替换要么不动原文件）"，不保证窗口内的再次替换。
	if opts.Overwrite && meta.taskID != "" {
		if actual, fpErr := fingerprintTarget(localPath); fpErr == nil && actual != meta.targetFingerprint {
			cleanup()
			return nil, m.fail(ctx, id, remotePath, errTargetReplaced(), meta)
		}
	}
	commit := commitNewFile
	if opts.Overwrite {
		commit = m.replaceFile
	}
	if err := commit(tempName, localPath); err != nil {
		cleanup()
		if !opts.Overwrite && errors.Is(err, os.ErrExist) {
			return nil, m.fail(ctx, id, remotePath, errTargetConflict(), meta)
		}
		return nil, m.fail(ctx, id, remotePath, core.NewError(core.ErrStorage, "sftp.rename", "写入目标文件失败，原文件未改动", err), meta)
	}
	if !opts.Overwrite {
		cleanup()
	}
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

// Cancel 取消下载。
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
