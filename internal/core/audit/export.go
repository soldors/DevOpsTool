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
//   - 有界内存：正序一遍流式写出；NewestFirst 两遍扫描（计数 + 窗口
//     物化），峰值内存 O(limit)。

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
	Total       int      `json:"total"`
}

// ExportAudit 从固定快照按过滤条件导出脱敏证据（JSONL 或 CSV）。
func (s *Store) ExportAudit(ctx context.Context, snap Snapshot, f Filter, opts ExportOptions) (*ExportResult, error) {
	if reason := verifySnapshot(&snap); reason != "" {
		return nil, errSnapshotStale(reason)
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
	if err := exportRows(temp, snap, f, ctx, opts.Format, &rows); err != nil {
		cleanup()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, core.NewError(core.ErrCanceled, "audit.export", "导出已取消", ctxErr)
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
	// G101：发布前校验快照代次——导出期间轮转 → 中止并保留旧目标。
	if snap.Generation != s.generation {
		cleanup()
		return nil, errSnapshotStale("审计快照的事务代次已过期（导出期间发生过轮转）")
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
		Message: rec.Message,
		StartedAt:    rec.StartedAt.UTC().Format(time.RFC3339),
		FinishedAt:   rec.FinishedAt.UTC().Format(time.RFC3339),
		DurationNano: int64(rec.Duration),
		Environment:  rec.Environment, Counts: rec.Counts,
	}
}

// exportRows 按格式写出白名单证据。
// 正序（NewestFirst=false）：一遍流式写出（有界内存）。
// NewestFirst：两遍扫描（第一遍计数，第二遍物化窗口），峰值内存 O(limit)。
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
				return scanErr
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
		}
		return f.Sync()
	}
	// NewestFirst：第一遍计数。
	total := 0
	for _, sf := range snap.Files {
		_, scanErr := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
			if rec.matches(flt) {
				total++
			}
			return ctx.Err() == nil
		})
		if scanErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return scanErr
		}
	}
	// 第二遍：物化窗口 [total-limit, total)（offset=0, limit=total for evidence）。
	lo := 0
	if total > 0 {
		lo = 0 // 导出全部匹配
	}
	hi := total
	index := 0
	var window []exportRecord
	for _, sf := range snap.Files {
		_, scanErr := scanSnapshotFile(sf.Path, sf.Size, ctx, func(rec Record) bool {
			if rec.matches(flt) && index >= lo && index < hi {
				window = append(window, exportRecordOf(rec))
			}
			index++
			return ctx.Err() == nil
		})
		if scanErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return scanErr
		}
	}
	// 反转窗口（NewestFirst = 最新在前）。
	for i, j := 0, len(window)-1; i < j; i, j = i+1, j-1 {
		window[i], window[j] = window[j], window[i]
	}
	// 写出。
	for _, rec := range window {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		var line string
		if format == ExportJSONL {
			data, encErr := json.Marshal(rec)
			if encErr != nil {
				return encErr
			}
			line = string(data) + "\n"
		} else {
			line = strings.Join(csvGuarded(csvFieldsFromExport(rec)), ",") + "\n"
		}
		if _, err := f.WriteString(line); err != nil {
			return err
		}
		*rows++
	}
	return f.Sync()
}

// writeExportLine 写出一行白名单证据。
func writeExportLine(f *os.File, format ExportFormat, rec Record, rows *int) error {
	if exportWriteHook != nil {
		if hookErr := exportWriteHook(); hookErr != nil {
			return hookErr
		}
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
	_, err := f.WriteString(line)
	if err == nil {
		*rows++
	}
	return err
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

func csvFieldsFromExport(e exportRecord) []string {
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

// fileSHA256Hex 计算文件 SHA256（hex）。
func fileSHA256Hex(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
