package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"opstool/internal/core/schemacmp"
)

// schemaConstraintRow 是约束 UNION 查询的一行（一个键列一行）。
type schemaConstraintRow struct {
	src       string
	relation  string
	name      string
	kind      string
	expr      string
	ordinal   int
	column    string
	refSchema string
	refTable  string
	refColumn string
	onDelete  string
	onUpdate  string
	option    string
	truncated bool
}

func readSchemaColumns(ctx context.Context, tx *sql.Tx, req schemacmp.CaptureRequest) (map[string][]schemacmp.Column, error) {
	rows, err := tx.QueryContext(ctx, schemaQuery(schemaColumnsSQL, req.IncludeViews), sql.Named("schema", req.Schema))
	if err != nil {
		return nil, classify(err, "mssql.schemacmp.columns", req.Secrets)
	}
	defer rows.Close()
	out := map[string][]schemacmp.Column{}
	for rows.Next() {
		var relation, name, typeName, collation, defaultText, computed string
		var columnID, maxLength, precision, scale int64
		var nullable, defaultTruncated, computedTruncated, isComputed, persisted, columnVisible bool
		var seed, increment float64
		if err := rows.Scan(&relation, &columnID, &name, &typeName, &maxLength, &precision, &scale,
			&nullable, &collation, &defaultText, &defaultTruncated, &seed, &increment, &computed, &computedTruncated,
			&isComputed, &persisted, &columnVisible); err != nil {
			return nil, classify(err, "mssql.schemacmp.columns", req.Secrets)
		}
		column := schemacmp.Column{
			Name: name, Position: int(columnID), DataType: columnType(typeName, maxLength, precision, scale),
			RawType: typeName, TypeClass: typeNameClass(typeName), Nullable: nullable,
			DefaultRaw: strings.TrimSpace(defaultText), Collation: collation,
		}
		if isComputed {
			column.Computed = strings.TrimSpace(computed)
			column.Generated = "computed"
			if persisted {
				column.Generated = "computed persisted"
			}
			column.DefaultRaw = ""
			column.DefaultKind = "generated"
		}
		if seed != 0 || increment != 0 {
			column.Identity = fmt.Sprintf("IDENTITY(%s,%s)", trimNumber(seed), trimNumber(increment))
			if column.DefaultKind == "" {
				column.DefaultKind = "identity"
			}
		}
		if !columnVisible {
			column.StorageState = "metadata-only"
		}
		if defaultTruncated || computedTruncated {
			column.StorageState = "expression-truncated"
		}
		out[relation] = append(out[relation], column)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.schemacmp.columns", req.Secrets)
	}
	return out, nil
}

func readSchemaIndexes(ctx context.Context, tx *sql.Tx, req schemacmp.CaptureRequest) (map[string][]schemacmp.Index, error) {
	rows, err := tx.QueryContext(ctx, schemaQuery(schemaIndexesSQL, req.IncludeViews), sql.Named("schema", req.Schema))
	if err != nil {
		return nil, classify(err, "mssql.schemacmp.indexes", req.Secrets)
	}
	defer rows.Close()
	type pending struct {
		index   schemacmp.Index
		visible bool
	}
	grouped := map[string]map[string]*pending{}
	order := map[string][]string{}
	for rows.Next() {
		var relation, name, typeDesc, filterDefinition, columnName string
		var indexID, keyOrdinal, partitionOrdinal int
		var unique, primary, filterTruncated, disabled, uniqueConstraint, descending, included bool
		if err := rows.Scan(&relation, &name, &indexID, &typeDesc, &unique, &primary, &filterDefinition,
			&filterTruncated, &disabled, &uniqueConstraint, &keyOrdinal, &descending, &included, &columnName, &partitionOrdinal); err != nil {
			return nil, classify(err, "mssql.schemacmp.indexes", req.Secrets)
		}
		bucket := grouped[relation]
		if bucket == nil {
			bucket = map[string]*pending{}
			grouped[relation] = bucket
		}
		id := fmt.Sprintf("%d\x00%s", indexID, name)
		item := bucket[id]
		if item == nil {
			item = &pending{index: schemacmp.Index{
				Name: name, Unique: unique, Primary: primary, Method: strings.TrimSpace(typeDesc),
				Predicate: strings.TrimSpace(filterDefinition),
				// Definition 留空：SQL Server 目录没有可对照的索引定义原文，
				// index_id 是瞬时值，写入会污染结构摘要。
			}}
			if uniqueConstraint {
				item.index.Coverage = append(item.index.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectUniqueKeys,
					Status: schemacmp.CoverageComplete, Reason: "唯一索引由 UNIQUE 约束支撑"})
			}
			if filterTruncated {
				item.index.Coverage = append(item.index.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectExpressions,
					Status: schemacmp.CoveragePartial, Reason: fmt.Sprintf("索引 %s 的过滤谓词超长，目录文本被截断", name)})
			}
			if disabled {
				item.index.Coverage = append(item.index.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectIndexes,
					Status: schemacmp.CoveragePartial, Reason: fmt.Sprintf("索引 %s 处于 disabled 状态", name)})
			}
			clustered := strings.EqualFold(typeDesc, "CLUSTERED")
			value := clustered
			item.index.Clustered = &value
			bucket[id] = item
			order[relation] = append(order[relation], id)
		}
		if columnName != "" {
			key := schemacmp.KeyColumn{Name: columnName, Position: keyOrdinal, Descending: descending, Included: included}
			if key.Position == 0 {
				key.Position = len(item.index.Columns) + 1
			}
			if included {
				key.Position = 10000 + len(item.index.Columns)
			}
			item.index.Columns = append(item.index.Columns, key)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.schemacmp.indexes", req.Secrets)
	}
	out := map[string][]schemacmp.Index{}
	for relation, ids := range order {
		sort.Strings(ids)
		for _, id := range ids {
			out[relation] = append(out[relation], grouped[relation][id].index)
		}
	}
	return out, nil
}

func readSchemaConstraints(ctx context.Context, tx *sql.Tx, req schemacmp.CaptureRequest) (map[string][]schemaConstraintRow, error) {
	rows, err := tx.QueryContext(ctx, schemaQuery(schemaConstraintsSQL, req.IncludeViews), sql.Named("schema", req.Schema))
	if err != nil {
		return nil, classify(err, "mssql.schemacmp.constraints", req.Secrets)
	}
	defer rows.Close()
	out := map[string][]schemaConstraintRow{}
	for rows.Next() {
		var item schemaConstraintRow
		if err := rows.Scan(&item.src, &item.relation, &item.name, &item.kind, &item.expr, &item.ordinal, &item.column,
			&item.refSchema, &item.refTable, &item.refColumn, &item.onDelete, &item.onUpdate, &item.option, &item.truncated); err != nil {
			return nil, classify(err, "mssql.schemacmp.constraints", req.Secrets)
		}
		out[item.relation] = append(out[item.relation], item)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.schemacmp.constraints", req.Secrets)
	}
	return out, nil
}

// applySchemaConstraints 把按列展开的约束行重组成主键/唯一键/外键/检查约束。
func applySchemaConstraints(rel *schemacmp.Relation, list []schemaConstraintRow) {
	type keyEntry struct {
		name    string
		columns []schemacmp.KeyColumn
	}
	var pk *keyEntry
	unique := map[string]*keyEntry{}
	type fkEntry struct {
		columns []schemacmp.KeyColumn
		refs    []schemacmp.KeyColumn
		fk      schemacmp.ForeignKey
	}
	foreign := map[string]*fkEntry{}
	var truncated int
	for _, row := range list {
		if row.truncated {
			truncated++
		}
		switch row.kind {
		case "P":
			if pk == nil {
				pk = &keyEntry{name: row.name}
			}
			pk.columns = append(pk.columns, keyColumnAt(row.column, row.ordinal, false))
		case "U":
			item := unique[row.name]
			if item == nil {
				item = &keyEntry{name: row.name}
				unique[row.name] = item
			}
			item.columns = append(item.columns, keyColumnAt(row.column, row.ordinal, false))
		case "F":
			item := foreign[row.name]
			if item == nil {
				item = &fkEntry{fk: schemacmp.ForeignKey{
					Name: row.name, RefSchema: row.refSchema, RefTable: row.refTable,
					OnDelete: actionText(row.onDelete), OnUpdate: actionText(row.onUpdate),
					Enforced: row.option,
				}}
				foreign[row.name] = item
			}
			if strings.TrimSpace(row.column) != "" {
				item.columns = append(item.columns, keyColumnAt(row.column, row.ordinal, false))
			}
			if strings.TrimSpace(row.refColumn) != "" {
				item.refs = append(item.refs, keyColumnAt(row.refColumn, row.ordinal, false))
			}
		case "C":
			check := schemacmp.Check{Name: row.name, Expr: strings.TrimSpace(row.expr), Enforced: row.option}
			rel.Checks = append(rel.Checks, check)
		}
	}
	if pk != nil {
		key := &schemacmp.Key{Name: pk.name, Columns: sortedKeyColumns(pk.columns)}
		rel.PrimaryKey = key
	}
	names := make([]string, 0, len(unique))
	for name := range unique {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rel.UniqueKeys = append(rel.UniqueKeys, schemacmp.Key{Name: name, Columns: sortedKeyColumns(unique[name].columns)})
	}
	fkNames := make([]string, 0, len(foreign))
	for name := range foreign {
		fkNames = append(fkNames, name)
	}
	sort.Strings(fkNames)
	for _, name := range fkNames {
		item := foreign[name]
		fk := item.fk
		fk.Columns = sortedKeyColumns(item.columns)
		for _, ref := range sortedKeyColumns(item.refs) {
			fk.RefColumns = append(fk.RefColumns, ref.Name)
		}
		rel.ForeignKeys = append(rel.ForeignKeys, fk)
	}
	if truncated > 0 {
		rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectExpressions, Status: schemacmp.CoveragePartial,
			Reason: fmt.Sprintf("%d 个检查约束表达式超出目录返回上限，按可见文本对照", truncated), Visible: truncated, Total: truncated})
	}
}

func keyColumnAt(name string, ordinal int, included bool) schemacmp.KeyColumn {
	if ordinal <= 0 {
		ordinal = 1
	}
	return schemacmp.KeyColumn{Name: name, Position: ordinal, Included: included}
}

func sortedKeyColumns(cols []schemacmp.KeyColumn) []schemacmp.KeyColumn {
	out := append([]schemacmp.KeyColumn(nil), cols...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	for i := range out {
		out[i].Position = i + 1
	}
	return out
}

// actionText 把 sys.foreign_keys 的 *_referential_action_desc 归一为可读动作名。
func actionText(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "_", " ")
	switch value {
	case "NO ACTION", "RESTRICT", "CASCADE", "SET NULL", "SET DEFAULT":
		return value
	default:
		return strings.TrimSpace(value)
	}
}

func trimNumber(value float64) string {
	text := fmt.Sprintf("%.0f", value)
	return text
}

func typeNameClass(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "int", "bigint", "smallint", "tinyint", "bit":
		return "integer"
	case "decimal", "numeric", "money", "smallmoney", "float", "real":
		return "numeric"
	case "char", "varchar", "nchar", "nvarchar", "text", "ntext":
		return "text"
	case "date", "time", "datetime", "datetime2", "smalldatetime", "datetimeoffset":
		return "datetime"
	case "binary", "varbinary", "image", "timestamp", "rowversion":
		return "binary"
	case "uniqueidentifier", "hierarchyid", "geography", "geometry":
		return "other"
	case "xml", "json":
		return "structured"
	default:
		return "user-defined"
	}
}
