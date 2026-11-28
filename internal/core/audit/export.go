package audit

// G97 · 脱敏证据导出：从固定快照按白名单字段生成 JSONL 与 CSV 证据。
//
// 契约：
//   - 导出与查询同源：同一 Filter、同一快照冻结范围、同一稳定顺序；
//     导出为只读扫描，不修改审计历史；
//   - 字段白名单：仅导出 id/module/action/refId/corrId/target/state/
//     errorKind/message/startedAt/finishedAt/durationNanos/environment/
//     counts。原始 SQL（sqlPreview）、资产 ID、会话 ID 等未列入白名单
//     的字段一律不进入证据文件；message 为发送侧已脱敏文案；
//   - CSV 沿用项目公式防护契约（=、+、-、@、Tab/CR/LF 开头前置单引
//     号，纯数字除外），覆盖中文、逗号、换行与缺失字段；
//   - 同目标冲突：Dest 已存在且未声明覆盖 → ErrState，旧文件保留；
//   - 写入/替换失败：保留旧文件、清理临时产物；
//   - 导出期间追加事件或轮转：输出与所选快照一致（活动文件按快照
//     尺寸封顶）；快照失效 → 明确失败（不产出半截证据）；
//   - 取消：ctx 在逐条边界生效；临时产物在取消/失败时清理。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	Total       int      `json:"total"` // 快照范围内匹配总数（全集导出时 Rows == Total）
}

// ExportAudit 从固定快照按过滤条件导出脱敏证据（JSONL 或 CSV）。
// 目标写入走临时文件 + 原子替换；取消/失败时清理临时产物。
func (s *Store) ExportAudit(ctx context.Context, snap Snapshot, f Filter, opts ExportOptions) (*ExportResult, error) {
	if reason := verifySnapshot(&snap); reason != "" {
		return nil, errSnapshotStale(reason)
	}
	if snap.Generation != s.generation {
		return nil, errSnapshotStale("审计快照的事务代次已过期（发生过轮转）")
	}
	if snap.Generation != s.generation {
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
	writeErr := exportRows(temp, snap, f, ctx, opts.Format, &rows)
	if writeErr != nil {
		cleanup()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, core.NewError(core.ErrCanceled, "audit.export", "导出已取消", ctxErr)
		}
		return nil, core.NewError(core.ErrStorage, "audit.export",
			"证据导出写入失败，旧文件与审计历史未改动", writeErr)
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
	// G100：覆盖语义由 Overwrite 控制——false 用原子拒绝覆盖
	// （目标被抢先创建时返回冲突），true 用 os.Rename（覆盖）。
	var renameErr error
	if opts.Overwrite {
		renameErr = os.Rename(tempPath, opts.Dest)
	} else {
		renameErr = commitNewFile(tempPath, opts.Dest)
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
		Message: rec.Message,
		StartedAt:    rec.StartedAt.UTC().Format(time.RFC3339),
		FinishedAt:   rec.FinishedAt.UTC().Format(time.RFC3339),
		DurationNano: int64(rec.Duration),
		Environment:  rec.Environment, Counts: rec.Counts,
	}
}

// exportRows 按格式写出白名单证据（JSONL：每行一条；CSV：表头 + 行，
// 公式防护 + 引号包裹）。导出遵守查询的筛选与排序语义（G100）：
// 先收集匹配记录（应用排序），再按序写出。
func exportRows(f *os.File, snap Snapshot, flt Filter, ctx context.Context,
	format ExportFormat, rows *int) error {

	// 第一遍：收集全部匹配记录（同 QuerySnapshot 的筛选语义）。
	var matched []Record
	for _, sf := range snap.Files {
		_, scanErr := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
			if rec.matches(flt) {
				matched = append(matched, rec)
			}
			return ctx.Err() == nil
		})
		if scanErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return scanErr
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
	}
	// 排序：与 QuerySnapshot 的 NewestFirst 一致。
	if flt.NewestFirst {
		for i, j := 0, len(matched)-1; i < j; i, j = i+1, j-1 {
			matched[i], matched[j] = matched[j], matched[i]
		}
	}
	// 第二遍：按序写出。
	var writeErr error
	writeLine := func(line string) error {
		if exportWriteHook != nil {
			if hookErr := exportWriteHook(); hookErr != nil {
				writeErr = hookErr
				return hookErr
			}
		}
		_, err := f.WriteString(line)
		if err != nil {
			writeErr = err
		}
		return err
	}
	if format == ExportCSV {
		if err := writeLine(strings.Join(csvEvidenceHeader, ",") + "\n"); err != nil {
			return err
		}
	}
	for _, rec := range matched {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		var line string
		if format == ExportJSONL {
			data, encErr := json.Marshal(exportRecordOf(rec))
			if encErr != nil {
				return encErr
			}
			line = string(data) + "\n"
		} else {
			line = strings.Join(csvGuarded(csvFieldsOf(rec)), ",") + "\n"
		}
		if err := writeLine(line); err != nil {
			return err
		}
		*rows++
	}
	if writeErr != nil {
		return writeErr
	}
	return f.Sync()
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

// csvGuarded 对每个字段应用公式防护 + CSV 引号包裹（含逗号/引号/
// 换行的字段以双引号包裹并转义内部引号；公式防护先于引号包裹）。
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

// commitNewFile 原子拒绝覆盖：目标已存在时返回 os.ErrExist（G100）。
// Windows 使用 MoveFileEx(flags=0)，非 Windows 使用 os.Link+os.Remove。
func commitNewFile(from, to string) error {
	return renameNoReplace(from, to)
}

// fileSHA256Hex 计算文件 SHA256（hex）。
func fileSHA256Hex(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
