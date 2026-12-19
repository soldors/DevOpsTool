package audit

// G97/G101 · 脱敏证据导出：从固定快照按白名单字段生成 JSONL 与 CSV。
//
// 契约：
//   - 导出与查询同源：同一 Filter、同一快照冻结范围、同一稳定顺序
//     （含 NewestFirst）；导出为只读扫描，不修改审计历史；
//   - 字段白名单：仅导出 id/module/action/refId/corrId/target/state/
//     errorKind/message/startedAt/finishedAt/durationNanos/environment/
//     counts；原始 SQL、资产 ID、会话 ID 等不进入证据文件；
//   - CSV 公式防护：沿用项目 export.FormulaGuard 契约 + 引号包裹；
//   - 同目标冲突：Dest 已存在且未声明覆盖 → ErrState，旧文件保留；
//     覆盖确认 → 原子替换；目标被抢先创建 → 冲突（commitNewFile）；
//   - 导出期间追加或轮转：输出与所选快照一致；快照失效 → 明确失败；
//   - 取消：ctx 在逐条边界生效；临时产物在取消/失败时清理；
//   - 有界内存：正序一遍流式写出；NewestFirst 一遍收集全部匹配后反转
//     写出（导出无分页，反转语义下无法流式），峰值内存 O(匹配数)。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

// exportTempCreate 供测试注入临时文件创建失败；生产实现为 os.CreateTemp。
var exportTempCreate = os.CreateTemp

// exportWriteHook 供测试注入写入失败；生产为 nil。
var exportWriteHook func() error

// ExportFormat 是证据文件的格式。
type ExportFormat string

const (
	ExportJSONL ExportFormat = "jsonl"
	ExportCSV   ExportFormat = "csv"
)

// resolveLinkComponent 解析单个路径组件上的联接/符号链接（G106）：
// os.Readlink 在 Windows 上可读取目录联接目标（EvalSymlinks 不可靠）；
// 相对目标按其父目录拼接。
func resolveLinkComponent(next string) (string, error) {
	target, err := os.Readlink(next)
	if err != nil {
		return next, err // 非联接/符号链接
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(next), target)
	}
	return filepath.Clean(target), nil
}

// resolvePathWalk 自 base（已解析）逐组件解析 comps（G107：联接目标
// 路径的每个组件都可能有别名——递归走目标组件而非仅解析末组件）。
// 返回最终解析路径与是否完整解析（深度耗尽 = 循环或超长别名链）。
func resolvePathWalk(base string, comps []string, depth int) (string, bool) {
	complete := true
	for _, comp := range comps {
		if comp == "" {
			continue
		}
		next := filepath.Join(base, comp)
		target, err := resolveLinkComponent(next)
		if err != nil {
			base = next // 非链接：推进
			continue
		}
		if depth <= 0 {
			// 解析深度耗尽（循环或超长别名链）→ 未完成解析。
			complete = false
			base = next
			continue
		}
		tVol := filepath.VolumeName(target)
		tRest := strings.TrimPrefix(strings.TrimPrefix(target, tVol), string(os.PathSeparator))
		tBase := tVol
		if tVol != "" && !strings.HasSuffix(tVol, string(os.PathSeparator)) {
			tBase += string(os.PathSeparator)
		}
		var tComplete bool
		base, tComplete = resolvePathWalk(tBase, strings.Split(tRest, string(os.PathSeparator)), depth-1)
		complete = complete && tComplete
	}
	return base, complete
}

// resolvePathAliases 自根向下逐组件解析路径中的文件系统别名（G106：
// 目录联接、符号链接）；返回解析路径与是否完整解析（G107：未完成时
// 调用方不得据此确认目标归属）。
func resolvePathAliases(p string) (string, bool) {
	p = filepath.Clean(p)
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	vol := filepath.VolumeName(p)
	rest := strings.TrimPrefix(strings.TrimPrefix(p, vol), string(os.PathSeparator))
	root := vol
	if vol != "" && !strings.HasSuffix(vol, string(os.PathSeparator)) {
		root += string(os.PathSeparator)
	}
	if rest == "" {
		return root, true
	}
	return resolvePathWalk(root, strings.Split(rest, string(os.PathSeparator)), 16)
}

// normalizeAuditPath 归一化路径用于等价比较（G105/G106/G107）：别名
// 解析、绝对化、清理分隔符与相对成分、去除 Windows \\?\ 前缀、去除
// 末尾空格/点（Windows 打开文件时会剥离）、Windows 下大小写折叠。
func normalizeAuditPath(p string) string {
	if p == "" {
		return ""
	}
	p, _ = resolvePathAliases(p)
	p = filepath.Clean(p)
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = strings.TrimPrefix(p, `\\?\`)
	if len(p) >= 6 && strings.EqualFold(p[:6], `\\?\UNC`) {
		// \\?\UNC\server\share → \\server\share
		p = `\\` + p[8:]
	}
	p = filepath.Clean(p)
	p = strings.TrimRight(p, " .")
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// protectedExportTargets 返回本 Store 不可作为导出目标的路径集合
// （解析+归一化后）：活动文件、全部数字归档（含超出当前保留上限的
// 代）、轮转 WAL 及其临时文件、.pending、.retiring 与写者锁。第二返回
// 值表示保护集合是否完整解析（G107：不完整时无法确认目标归属）。
func (s *Store) protectedExportTargets() (map[string]struct{}, bool) {
	protected := map[string]struct{}{}
	complete := true
	add := func(p string) {
		norm, ok := resolveProtectedPath(p)
		protected[norm] = struct{}{}
		complete = complete && ok
	}
	add(s.path)
	add(s.rotatePendingPath())
	add(s.rotateRetiringPath())
	add(s.rotateJournalPath())
	add(s.rotateJournalTmpPath())
	if s.writerLock != nil {
		add(s.writerLock.path)
	} else {
		add(filepath.Join(filepath.Dir(s.path), writerLockFile))
	}
	for n := 1; n <= s.maxArchives; n++ {
		add(s.archiveName(n))
	}
	return protected, complete
}

// resolveProtectedPath 解析并归一化路径，返回实际归属路径与解析是否
// 完整（G107：联接目标内部的每个组件都可能有别名）。
func resolveProtectedPath(p string) (string, bool) {
	resolved, complete := resolvePathAliases(p)
	return normalizeAuditPath(resolved), complete
}

// exportDestProtectionErr 判断导出目标是否属于审计源/恢复材料；命中时
// 返回分类错误（无论 Overwrite 与否一律拒绝）。解析未完成（循环、超
// 长别名链）或目标尚未创建时先核对已存在父目录的实际归属——无法确认
// 目标归属时拒绝覆盖（G107），不继续导出。
func (s *Store) exportDestProtectionErr(dest string) error {
	root, _ := resolveProtectedPath(s.path)
	d, destOK := resolveProtectedPath(dest)
	protected, protectedOK := s.protectedExportTargets()
	if !destOK || !protectedOK {
		return core.NewError(core.ErrInvalid, "audit.export",
			"无法确认导出目标的实际归属（路径别名解析未完成，可能存在循环联接），拒绝覆盖", nil)
	}
	// 精确保护集合（活动文件、当前保留代、WAL、.pending、.retiring、
	// 写者锁）。
	if _, hit := protected[d]; hit {
		return core.NewError(core.ErrInvalid, "audit.export",
			"导出目标指向审计存储自身的源文件或恢复材料，拒绝覆盖", nil)
	}
	// 数字归档家族：path.<任意数字>（含当前保留上限之外的旧代）。
	if root != "" && strings.HasPrefix(d, root+".") {
		suffix := d[len(root)+1:]
		if isAllDigits(suffix) {
			return core.NewError(core.ErrInvalid, "audit.export",
				"导出目标指向审计归档文件，拒绝覆盖", nil)
		}
	}
	return nil
}

// ExportOptions 是一次证据导出的参数。
type ExportOptions struct {
	Format    ExportFormat `json:"format"`    // jsonl / csv
	Dest      string       `json:"dest"`      // 目标文件路径
	Overwrite bool         `json:"overwrite"` // 目标已存在时是否覆盖（默认拒绝）
}

// ExportResult 是导出的验证信息：行数、来源范围与完整性摘要。
type ExportResult struct {
	Dest        string   `json:"dest"`
	Format      string   `json:"format"`
	Rows        int      `json:"rows"`
	SHA256      string   `json:"sha256"`
	SourceFiles []string `json:"sourceFiles"`
	Total       int      `json:"total"`
}

// ExportAudit 从固定快照按过滤条件导出脱敏证据（JSONL 或 CSV）。
func (s *Store) ExportAudit(ctx context.Context, snap Snapshot, f Filter, opts ExportOptions) (*ExportResult, error) {
	// G105：快照归属校验（跨实例/跨重开一律失效）。
	if !s.verifySnapshotOwnership(snap) {
		return nil, snapshotOwnerMismatchErr()
	}
	// G103：恢复未完成 → 布局不完整，拒绝导出（旧目标保持原样，
	// 尚未创建临时文件，无需清理）。
	s.mu.Lock()
	pending := s.recoveryPendingLocked()
	s.mu.Unlock()
	if pending {
		return nil, errRecoveryPending()
	}
	if reason := verifySnapshot(&snap); reason != "" {
		return nil, errSnapshotStale(reason)
	}
	if snap.Generation != s.snapshotGeneration() {
		return nil, errSnapshotStale("审计快照的事务代次已过期（发生过轮转）")
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, core.NewError(core.ErrCanceled, "audit.export", "导出已取消", ctxErr)
	}
	switch opts.Format {
	case ExportJSONL, ExportCSV:
	default:
		return nil, core.NewError(core.ErrInvalid, "audit.export", "导出格式不受支持", nil)
	}
	if strings.TrimSpace(opts.Dest) == "" {
		return nil, core.NewError(core.ErrInvalid, "audit.export", "缺少导出目标路径", nil)
	}
	// G105：目标归属校验——拒绝覆盖活动文件、数字归档、WAL、.pending、
	// .retiring 与写者锁（Overwrite 只对普通输出文件生效）。
	if protErr := s.exportDestProtectionErr(opts.Dest); protErr != nil {
		return nil, protErr
	}
	if _, statErr := os.Stat(opts.Dest); statErr == nil && !opts.Overwrite {
		return nil, core.NewError(core.ErrState, "audit.export",
			"导出目标已存在，未获得覆盖确认（旧文件保留）", nil)
	}

	temp, err := exportTempCreate(filepath.Dir(opts.Dest), ".audit-export-*")
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "audit.export", "无法创建临时导出文件", err)
	}
	tempPath := temp.Name()
	cleanup := func() { temp.Close(); os.Remove(tempPath) }

	rows := 0
	if err := exportRows(temp, snap, f, ctx, opts.Format, &rows); err != nil {
		cleanup()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, core.NewError(core.ErrCanceled, "audit.export", "导出已取消", ctxErr)
		}
		// G102：读取故障/写入失败均已由 exportRows 映射为分类错误，
		// 原样返回（旧目标文件与审计历史未改动，临时产物已清理）。
		if core.IsKind(err, core.ErrStorage) || core.IsKind(err, core.ErrState) ||
			core.IsKind(err, core.ErrCanceled) || core.IsKind(err, core.ErrInvalid) {
			return nil, err
		}
		return nil, core.NewError(core.ErrStorage, "audit.export",
			"证据导出写入失败，旧文件与审计历史未改动", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return nil, core.NewError(core.ErrStorage, "audit.export", "临时导出文件关闭失败", err)
	}
	sum, sumErr := fileSHA256Hex(tempPath)
	if sumErr != nil {
		cleanup()
		return nil, core.NewError(core.ErrStorage, "audit.export", "导出文件校验失败", sumErr)
	}
	// G101/G102：发布前校验快照代次——导出期间轮转 → 中止并保留旧目标。
	if snap.Generation != s.snapshotGeneration() {
		cleanup()
		return nil, errSnapshotStale("审计快照的事务代次已过期（导出期间发生过轮转）")
	}
	// G105：发布前复核目标归属（同一同步边界，防 TOCTOU 误判）。
	if protErr := s.exportDestProtectionErr(opts.Dest); protErr != nil {
		cleanup()
		return nil, protErr
	}
	// G100：Overwrite=false 用 commitNewFile 原子拒绝覆盖（目标被抢先
	// 创建时返回冲突）；true 用 os.Rename 覆盖。
	var renameErr error
	if opts.Overwrite {
		renameErr = os.Rename(tempPath, opts.Dest)
	} else {
		renameErr = renameNoReplace(tempPath, opts.Dest)
	}
	if renameErr != nil {
		cleanup()
		if errors.Is(renameErr, os.ErrExist) {
			return nil, core.NewError(core.ErrState, "audit.export",
				"导出目标已被其他写者创建，未获得覆盖确认，对方文件保留", renameErr)
		}
		return nil, core.NewError(core.ErrStorage, "audit.export",
			"导出文件替换失败，旧文件保留，审计历史未改动", renameErr)
	}
	var sources []string
	for _, sf := range snap.Files {
		sources = append(sources, filepath.Base(sf.Path))
	}
	return &ExportResult{
		Dest: opts.Dest, Format: string(opts.Format), Rows: rows,
		SHA256: sum, SourceFiles: sources, Total: rows,
	}, nil
}

// exportRecord 是证据文件的白名单字段形态。
type exportRecord struct {
	Version      int              `json:"v"`
	ID           string           `json:"id"`
	Module       string           `json:"module"`
	Action       string           `json:"action"`
	RefID        string           `json:"refId,omitempty"`
	CorrID       string           `json:"corrId,omitempty"`
	Target       string           `json:"target,omitempty"`
	State        string           `json:"state"`
	ErrorKind    core.ErrorKind   `json:"errorKind,omitempty"`
	Message      string           `json:"message,omitempty"`
	StartedAt    string           `json:"startedAt,omitempty"`
	FinishedAt   string           `json:"finishedAt,omitempty"`
	DurationNano int64            `json:"durationNanos,omitempty"`
	Environment  core.Environment `json:"environment,omitempty"`
	Counts       map[string]int64 `json:"counts,omitempty"`
}

func exportRecordOf(rec Record) exportRecord {
	return exportRecord{
		Version: rec.Version, ID: rec.ID, Module: string(rec.Module),
		Action: rec.Action, RefID: rec.RefID, CorrID: rec.CorrID,
		Target: rec.Target, State: rec.State, ErrorKind: rec.ErrorKind,
		Message:      rec.Message,
		StartedAt:    rec.StartedAt.UTC().Format(time.RFC3339),
		FinishedAt:   rec.FinishedAt.UTC().Format(time.RFC3339),
		DurationNano: int64(rec.Duration),
		Environment:  rec.Environment, Counts: rec.Counts,
	}
}

// exportRows 按格式写出白名单证据。
// 正序（NewestFirst=false）：一遍流式写出（有界内存）。
// NewestFirst：按冻结范围从尾部分块倒读，块内行序反转写出（G102：
// 不再物化全部匹配记录），峰值内存 O(块大小 + 单行上限)。
func exportRows(f *os.File, snap Snapshot, flt Filter, ctx context.Context,
	format ExportFormat, rows *int) error {

	if !flt.NewestFirst {
		// 正序：一遍流式写出。
		if format == ExportCSV {
			if err := writeCSVHeader(f); err != nil {
				return err
			}
		}
		var writeErr error
		for _, sf := range snap.Files {
			_, scanErr := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
				if !rec.matches(flt) {
					return true
				}
				if wErr := writeExportLine(f, format, rec, rows); wErr != nil {
					writeErr = wErr
					return false
				}
				return ctx.Err() == nil
			})
			if writeErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				return core.NewError(core.ErrStorage, "audit.export", "证据导出写入失败", writeErr)
			}
			if scanErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				return classifiedScanErr(scanErr)
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
		}
		return f.Sync()
	}
	// NewestFirst：文件序倒序（活动文件最先 = 最新记录最先），文件内
	// 分块倒读；结果与 QuerySnapshot 的 NewestFirst 顺序一致。
	if format == ExportCSV {
		if err := writeCSVHeader(f); err != nil {
			return err
		}
	}
	for i := len(snap.Files) - 1; i >= 0; i-- {
		if err := exportReverseFile(f, snap.Files[i], flt, ctx, format, rows); err != nil {
			return err // 已分类（读取失败 / 写入失败 / 取消）
		}
	}
	return f.Sync()
}

// exportChunkBytes 是倒序导出的分块大小。窗口额外向后扩展
// maxRecordLineBytes，保证跨越块边界的记录在窗口内完整。
// 测试可注入更小的块以覆盖跨块记录边界（exportReverseFile 的块逻辑）。
var exportChunkBytes = 1 << 20

// classifiedScanErr 把快照扫描中的真实读取故障映射为分类错误。
func classifiedScanErr(err error) error {
	return core.NewError(core.ErrStorage, "audit.export", "审计文件读取失败", err)
}

// exportReverseFile 按冻结字节范围从尾部分块倒读一个快照文件，把通过
// 过滤的记录以 NewestFirst 行序写出。每块读取窗口向后扩展
// maxRecordLineBytes+2（G103：覆盖最长合法行 = 内容上限 + CRLF 行尾，
// 与正序扫描的行判定一致），只发出起点落在本块 [chunkStart,
// processedFrom) 内的行——每条记录恰好发出一次且完整。行规整与正序
// 扫描相同：按 \n 切分、整行统一去行尾 \r、再做空行/超限/损坏判定；
// 快照边界截断的半行（无 \n 且 JSON 不完整）按损坏行跳过，合法的无
// 换行末行照常解析。
func exportReverseFile(out *os.File, sf SnapshotFile, flt Filter, ctx context.Context,
	format ExportFormat, rows *int) error {

	f, err := os.Open(sf.Path)
	if err != nil {
		return classifiedScanErr(err)
	}
	defer f.Close()
	size := sf.Size
	processedFrom := size
	for processedFrom > 0 {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return core.NewError(core.ErrCanceled, "audit.export", "导出已取消", ctxErr)
		}
		chunkStart := processedFrom - int64(exportChunkBytes)
		if chunkStart < 0 {
			chunkStart = 0
		}
		windowEnd := processedFrom + maxRecordLineBytes + 2
		if windowEnd > size {
			windowEnd = size
		}
		readStart := chunkStart
		if chunkStart > 0 {
			readStart = chunkStart - 1 // 取前一字节判断块首是否行边界
		}
		buf := make([]byte, windowEnd-readStart)
		if _, err := f.ReadAt(buf, readStart); err != nil && !errors.Is(err, io.EOF) {
			return classifiedScanErr(err)
		}
		off := 0
		if chunkStart > 0 {
			// 块首可能是跨块残行的尾部：定位其后第一个行边界。
			if buf[0] == '\n' {
				off = 1
			} else if idx := bytes.IndexByte(buf, '\n'); idx >= 0 {
				off = idx + 1
			} else {
				off = len(buf) // 整个窗口都是残行尾部 → 本块无完整行
			}
		}
		var outLines []string
		for off < len(buf) {
			start := off
			nl := bytes.IndexByte(buf[off:], '\n')
			var seg []byte
			if nl < 0 {
				seg = buf[off:] // EOF 结尾的无换行行（合法末行或截断半行）
				off = len(buf)
			} else {
				seg = buf[off : off+nl]
				off += nl + 1
			}
			absStart := readStart + int64(start)
			if absStart < chunkStart || absStart >= processedFrom {
				continue // 残行尾部 / 已由更晚块发出的行
			}
			// G103：与正序扫描相同的行规整——先去行尾 \r 再做判定。
			content := trimCR(seg)
			if len(bytes.TrimSpace(content)) == 0 {
				continue
			}
			if len(content) > maxRecordLineBytes {
				continue // 超限行（与正序扫描契约一致：跳过）
			}
			var rec Record
			if json.Unmarshal(content, &rec) != nil || rec.Version > 1 {
				continue // 损坏行/未知版本行/快照边界截断的半行
			}
			if !rec.matches(flt) {
				continue
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return core.NewError(core.ErrCanceled, "audit.export", "导出已取消", ctxErr)
			}
			line, encErr := exportFormatLine(format, rec)
			if encErr != nil {
				return core.NewError(core.ErrStorage, "audit.export", "证据导出写入失败", encErr)
			}
			outLines = append(outLines, line)
		}
		// 块内行序反转写出（块内缓存 = 已格式化行，峰值 O(块大小)）。
		for i := len(outLines) - 1; i >= 0; i-- {
			if wErr := writeExportFormatted(out, outLines[i], rows); wErr != nil {
				return core.NewError(core.ErrStorage, "audit.export", "证据导出写入失败", wErr)
			}
		}
		processedFrom = chunkStart
	}
	return nil
}

// exportFormatLine 按格式序列化一条白名单证据行。
func exportFormatLine(format ExportFormat, rec Record) (string, error) {
	if format == ExportJSONL {
		data, encErr := json.Marshal(exportRecordOf(rec))
		if encErr != nil {
			return "", encErr
		}
		return string(data) + "\n", nil
	}
	return strings.Join(csvGuarded(csvFieldsOf(rec)), ",") + "\n", nil
}

// writeExportFormatted 写出一行已格式化的证据（注入钩子在逐行边界生效）。
func writeExportFormatted(f *os.File, line string, rows *int) error {
	if exportWriteHook != nil {
		if hookErr := exportWriteHook(); hookErr != nil {
			return hookErr
		}
	}
	if _, err := f.WriteString(line); err != nil {
		return err
	}
	*rows++
	return nil
}

// writeExportLine 写出一行白名单证据。
func writeExportLine(f *os.File, format ExportFormat, rec Record, rows *int) error {
	line, err := exportFormatLine(format, rec)
	if err != nil {
		return err
	}
	return writeExportFormatted(f, line, rows)
}

// csvEvidenceHeader 是 CSV 证据的列（白名单字段顺序固定）。
var csvEvidenceHeader = []string{
	"v", "id", "module", "action", "refId", "corrId", "target", "state",
	"errorKind", "message", "startedAt", "finishedAt", "durationNanos",
	"environment", "counts",
}

func csvFieldsOf(rec Record) []string {
	e := exportRecordOf(rec)
	counts := ""
	if len(e.Counts) > 0 {
		var parts []string
		for k, v := range e.Counts {
			parts = append(parts, k+"="+strconv.FormatInt(v, 10))
		}
		counts = strings.Join(parts, ";")
	}
	return []string{
		strconv.Itoa(e.Version), e.ID, e.Module, e.Action, e.RefID, e.CorrID,
		e.Target, e.State, string(e.ErrorKind), e.Message,
		e.StartedAt, e.FinishedAt, strconv.FormatInt(e.DurationNano, 10),
		string(e.Environment), counts,
	}
}

// csvGuarded 对每个字段应用公式防护 + CSV 引号包裹。
func csvGuarded(fields []string) []string {
	guarded := make([]string, len(fields))
	for i, field := range fields {
		field = export.FormulaGuard(field)
		if strings.ContainsAny(field, ",\"\n\r") {
			field = "\"" + strings.ReplaceAll(field, "\"", "\"\"") + "\""
		}
		guarded[i] = field
	}
	return guarded
}

// writeCSVHeader 写出 CSV 表头行。
func writeCSVHeader(f *os.File) error {
	_, err := f.WriteString(strings.Join(csvEvidenceHeader, ",") + "\n")
	return err
}

// fileSHA256Hex 流式计算文件 SHA256（hex）——峰值内存 O(io.Copy 缓冲)，
// 结果覆盖最终文件的精确字节（导出在改名前对临时文件计算）。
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

// EvidenceJSON uses the same field allowlist as JSONL exports for clipboard copies.
func EvidenceJSON(rec Record) string {
	b, _ := json.Marshal(exportRecordOf(rec))
	return string(b)
}
