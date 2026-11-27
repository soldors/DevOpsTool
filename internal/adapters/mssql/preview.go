package mssql

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const previewPermissionQuery = `SELECT o.object_id, o.type, HAS_PERMS_BY_NAME(@qualified, 'OBJECT', 'SELECT')
FROM %s.sys.objects o
JOIN %s.sys.schemas s ON s.schema_id = o.schema_id
WHERE o.is_ms_shipped = 0 AND s.name = @schema AND o.name = @relation AND (@oid = 0 OR o.object_id = @oid)`

// RunQuery 不开放 SQL Server 任意文本执行；对象数据只通过 RunObjectPreview 读取。
func (a *Adapter) RunQuery(context.Context, core.Target, core.Secrets, string, int) (*core.ResultSnapshot, error) {
	return nil, core.NewError(core.ErrInvalid, "mssql.run", "SQL Server 通用文本执行未开放，请使用受限对象预览", nil)
}

// RunObjectPreview 校验目录身份与实际 SELECT 权限，再执行固定对象查询。
func (a *Adapter) RunObjectPreview(ctx context.Context, target core.Target, secrets core.Secrets, req browse.ObjectPreviewRequest) (*core.ResultSnapshot, error) {
	ref, limit, err := validateObjectPreview(target, req)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	db, err := a.open(ctx, target, secrets)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetConnMaxIdleTime(0)

	qualified := quoteIdent(ref.Database) + "." + quoteIdent(ref.Schema) + "." + quoteIdent(ref.Relation)
	ident := quoteIdent(ref.Database)
	permissionQuery := fmt.Sprintf(previewPermissionQuery, ident, ident)
	var objectID int64
	var objectType string
	var allowed bool
	err = db.QueryRowContext(ctx, permissionQuery,
		sql.Named("qualified", qualified), sql.Named("schema", ref.Schema),
		sql.Named("relation", ref.Relation), sql.Named("oid", int64(ref.OID))).Scan(&objectID, &objectType, &allowed)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, core.NewError(core.ErrPermission, "mssql.preview", "对象不存在或当前账号不可见", nil)
		}
		return nil, classify(err, "mssql.preview.authorize", secrets)
	}
	actualKind := browse.ObjectTable
	switch objectType {
	case "U":
	case "V":
		actualKind = browse.ObjectView
	default:
		return nil, core.NewError(core.ErrInvalid, "mssql.preview", "对象不是可预览的表或视图", nil)
	}
	if ref.Kind != actualKind || ref.OID != 0 && uint32(objectID) != ref.OID {
		return nil, core.NewError(core.ErrInvalid, "mssql.preview", "对象身份与授权目录不一致", nil)
	}
	// ApplicationIntent=ReadOnly 只是意图；实际权限由上面的服务器权限检查与 SELECT 共同决定。
	if !allowed {
		return nil, core.NewError(core.ErrPermission, "mssql.preview", "当前账号没有对象 SELECT 权限", nil)
	}

	query := "SELECT TOP (" + strconv.Itoa(limit+1) + ") * FROM " + qualified
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, classify(err, "mssql.preview", secrets)
	}
	defer rows.Close()
	return buildObjectPreviewSnapshot(ctx, rows, target, query, limit, started, secrets)
}

func validateObjectPreview(target core.Target, req browse.ObjectPreviewRequest) (browse.ObjectRef, int, error) {
	ref := req.Object
	if err := ref.Validate(); err != nil {
		return ref, 0, err
	}
	if target.Driver != core.DriverMSSQL || ref.Driver != core.DriverMSSQL {
		return ref, 0, core.NewError(core.ErrInvalid, "mssql.preview", "对象预览只支持 SQL Server", nil)
	}
	if ref.AssetID != target.AssetID {
		return ref, 0, core.NewError(core.ErrInvalid, "mssql.preview", "对象引用与执行目标不一致", nil)
	}
	if ref.Kind != browse.ObjectTable && ref.Kind != browse.ObjectView {
		return ref, 0, core.NewError(core.ErrInvalid, "mssql.preview", "只允许表或视图预览", nil)
	}
	database := target.Database
	if database == "" {
		database = "master"
	}
	if ref.Database != database {
		return ref, 0, core.NewError(core.ErrInvalid, "mssql.preview", "对象数据库与执行目标不一致", nil)
	}
	limit := req.Limit
	if limit == 0 {
		limit = 100
	}
	if limit < 0 || limit > core.PreviewRowLimit {
		return ref, 0, core.NewError(core.ErrInvalid, "mssql.preview", "预览行数超出允许范围", nil)
	}
	return ref, limit, nil
}

func buildObjectPreviewSnapshot(ctx context.Context, rows *sql.Rows, target core.Target, query string, limit int, started time.Time, secrets core.Secrets) (*core.ResultSnapshot, error) {
	columnTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, classify(err, "mssql.preview.columns", secrets)
	}
	columns := make([]core.Column, len(columnTypes))
	byteCount := 0
	for i, columnType := range columnTypes {
		typeName := strings.ToLower(columnType.DatabaseTypeName())
		if typeName == "" {
			typeName = "unknown"
		}
		columns[i] = core.Column{Name: columnType.Name(), TypeName: typeName}
		byteCount += len(columns[i].Name)
	}
	values := make([]any, len(columns))
	dest := make([]any, len(columns))
	for i := range dest {
		dest[i] = &values[i]
	}
	var result []core.Row
	truncated := false
	byteLimited := false
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, classify(err, "mssql.preview.fetch", secrets)
		}
		if len(result) >= limit {
			truncated = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, classify(err, "mssql.preview.fetch", secrets)
		}
		row := make(core.Row, len(values))
		rowBytes := 0
		for i, value := range values {
			row[i] = snapshotCell(value, columns[i].TypeName)
			rowBytes += len(row[i].Text)
			values[i] = nil
		}
		if byteCount+rowBytes > core.PreviewByteLimit {
			truncated, byteLimited = true, true
			break
		}
		byteCount += rowBytes
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.preview.fetch", secrets)
	}
	snapshot := &core.ResultSnapshot{
		Target: target, Permission: core.PermissionReadOnly, SQL: query,
		Columns: columns, Rows: result, ReadRows: len(result), Truncated: truncated,
		Elapsed: time.Since(started), CompletedAt: time.Now(),
	}
	if byteLimited {
		snapshot.Notice = "结果达到预览字节上限（1 MiB），已停止读取；导出仅包含已读取的数据"
	} else if truncated {
		snapshot.Notice = "结果超出预览上限，已显示前 " + strconv.Itoa(limit) + " 行；导出仅包含已读取的数据"
	}
	return snapshot, nil
}

func snapshotCell(value any, typeName string) core.Cell {
	if value == nil {
		return core.Cell{}
	}
	switch typeName {
	case "decimal", "numeric", "money", "smallmoney":
		if raw, ok := value.([]byte); ok {
			text := string(raw)
			return core.Cell{Value: text, Text: text}
		}
	}
	switch v := value.(type) {
	case time.Time:
		layout := time.RFC3339Nano
		switch typeName {
		case "datetime2", "datetime", "smalldatetime":
			layout = "2006-01-02 15:04:05.999999999"
		case "date":
			layout = "2006-01-02"
		case "time":
			layout = "15:04:05.999999999"
		}
		return core.Cell{Value: v, Text: v.Format(layout)}
	case []byte:
		text := "0x" + hex.EncodeToString(v)
		return core.Cell{Value: v, Text: text}
	case string:
		return core.Cell{Value: v, Text: v}
	case int64:
		return core.Cell{Value: v, Text: strconv.FormatInt(v, 10)}
	case int32:
		return core.Cell{Value: int64(v), Text: strconv.FormatInt(int64(v), 10)}
	case int:
		return core.Cell{Value: int64(v), Text: strconv.Itoa(v)}
	case bool:
		return core.Cell{Value: v, Text: strconv.FormatBool(v)}
	case float64:
		return core.Cell{Value: v, Text: strconv.FormatFloat(v, 'g', -1, 64)}
	case float32:
		return core.Cell{Value: float64(v), Text: strconv.FormatFloat(float64(v), 'g', -1, 32)}
	default:
		text := fmt.Sprint(v)
		return core.Cell{Value: v, Text: text}
	}
}

var (
	_ core.QueryRunner           = (*Adapter)(nil)
	_ browse.ObjectPreviewRunner = (*Adapter)(nil)
)
