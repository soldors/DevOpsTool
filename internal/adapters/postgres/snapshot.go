package postgres

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"opstool/internal/core"
)

// rowSource 抽象行来源，使快照构建可脱离真实连接做单元测试。
// *pgx.Rows 天然满足该接口。
type rowSource interface {
	FieldDescriptions() []pgconn.FieldDescription
	Next() bool
	Values() ([]any, error)
	Err() error
	CommandTag() pgconn.CommandTag
}

// buildSnapshot 构建不可变结果快照（G10）。
//
//   - 行数或字节预算不足时仅保留完整的前序行，并标记截断；
//   - NULL（Value=nil，Text=""）与空串（Value=""，Text=""）严格区分；
//   - 零行是合法结果，Columns 仍保留；
//   - 无字段集（非查询语句）时以 Notice 返回命令标签；
//   - 读值中断或流错误返回分类错误（结果读中断状态）。
func buildSnapshot(src rowSource, limit int, t core.Target, sql string, permission core.PermissionState, started time.Time, onFirstRow ...func()) (*core.ResultSnapshot, error) {
	if limit <= 0 {
		limit = core.PreviewRowLimit
	}
	fields := src.FieldDescriptions()
	typeMap := pgtype.NewMap()
	columns := make([]core.Column, len(fields))
	byteCount := 0
	for i, fd := range fields {
		name := ""
		if dt, ok := typeMap.TypeForOID(fd.DataTypeOID); ok {
			name = dt.Name
		}
		columns[i] = core.Column{Name: fd.Name, TypeName: name}
		byteCount += len(fd.Name)
	}
	if byteCount > core.TextQueryByteLimit {
		return nil, core.NewError(core.ErrInvalid, "postgres.fetch", "结果列名总字节数超出文本查询快照预算", nil)
	}

	var rows []core.Row
	rowLimited, byteLimited := false, false
readRows:
	for src.Next() {
		if len(rows) >= limit {
			rowLimited = true // 探测到还有数据，停止读取
			break
		}
		values, err := src.Values()
		if err != nil {
			ce := classify(err, "postgres.fetch", nil)
			ce.Message = "结果读取中断，连接异常: " + ce.Message
			return nil, ce
		}
		if len(values) > len(columns) {
			return nil, core.NewError(core.ErrInternal, "postgres.fetch", "结果读取中断，列数与字段定义不一致", nil)
		}
		if len(rows) == 0 && len(onFirstRow) > 0 && onFirstRow[0] != nil {
			onFirstRow[0]()
		}
		row := make(core.Row, len(columns))
		rowBytes := 0
		for i, value := range values {
			remaining := core.TextQueryByteLimit - byteCount - rowBytes
			raw, isBinary := value.([]byte)
			// bytea 同时保留原始字节和显示文本。超限时避免生成额外副本。
			if isBinary && len(raw) > remaining/2 {
				byteLimited = true
				break readRows
			}
			cell := cellFrom(value, columns[i].TypeName)
			cellBytes := len(cell.Text) + len(raw)
			if cellBytes > remaining {
				byteLimited = true
				break readRows
			}
			row[i] = cell
			rowBytes += cellBytes
		}
		rows = append(rows, row)
		byteCount += rowBytes
	}
	if err := src.Err(); err != nil {
		// 结果读中断：连接/流异常归为分类错误。
		ce := classify(err, "postgres.fetch", nil)
		ce.Message = "结果读取中断，连接异常: " + ce.Message
		return nil, ce
	}

	snap := &core.ResultSnapshot{
		Target:      t,
		Permission:  permission,
		SQL:         sql,
		Columns:     columns,
		Rows:        rows,
		ReadRows:    len(rows),
		Truncated:   rowLimited || byteLimited,
		Elapsed:     time.Since(started),
		CompletedAt: time.Now(),
	}
	if len(fields) == 0 {
		snap.Notice = src.CommandTag().String()
	}
	switch {
	case byteLimited:
		snap.Notice = fmt.Sprintf("文本查询达到快照字节上限（%d 字节），已保留 %d 行；导出仅包含已保留的数据", core.TextQueryByteLimit, snap.ReadRows)
	case rowLimited:
		snap.Notice = fmt.Sprintf("结果超出预览上限，已显示前 %d 行；导出仅包含已读取的数据", limit)
	}
	return snap, nil
}
