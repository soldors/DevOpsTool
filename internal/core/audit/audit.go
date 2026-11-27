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
	activeKeys, archiveKeys map[recordKey]struct{}
	// replaceFile 供测试注入轮转重命名失败。
	replaceFile func(from, to string) error
	// writeFn 供测试注入写入失败；生产实现为 file.Write。
	writeFn func(data []byte) (int, error)
}

const defaultMaxBytes = 10 << 20

// Open 打开（或创建）历史文件。
func Open(path string) (*Store, error) {
	s := &Store{path: path, maxBytes: defaultMaxBytes, replaceFile: os.Rename}
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) ensureOpen() error {
	if s.file != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return core.NewError(core.ErrStorage, "audit.open", "无法创建历史目录", err)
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

// Append 追加一条记录并落盘。
func (s *Store) Append(rec Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendLocked(rec)
}

func (s *Store) appendLocked(rec Record) error {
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
	archive := s.path + ".1"
	// Rename replaces the archive on success. Keep its contents until then.
	if err := s.replaceFile(s.path, archive); err != nil {
		s.activeKeys = nil
		return core.NewError(core.ErrStorage, "audit.rotate", "历史轮转失败", err)
	}
	if s.activeKeys != nil {
		s.archiveKeys, s.activeKeys = s.activeKeys, make(map[recordKey]struct{})
	}
	return nil
}

// ReadAll 读取当前活动文件的全部记录；损坏行跳过并计数。
func (s *Store) ReadAll() (records []Record, corruptLines int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readRecords(s.path)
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
	s.activeKeys, s.archiveKeys = nil, nil
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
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

func (s *Store) loadKeysLocked() error {
	if s.activeKeys != nil {
		return nil
	}
	active, _, err := readRecords(s.path)
	if err != nil {
		return err
	}
	archive, _, err := readRecords(s.path + ".1")
	if err != nil {
		return err
	}
	s.activeKeys, s.archiveKeys = recordKeys(active), recordKeys(archive)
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
