package export

import (
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core"
)

// Preparation 是导出前的准备信息（与实际写入同源：同一快照、同一顺序与列投影）。
type Preparation struct {
	RunID          core.RunID `json:"runId"`
	TargetPath     string     `json:"targetPath"`
	TargetExists   bool       `json:"targetExists"`
	TargetSize     int64      `json:"targetSize,omitempty"`
	Rows           int        `json:"rows"`    // 将写出的数据行数
	Columns        []string   `json:"columns"` // 表头（已按投影）
	IncludeHeader  bool       `json:"includeHeader"`
	EstimatedBytes int64      `json:"estimatedBytes"` // 估算输出字节
	Truncated      bool       `json:"truncated"`      // 快照是否被预览上限截断
	Guarded        int        `json:"guarded"`        // 触发公式防护的单元格数
	Problems       []string   `json:"problems,omitempty"`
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

// Prepare 计算导出准备信息；只读取快照与目标路径，不写文件、不发起数据库请求。
func Prepare(req Request) (Preparation, *core.Error) {
	prep := Preparation{TargetPath: req.TargetPath, IncludeHeader: req.IncludeHeader}
	if req.Snapshot == nil {
		return prep, core.NewError(core.ErrInvalid, "export.prepare", "缺少结果快照", nil)
	}
	prep.RunID = req.Snapshot.RunID
	prep.Truncated = req.Snapshot.Truncated

	rows := orderedRows(req)
	prep.Rows = len(rows)
	columns, colIndexes := projectedColumns(req)
	prep.Columns = columns
	// 估算：表头 + 每行字段（以 16 字节估值 + 原值长度），与 writeCSV 使用同一投影。
	if prep.IncludeHeader {
		for _, name := range prep.Columns {
			prep.EstimatedBytes += int64(len(name)) + 2
		}
	}
	for _, rowIdx := range rows {
		row := req.Snapshot.Rows[rowIdx]
		for _, ci := range colIndexes {
			if ci < 0 || ci >= len(row) {
				if !containsProblem(prep.Problems, "short-row") {
					prep.Problems = append(prep.Problems, "short-row")
				}
				continue
			}
			cell := row[ci]
			text := cell.Text
			if cell.Value == nil {
				text = ""
			} else if guarded := formulaGuard(text); guarded != text {
				prep.Guarded++
			}
			prep.EstimatedBytes += int64(len(text)) + 3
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

func orderedRows(req Request) []int {
	if len(req.Order) > 0 {
		out := make([]int, 0, len(req.Order))
		for _, idx := range req.Order {
			if idx >= 0 && idx < len(req.Snapshot.Rows) {
				out = append(out, idx)
			}
		}
		return out
	}
	out := make([]int, len(req.Snapshot.Rows))
	for i := range out {
		out[i] = i
	}
	return out
}

func projectedColumns(req Request) ([]string, []int) {
	if req.Snapshot == nil {
		return nil, nil
	}
	total := len(req.Snapshot.Columns)
	indexes := req.Columns
	if len(indexes) == 0 {
		indexes = make([]int, 0, total)
		for i := 0; i < total; i++ {
			indexes = append(indexes, i)
		}
	}
	names := make([]string, 0, len(indexes))
	valid := make([]int, 0, len(indexes))
	for _, idx := range indexes {
		if idx < 0 || idx >= total {
			continue
		}
		names = append(names, req.Snapshot.Columns[idx].Name)
		valid = append(valid, idx)
	}
	return names, valid
}

func containsProblem(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
