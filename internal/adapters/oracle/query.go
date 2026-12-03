package oracle

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	go_ora "github.com/sijms/go-ora/v2"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

func (a *Adapter) RunQuery(ctx context.Context, t core.Target, s core.Secrets, script string, limit int) (*core.ResultSnapshot, error) {
	if t.ReadOnly {
		if err := sqltext.ValidateReadOnlyDialect(script, "oracle"); err != nil && !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(script)), "EXPLAIN") {
			return nil, core.NewError(core.ErrPermission, "oracle.run", err.Error(), nil)
		}
	}
	statements := sqltext.SplitSQLStatements(script, "oracle")
	if len(statements) == 0 {
		return nil, core.NewError(core.ErrInvalid, "oracle.run", "SQL 为空，无法运行", nil)
	}
	return a.runSQL(ctx, t, s, statements[0].Text, limit)
}

func (a *Adapter) RunQueryWithProgress(ctx context.Context, t core.Target, s core.Secrets, script string, limit int, report func(int, bool)) (*core.ResultSnapshot, error) {
	return a.RunQuery(ctx, t, s, script, limit)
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
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, classify(err, "oracle.conn", s)
	}
	defer conn.Close()
	if schema := strings.TrimSpace(t.Schema); schema != "" {
		if _, err := conn.ExecContext(ctx, `ALTER SESSION SET CURRENT_SCHEMA = `+sqlident.QuoteIdent("oracle", schema)); err != nil {
			return nil, classify(err, "oracle.session", s)
		}
	}
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, classify(err, "oracle.run", s)
	}
	defer rows.Close()
	snap, err := scanRows(rows, t, query, limit, started)
	if err != nil {
		return nil, classify(err, "oracle.fetch", s)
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
	switch val := v.(type) {
	case go_ora.Clob:
		if !val.Valid {
			return core.Cell{}
		}
		return core.Cell{Value: val.String, Text: val.String}
	case go_ora.NClob:
		if !val.Valid {
			return core.Cell{}
		}
		return core.Cell{Value: val.String, Text: val.String}
	case go_ora.Blob:
		return binaryCell(val.Data)
	case []byte:
		if isBinaryType(typeName) {
			return binaryCell(val)
		}
		text := string(val)
		return core.Cell{Value: text, Text: text}
	case string:
		return core.Cell{Value: val, Text: val}
	case time.Time:
		text := val.Format(time.RFC3339Nano)
		return core.Cell{Value: val, Text: text}
	default:
		text := fmt.Sprint(val)
		return core.Cell{Value: val, Text: text}
	}
}

func binaryCell(data []byte) core.Cell {
	limit := len(data)
	if limit > 64 {
		limit = 64
	}
	text := "0x" + hex.EncodeToString(data[:limit])
	if len(data) > limit {
		text += fmt.Sprintf("… (%d bytes)", len(data))
	}
	return core.Cell{Value: data, Text: text}
}

func isBinaryType(t string) bool {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "RAW", "LONG RAW", "BLOB", "BFILE":
		return true
	}
	return false
}

func (a *Adapter) RunObjectPreview(ctx context.Context, t core.Target, s core.Secrets, req browse.ObjectPreviewRequest) (*core.ResultSnapshot, error) {
	obj := req.Object
	if err := obj.Validate(); err != nil {
		return nil, err
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	return a.runSQL(ctx, t, s, sqlident.PreviewSQL("oracle", obj.Schema, obj.Relation, limit), limit)
}

// StreamQuery streams a query for CSV/JSON export without materializing a snapshot.
func (a *Adapter) StreamQuery(ctx context.Context, t core.Target, s core.Secrets, query string, fn func(cols []string, row []string) error) (int, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return 0, classify(err, "oracle.stream", s)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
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
		row := make([]string, len(cols))
		for i := range raw {
			row[i] = cell(raw[i], typeNames[i]).Text
			raw[i] = nil
		}
		if err := fn(cols, row); err != nil {
			return count, err
		}
		count++
	}
	return count, rows.Err()
}

// Explain runs EXPLAIN PLAN FOR and DBMS_XPLAN on one dedicated connection.
func (a *Adapter) Explain(ctx context.Context, t core.Target, s core.Secrets, script string) (*core.ResultSnapshot, error) {
	statements := sqltext.SplitSQLStatements(script, "oracle")
	if len(statements) == 0 {
		return nil, core.NewError(core.ErrInvalid, "oracle.explain", "SQL 为空，无法解释", nil)
	}
	query := statements[0].Text
	if err := sqltext.ValidateReadOnlyDialect(query, "oracle"); err != nil {
		return nil, core.NewError(core.ErrPermission, "oracle.explain", err.Error(), nil)
	}
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, classify(err, "oracle.explain", s)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "EXPLAIN PLAN FOR "+query); err != nil {
		return nil, classify(err, "oracle.explain", s)
	}
	rows, err := conn.QueryContext(ctx, "SELECT PLAN_TABLE_OUTPUT FROM TABLE(DBMS_XPLAN.DISPLAY())")
	if err != nil {
		return nil, classify(err, "oracle.explain.plan", s)
	}
	defer rows.Close()
	started := time.Now()
	return scanRows(rows, t, script, core.PreviewRowLimit, started)
}
