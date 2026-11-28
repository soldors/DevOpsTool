// Package audit 实现本地历史与审计事件契约（G13）与查询（G14）。
//
// 契约：
//   - 事件统一覆盖 SQL、API、SSH/SFTP：模块、动作、脱敏目标、终态、
//     耗时与计数；RefID 归属任务（RunID/TransferID/RequestID/SSHID）。
//   - 终态仅记录一次：RecordOnce 按 Module+RefID 幂等去重。
//   - 本地存储为 JSONL 追加文件，超限轮转为 .1 归档；损坏行跳过。
//   - 目标与消息必须由调用方脱敏后传入；DescribeTarget 只输出
//     用户、主机、端口与库名，不包含凭据。
package audit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// Module 标识事件来源模块。
type Module string

const (
	ModuleSQL  Module = "sql"
	ModuleAPI  Module = "api"
	ModuleSSH  Module = "ssh"
	ModuleSFTP Module = "sftp"
)

// Record 是一条审计/历史事件（终态记录）。
type Record struct {
	Version     int              `json:"v"`
	ID          string           `json:"id"`
	Module      Module           `json:"module"`
	Action      string           `json:"action"` // run-query / export / test-connection / http-request / ssh-session / sftp-download
	RefID       string           `json:"refId"`  // RunID/TransferID/RequestID/SSHID
	CorrID      string           `json:"corrId,omitempty"` // 逻辑身份（G79：重试链共享；HTTP→冻结请求 ID，SFTP→任务 TaskID）
	AssetID     core.AssetID     `json:"assetId,omitempty"`
	Environment core.Environment `json:"environment,omitempty"`
	Target      string           `json:"target"` // 已脱敏的目标描述
	SessionID   core.SessionID   `json:"sessionId,omitempty"`
	Source      string           `json:"source,omitempty"` // local / server（本地历史固定 local）
	State       string           `json:"state"`            // succeeded/failed/canceled/timed-out
	ErrorKind   core.ErrorKind   `json:"errorKind,omitempty"`
	Message     string           `json:"message,omitempty"`    // 已脱敏的错误或说明
	SQLPreview  string           `json:"sqlPreview,omitempty"` // SQL 摘要（截断+脱敏）
	StartedAt   time.Time        `json:"startedAt"`
	FinishedAt  time.Time        `json:"finishedAt"`
	Duration    time.Duration    `json:"durationNanos"`
	Counts      map[string]int64 `json:"counts,omitempty"` // rows/bytes/truncated/attempt 等
}

// DescribeTarget 组装脱敏目标描述："user@host:port/db"。
// 密码、Token 与连接串不允许进入该字符串。
func DescribeTarget(user, host string, port int, database string) string {
	target := host
	if port > 0 {
		target = fmt.Sprintf("%s:%d", host, port)
	}
	if user != "" {
		target = user + "@" + target
	}
	if database != "" {
		target += "/" + database
	}
	return target
}

// SQLPreviewOf 生成 SQL 摘要：压缩空白并截断到 max 字节，按 UTF-8 边界截断。
func SQLPreviewOf(sql string, max int) string {
	compact := strings.Join(strings.Fields(sql), " ")
	if len(compact) <= max {
		return compact
	}
	cut := compact[:max]
	n := len(cut)
	for n > 0 && cut[n-1]&0xC0 == 0x80 {
		n-- // 收缩 UTF-8 连续字节
	}
	if n > 0 && cut[n-1]&0xC0 == 0xC0 {
		n-- // 收缩被切开的引导字节
	}
	return cut[:n] + "…"
}

// Store 是 JSONL 追加式本地存储。
type Store struct {
	mu                      sync.Mutex
	path                    string
	file                    *os.File
	maxBytes                int64 // 轮转阈值；0 = 默认 10MB
	maxArchives             int   // 归档保留代数上限；0 = 默认 3（G95）
	generation              uint64 // 事务代次（G100：快照身份校验）
	closed                  bool  // G100：关闭后拒绝写入
	writerLock              *writerLock
	activeKeys, archiveKeys map[recordKey]struct{}
	// replaceFile 供测试注入轮转重命名失败。
	replaceFile func(from, to string) error
	// writeFn 供测试注入写入失败；生产实现为 file.Write。
	writeFn func(data []byte) (int, error)
}

const defaultMaxBytes = 10 << 20

// Open 打开（或创建）历史文件（主线默认策略：10MB 轮转、保留 3 代
// 归档、单写者锁）。
func Open(path string) (*Store, error) {
	return OpenWithOptions(path, Options{})
}

func (s *Store) ensureOpen() error {
	if s.file != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return core.NewError(core.ErrStorage, "audit.open", "无法创建历史目录", err)
	}
	// G100/G101 recovery: restore from interrupted rotation.
	// .pending 存在 = 轮转未提交 → 回滚：恢复 current 和归档。
	pending := s.path + ".pending"
	if _, statErr := os.Stat(pending); statErr == nil {
		// 回滚移位（从低到高撤销）：如果 .n 缺失且 .n+1 存在，说明
		// .n→.n+1 的移位已执行，撤销之。
		for n := 1; n <= s.maxArchives-1; n++ {
			orig := s.archiveName(n)
			shifted := s.archiveName(n + 1)
			if _, hasOrig := os.Stat(orig); os.IsNotExist(hasOrig) {
				if _, hasShifted := os.Stat(shifted); hasShifted == nil {
					os.Rename(shifted, orig)
				}
			}
		}
		// 恢复最老归档。
		retiring := s.path + ".retiring"
		if _, retErr := os.Stat(retiring); retErr == nil {
			os.Rename(retiring, s.archiveName(s.maxArchives))
		}
		// 恢复当前文件。
		os.Rename(pending, s.path)
	} else if _, retErr := os.Stat(s.path + ".retiring"); retErr == nil {
		// .pending 不存在但 .retiring 存在 → 提交后中断（清理未完成）。
		// .1 已经是提交后的内容，仅删除 .retiring。
		os.Remove(s.path + ".retiring")
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return core.NewError(core.ErrStorage, "audit.open", "无法打开历史文件", err)
	}
	if err := terminateAuditTail(f); err != nil {
		f.Close()
		return core.NewError(core.ErrStorage, "audit.open", "无法修复历史文件尾行", err)
	}
	s.file = f
	return nil
}

// terminateAuditTail separates a record interrupted by an earlier write from the next append.
func terminateAuditTail(f *os.File) error {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}
	var last [1]byte
	if _, err := f.ReadAt(last[:], info.Size()-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	if _, err := f.WriteString("\n"); err != nil {
		return err
	}
	return f.Sync()
}

// SetReplaceFileForTest 注入轮转重命名失败（G95 回归）；nil 恢复生产实现。
func (s *Store) SetReplaceFileForTest(fn func(from, to string) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn == nil {
		s.replaceFile = os.Rename
		return
	}
	s.replaceFile = fn
}

// SetWriteFnForTest 注入写入失败/短写（G95 回归）；nil 恢复生产实现。
func (s *Store) SetWriteFnForTest(fn func(data []byte) (int, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeFn = fn
}

// Append 追加一条记录并落盘。
func (s *Store) Append(rec Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendLocked(rec)
}

func (s *Store) appendLocked(rec Record) error {
	if s.closed {
		return core.NewError(core.ErrState, "audit.append",
			"审计存储已关闭，不能写入", nil)
	}
	rec.Version = 1
	if rec.ID == "" {
		rec.ID = core.NewID("audit")
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return core.NewError(core.ErrStorage, "audit.append", "审计记录序列化失败", err)
	}
	if err := s.rotateLocked(); err != nil {
		return err
	}
	if err := s.ensureOpen(); err != nil {
		return err
	}
	write := s.writeFn
	if write == nil {
		write = s.file.Write
	}
	data = append(data, '\n')
	written, err := write(data)
	if err == nil && written != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		s.activeKeys = nil
		s.file.Close()
		s.file = nil // Reopening also separates any partial record before the next append.
		return core.NewError(core.ErrStorage, "audit.append", "审计写入失败", err)
	}
	if err := s.file.Sync(); err != nil {
		s.activeKeys = nil // A later attempt can check what reached the file.
		return core.NewError(core.ErrStorage, "audit.append", "审计落盘失败", err)
	}
	if s.activeKeys != nil {
		s.activeKeys[recordKey{rec.Module, rec.RefID}] = struct{}{}
	}
	return nil
}

// rotateLocked 在超过阈值时轮转：当前文件更名为 .1（覆盖旧归档）。
func (s *Store) rotateLocked() error {
	if s.maxBytes <= 0 {
		return nil
	}
	info, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "无法读取历史文件信息", err)
	}
	if info.Size() < s.maxBytes {
		return nil
	}
	if s.file != nil {
		s.file.Close()
		s.file = nil
	}
	// G100：可恢复轮转（prepare → commit → cleanup）。
	// 1. Prepare：当前文件移为 .pending；最老归档移为 .retiring（延迟清理）。
	pending := s.path + ".pending"
	retiring := ""
	if err := s.replaceFile(s.path, pending); err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "无法暂存当前文件", err)
	}
	if s.maxArchives >= 1 {
		oldest := s.archiveName(s.maxArchives)
		if _, statErr := os.Stat(oldest); statErr == nil {
			retiring = s.path + ".retiring"
			if err := s.replaceFile(oldest, retiring); err != nil {
				s.replaceFile(pending, s.path) // 恢复当前文件
				return core.NewError(core.ErrStorage, "audit.rotate", "无法暂存最老归档", err)
			}
		}
	}
	// 2. Shift：归档 .n 移为 .n+1（从高到低，每个目标已被腾出）。
	for n := s.maxArchives - 1; n >= 1; n-- {
		from, to := s.archiveName(n), s.archiveName(n+1)
		if _, statErr := os.Stat(from); errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if err := s.replaceFile(from, to); err != nil {
			// 回滚：撤销已完成的移位，恢复暂存文件和最老归档。
			for m := n + 1; m <= s.maxArchives-1; m++ {
				undo_from, undo_to := s.archiveName(m+1), s.archiveName(m)
				if _, uErr := os.Stat(undo_from); uErr == nil {
					s.replaceFile(undo_from, undo_to)
				}
			}
			if retiring != "" {
				s.replaceFile(retiring, s.archiveName(s.maxArchives))
			}
			s.replaceFile(pending, s.path)
			s.activeKeys, s.archiveKeys = nil, nil
			return core.NewError(core.ErrStorage, "audit.rotate",
				"归档移位失败，已回滚到轮转前状态", err)
		}
	}
	// 3. Commit：暂存文件移为 .1（提交点——此后轮转不可回退）。
	if err := s.replaceFile(pending, s.archiveName(1)); err != nil {
		// 回滚（同上）。
		for m := 1; m <= s.maxArchives-1; m++ {
			undo_from, undo_to := s.archiveName(m+1), s.archiveName(m)
			if _, uErr := os.Stat(undo_from); uErr == nil {
				s.replaceFile(undo_from, undo_to)
			}
		}
		if retiring != "" {
			s.replaceFile(retiring, s.archiveName(s.maxArchives))
		}
		s.replaceFile(pending, s.path)
		s.activeKeys, s.archiveKeys = nil, nil
		return core.NewError(core.ErrStorage, "audit.rotate",
			"轮转提交失败，已回滚到轮转前状态", err)
	}
	// 4. Cleanup：删除 .retiring（过期清理，提交后执行）。
	if retiring != "" {
		os.Remove(retiring)
	}
	s.generation++
	s.activeKeys, s.archiveKeys = nil, nil
	return nil
}

// ReadAll 读取保留范围内活动文件与全部归档的记录（G95：历史顺序，
// 最老代在前）；损坏行与未知版本行逐代跳过并计数，不影响其他记录。
func (s *Store) ReadAll() (records []Record, corruptLines int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readAllGenerations()
}

func readRecords(path string) (records []Record, corruptLines int, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, core.NewError(core.ErrStorage, "audit.read", "无法读取历史文件", err)
	}
	defer f.Close()
	return scanRecords(f)
}

const maxRecordLineBytes = 1 << 20

func scanRecords(input io.Reader) (records []Record, corruptLines int, err error) {
	reader := bufio.NewReaderSize(input, 64*1024)
	var fragments []byte
	oversized := false
	for {
		line, readErr := reader.ReadSlice('\n')
		line = bytes.TrimSuffix(line, []byte{'\n'})
		if !oversized {
			// Keep at most one record plus the optional CR from a CRLF line ending.
			if len(fragments)+len(line) > maxRecordLineBytes+1 {
				oversized = true
			} else if readErr == bufio.ErrBufferFull || len(fragments) > 0 {
				fragments = append(fragments, line...)
				line = fragments
			}
		}
		if readErr == bufio.ErrBufferFull {
			continue
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		switch {
		case oversized, len(line) > maxRecordLineBytes:
			corruptLines++
		case len(bytes.TrimSpace(line)) != 0:
			var rec Record
			if jsonErr := json.Unmarshal(line, &rec); jsonErr != nil {
				corruptLines++
			} else if rec.Version > 1 {
				// G95：未知版本记录按损坏行处理（跳过且不影响其他记录）。
				corruptLines++
			} else {
				records = append(records, rec)
			}
		}
		fragments = fragments[:0]
		oversized = false
		if readErr != nil {
			if readErr == io.EOF {
				return records, corruptLines, nil
			}
			return records, corruptLines, core.NewError(core.ErrStorage, "audit.read", "读取历史失败", readErr)
		}
	}
}

// Close 关闭文件句柄。
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true // G100：关闭后拒绝写入
	s.activeKeys, s.archiveKeys = nil, nil
	if s.file == nil {
		s.releaseWriterLock()
		return nil
	}
	err := s.file.Close()
	s.file = nil
	s.releaseWriterLock()
	return err
}


// Service 提供幂等终态记录（终态仅记录一次）。
type Service struct {
	store *Store
}

func NewService(store *Store) *Service {
	return &Service{store: store}
}

type recordKey struct {
	module Module
	refID  string
}

// RecordOnce checks both retained files and appends under the same store lock.
func (s *Service) RecordOnce(rec Record) (bool, error) {
	store := s.store
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.closed {
		return false, core.NewError(core.ErrState, "audit.record",
			"审计存储已关闭，不能写入", nil)
	}
	if err := store.loadKeysLocked(); err != nil {
		return false, err
	}
	if store.hasKeyLocked(recordKey{rec.Module, rec.RefID}) {
		return false, nil
	}
	if err := store.appendLocked(rec); err != nil {
		return false, err
	}
	return true, nil
}

// loadKeysLocked 从保留范围内全部代重建幂等去重键（G95：轮转与
// 进程重启后 Module+RefID 去重仍覆盖保留范围内全部记录）。
func (s *Store) loadKeysLocked() error {
	if s.activeKeys != nil {
		return nil
	}
	all, _, err := s.readAllGenerations()
	if err != nil {
		return err
	}
	keys := recordKeys(all)
	s.activeKeys = keys  // 全量键（含归档代）
	s.archiveKeys = keys // 兼容既有 archiveKeys 判断
	return nil
}

func recordKeys(records []Record) map[recordKey]struct{} {
	keys := make(map[recordKey]struct{}, len(records))
	for _, rec := range records {
		keys[recordKey{rec.Module, rec.RefID}] = struct{}{}
	}
	return keys
}

func (s *Store) hasKeyLocked(key recordKey) bool {
	_, active := s.activeKeys[key]
	_, archived := s.archiveKeys[key]
	return active || archived
}

// Recorded 报告某任务终态是否已记录。
func (s *Service) Recorded(module Module, refID string) bool {
	store := s.store
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.loadKeysLocked() == nil && store.hasKeyLocked(recordKey{module, refID})
}
