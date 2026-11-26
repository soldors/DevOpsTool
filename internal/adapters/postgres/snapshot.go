package postgres

import (
	"strconv"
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
//   - limit 为预览上限：读满后再探测一行，仍有数据则 Truncated 置位并写 Notice；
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
	for i, fd := range fields {
		name := ""
		if dt, ok := typeMap.TypeForOID(fd.DataTypeOID); ok {
			name = dt.Name
		}
		columns[i] = core.Column{Name: string(fd.Name), TypeName: name}
	}

	var rows []core.Row
	truncated := false
	for src.Next() {
		if len(rows) >= limit {
			truncated = true // 探测到还有数据，停止读取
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
		row := make(core.Row, len(columns))
		for i, value := range values {
			row[i] = cellFrom(value, columns[i].TypeName)
		}
		rows = append(rows, row)
		if len(rows) == 1 && len(onFirstRow) > 0 && onFirstRow[0] != nil {
			onFirstRow[0]()
		}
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
		Truncated:   truncated,
		Elapsed:     time.Since(started),
		CompletedAt: time.Now(),
	}
	if len(fields) == 0 {
		snap.Notice = src.CommandTag().String()
	}
	if truncated {
		snap.Notice = "结果超出预览上限，已显示前 " + strconv.Itoa(limit) + " 行；导出仅包含已读取的数据"
	}
	return snap, nil
}
