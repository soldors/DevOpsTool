package audit

// G95 · 多代归档、保留策略与单写者策略。
//
// 契约：
//   - 存储 = 活动文件 history.jsonl + 有上限的多代归档 .1（最新归档）
//     … .N（最老归档）；轮转把活动文件移为 .1，其余代依次后移，超出
//     保留上限的最老归档被覆盖删除（保留范围外语义：删除）。
//   - 轮转按"最老代先移位"执行，任何一步失败都中止轮转：当前文件
//     保持完整、记录零丢失，下一次追加重试（幂等）。
//   - ReadAll/Query/Get 覆盖保留范围内的活动文件与全部归档，按历史
//     顺序（最老代在前）返回；损坏行/未知版本行逐代跳过，不影响
//     其他记录。
//   - RecordOnce 的 Module+RefID 幂等去重覆盖保留范围内全部代——
//     轮转与进程重启后仍有效。
//   - 同一审计根目录采用单写者拒绝策略（G92 句柄独占锁）：持有者
//     进程死亡后锁由操作系统自动释放，立即可接管（崩溃安全）。

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"opstool/internal/core"
)

// defaultMaxArchives 是主线默认保留代数（活动文件之外保留 3 代归档）。
const defaultMaxArchives = 3

// Options 是审计存储的可配置策略（零值 = 主线默认）。
type Options struct {
	// MaxBytes 是轮转阈值（活动文件超过该字节数即轮转）；0 = 默认 10MB。
	MaxBytes int64
	// MaxArchives 是归档保留代数上限（.1 … .MaxArchives）；0 = 默认 3。
	// 超出上限的最老归档在轮转时被覆盖删除。
	MaxArchives int
	// DisableWriterLock 仅供隔离测试禁用单写者锁（生产必须启用）。
	DisableWriterLock bool
}

func (o Options) maxArchives() int {
	if o.MaxArchives > 0 {
		return o.MaxArchives
	}
	return defaultMaxArchives
}

func (o Options) maxBytes() int64 {
	if o.MaxBytes > 0 {
		return o.MaxBytes
	}
	return defaultMaxBytes
}

// openReplaceFileHook 仅供测试在 OpenWithOptions 装配阶段注入
// replaceFile（覆盖冷重开恢复路径的子进程中断注入需求）；生产为 nil。
var openReplaceFileHook func() func(from, to string) error

// newInstanceID 生成实例标识（G105：快照归属绑定——随机 96 位，进程
// 内唯一、跨进程不碰撞；存储重开即新实例，旧快照随之失效）。
func newInstanceID() string { return core.NewID("aowner") }

// OpenWithOptions 按可配置策略打开审计存储（生产推荐入口）。
func OpenWithOptions(path string, opts Options) (*Store, error) {
	s := &Store{
		path:        path,
		maxBytes:    opts.maxBytes(),
		maxArchives: opts.maxArchives(),
		replaceFile: os.Rename,
		instance:    newInstanceID(), // G105：快照归属绑定
	}
	if openReplaceFileHook != nil {
		s.replaceFile = openReplaceFileHook()
	}
	if !opts.DisableWriterLock {
		lock, err := acquireWriterLock(path)
		if err != nil {
			return nil, err
		}
		s.writerLock = lock
	}
	if err := s.ensureOpen(); err != nil {
		s.releaseWriterLock()
		return nil, err
	}
	return s, nil
}

// archiveName 返回第 n 代归档路径（n 从 1 开始，1 = 最新归档）。
func (s *Store) archiveName(n int) string {
	return s.path + "." + strconv.Itoa(n)
}

// generationPaths 返回保留范围内按历史顺序（最老在前）的既有文件
// 路径：归档 .MaxArchives … .1，最后是活动文件。
func (s *Store) generationPaths() []string {
	var paths []string
	for n := s.maxArchives; n >= 1; n-- {
		p := s.archiveName(n)
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}
	paths = append(paths, s.path)
	return paths
}

// readAllGenerations 读取保留范围内全部代（最老在前），损坏行与
// 未知版本行逐代跳过并计数。
func (s *Store) readAllGenerations() (records []Record, corruptLines int, err error) {
	for _, p := range s.generationPaths() {
		recs, corrupt, genErr := readRecords(p)
		if genErr != nil {
			return nil, corruptLines, genErr
		}
		records = append(records, recs...)
		corruptLines += corrupt
	}
	return records, corruptLines, nil
}

// writerLockFile 是单写者锁文件名（位于审计目录下）。
const writerLockFile = "history.jsonl.writer"

// ErrWriterBusy identifies an active writer separately from storage errors.
var ErrWriterBusy = errors.New("audit writer is active")

// acquireWriterLock 获取单写者锁（G92 模式：句柄独占）——持有者进程
// 保持锁文件句柄打开，其他进程打开即共享冲突；持有者死亡后操作系统
// 自动关闭句柄，锁立即可接管（崩溃安全，与 PID 复用无关）。
func acquireWriterLock(auditPath string) (*writerLock, error) {
	lock, err := newWriterLock(filepath.Join(filepath.Dir(auditPath), writerLockFile))
	switch {
	case errors.Is(err, ErrWriterBusy):
		return nil, core.NewError(core.ErrState, "audit.open",
			"审计目录已有其他写者（同一审计根目录采用单写者策略），请确认无其他实例后重试", err)
	case err != nil:
		return nil, core.NewError(core.ErrStorage, "audit.open", "无法打开审计写入锁", err)
	}
	return lock, nil
}

// releaseWriterLock 释放单写者锁（Store.Close 路径；幂等）。
func (s *Store) releaseWriterLock() {
	if s.writerLock != nil {
		s.writerLock.release()
		s.writerLock = nil
	}
}
