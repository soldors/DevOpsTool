package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/schemacmp"
)

// schemaObjectTypes 列出参与结构快照的对象类型（表 + 可选视图）。
// 返回不带括号的列表：模板已写成 `IN (@objtypes)`，再包一层括号会被 T-SQL 判为语法错误。
func schemaObjectTypes(includeViews bool) string {
	if includeViews {
		return "'U','V'"
	}
	return "'U'"
}

// schemaObjectName 生成 HAS_PERMS_BY_NAME 使用的三段名表达式。
func schemaObjectName(schemaAlias, objectAlias string) string {
	return "QUOTENAME(DB_NAME()) + N'.' + QUOTENAME(" + schemaAlias + ".name) + N'.' + QUOTENAME(" + objectAlias + ".name)"
}

func schemaObjectAccess(schemaAlias, objectAlias string) string {
	name := schemaObjectName(schemaAlias, objectAlias)
	return `(HAS_PERMS_BY_NAME(` + name + `, 'OBJECT', 'SELECT') = 1 OR EXISTS (
		SELECT 1 FROM sys.columns cc
		WHERE cc.object_id = ` + objectAlias + `.object_id
		  AND HAS_PERMS_BY_NAME(` + name + `, 'OBJECT', 'SELECT', cc.name, 'COLUMN') = 1))`
}

const schemaProvenanceSQL = `
SELECT CAST(ISNULL(SERVERPROPERTY('ProductVersion'), N'') AS nvarchar(128)),
       ISNULL(DB_NAME(), N''),
       CAST(ISNULL(DATABASEPROPERTYEX(DB_NAME(), 'Collation'), ISNULL(CAST(SERVERPROPERTY('Collation') AS nvarchar(128)), N'')) AS nvarchar(128)),
       CASE WHEN HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', 'CONTROL') = 1 THEN 1 ELSE 0 END,
       CASE WHEN EXISTS (SELECT 1 FROM sys.databases d WHERE d.name = DB_NAME() AND d.snapshot_isolation_state = 1) THEN 1 ELSE 0 END,
       (SELECT COUNT(*) FROM sys.schemas s WHERE s.name = @schema)`

var schemaRelationsSQL = `
SELECT o.name, o.type,
       CASE WHEN HAS_PERMS_BY_NAME(` + schemaObjectName("s", "o") + `, 'OBJECT', 'SELECT') = 1 THEN 1 ELSE 0 END,
       (SELECT COUNT(*) FROM sys.objects t2 JOIN sys.schemas s2 ON s2.schema_id = t2.schema_id
         WHERE s2.name = @schema AND t2.type IN (@objtypes)) AS visible_count,
       (SELECT COUNT(*) FROM sys.objects t3 JOIN sys.schemas s3 ON s3.schema_id = t3.schema_id
         WHERE s3.name = @schema AND t3.type IN (@objtypes) AND ` + schemaObjectAccess("s3", "t3") + `) AS accessible_count,
       CASE WHEN ` + schemaObjectAccess("s", "o") + ` THEN 1 ELSE 0 END AS any_select
FROM sys.objects o
JOIN sys.schemas s ON s.schema_id = o.schema_id
WHERE s.name = @schema AND o.type IN (@objtypes)
ORDER BY o.name, o.object_id`

var schemaColumnsSQL = `
SELECT o.name, c.column_id, c.name, t.name,
       CAST(c.max_length AS int), CAST(c.precision AS int), CAST(c.scale AS int),
       CAST(c.is_nullable AS bit), CAST(ISNULL(c.collation_name, N'') AS nvarchar(128)),
       CAST(ISNULL(dc.definition, N'') AS nvarchar(4000)),
       CASE WHEN DATALENGTH(ISNULL(dc.definition, N'')) > 8000 THEN 1 ELSE 0 END,
       CONVERT(nvarchar(40), CAST(ISNULL(ic.seed_value, 0) AS decimal(38, 0))),
       CONVERT(nvarchar(40), CAST(ISNULL(ic.increment_value, 0) AS decimal(38, 0))),
       CAST(ISNULL(cc.definition, N'') AS nvarchar(4000)),
       CASE WHEN DATALENGTH(ISNULL(cc.definition, N'')) > 8000 THEN 1 ELSE 0 END,
       CAST(c.is_computed AS bit), CAST(ISNULL(cc.is_persisted, 0) AS bit),
       CASE WHEN HAS_PERMS_BY_NAME(` + schemaObjectName("s", "o") + `, 'OBJECT', 'SELECT', c.name, 'COLUMN') = 1 THEN 1 ELSE 0 END
FROM sys.columns c
JOIN sys.objects o ON o.object_id = c.object_id
JOIN sys.schemas s ON s.schema_id = o.schema_id
JOIN sys.types t ON t.user_type_id = c.user_type_id
LEFT JOIN sys.default_constraints dc ON dc.parent_object_id = c.object_id AND dc.parent_column_id = c.column_id
LEFT JOIN sys.identity_columns ic ON ic.object_id = c.object_id AND ic.column_id = c.column_id
LEFT JOIN sys.computed_columns cc ON cc.object_id = c.object_id AND cc.column_id = c.column_id
WHERE s.name = @schema AND o.type IN (@objtypes) AND ` + schemaObjectAccess("s", "o") + `
ORDER BY o.name, c.column_id`

var schemaIndexesSQL = `
SELECT o.name, i.name, CAST(i.index_id AS int), i.type_desc,
       CAST(i.is_unique AS bit), CAST(i.is_primary_key AS bit),
       CAST(ISNULL(i.filter_definition, N'') AS nvarchar(4000)),
       CASE WHEN DATALENGTH(ISNULL(i.filter_definition, N'')) > 8000 THEN 1 ELSE 0 END,
       CAST(i.is_disabled AS bit), CAST(i.is_unique_constraint AS bit),
       CAST(ISNULL(ic.key_ordinal, 0) AS int), CAST(ISNULL(ic.is_descending_key, 0) AS bit),
       CAST(ISNULL(ic.is_included_column, 0) AS bit), CAST(ISNULL(c.name, N'') AS nvarchar(256)),
       CAST(ISNULL(ic.partition_ordinal, 0) AS int)
FROM sys.indexes i
JOIN sys.objects o ON o.object_id = i.object_id
JOIN sys.schemas s ON s.schema_id = o.schema_id
LEFT JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id
LEFT JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
WHERE s.name = @schema AND o.type IN (@objtypes) AND i.name IS NOT NULL AND ` + schemaObjectAccess("s", "o") + `
ORDER BY o.name, i.index_id, ISNULL(ic.key_ordinal, 0), ISNULL(ic.index_column_id, 0)`

// schemaConstraintsSQL 一次取回主键/唯一键/外键/检查约束（默认值随列读取）。
var schemaConstraintsSQL = `
SELECT 'K', o.name, k.name, CASE WHEN k.type = 'PK' THEN 'P' ELSE 'U' END,
       CAST(N'' AS nvarchar(4000)), CAST(ic.key_ordinal AS int), CAST(c.name AS nvarchar(256)),
       CAST(N'' AS nvarchar(128)), CAST(N'' AS nvarchar(128)), CAST(N'' AS nvarchar(256)),
       CAST(N'' AS nvarchar(60)), CAST(N'' AS nvarchar(60)), CAST(N'' AS nvarchar(60)), CAST(0 AS bit)
FROM sys.key_constraints k
JOIN sys.objects o ON o.object_id = k.parent_object_id
JOIN sys.schemas s ON s.schema_id = o.schema_id
JOIN sys.index_columns ic ON ic.object_id = k.parent_object_id AND ic.index_id = k.unique_index_id
JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
WHERE s.name = @schema AND o.type IN (@objtypes) AND ` + schemaObjectAccess("s", "o") + `
UNION ALL
SELECT 'F', o.name, f.name, 'F', CAST(N'' AS nvarchar(4000)),
       CAST(fk.constraint_column_id AS int), CAST(c.name AS nvarchar(256)),
       CAST(rs.name AS nvarchar(128)), CAST(rt.name AS nvarchar(128)), CAST(rc.name AS nvarchar(256)),
       CAST(f.delete_referential_action_desc AS nvarchar(60)), CAST(f.update_referential_action_desc AS nvarchar(60)),
       CAST(CONCAT(CASE WHEN f.is_disabled = 1 THEN N'DISABLED' WHEN f.is_not_trusted = 1 THEN N'NOT TRUSTED' ELSE N'' END,
                   CASE WHEN f.is_not_for_replication = 1 THEN N'|NOT FOR REPLICATION' ELSE N'' END) AS nvarchar(60)), CAST(0 AS bit)
FROM sys.foreign_keys f
JOIN sys.objects o ON o.object_id = f.parent_object_id
JOIN sys.schemas s ON s.schema_id = o.schema_id
JOIN sys.foreign_key_columns fk ON fk.constraint_object_id = f.object_id
JOIN sys.columns c ON c.object_id = fk.parent_object_id AND c.column_id = fk.parent_column_id
JOIN sys.tables rt ON rt.object_id = f.referenced_object_id
JOIN sys.schemas rs ON rs.schema_id = rt.schema_id
JOIN sys.columns rc ON rc.object_id = fk.referenced_object_id AND rc.column_id = fk.referenced_column_id
WHERE s.name = @schema AND o.type IN (@objtypes) AND ` + schemaObjectAccess("s", "o") + `
UNION ALL
SELECT 'C', o.name, ck.name, 'C', CAST(ck.definition AS nvarchar(4000)), 0, CAST(N'' AS nvarchar(256)),
       CAST(N'' AS nvarchar(128)), CAST(N'' AS nvarchar(128)), CAST(N'' AS nvarchar(256)),
       CAST(N'' AS nvarchar(60)), CAST(N'' AS nvarchar(60)),
       CAST(CONCAT(CASE WHEN ck.is_disabled = 1 THEN N'DISABLED' WHEN ck.is_not_trusted = 1 THEN N'NOT TRUSTED' ELSE N'ENFORCED' END,
                   CASE WHEN ck.is_not_for_replication = 1 THEN N'|NOT FOR REPLICATION' ELSE N'' END) AS nvarchar(60)),
       CAST(CASE WHEN DATALENGTH(ck.definition) > 8000 THEN 1 ELSE 0 END AS bit)
FROM sys.check_constraints ck
JOIN sys.objects o ON o.object_id = ck.parent_object_id
JOIN sys.schemas s ON s.schema_id = o.schema_id
WHERE s.name = @schema AND o.type IN (@objtypes) AND ` + schemaObjectAccess("s", "o") + `
ORDER BY 1, 2, 3, 6`

// schemaProvider 实现 schemacmp.Provider（SQL Server 目录）。
type schemaProvider struct{ adapter *Adapter }

// SchemaProvider 返回可传给 schemacmp.Capture 的 SQL Server 目录 provider。
func (a *Adapter) SchemaProvider() schemacmp.Provider { return schemaProvider{adapter: a} }

// CaptureSchemaSnapshot 从冻结目标与显式 schema 读取结构快照（只读目录访问）。
func (a *Adapter) CaptureSchemaSnapshot(ctx context.Context, req schemacmp.CaptureRequest) (*schemacmp.Snapshot, error) {
	return schemacmp.Capture(ctx, a.SchemaProvider(), req)
}

func (p schemaProvider) Capture(ctx context.Context, req schemacmp.CaptureRequest, col *schemacmp.Collector) error {
	target := req.Target
	if target.Driver != core.DriverMSSQL {
		return core.NewError(core.ErrInvalid, "mssql.schemacmp", "目标驱动不是 SQL Server", nil)
	}
	db, err := open(ctx, target, req.Secrets)
	if err != nil {
		return err
	}
	defer db.Close()

	var productVersion, database, collation string
	var hasControl, allowSnapshot, schemaCount int
	if err := db.QueryRowContext(ctx, schemaProvenanceSQL, sql.Named("schema", req.Schema)).
		Scan(&productVersion, &database, &collation, &hasControl, &allowSnapshot, &schemaCount); err != nil {
		return classify(err, "mssql.schemacmp.provenance", req.Secrets)
	}
	if strings.TrimSpace(database) != strings.TrimSpace(target.Database) {
		return core.NewError(core.ErrState, "mssql.schemacmp",
			fmt.Sprintf("连接落在数据库 %q，与冻结目标 %q 不一致", database, target.Database), nil)
	}
	if schemaCount == 0 {
		return core.NewError(core.ErrNotFound, "mssql.schemacmp", fmt.Sprintf("数据库 %s 中没有可见的架构 %q", database, req.Schema), nil)
	}
	rule, ruleReason := identifierRule(collation)
	col.SetSource(schemacmp.SourceUpdate{
		EngineVersion:   strings.TrimSpace(productVersion),
		Database:        database,
		CatalogIdentity: "sys.* of " + database,
		IdentifierRule:  rule,
		Collation:       collation,
		Consistency:     consistencyLabel(allowSnapshot == 1),
	})
	col.Note(schemacmp.Coverage{Aspect: "identifier-collation", Status: schemacmp.CoverageComplete, Reason: ruleReason})

	// 全部目录读取放进一个显式事务：SNAPSHOT（若库启用）给出一致性视图，
	// 否则退化为 REPEATABLE READ，靠架构稳定性锁阻止并发 DDL 交叉进来。
	isolation := sql.LevelRepeatableRead
	if allowSnapshot == 1 {
		isolation = sql.LevelSnapshot
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: isolation})
	if err != nil {
		return classify(err, "mssql.schemacmp.begin", req.Secrets)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	queries := 1

	relations, visibleCount, accessibleCount, err := readSchemaRelations(ctx, tx, req)
	if err != nil {
		return err
	}
	queries++
	// sys.schemas 不按权限过滤（真库实测：无授权的架构行仍可见），「架构存在」不代表看得见对象。
	// 零可见且登录无数据库 CONTROL 时，无法区分「空架构」与「权限受限」，只能报权限错误而不是产出空快照。
	if len(relations) == 0 && visibleCount == 0 && hasControl == 0 {
		return core.NewError(core.ErrPermission, "mssql.schemacmp",
			fmt.Sprintf("架构 %q 在数据库 %s 下没有可见对象，且当前登录无数据库 CONTROL 权限：无法区分空架构与权限受限，未观测不等于不存在",
				req.Schema, database), nil)
	}
	columns, err := readSchemaColumns(ctx, tx, req)
	if err != nil {
		return err
	}
	queries++
	indexes, err := readSchemaIndexes(ctx, tx, req)
	if err != nil {
		return err
	}
	queries++
	constraints, err := readSchemaConstraints(ctx, tx, req)
	if err != nil {
		return err
	}
	queries++

	visible := len(relations)
	if accessibleCount != visibleCount {
		col.Note(schemacmp.Coverage{Aspect: "object-permissions", Status: schemacmp.CoverageLimited,
			Reason:  fmt.Sprintf("架构内可见 %d 个对象，其中 %d 个具备 SELECT 权限；其余对象的列/索引/约束不可观测", visibleCount, accessibleCount),
			Visible: accessibleCount, Total: visibleCount})
	}
	if hasControl != 1 {
		col.Scope(schemacmp.ScopeObservation{
			Enumeration: schemacmp.CoverageLimited, Total: visible, Visible: visible,
			Reason: "SQL Server 按元数据可见性过滤 sys.objects：缺少数据库 CONTROL/VIEW DEFINITION 权限时，" +
				"无权限对象不会出现在目录中，清单不能当作全库清单，未观测不等于不存在",
		})
		col.Note(schemacmp.Coverage{Aspect: schemacmp.AspectCatalogAccess, Status: schemacmp.CoverageLimited,
			Reason: "当前账号无数据库 CONTROL 权限，目录清单可能不完整", Visible: visible, Total: -1})
	} else {
		col.Scope(schemacmp.ScopeObservation{
			Enumeration: schemacmp.CoverageComplete, Total: visible, Visible: visible,
			Reason: "账号具备数据库 CONTROL 权限，架构内对象清单可证明完整",
		})
	}
	if allowSnapshot == 1 {
		col.Note(schemacmp.Coverage{Aspect: schemacmp.AspectConsistency, Status: schemacmp.CoverageComplete,
			Reason: "目录读取在同一 SNAPSHOT 隔离事务内完成，并发 DDL 不会拼入本快照"})
	} else {
		col.Note(schemacmp.Coverage{Aspect: schemacmp.AspectConsistency, Status: schemacmp.CoveragePartial,
			Reason: "库未启用 ALLOW_SNAPSHOT_ISOLATION：改用 REPEATABLE READ 事务，读取期间持有架构稳定性锁阻止并发 DDL，" +
				"但这不是目录一致性快照，若被取消则整份快照作废"})
	}
	if !req.IncludeViews {
		col.Note(schemacmp.RelationKindCoverage(schemacmp.CoveragePartial,
			"按要求仅采集表，视图未纳入", map[string]bool{"table": true, "view": false}, visible, visible))
	} else {
		col.Note(schemacmp.RelationKindCoverage(schemacmp.CoverageComplete,
			"表与视图均已纳入枚举", map[string]bool{"table": true, "view": true}, visible, visible))
	}

	for _, entry := range relations {
		rel := schemacmp.Relation{Schema: req.Schema, Name: entry.name, Readable: entry.selectable}
		if entry.typ == "V" {
			rel.Kind = "view"
		} else {
			rel.Kind = "table"
		}
		rel.RelKind = entry.typ
		if !entry.selectable {
			reason := "无对象或列级 SELECT 权限，列结构不可观测"
			if entry.columnOnly {
				reason = "仅授予列级 SELECT 权限，对象级结构不可完整观测"
			}
			rel.Coverage = append(rel.Coverage,
				schemacmp.Coverage{Aspect: schemacmp.AspectColumns, Status: schemacmp.CoverageUnavailable, Reason: reason},
				schemacmp.Coverage{Aspect: schemacmp.AspectIndexes, Status: schemacmp.CoverageUnavailable, Reason: "无对象级 SELECT 权限，索引不可观测"},
				schemacmp.Coverage{Aspect: schemacmp.AspectPrimaryKeys, Status: schemacmp.CoverageUnavailable, Reason: "无对象级 SELECT 权限，约束不可观测"})
			if !col.Relation(rel) {
				break
			}
			continue
		}
		rel.Columns = columns[entry.name]
		applySchemaConstraints(&rel, constraints[entry.name])
		rel.Indexes = append(rel.Indexes, indexes[entry.name]...)
		if _, ok := indexes[entry.name]; !ok && entry.typ == "U" {
			rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectIndexes, Status: schemacmp.CoverageComplete,
				Reason: "该表没有用户索引"})
		}
		if !col.Relation(rel) {
			break
		}
	}
	col.QueryCount(queries)
	if err := tx.Commit(); err != nil {
		return classify(err, "mssql.schemacmp.commit", req.Secrets)
	}
	committed = true
	return nil
}

// identifierRule 依据排序规则推导名称匹配语义；无法证明时使用 uncertain。
func identifierRule(collation string) (schemacmp.IdentifierRule, string) {
	value := strings.ToUpper(strings.TrimSpace(collation))
	if value == "" {
		return schemacmp.RuleUncertain, "无法读取排序规则，标识符匹配降级为精确匹配，折叠重命名判为无法判定"
	}
	parts := strings.Split(value, "_")
	binary := false
	for _, p := range parts {
		if p == "BIN" || p == "BINS" || p == "BIN2" {
			binary = true
		}
	}
	if binary {
		return schemacmp.RuleExact, fmt.Sprintf("排序规则 %s 为二进制比较，标识符按原始字节精确匹配", value)
	}
	for _, p := range parts {
		switch p {
		case "CS":
			return schemacmp.RuleExact, fmt.Sprintf("排序规则 %s 区分大小写，标识符按原始字节精确匹配", value)
		case "CI":
			return schemacmp.RuleFoldCI, fmt.Sprintf("排序规则 %s 不区分大小写，标识符按大小写折叠匹配", value)
		}
	}
	return schemacmp.RuleUncertain, fmt.Sprintf("排序规则 %s 无法证明大小写语义，折叠重命名判为无法判定", value)
}

func consistencyLabel(snapshot bool) string {
	if snapshot {
		return "snapshot-transaction"
	}
	return "repeatable-read-transaction"
}

type schemaRelationEntry struct {
	name       string
	typ        string
	selectable bool
	columnOnly bool
}

// schemaQuery 把对象类型集合内联进目录语句（值来自本包常量，非用户输入）。
func schemaQuery(query string, includeViews bool) string {
	return strings.ReplaceAll(query, "@objtypes", schemaObjectTypes(includeViews))
}

func readSchemaRelations(ctx context.Context, tx *sql.Tx, req schemacmp.CaptureRequest) ([]schemaRelationEntry, int, int, error) {
	rows, err := tx.QueryContext(ctx, schemaQuery(schemaRelationsSQL, req.IncludeViews), sql.Named("schema", req.Schema))
	if err != nil {
		return nil, 0, 0, classify(err, "mssql.schemacmp.relations", req.Secrets)
	}
	defer rows.Close()
	var out []schemaRelationEntry
	var visible, accessible int
	for rows.Next() {
		var item schemaRelationEntry
		var anySelect int
		if err := rows.Scan(&item.name, &item.typ, &item.selectable, &visible, &accessible, &anySelect); err != nil {
			return nil, 0, 0, classify(err, "mssql.schemacmp.relations", req.Secrets)
		}
		// sys.objects.type 是 nchar(2)：不修剪则 'V' 变 'V '，视图会被误判为表。
		item.typ = strings.TrimSpace(item.typ)
		item.columnOnly = !item.selectable && anySelect == 1
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, 0, classify(err, "mssql.schemacmp.relations", req.Secrets)
	}
	return out, visible, accessible, nil
}
