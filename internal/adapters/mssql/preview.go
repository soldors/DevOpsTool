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

const previewColumnsQuery = `SELECT c.name, ty.name, c.max_length, c.column_id
FROM %s.sys.columns c
JOIN %s.sys.types ty ON ty.user_type_id = c.user_type_id
WHERE c.object_id = @objectID ORDER BY c.column_id`

const previewLargeFieldThreshold = 16 * 1024

type previewColumn struct {
	Name, TypeName string
	MaxLength      int64
	ID             int64
}

type previewFieldBudget struct {
	Index int
	Limit int
	Kind  string
}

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
	switch strings.TrimSpace(objectType) {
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

	metadata, err := readPreviewColumns(ctx, db, ident, objectID, secrets)
	if err != nil {
		return nil, err
	}
	projection, budgets := buildObjectPreviewProjection(metadata)
	columns := make([]core.Column, len(metadata))
	for i := range metadata {
		columns[i] = core.Column{Name: metadata[i].Name, TypeName: strings.ToLower(metadata[i].TypeName)}
	}
	query := "SELECT TOP (" + strconv.Itoa(limit+1) + ") " + projection + " FROM " + qualified
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, classify(err, "mssql.preview", secrets)
	}
	defer rows.Close()
	return buildObjectPreviewSnapshot(ctx, rows, target, query, limit, started, secrets, columns, budgets)
}

func readPreviewColumns(ctx context.Context, db *sql.DB, ident string, objectID int64, secrets core.Secrets) ([]previewColumn, error) {
	query := fmt.Sprintf(previewColumnsQuery, ident, ident)
	rows, err := db.QueryContext(ctx, query, sql.Named("objectID", objectID))
	if err != nil {
		return nil, classify(err, "mssql.preview.columns", secrets)
	}
	defer rows.Close()
	var columns []previewColumn
	for rows.Next() {
		var column previewColumn
		if err := rows.Scan(&column.Name, &column.TypeName, &column.MaxLength, &column.ID); err != nil {
			return nil, classify(err, "mssql.preview.columns", secrets)
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.preview.columns", secrets)
	}
	if len(columns) == 0 {
		return nil, core.NewError(core.ErrPermission, "mssql.preview", "无法读取对象列元数据", nil)
	}
	return columns, nil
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

func buildObjectPreviewProjection(columns []previewColumn) (string, []previewFieldBudget) {
	headerBytes := 0
	ordinaryBytes := 0
	large := make([]int, 0)
	for i, column := range columns {
		headerBytes += len(column.Name)
		kind, _, unit := previewLargeField(column)
		if kind != "" {
			large = append(large, i)
			continue
		}
		if unit > 0 && column.MaxLength >= 0 {
			ordinaryBytes += int(column.MaxLength) * unit
			typeName := strings.ToLower(column.TypeName)
			if typeName == "varbinary" || typeName == "binary" || typeName == "image" {
				ordinaryBytes += int(column.MaxLength) + 2
			}
		} else if strings.EqualFold(column.TypeName, "xml") || column.MaxLength < 0 {
			ordinaryBytes += core.PreviewByteLimit
		} else {
			ordinaryBytes += 40
		}
	}
	available := core.PreviewByteLimit - headerBytes - ordinaryBytes
	if available < 0 {
		available = 0
	}
	budgets := make([]previewFieldBudget, 0, len(large))
	limits := make(map[int]int, len(large))
	for _, index := range large {
		kind, weight, _ := previewLargeField(columns[index])
		share := available / len(large)
		limit := share / weight
		if kind == "binary" {
			limit = max(0, (share-2)/2)
		}
		limits[index] = limit
		budgets = append(budgets, previewFieldBudget{Index: index, Limit: limit, Kind: kind})
	}
	parts := make([]string, 0, len(columns))
	flags := make([]string, 0, len(budgets))
	for i, column := range columns {
		limit, ok := limits[i]
		if !ok {
			parts = append(parts, quoteIdent(column.Name))
			continue
		}
		kind, _, _ := previewLargeField(column)
		value := quoteIdent(column.Name)
		var projected, raw string
		switch kind {
		case "utf16":
			prefix := "LEFT(CONVERT(nvarchar(max), " + value + "), "
			projected = "CONVERT(nvarchar(max), " + prefix + strconv.Itoa(limit) + "))"
			raw = "DATALENGTH(" + prefix + strconv.Itoa(limit+1) + ")) > DATALENGTH(" + prefix + strconv.Itoa(limit) + "))"
		case "bytes":
			prefix := "LEFT(CONVERT(varchar(max), " + value + "), "
			projected = "CONVERT(varchar(max), " + prefix + strconv.Itoa(limit) + "))"
			raw = "DATALENGTH(" + prefix + strconv.Itoa(limit+1) + ")) > DATALENGTH(" + prefix + strconv.Itoa(limit) + "))"
		case "binary":
			projected = "CONVERT(varbinary(max), LEFT(CONVERT(varbinary(max), " + value + "), " + strconv.Itoa(limit) + "))"
			raw = "DATALENGTH(" + value + ") > " + strconv.Itoa(limit)
		}
		parts = append(parts, projected+" AS "+quoteIdent(column.Name))
		flags = append(flags, "CASE WHEN "+raw+" THEN 1 ELSE 0 END AS "+quoteIdent(fmt.Sprintf("__opstool_trunc_%d", i)))
	}
	return strings.Join(append(parts, flags...), ", "), budgets
}

func previewLargeField(column previewColumn) (kind string, weight, unit int) {
	typeName := strings.ToLower(column.TypeName)
	switch typeName {
	case "nvarchar", "nchar", "ntext", "xml":
		unit = 2
		weight = 4
		kind = "utf16"
	case "varchar", "char", "text":
		unit = 1
		weight = 4
		kind = "bytes"
	case "varbinary", "binary", "image":
		unit = 1
		weight = 2
		kind = "binary"
	default:
		return "", 0, 0
	}
	if column.MaxLength < 0 || int64(unit)*column.MaxLength > previewLargeFieldThreshold {
		return kind, weight, unit
	}
	return "", 0, unit
}

func buildObjectPreviewSnapshot(ctx context.Context, rows *sql.Rows, target core.Target, query string, limit int, started time.Time, secrets core.Secrets, columns []core.Column, budgets []previewFieldBudget) (*core.ResultSnapshot, error) {
	columnTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, classify(err, "mssql.preview.columns", secrets)
	}
	if len(columnTypes) != len(columns)+len(budgets) {
		return nil, core.NewError(core.ErrInternal, "mssql.preview.fetch", "预览投影列数与元数据不一致", nil)
	}
	byteCount := 0
	for _, column := range columns {
		byteCount += len(column.Name)
	}
	values := make([]any, len(columnTypes))
	dest := make([]any, len(columnTypes))
	for i := range dest {
		dest[i] = &values[i]
	}
	var result []core.Row
	truncated, byteLimited, rowLimited, fieldTruncated := false, false, false, false
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, classify(err, "mssql.preview.fetch", secrets)
		}
		if len(result) >= limit {
			rowLimited = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, classify(err, "mssql.preview.fetch", secrets)
		}
		row := make(core.Row, len(columns))
		rowBytes := 0
		for i := range columns {
			row[i] = snapshotCell(values[i], columns[i].TypeName)
			rowBytes += len(row[i].Text)
		}
		rowTruncated := false
		for i := range budgets {
			if previewTruncatedFlag(values[len(columns)+i]) {
				rowTruncated = true
			}
		}
		for i := range values {
			values[i] = nil
		}
		if byteCount+rowBytes > core.PreviewByteLimit {
			byteLimited = true
			fieldTruncated = fieldTruncated || rowTruncated
			break
		}
		byteCount += rowBytes
		fieldTruncated = fieldTruncated || rowTruncated
		result = append(result, row)
	}
	if err := ctx.Err(); err != nil {
		return nil, classify(err, "mssql.preview.fetch", secrets)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.preview.fetch", secrets)
	}
	truncated = byteLimited || rowLimited || fieldTruncated
	snapshot := &core.ResultSnapshot{
		Target: target, Permission: core.PermissionReadOnly, SQL: query,
		Columns: columns, Rows: result, ReadRows: len(result), Truncated: truncated,
		Elapsed: time.Since(started), CompletedAt: time.Now(),
	}
	var notices []string
	if len(budgets) > 0 {
		notices = append(notices, "大字段服务端读取预算："+previewBudgetNotice(columns, budgets)+"；快照预算 1 MiB")
	}
	if byteLimited {
		notices = append(notices, "结果达到快照字节上限（1 MiB），已停止读取")
	}
	if fieldTruncated {
		notices = append(notices, "检测到字段截断（达到服务端读取预算），已显示投影前缀")
	}
	if rowLimited {
		notices = append(notices, "结果超出预览上限，已显示前 "+strconv.Itoa(limit)+" 行")
	}
	if truncated {
		notices = append(notices, "导出仅包含已读取的数据")
	}
	snapshot.Notice = strings.Join(notices, "；")
	return snapshot, nil
}

func previewTruncatedFlag(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case int64:
		return v != 0
	case int:
		return v != 0
	case []byte:
		return len(v) > 0 && v[0] != 0
	default:
		return false
	}
}

func previewBudgetNotice(columns []core.Column, budgets []previewFieldBudget) string {
	parts := make([]string, len(budgets))
	for i, budget := range budgets {
		name := columns[budget.Index].Name
		switch budget.Kind {
		case "utf16":
			parts[i] = name + "≤" + strconv.Itoa(budget.Limit) + " 字符"
		case "bytes":
			parts[i] = name + "≤" + strconv.Itoa(budget.Limit) + " 字符（UTF-8 文本≤" + strconv.Itoa(budget.Limit*4) + " 字节）"
		case "binary":
			parts[i] = name + "≤" + strconv.Itoa(budget.Limit) + " 原始字节（hex 文本≤" + strconv.Itoa(budget.Limit*2+2) + "）"
		}
	}
	return strings.Join(parts, "，")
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
