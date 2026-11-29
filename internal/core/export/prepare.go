package export

import (
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core"
)

// Preparation 是导出前的准备信息（与实际写入同源：同一快照、同一顺序与列投影）。
type Preparation struct {
	RunID          core.RunID  `json:"runId"`
	Target         core.Target `json:"target"`
	TargetPath     string      `json:"targetPath"`
	TargetExists   bool        `json:"targetExists"`
	TargetSize     int64       `json:"targetSize,omitempty"`
	Rows           int         `json:"rows"`    // 将写出的数据行数
	Columns        []string    `json:"columns"` // 表头（已按投影）
	IncludeHeader  bool        `json:"includeHeader"`
	EstimatedBytes int64       `json:"estimatedBytes"` // 按同一 CSV 编码规则计算的投影字节数
	Truncated      bool        `json:"truncated"`      // 快照是否被预览上限截断
	Guarded        int         `json:"guarded"`        // 表头与数据字段中触发公式防护的字段数
	Problems       []string    `json:"problems,omitempty"`
}

// 目标路径诊断分类（稳定字符串，供 UI 展示与重试决策）。
const (
	TargetOK            = "ok"
	TargetParentMissing = "parent-missing"
	TargetIsDir         = "is-dir"
	TargetLocked        = "locked"
	TargetTooLong       = "too-long"
	TargetConflict      = "conflict"
)

type csvProjection struct {
	order   []int
	columns []int
}

// resolveProjection 是 Prepare 与实际写入共用的投影解析与校验。
// nil 表示全部；显式空切片表示零行或零列。重复的有效索引保持原顺序。
func resolveProjection(req Request, stage string) (csvProjection, *core.Error) {
	projection := csvProjection{order: req.Order, columns: req.Columns}
	if req.Snapshot == nil {
		return projection, core.NewError(core.ErrInvalid, stage, "缺少结果快照", nil)
	}
	for _, column := range req.Columns {
		if column < 0 || column >= len(req.Snapshot.Columns) {
			return csvProjection{}, core.NewError(core.ErrInvalid, stage, "导出列不存在", nil)
		}
	}
	for _, row := range req.Order {
		if row < 0 || row >= len(req.Snapshot.Rows) {
			return csvProjection{}, core.NewError(core.ErrInvalid, stage, "行号超出快照范围", nil)
		}
	}
	return projection, nil
}

func (p csvProjection) rowCount(total int) int {
	if p.order == nil {
		return total
	}
	return len(p.order)
}

func (p csvProjection) columnCount(total int) int {
	if p.columns == nil {
		return total
	}
	return len(p.columns)
}

func (p csvProjection) rowAt(position int) int {
	if p.order == nil {
		return position
	}
	return p.order[position]
}

func (p csvProjection) columnAt(position int) int {
	if p.columns == nil {
		return position
	}
	return p.columns[position]
}

// Prepare 计算导出准备信息；只读取快照与目标路径，不写文件、不发起数据库请求。
func Prepare(req Request) (Preparation, *core.Error) {
	projection, err := resolveProjection(req, "export.prepare")
	if err != nil {
		return Preparation{}, err
	}
	return prepare(req, projection)
}

func prepare(req Request, projection csvProjection) (Preparation, *core.Error) {
	prep := Preparation{TargetPath: req.TargetPath, IncludeHeader: req.IncludeHeader}
	prep.RunID = req.Snapshot.RunID
	prep.Target = req.Snapshot.Target
	prep.Truncated = req.Snapshot.Truncated
	prep.Rows = projection.rowCount(len(req.Snapshot.Rows))
	prep.Columns = make([]string, projection.columnCount(len(req.Snapshot.Columns)))
	for i := range prep.Columns {
		prep.Columns[i] = req.Snapshot.Columns[projection.columnAt(i)].Name
	}
	prep.EstimatedBytes = 3 // UTF-8 BOM
	if prep.IncludeHeader {
		prep.EstimatedBytes += 2 // CRLF
		for i, name := range prep.Columns {
			if i > 0 {
				prep.EstimatedBytes++
			}
			guarded := formulaGuard(name)
			if guarded != name {
				prep.Guarded++
			}
			prep.EstimatedBytes += csvFieldBytes(guarded, len(prep.Columns))
		}
	}
	for position := 0; position < prep.Rows; position++ {
		row := req.Snapshot.Rows[projection.rowAt(position)]
		short := false
		prep.EstimatedBytes += 2 // CRLF
		for i := 0; i < len(prep.Columns); i++ {
			if i > 0 {
				prep.EstimatedBytes++
			}
			column := projection.columnAt(i)
			text := ""
			if column >= len(row) {
				short = true
			} else {
				text = csvCellText(row[column])
			}
			guarded := formulaGuard(text)
			if guarded != text {
				prep.Guarded++
			}
			prep.EstimatedBytes += csvFieldBytes(guarded, len(prep.Columns))
		}
		if short && !containsProblem(prep.Problems, "short-row") {
			prep.Problems = append(prep.Problems, "short-row")
		}
	}
	if info, err := os.Stat(req.TargetPath); err == nil {
		if info.IsDir() {
			prep.Problems = append(prep.Problems, TargetIsDir)
		} else {
			prep.TargetExists = true
			prep.TargetSize = info.Size()
		}
	} else if os.IsNotExist(err) {
		if parent := filepath.Dir(req.TargetPath); parent != "" && parent != "." {
			if pinfo, perr := os.Stat(parent); perr != nil || !pinfo.IsDir() {
				prep.Problems = append(prep.Problems, TargetParentMissing)
			}
		}
	} else {
		prep.Problems = append(prep.Problems, TargetLocked)
	}
	return prep, nil
}

func csvCellText(cell core.Cell) string {
	if cell.Value == nil {
		return ""
	}
	return cell.Text
}

func csvFieldQuoted(field string, columnCount int) bool {
	return (columnCount == 1 && field == "") || strings.ContainsAny(field, ",\"\r\n")
}

func csvFieldBytes(field string, columnCount int) int64 {
	size := int64(len(field))
	if csvFieldQuoted(field, columnCount) {
		size += 2 + int64(strings.Count(field, "\""))
	}
	return size
}

// ClassifyTarget 只做路径可写性分类，供 UI 提前提示（不创建文件）。
func ClassifyTarget(path string) (string, *core.Error) {
	if strings.TrimSpace(path) == "" {
		return "", core.NewError(core.ErrInvalid, "export.target", "缺少目标路径", nil)
	}
	if len(path) > 240 {
		return TargetTooLong, core.NewError(core.ErrInvalid, "export.target", "目标路径过长", nil)
	}
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return TargetIsDir, core.NewError(core.ErrInvalid, "export.target", "目标是目录", nil)
		}
		return TargetOK, nil
	} else if !os.IsNotExist(err) {
		return TargetLocked, core.NewError(core.ErrPermission, "export.target", "目标被占用或无权限", nil)
	}
	parent := filepath.Dir(path)
	if parent != "" && parent != "." {
		if info, err := os.Stat(parent); err != nil || !info.IsDir() {
			return TargetParentMissing, core.NewError(core.ErrInvalid, "export.target", "父路径不存在", nil)
		}
	}
	return TargetOK, nil
}

func containsProblem(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
