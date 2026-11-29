package export

import (
	"time"

	"opstool/internal/core"
	"opstool/internal/core/result"
)

// FrozenExport 固定一次导出操作的 RunID、来源目标、快照、行序、列投影与选项。
// 字段不导出；确认、统计、同步和异步写入共享同一份不可变数据。
type FrozenExport struct {
	request    Request
	projection csvProjection
}

// Freeze 校验并深拷贝请求。后续修改原快照、Cell.Value、Order 或 Columns 不影响本对象。
func Freeze(req Request) (*FrozenExport, *core.Error) {
	if err := Validate(req); err != nil {
		return nil, err
	}
	frozen := freezeRequest(req)
	projection, err := resolveProjection(frozen, "export.freeze")
	if err != nil {
		return nil, err
	}
	frozen.Order = projection.order
	frozen.Columns = projection.columns
	return &FrozenExport{request: frozen, projection: projection}, nil
}

// Prepare 使用冻结投影计算确认信息；目标路径诊断不代表原子提交一定成功。
func (f *FrozenExport) Prepare() (Preparation, *core.Error) {
	if f == nil || f.request.Snapshot == nil {
		return Preparation{}, core.NewError(core.ErrInvalid, "export.prepare", "缺少冻结导出", nil)
	}
	return prepare(f.request, f.projection)
}

// Overview 使用与导出相同的行序和列投影计算可见行统计。
func (f *FrozenExport) Overview() result.Overview {
	if f == nil {
		return result.Overview{}
	}
	return result.BuildOverviewProjection(f.request.Snapshot, f.projection.order, f.projection.columns)
}

func (f *FrozenExport) RunID() core.RunID {
	if f == nil || f.request.Snapshot == nil {
		return ""
	}
	return f.request.Snapshot.RunID
}

func (f *FrozenExport) Target() core.Target {
	if f == nil || f.request.Snapshot == nil {
		return core.Target{}
	}
	return f.request.Snapshot.Target
}

func (f *FrozenExport) Truncated() bool {
	return f != nil && f.request.Snapshot != nil && f.request.Snapshot.Truncated
}

func (f *FrozenExport) Rows() int {
	if f == nil || f.request.Snapshot == nil {
		return 0
	}
	return f.projection.rowCount(len(f.request.Snapshot.Rows))
}

func (f *FrozenExport) Columns() []string {
	if f == nil || f.request.Snapshot == nil {
		return nil
	}
	columns := make([]string, f.projection.columnCount(len(f.request.Snapshot.Columns)))
	for i := range columns {
		columns[i] = f.request.Snapshot.Columns[f.projection.columnAt(i)].Name
	}
	return columns
}

func (f *FrozenExport) IncludeHeader() bool {
	return f != nil && f.request.IncludeHeader
}

func (f *FrozenExport) TargetPath() string {
	if f == nil {
		return ""
	}
	return f.request.TargetPath
}

func (f *FrozenExport) Timeout() time.Duration {
	if f == nil {
		return 0
	}
	return f.request.Timeout
}

func cloneSnapshot(snapshot *core.ResultSnapshot) *core.ResultSnapshot {
	if snapshot == nil {
		return nil
	}
	cloned := *snapshot
	if snapshot.Columns != nil {
		cloned.Columns = make([]core.Column, len(snapshot.Columns))
		copy(cloned.Columns, snapshot.Columns)
	}
	if snapshot.Rows != nil {
		cloned.Rows = make([]core.Row, len(snapshot.Rows))
		for i, row := range snapshot.Rows {
			cloned.Rows[i] = make(core.Row, len(row))
			for j, cell := range row {
				cloned.Rows[i][j] = cloneCell(cell)
			}
		}
	}
	return &cloned
}

func cloneCell(cell core.Cell) core.Cell {
	if raw, ok := cell.Value.([]byte); ok {
		value := make([]byte, len(raw))
		copy(value, raw)
		cell.Value = value
	}
	return cell
}
