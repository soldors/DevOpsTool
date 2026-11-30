package audit

// G96 · 跨归档稳定检索：固定读取范围（快照）下的分页、详情与对账。
//
// 契约：
//   - Snapshot 冻结读取范围：保留范围内各代的路径与读取字节数（活动
//     文件按快照时刻的字节数封顶，其后的追加不进入本次范围）；
//   - QuerySnapshot 按 Filter 过滤并分页：总数字口径 = 快照范围内全部
//     匹配记录数；稳定排序 = 历史顺序（最老代在前、代内按行序），同
//     时间戳不重排；NewestFirst 反转；
//   - 追加/轮转期间已开始的分页：同一快照重复查询结果一致（一致性
//     定义）；快照文件被轮转移位或截断 → 明确返回 ErrState"快照已失
//     效，请刷新"，不静默漏行/重复行；
//   - GetSnapshot 按 ID 在快照范围内查详情，保证列表有则详情有；
//   - 取消：ctx 取消/超时在逐代扫描边界生效；有界资源：分页只物化
//     当页记录，不物化全量；
//   - QueryPage.Limit<=0 的现有语义保留（仅返回 total）。

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"opstool/internal/core"
)

// SnapshotFile 是快照内的一个代文件（路径 + 冻结字节数）。
type SnapshotFile struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	IsAct bool   `json:"isCurrent"` // 活动文件（其后追加不进入本快照）
}

// Snapshot 是一次检索的固定读取范围。
// G105：Owner 绑定创建它的 Store 实例——存储重开（代次归零）或跨实例
// 时旧快照一律失效，不会静默读到新布局；Generation 绑定轮转代次。
type Snapshot struct {
	Owner      string         `json:"owner,omitempty"` // 创建实例标识（G105）
	Files      []SnapshotFile `json:"files"`
	TakenAt    int64          `json:"takenAtUnix"` // 记录快照时刻
	ActiveAt   int64          `json:"-"`
	Generation uint64         `json:"generation"` // 事务代次（G100：同尺寸轮转也能检测）
}

// recoveryGenSentinel 是"恢复未完成"时 TakeSnapshot 发布的代次哨兵：
// 它不会匹配任何真实代次，因此该快照在恢复完成后也不会静默变成有效
// 快照（G103）。
const recoveryGenSentinel = ^uint64(0)

// snapshotOwnerMismatchErr 是快照归属不符（跨实例/跨重开）的失效错误。
func snapshotOwnerMismatchErr() error {
	return errSnapshotStale("审计快照不属于当前存储会话（存储已重开或来自其他实例），请重新获取快照后刷新")
}

// verifySnapshotOwnership 校验快照归属：必须由当前 Store 实例创建
// （G105）；恢复期哨兵快照因代次不匹配继续保持失效。
func (s *Store) verifySnapshotOwnership(snap Snapshot) bool {
	return snap.Owner == s.instance
}

// TakeSnapshot 冻结当前保留范围的读取视图（Store.mu 保护下采集）。
// 快照绑定创建实例与轮转代次（G105：存储重开或跨实例后旧快照一律
// 失效）。恢复未完成（存在恢复材料）时不发布快照：返回带代次哨兵的
// 空范围，后续查询/详情/导出对它一律返回明确的失效错误。
func (s *Store) TakeSnapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recoveryPendingLocked() {
		return Snapshot{Owner: s.instance, Generation: recoveryGenSentinel}
	}
	snap := Snapshot{Owner: s.instance, Generation: s.generation}
	for n := s.maxArchives; n >= 1; n-- {
		p := s.archiveName(n)
		if info, err := os.Stat(p); err == nil {
			snap.Files = append(snap.Files, SnapshotFile{Path: p, Size: info.Size()})
		}
	}
	if info, err := os.Stat(s.path); err == nil {
		snap.Files = append(snap.Files, SnapshotFile{Path: s.path, Size: info.Size(), IsAct: true})
	}
	// 顺序保持收集时的数字代序（.N 最老在前，current 最后）——
	// 不能按路径字典序排序（.10 会排在 .1 与 .2 之间）。
	return snap
}

// snapFileName 由快照文件推导文件名（用于失效检测）。
func snapFileName(f SnapshotFile) string { return f.Path }

// snapshotGeneration 返回当前事务代次。与轮转共用同一互斥锁：轮转
// 全程持锁，因此读取结果要么对应轮转前的完整布局，要么对应轮转后的
// 完整布局——绝不会观察到轮转中间的文件布局（G102 同步读取要求）。
func (s *Store) snapshotGeneration() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation
}

// staleGenerationErr 是各查询出口共用的"代次已过期"失效错误。
func staleGenerationErr(when string) error {
	return errSnapshotStale("审计快照的事务代次已过期（" + when + "发生过轮转）")
}

// verifySnapshot 校验快照仍然有效：各代文件存在且尺寸未变（活动文件
// 允许增长——其快照尺寸封顶部分不受影响；归档文件尺寸变化即失效）。
// 代次校验由 QuerySnapshot/GetSnapshot/ExportAudit 对照 Store 当前值。
// 返回失效原因（空 = 有效）。
func verifySnapshot(snap *Snapshot) string {
	for _, f := range snap.Files {
		info, err := os.Stat(snapFileName(f))
		if errors.Is(err, os.ErrNotExist) {
			return "快照内的归档已被保留清理移出"
		}
		if err != nil {
			return "快照内文件无法访问"
		}
		if !f.IsAct && info.Size() != f.Size {
			return "快照内的归档已被后续轮转移位"
		}
	}
	return ""
}

// errSnapshotStale 返回"快照已失效"错误（调用方提示刷新）。
func errSnapshotStale(reason string) error {
	return core.NewError(core.ErrState, "audit.snapshot",
		"审计快照已失效（"+reason+"），请重新获取快照后刷新查询", nil)
}

// scanSnapshotFile 流式扫描一个快照文件的前 size 字节，逐条回调；
// 回调返回 false 时中止（取消）。损坏行/未知版本行跳过。
// G101：使用 io.LimitedReader 强制快照字节上限——跨越边界的不完整
// 记录被截断为损坏行（不产生完整记录），不会读取快照范围外的字节。
func scanSnapshotFile(path string, size int64, ctx context.Context, fn func(Record) bool) (matched int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	limited := io.LimitReader(f, size) // G101：硬性字节上限
	reader := bufio.NewReaderSize(limited, 64*1024)
	var fragments []byte
	oversized := false
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return matched, ctxErr
		}
		line, readErr := reader.ReadSlice('\n')
		// G102：区分正常 EOF 与真实读取故障——后者向上传播，由调用方
		// 映射为分类错误（不再吞成"到文件尾"）。
		if readErr != nil && !errors.Is(readErr, io.EOF) && readErr != bufio.ErrBufferFull {
			return matched, readErr
		}
		// G103：与 scanRecords（及倒序分块读）相同的行规整次序——分块
		// 累积阶段只去行尾 \n，整行结束后统一去 \r；保证 CRLF、恰好达
		// 限与超限行的判定在正序/倒序两条路径上完全一致。
		line = trimNewline(line)
		if !oversized {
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
		trimmed := trimCR(line)
		switch {
		case oversized, len(trimmed) > maxRecordLineBytes:
			// 损坏/超限行跳过
		case len(trimmed) != 0:
			var rec Record
			if jsonErr := json.Unmarshal(trimmed, &rec); jsonErr == nil && rec.Version <= 1 {
				matched++
				if !fn(rec) {
					return matched, nil
				}
			}
		}
		fragments = fragments[:0]
		oversized = false
		if readErr != nil {
			break // EOF 或快照边界
		}
	}
	return matched, ctx.Err()
}

// trimLine / trimCR 与既有 scanRecords 的行预处理一致。
func trimLine(line []byte) []byte { return trimCR(trimNewline(line)) }

func trimNewline(line []byte) []byte {
	if n := len(line); n > 0 && line[n-1] == '\n' {
		return line[:n-1]
	}
	return line
}

func trimCR(line []byte) []byte {
	if n := len(line); n > 0 && line[n-1] == '\r' {
		return line[:n-1]
	}
	return line
}

// QuerySnapshot 在固定快照范围内执行过滤分页。
//   - 返回 total = 快照范围内全部匹配数（与数据同源）；
//   - rows 仅物化当页记录（Limit<=0 时为 nil，仅 total——保留现有语义）；
//   - 排序：历史顺序（最老代在前）；NewestFirst 时反转；
//   - 快照失效（归档被清理/移位）返回 ErrState，要求刷新；
//   - ctx 取消返回 ErrCanceled。
func (s *Store) QuerySnapshot(ctx context.Context, snap Snapshot, f Filter, page QueryPage) ([]Record, int, error) {
	// G105：快照归属校验（跨实例/跨重开一律失效）。
	if !s.verifySnapshotOwnership(snap) {
		return nil, 0, snapshotOwnerMismatchErr()
	}
	// G103：恢复未完成 → 布局不完整，拒绝快照族成功出口（无部分结果）。
	s.mu.Lock()
	pending := s.recoveryPendingLocked()
	s.mu.Unlock()
	if pending {
		return nil, 0, errRecoveryPending()
	}
	if reason := verifySnapshot(&snap); reason != "" {
		return nil, 0, errSnapshotStale(reason)
	}
	// G100/G102：事务代次校验（互斥锁同步读取；同尺寸轮转也能检测）。
	if snap.Generation != s.snapshotGeneration() {
		return nil, 0, staleGenerationErr("查询开始前")
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, 0, core.NewError(core.ErrCanceled, "audit.query", "查询已取消", ctxErr)
	}
	limit := page.Limit
	if limit < 0 {
		limit = 0
	}
	offset := page.Offset
	if offset < 0 {
		offset = 0
	}
	// 单遍扫描：计数全部匹配（总数字口径 = 快照范围内全部匹配记录）；
	// 正序时顺带物化当页窗口。NewestFirst 的窗口从尾部倒推，需要先
	// 知道 total——采用两遍扫描（第二遍仅物化窗口），内存有界。
	total := 0
	if !f.NewestFirst {
		var rows []Record
		emitted := 0
		for _, sf := range snap.Files {
			_, err := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
				if !rec.matches(f) {
					return true
				}
				total++
				if limit > 0 && emitted >= offset && len(rows) < limit {
					rows = append(rows, rec) // 仅物化当页
				}
				emitted++
				return true
			})
			if err != nil {
				return scanErr(ctx, err)
			}
		}
	// G101/G102：扫描完成后再次校验代次——扫描期间轮转 → 返回失效。
	if snap.Generation != s.snapshotGeneration() {
		return nil, 0, staleGenerationErr("扫描期间")
	}
	return rows, total, nil
	}
	// NewestFirst：第一遍计数。
	for _, sf := range snap.Files {
		_, err := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
			if rec.matches(f) {
				total++
			}
			return true
		})
		if err != nil {
			return scanErr(ctx, err)
		}
	}
	// G102：仅计数出口（Limit=0 / offset 越界 / 无匹配）同样必须在返回
	// 前校验代次——计数期间轮转 → 返回失效，不返回跨代 total。
	if snap.Generation != s.snapshotGeneration() {
		return nil, 0, staleGenerationErr("扫描期间")
	}
	// 第二遍：物化窗口 [total-offset-limit, total-offset)，倒序返回。
	if limit == 0 || offset >= total {
		return nil, total, nil
	}
	lo := total - offset - limit
	if lo < 0 {
		lo = 0
	}
	hi := total - offset
	var rows []Record
	index := 0
	for _, sf := range snap.Files {
		_, err := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
			if !rec.matches(f) {
				return true
			}
			if index >= lo && index < hi {
				rows = append(rows, rec)
			}
			index++
			if index >= hi {
				return false
			}
			return true
		})
		if err != nil {
			return scanErr(ctx, err)
		}
		if index >= hi {
			break
		}
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	// G101/G102：两遍扫描完成后校验代次（两遍之间轮转 → 返回失效）。
	if snap.Generation != s.snapshotGeneration() {
		return nil, 0, staleGenerationErr("扫描期间")
	}
	return rows, total, nil
}

func scanErr(ctx context.Context, err error) ([]Record, int, error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, 0, core.NewError(core.ErrCanceled, "audit.query", "查询已取消", ctxErr)
	}
	return nil, 0, core.NewError(core.ErrStorage, "audit.query", "审计文件读取失败", err)
}

// GetSnapshot 按 ID 在固定快照范围内查详情（与 QuerySnapshot 同源，
// 保证列表有则详情有）；ctx 取消生效。
func (s *Store) GetSnapshot(ctx context.Context, snap Snapshot, id string) (Record, bool, error) {
	// G105：快照归属校验（跨实例/跨重开一律失效）。
	if !s.verifySnapshotOwnership(snap) {
		return Record{}, false, snapshotOwnerMismatchErr()
	}
	// G103：恢复未完成 → 拒绝（与查询同一状态错误）。
	s.mu.Lock()
	pending := s.recoveryPendingLocked()
	s.mu.Unlock()
	if pending {
		return Record{}, false, errRecoveryPending()
	}
	if reason := verifySnapshot(&snap); reason != "" {
		return Record{}, false, errSnapshotStale(reason)
	}
	if snap.Generation != s.snapshotGeneration() {
		return Record{}, false, staleGenerationErr("查询开始前")
	}
	for _, sf := range snap.Files {
		var found Record
		foundOK := false
		_, err := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
			if rec.ID == id {
				found = rec
				foundOK = true
				return false
			}
			return true
		})
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Record{}, false, core.NewError(core.ErrCanceled, "audit.detail", "查询已取消", ctxErr)
			}
			return Record{}, false, core.NewError(core.ErrStorage, "audit.detail", "审计文件读取失败", err)
		}
		if foundOK {
			// G101/G102：详情提前命中同样校验代次。
			if snap.Generation != s.snapshotGeneration() {
				return Record{}, false, staleGenerationErr("扫描期间")
			}
			return found, true, nil
		}
	}
	// G101/G102：全部扫描完成后校验代次。
	if snap.Generation != s.snapshotGeneration() {
		return Record{}, false, staleGenerationErr("扫描期间")
	}
	return Record{}, false, nil
}
