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
	TransferID core.TransferID `json:"transferId"`
	RemotePath string          `json:"remotePath"`
	Bytes      int64           `json:"bytes"`
	Total      int64           `json:"total"`
}

// TransferOutcome 是下载终态事件的载荷（成功时）。
type TransferOutcome struct {
	TransferID  core.TransferID `json:"transferId"`
	RemotePath  string          `json:"remotePath"`
	LocalPath   string          `json:"localPath"`
	Bytes       int64           `json:"bytes"`
	Elapsed     time.Duration   `json:"elapsedNanos"`
	CompletedAt time.Time       `json:"completedAt"`
}

// AuditStats 供审计服务解耦读取计数与耗时。
func (o *TransferOutcome) AuditStats() (int64, time.Duration) { return o.Bytes, o.Elapsed }

// TransferManager 编排 SFTP 下载任务。
type TransferManager struct {
	trust  *sshcfg.Store
	events *core.Dispatcher

	mu     sync.Mutex
	tasks  map[core.TransferID]*transferTask
	wg     sync.WaitGroup
	closed bool
	// progressEvery 每多少字节发布一次进度。
	progressEvery int64
	// replaceFile 供测试注入提交失败；生产实现为 os.Rename。
	replaceFile func(from, to string) error
}

type transferTask struct {
	id     core.TransferID
	cancel context.CancelFunc
}

func NewTransferManager(trust *sshcfg.Store, events *core.Dispatcher) *TransferManager {
	return &TransferManager{
		trust:         trust,
		events:        events,
		tasks:         make(map[core.TransferID]*transferTask),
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

	go m.run(ctx, id, t, s, remotePath, localPath, opts, onProgress, cancel)
	return id, nil
}

func (m *TransferManager) run(ctx context.Context, id core.TransferID, t core.Target, s core.Secrets,
	remotePath, localPath string, opts DownloadOptions, onProgress func(TransferProgress), cancel context.CancelFunc) {

	defer m.wg.Done()
	m.execute(ctx, id, t, s, remotePath, localPath, opts, onProgress)
	m.mu.Lock()
	delete(m.tasks, id)
	m.mu.Unlock()
	cancel()
}

func (m *TransferManager) execute(ctx context.Context, id core.TransferID, t core.Target, s core.Secrets,
	remotePath, localPath string, opts DownloadOptions, onProgress func(TransferProgress)) *TransferOutcome {

	m.publish(id, "running", remotePath, nil, nil)
	started := time.Now()

	client := New(m.trust)
	conn, _, dialErr := client.dialWithAuth(ctx, t, s)
	if dialErr != nil {
		var ce *core.Error
		if errors.As(dialErr, &ce) {
			m.fail(ctx, id, remotePath, ce)
		} else {
			m.fail(ctx, id, remotePath, classifyDial(dialErr))
		}
		return nil
	}
	defer conn.Close()
	stopCancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopCancel()
	sftpClient, err := sftp.NewClient(conn)
	if err != nil {
		m.fail(ctx, id, remotePath, core.NewError(core.ErrInternal, "sftp.open", "SFTP 子系统不可用", err))
		return nil
	}
	defer sftpClient.Close()

	remote, err := sftpClient.Open(remotePath)
	if err != nil {
		m.fail(ctx, id, remotePath, classifySFTP("sftp.open", err, s))
		return nil
	}
	defer remote.Close()
	info, err := remote.Stat()
	if err != nil {
		m.fail(ctx, id, remotePath, classifySFTP("sftp.stat", err, s))
		return nil
	}
	total := info.Size()

	// 本地临时文件（同目录，保证重命名原子性）。
	dir := filepath.Dir(localPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		m.fail(ctx, id, remotePath, core.NewError(core.ErrStorage, "sftp.download", "无法创建本地目录", err))
		return nil
	}
	temp, err := os.CreateTemp(dir, ".sftpdl-*") // 临时文件落点：与目标同目录，保证重命名原子性
	if err != nil {
		m.fail(ctx, id, remotePath, core.NewError(core.ErrStorage, "sftp.download", "无法创建临时文件", err))
		return nil
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }

	written, xferErr := copyWithProgress(ctx, temp, remote, total,
		func(current int64) {
			if onProgress != nil {
				onProgress(TransferProgress{TransferID: id, RemotePath: remotePath, Bytes: current, Total: total})
			}
			if current%m.progressEvery == 0 {
				m.publish(id, "running", remotePath, &TransferProgress{TransferID: id, RemotePath: remotePath, Bytes: current, Total: total}, nil)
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
		m.fail(ctx, id, remotePath, xferErr)
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		cleanup()
		m.fail(ctx, id, remotePath, nil)
		return nil
	}
	commit := commitNewFile
	if opts.Overwrite {
		commit = m.replaceFile
	}
	if err := commit(tempName, localPath); err != nil {
		cleanup()
		if !opts.Overwrite && errors.Is(err, os.ErrExist) {
			m.fail(ctx, id, remotePath, core.NewError(core.ErrState, "sftp.rename",
				"目标文件已存在，未获得覆盖确认，原文件保留", nil))
			return nil
		}
		m.fail(ctx, id, remotePath, core.NewError(core.ErrStorage, "sftp.rename", "写入目标文件失败，原文件未改动", err))
		return nil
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
	m.publish(id, "succeeded", remotePath, outcome, nil)
	return outcome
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
			// day-v25 G2：短写防御（io.Writer 契约允许 n<len）。
			if written < n {
				return current, core.NewError(core.ErrStorage, "sftp.download", "本地短写入，文件不完整", nil)
			}
			onTick(current)
		}
		if readErr == io.EOF {
			// day-v25 G2：远端提前 EOF（stat 尺寸 > 实际读取）→ 截断文件不得按成功提交。
			if total > 0 && current < total {
				return current, core.NewError(core.ErrStorage, "sftp.download", "远端提前关闭，文件不完整", nil)
			}
			return current, nil
		}
		if readErr != nil {
			return current, classifySFTP("sftp.read", readErr, nil)
		}
	}
}

func (m *TransferManager) fail(ctx context.Context, id core.TransferID, remotePath string, err *core.Error) {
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
	m.publish(id, state, remotePath, nil, err)
}

func (m *TransferManager) publish(id core.TransferID, state, remotePath string, payload any, err *core.Error) {
	m.events.Publish(core.Event{
		Kind:    core.EventSFTP,
		ID:      string(id),
		State:   state,
		Payload: payload,
		Err:     err,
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
