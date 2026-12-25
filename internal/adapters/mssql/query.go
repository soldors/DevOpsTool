package mssql

// query.go · SQL Server 查询执行（纯 Go go-mssqldb）。
//
// 连接池按规范化 endpoint/database/TLS/认证身份指纹复用；凭据只以不可逆版本参与键，绝不写入日志。

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

const (
	maxPreviewBytes    = 64
	binaryPreviewBytes = 32
	maxPlanRows        = 2000
	maxPlanBytes       = 512 << 10
	planCleanupTimeout = 5 * time.Second
	maxResultSets      = 16
)

// RunQuery 实现 core.QueryRunner：按目标策略执行，限制结果行数并格式化数据。
func (a *Adapter) RunQuery(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int) (*core.ResultSnapshot, error) {
	return a.runQuery(ctx, t, s, sqlText, limit, nil)
}

// RunQueryWithProgress 在首行到达时回调，供界面显示"执行中"。
func (a *Adapter) RunQueryWithProgress(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int, report func(int, bool)) (*core.ResultSnapshot, error) {
	var onFirstRow func()
	if report != nil {
		onFirstRow = func() { report(1, false) }
	}
	return a.runQuery(ctx, t, s, sqlText, limit, onFirstRow)
}

func (a *Adapter) runQuery(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int, onFirstRow func()) (*core.ResultSnapshot, error) {
	if t.ReadOnly {
		if err := sqltext.ValidateReadOnly(sqlText); err != nil {
			return nil, core.NewError(core.ErrPermission, "mssql.run", err.Error(), core.ErrReadOnlyProtection)
		}
	}
	if limit <= 0 {
		limit = core.PreviewRowLimit
	}
	if limit > core.PreviewRowLimit {
		return nil, core.NewError(core.ErrInvalid, "mssql.run", "预览行数超出允许范围", nil)
	}
	for attempt := 0; attempt < 2; attempt++ {
		snapshot, stale, err := a.runQueryOnce(ctx, t, s, sqlText, limit, onFirstRow)
		// On a writable connection a lost response can follow a committed write.
		if !t.ReadOnly || !stale || attempt == 1 || ctx.Err() != nil {
			return snapshot, err
		}
	}
	return nil, core.NewError(core.ErrInternal, "mssql.run", "查询重试未完成", nil)
}

func (a *Adapter) runQueryOnce(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int, onFirstRow func()) (*core.ResultSnapshot, bool, error) {
	started := time.Now()
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, core.IsKind(err, core.ErrAddress), err
	}
	sawRows := false
	fail := func(stage string, err error, hasRows bool) (*core.ResultSnapshot, bool, error) {
		ce := classify(err, stage, s)
		stale := !hasRows && ce.Kind == core.ErrAddress
		if stale {
			discardPool(t, s, db)
		}
		return nil, stale, ce
	}
	queryCtx, cancelQuery := context.WithCancel(ctx)
	defer cancelQuery()
	messageCapture := newMSSQLMessageCapture()
	rows, err := db.QueryContext(queryCtx, sqlText, messageCapture.argument())
	if err != nil {
		return fail("mssql.run", err, false)
	}
	defer rows.Close()
	messageCapture.start(queryCtx)
	defer messageCapture.stop()
	permission := core.PermissionUnknown
	if t.ReadOnly {
		permission = core.PermissionReadOnly
	}
	snap := &core.ResultSnapshot{Target: t, SQL: sqlText, Permission: permission}
	var sets []core.ResultSet
	totalRead := 0
	byteCount := 0
	truncated := false
	rowLimited, byteLimited, fieldLimited := false, false, false
	tooManySets := false

	for {
		cols, err := rows.ColumnTypes()
		if err != nil {
			return fail("mssql.result", err, sawRows)
		}
		if len(cols) == 0 {
			if !rows.NextResultSet() {
				break
			}
			continue
		}
		columns := make([]core.Column, len(cols))
		typeNames := make([]string, len(cols))
		nameBytes := 0
		for i, c := range cols {
			typeNames[i] = strings.ToUpper(c.DatabaseTypeName())
			columns[i] = core.Column{Name: c.Name(), TypeName: typeNames[i]}
			nameBytes += len(c.Name())
		}
		if byteCount+nameBytes > core.TextQueryByteLimit {
			if len(sets) == 0 {
				return nil, false, core.NewError(core.ErrInvalid, "mssql.result", "结果列名总字节数超出文本查询快照预算", nil)
			}
			byteLimited, truncated = true, true
			break
		}
		byteCount += nameBytes
		set := core.ResultSet{Columns: columns}
		set.Rows = make([]core.Row, 0, min(limit, 256))
		raw := make([]any, len(cols))
		pointers := make([]any, len(cols))
		for i := range raw {
			pointers[i] = &raw[i]
		}
		setRowLimited, setByteLimited, setFieldLimited := false, false, false
		for rows.Next() {
			if len(set.Rows) >= limit {
				setRowLimited = true
				truncated = true
				break
			}
			if err := rows.Scan(pointers...); err != nil {
				return fail("mssql.scan", err, sawRows)
			}
			if !sawRows {
				sawRows = true
				if onFirstRow != nil {
					onFirstRow()
				}
			}
			row := make(core.Row, len(cols))
			rowBytes := 0
			rowFieldLimited := false
			for i := range raw {
				row[i] = formatCell(raw[i], typeNames[i])
				rowBytes += textCellBytes(row[i])
				rowFieldLimited = rowFieldLimited || textCellTruncated(raw[i], typeNames[i])
			}
			if byteCount+rowBytes > core.TextQueryByteLimit {
				setByteLimited = true
				truncated = true
				break
			}
			byteCount += rowBytes
			if rowFieldLimited {
				setFieldLimited = true
				truncated = true
			}
			set.Rows = append(set.Rows, row)
			set.ReadRows++
		}
		budgetStopped := setByteLimited
		if budgetStopped {
			cancelQuery()
		}
		if err := ctx.Err(); err != nil {
			return fail("mssql.rows", err, sawRows)
		}
		if err := rows.Err(); err != nil && !(budgetStopped && isContextInterruption(err)) {
			return fail("mssql.rows", err, sawRows)
		}
		if err := ctx.Err(); err != nil {
			return fail("mssql.rows", err, sawRows)
		}
		set.Truncated = setRowLimited || setByteLimited || setFieldLimited
		var setNotices []string
		if setRowLimited {
			setNotices = append(setNotices, fmt.Sprintf("文本查询已达行数上限（%d 行），保留快照预算 %d/%d 字节", limit, byteCount, core.TextQueryByteLimit))
		}
		if setByteLimited {
			setNotices = append(setNotices, fmt.Sprintf("文本查询达到快照总字节上限（%d 字节），已保留 %d 行、%d 字节；超限行已由驱动解码但未保留", core.TextQueryByteLimit, set.ReadRows, byteCount))
		}
		if setFieldLimited {
			setNotices = append(setNotices, fmt.Sprintf("二进制字段超过 %d 字节，已显示十六进制前缀", maxPreviewBytes))
		}
		set.Notice = strings.Join(setNotices, "；")
		sets = append(sets, set)
		totalRead += set.ReadRows
		rowLimited = rowLimited || setRowLimited
		byteLimited = byteLimited || setByteLimited
		fieldLimited = fieldLimited || setFieldLimited
		if budgetStopped {
			break
		}
		if !rows.NextResultSet() {
			if err := rows.Err(); err != nil {
				return fail("mssql.rows", err, sawRows)
			}
			break
		}
		if len(sets) >= maxResultSets {
			tooManySets, truncated = true, true
			break
		}
	}
	if len(sets) > 0 {
		snap.Columns = sets[0].Columns
		snap.Rows = sets[0].Rows
		snap.ReadRows = sets[0].ReadRows
		if len(sets) > 1 {
			snap.AdditionalSets = sets[1:]
		}
	}
	snap.Truncated = truncated
	var notices []string
	if rowLimited {
		notices = append(notices, fmt.Sprintf("文本查询已达行数上限（%d 行），保留快照预算 %d/%d 字节", limit, byteCount, core.TextQueryByteLimit))
	}
	if byteLimited {
		notices = append(notices, fmt.Sprintf("文本查询达到快照总字节上限（%d 字节），已保留 %d 行、%d 字节；超限行已由驱动解码但未保留", core.TextQueryByteLimit, totalRead, byteCount))
	}
	if fieldLimited {
		notices = append(notices, fmt.Sprintf("二进制字段超过 %d 字节，已显示十六进制前缀", maxPreviewBytes))
	}
	if tooManySets {
		notices = append(notices, fmt.Sprintf("结果集数量超过上限（%d 个），后续结果集未读取", maxResultSets))
	}
	if truncated {
		notices = append(notices, "导出仅包含已保留的数据")
	}
	snap.Notice = strings.Join(notices, "；")
	snap.Messages = sanitizeServerMessages(messageCapture.finish(), s)
	snap.Elapsed = time.Since(started)
	snap.CompletedAt = time.Now()
	return snap, false, nil
}

// Explain 使用独占 *sql.Conn 执行 SHOWPLAN_TEXT，并在独立超时内确认会话恢复。
func (a *Adapter) Explain(ctx context.Context, t core.Target, s core.Secrets, sqlText string) (*core.ResultSnapshot, error) {
	if err := sqltext.ValidateReadOnly(sqlText); err != nil {
		return nil, core.NewError(core.ErrPermission, "mssql.explain", err.Error(), nil)
	}
	started := time.Now()
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, classify(err, "mssql.explain", s)
	}
	reusable := false
	defer func() {
		if reusable {
			_ = conn.Close()
			return
		}
		discardPlanConn(conn)
	}()
	if _, err := conn.ExecContext(ctx, "SET SHOWPLAN_TEXT ON"); err != nil {
		return nil, classify(err, "mssql.explain", s)
	}

	queryCtx, cancelQuery := context.WithCancel(ctx)
	defer cancelQuery()
	snap := &core.ResultSnapshot{Target: t, SQL: sqlText, Permission: core.PermissionReadOnly,
		Columns: []core.Column{{Name: "执行计划", TypeName: "NVARCHAR"}}}
	var executionErr *core.Error
	suspectConnection := false
	retainedBytes := 0
	rowLimited, byteLimited := false, false
	rows, err := conn.QueryContext(queryCtx, sqlText)
	if err != nil {
		executionErr = classify(err, "mssql.explain", s)
		suspectConnection = core.IsKind(executionErr, core.ErrAddress) || core.IsKind(executionErr, core.ErrTLS)
	} else {
		for rows.Next() {
			if len(snap.Rows) >= maxPlanRows {
				rowLimited = true
				snap.Truncated = true
				break
			}
			var line string
			if err := rows.Scan(&line); err != nil {
				executionErr = classify(err, "mssql.explain.scan", s)
				break
			}
			remaining := maxPlanBytes - retainedBytes
			if len(line) > remaining {
				line = truncateUTF8(line, remaining)
				byteLimited = true
				snap.Truncated = true
				if line == "" {
					break
				}
			}
			snap.Rows = append(snap.Rows, core.Row{{Value: line, Text: line}})
			retainedBytes += len(line)
			if byteLimited {
				break
			}
		}
		streamErr := rows.Err()
		if streamErr != nil && executionErr == nil {
			executionErr = classify(streamErr, "mssql.explain.rows", s)
		}
		if streamErr != nil && !isContextInterruption(streamErr) {
			suspectConnection = true
		}
		cancelQuery()
		closeErr := rows.Close()
		if closeErr != nil && executionErr == nil && !(snap.Truncated && isContextInterruption(closeErr)) {
			executionErr = classify(closeErr, "mssql.explain.rows", s)
		}
		if closeErr != nil && !isContextInterruption(closeErr) {
			suspectConnection = true
		}
		if streamErr == nil {
			streamErr = rows.Err()
			if streamErr != nil && executionErr == nil && !(snap.Truncated && isContextInterruption(streamErr)) {
				executionErr = classify(streamErr, "mssql.explain.rows", s)
			}
			if streamErr != nil && !isContextInterruption(streamErr) {
				suspectConnection = true
			}
		}
	}
	cancelQuery()

	cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), planCleanupTimeout)
	_, cleanupErr := conn.ExecContext(cleanupCtx, "SET SHOWPLAN_TEXT OFF")
	cancelCleanup()
	if cleanupErr != nil {
		cleanupFailure := classify(cleanupErr, "mssql.explain.cleanup", s)
		if executionErr != nil {
			return nil, core.NewError(executionErr.Kind, executionErr.Op,
				executionErr.Message+"；"+cleanupFailure.Message, errors.Join(executionErr, cleanupFailure))
		}
		return nil, cleanupFailure
	}
	reusable = !suspectConnection
	if executionErr != nil {
		return nil, executionErr
	}
	if err := ctx.Err(); err != nil {
		return nil, classify(err, "mssql.explain", s)
	}
	snap.ReadRows = len(snap.Rows)
	if byteLimited {
		snap.Notice = fmt.Sprintf("执行计划文本触发字节保留上限（%d 字节），实际保留 %d 字节、%d 行", maxPlanBytes, retainedBytes, snap.ReadRows)
	} else if rowLimited {
		snap.Notice = fmt.Sprintf("执行计划已达行数上限（%d 行），保留文本 %d 字节", maxPlanRows, retainedBytes)
	}
	snap.Elapsed = time.Since(started)
	snap.CompletedAt = time.Now()
	return snap, nil
}

func discardPlanConn(conn *sql.Conn) {
	_ = conn.Raw(func(raw any) error {
		if closer, ok := raw.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
		return driver.ErrBadConn
	})
	_ = conn.Close()
}

func isContextInterruption(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func truncateUTF8(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(text) <= limit {
		return text
	}
	truncated := text[:limit]
	for !utf8.ValidString(truncated) && len(truncated) > 0 {
		truncated = truncated[:len(truncated)-1]
	}
	return truncated
}

// formatCell 把驱动返回值转换为界面可读文本与原生值。
func formatCell(v any, typeName string) core.Cell {
	if v == nil {
		return core.Cell{Value: nil}
	}
	switch value := v.(type) {
	case time.Time:
		layout := "2006-01-02 15:04:05.999999999"
		switch typeName {
		case "DATETIMEOFFSET":
			layout = time.RFC3339Nano
		case "DATE":
			layout = "2006-01-02"
		case "TIME":
			layout = "15:04:05.999999999"
		}
		return core.Cell{Value: value, Text: value.Format(layout)}
	case bool:
		if value {
			return core.Cell{Value: true, Text: "true"}
		}
		return core.Cell{Value: false, Text: "false"}
	case []byte:
		return formatBytes(value, typeName)
	case string:
		return core.Cell{Value: value, Text: value}
	case int64:
		return core.Cell{Value: value, Text: fmt.Sprintf("%d", value)}
	case float64:
		return core.Cell{Value: value, Text: formatFloat(value)}
	}
	text := fmt.Sprint(v)
	return core.Cell{Value: v, Text: text}
}

func formatBytes(b []byte, typeName string) core.Cell {
	switch typeName {
	case "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY":
		if isASCIINumber(b) {
			text := string(b)
			return core.Cell{Value: text, Text: text}
		}
	case "UNIQUEIDENTIFIER":
		if len(b) == 16 {
			text := guidString(b)
			return core.Cell{Value: text, Text: text}
		}
		return core.Cell{Value: string(b), Text: string(b)}
	case "BINARY", "VARBINARY", "IMAGE", "TIMESTAMP", "ROWVERSION":
		return binaryCell(b)
	}
	// 其余类型按 UTF-8 文本展示；无法按文本解码的字节安全降级为 hex。
	if !utf8.Valid(b) {
		return binaryCell(b)
	}
	text := string(b)
	return core.Cell{Value: text, Text: text}
}

func binaryCell(b []byte) core.Cell {
	retained := b
	if len(b) > maxPreviewBytes {
		retained = append([]byte(nil), b[:binaryPreviewBytes]...)
	}
	return core.Cell{Value: retained, Text: hexPreview(b)}
}

func textCellBytes(cell core.Cell) int {
	total := len(cell.Text)
	if raw, ok := cell.Value.([]byte); ok {
		total += len(raw)
	}
	return total
}

func textCellTruncated(value any, typeName string) bool {
	raw, ok := value.([]byte)
	if !ok || len(raw) <= maxPreviewBytes {
		return false
	}
	switch typeName {
	case "BINARY", "VARBINARY", "IMAGE", "TIMESTAMP", "ROWVERSION":
		return true
	default:
		return !utf8.Valid(raw)
	}
}

func isASCIINumber(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '+' {
			continue
		}
		return false
	}
	return true
}

// guidString 按 SQL Server 混合端序把 16 字节格式化为标准 GUID。
func guidString(b []byte) string {
	return fmt.Sprintf("%02X%02X%02X%02X-%02X%02X-%02X%02X-%02X%02X-%02X%02X%02X%02X%02X%02X",
		b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6],
		b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15])
}

// hexPreview 输出 0x 前缀十六进制；超长时截断并附总字节数。
func hexPreview(b []byte) string {
	if len(b) <= maxPreviewBytes {
		return "0x" + strings.ToUpper(hex.EncodeToString(b))
	}
	return fmt.Sprintf("0x%s…（%d 字节）", strings.ToUpper(hex.EncodeToString(b[:binaryPreviewBytes])), len(b))
}

func formatFloat(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%g", v)
}
