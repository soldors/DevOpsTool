package mysql

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

func (a *Adapter) RunQuery(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int) (*core.ResultSnapshot, error) {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sqlText)), "EXPLAIN") {
		return a.runSQL(ctx, t, s, sqlText, limit)
	}
	if t.ReadOnly {
		if err := sqltext.ValidateReadOnlyDialect(sqlText, "mysql"); err != nil {
			return nil, core.NewError(core.ErrPermission, "mysql.run", err.Error(), nil)
		}
	}
	return a.runSQL(ctx, t, s, sqlText, limit)
}

func (a *Adapter) runSQL(ctx context.Context, t core.Target, s core.Secrets, query string, limit int) (*core.ResultSnapshot, error) {
	if limit <= 0 {
		limit = core.PreviewRowLimit
	}
	started := time.Now()
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, classify(err, "mysql.run", s)
	}
	defer rows.Close()
	snap, err := scanRows(rows, t, query, limit, started)
	if err != nil {
		return nil, classify(err, "mysql.fetch", s)
	}
	return snap, nil
}

func scanRows(rows *sql.Rows, t core.Target, query string, limit int, started time.Time) (*core.ResultSnapshot, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	types, _ := rows.ColumnTypes()
	columns := make([]core.Column, len(cols))
	typeNames := make([]string, len(cols))
	for i, name := range cols {
		columns[i] = core.Column{Name: name}
		if i < len(types) && types[i] != nil {
			columns[i].TypeName = types[i].DatabaseTypeName()
			typeNames[i] = strings.ToUpper(columns[i].TypeName)
		}
	}
	snap := &core.ResultSnapshot{Target: t, SQL: query, Columns: columns, Permission: core.PermissionReadOnly}
	raw := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	for rows.Next() {
		if len(snap.Rows) >= limit {
			snap.Truncated = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make(core.Row, len(cols))
		for i := range raw {
			row[i] = cell(raw[i], typeNames[i])
			raw[i] = nil
		}
		snap.Rows = append(snap.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	snap.ReadRows = len(snap.Rows)
	if snap.Truncated {
		snap.Notice = fmt.Sprintf("结果超出预览上限，已显示前 %d 行；导出仅包含已读取的数据", limit)
	}
	snap.Elapsed = time.Since(started)
	snap.CompletedAt = time.Now()
	return snap, nil
}

func cell(v any, typeName string) core.Cell {
	if v == nil {
		return core.Cell{}
	}
	var text string
	value := v
	switch val := v.(type) {
	case []byte:
		if isBinaryType(typeName) {
			limit := len(val)
			if limit > 64 {
				limit = 64
			}
			text = "0x" + hex.EncodeToString(val[:limit])
			if len(val) > limit {
				text += fmt.Sprintf("… (%d bytes)", len(val))
			}
		} else {
			text = string(val)
			value = text
		}
	case time.Time:
		text = val.Format(time.RFC3339Nano)
	case string:
		text = val
	case bool:
		if val {
			text = "1"
		} else {
			text = "0"
		}
	default:
		text = fmt.Sprint(val)
	}
	return core.Cell{Value: value, Text: text}
}

func isBinaryType(t string) bool {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "BLOB", "TINYBLOB", "MEDIUMBLOB", "LONGBLOB", "BINARY", "VARBINARY", "GEOMETRY", "BIT":
		return true
	}
	return false
}

// RunObjectPreview runs a restricted SELECT for a table/view.
func (a *Adapter) RunObjectPreview(ctx context.Context, t core.Target, s core.Secrets, req browse.ObjectPreviewRequest) (*core.ResultSnapshot, error) {
	obj := req.Object
	if err := obj.Validate(); err != nil {
		return nil, err
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	query := sqlident.PreviewSQL("mysql", obj.Schema, obj.Relation, limit)
	return a.runSQL(ctx, t, s, query, limit)
}

// StreamQuery streams a query for CSV/JSON export without materializing a snapshot.
func (a *Adapter) StreamQuery(ctx context.Context, t core.Target, s core.Secrets, query string, fn func(cols []string, row []string) error) (int, error) {
	return a.StreamQueryWithHeader(ctx, t, s, query, nil, func(cols []string, row core.Row) error {
		values := make([]string, len(row))
		for i := range row {
			values[i] = row[i].Text
		}
		return fn(cols, values)
	})
}

// StreamQueryWithHeader streams typed cells and reports the header even for an empty result.
func (a *Adapter) StreamQueryWithHeader(ctx context.Context, t core.Target, s core.Secrets, query string,
	header func([]string) error, fn func(cols []string, row core.Row) error) (int, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return 0, err
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return 0, classify(err, "mysql.stream", s)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	if header != nil {
		if err := header(cols); err != nil {
			return 0, err
		}
	}
	if fn == nil {
		return 0, rows.Err()
	}
	types, _ := rows.ColumnTypes()
	typeNames := make([]string, len(cols))
	for i := range types {
		if i < len(types) && types[i] != nil {
			typeNames[i] = types[i].DatabaseTypeName()
		}
	}
	raw := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	count := 0
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return count, err
		}
		row := make(core.Row, len(cols))
		for i := range raw {
			row[i] = cell(raw[i], typeNames[i])
			raw[i] = nil
		}
		if err := fn(cols, row); err != nil {
			return count, err
		}
		count++
	}
	return count, rows.Err()
}

func (a *Adapter) Explain(ctx context.Context, t core.Target, s core.Secrets, sqlText string) (*core.ResultSnapshot, error) {
	snap, err := a.runSQL(ctx, t, s, "EXPLAIN FORMAT=TREE "+sqlText, core.PreviewRowLimit)
	if err == nil {
		return snap, nil
	}
	return a.runSQL(ctx, t, s, "EXPLAIN "+sqlText, core.PreviewRowLimit)
}
