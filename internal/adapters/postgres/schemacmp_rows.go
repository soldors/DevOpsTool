package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core/schemacmp"
)

// schemaConstraint 是 pg_constraint 的一行（键列顺序已在 SQL 侧确定）。
type schemaConstraint struct {
	relation   string
	name       string
	kind       string
	definition string
	deferrable bool
	deferred   bool
	validated  bool
	local      bool
	refSchema  string
	refTable   string
	columns    []string
	refColumns []string
	update     string
	del        string
	match      string
}

func (p schemaProvider) readColumns(ctx context.Context, tx pgx.Tx, req schemacmp.CaptureRequest) (map[string][]schemacmp.Column, error) {
	rows, err := tx.Query(ctx, schemaProviderColumns, req.Schema)
	if err != nil {
		return nil, classify(err, "postgres.schemacmp.columns", req.Secrets)
	}
	defer rows.Close()
	out := map[string][]schemacmp.Column{}
	for rows.Next() {
		var relation, attname, formatted, typeName, identity, generated, defaultText, collation, storage, sequence, comment string
		var position int
		var notNull bool
		if err := rows.Scan(&relation, &position, &attname, &formatted, &typeName, &notNull, &identity, &generated,
			&defaultText, &collation, &storage, &sequence, &comment); err != nil {
			return nil, classify(err, "postgres.schemacmp.columns", req.Secrets)
		}
		column := schemacmp.Column{
			Name: attname, Position: position, DataType: formatted, RawType: formatted,
			TypeClass: typeName, Nullable: !notNull, DefaultRaw: defaultText,
			Identity: identity, Generated: generated, Collation: collation, Comment: comment, StorageState: storage,
		}
		if sequence != "" {
			column.Identity = strings.TrimSpace(identity + " sequence:" + sequence)
			if column.DefaultKind == "" {
				column.DefaultKind = "identity"
			}
		}
		out[relation] = append(out[relation], column)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "postgres.schemacmp.columns", req.Secrets)
	}
	return out, nil
}

func (p schemaProvider) readConstraints(ctx context.Context, tx pgx.Tx, req schemacmp.CaptureRequest) (map[string][]schemaConstraint, error) {
	rows, err := tx.Query(ctx, schemaProviderConstraints, req.Schema)
	if err != nil {
		return nil, classify(err, "postgres.schemacmp.constraints", req.Secrets)
	}
	defer rows.Close()
	out := map[string][]schemaConstraint{}
	for rows.Next() {
		var item schemaConstraint
		var deferrable, deferred, validated, local bool
		var columns, refColumns []string
		if err := rows.Scan(&item.relation, &item.name, &item.kind, &item.definition, &deferrable, &deferred, &validated,
			&item.refSchema, &item.refTable, &columns, &refColumns, &item.update, &item.del, &item.match, &local); err != nil {
			return nil, classify(err, "postgres.schemacmp.constraints", req.Secrets)
		}
		item.columns = columns
		item.refColumns = refColumns
		item.deferrable = deferrable
		item.deferred = deferred
		item.validated = validated
		item.local = local
		out[item.relation] = append(out[item.relation], item)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "postgres.schemacmp.constraints", req.Secrets)
	}
	return out, nil
}

func (p schemaProvider) readIndexes(ctx context.Context, tx pgx.Tx, req schemacmp.CaptureRequest) (map[string][]schemacmp.Index, error) {
	rows, err := tx.Query(ctx, schemaProviderIndexes, req.Schema)
	if err != nil {
		return nil, classify(err, "postgres.schemacmp.indexes", req.Secrets)
	}
	defer rows.Close()
	out := map[string][]schemacmp.Index{}
	for rows.Next() {
		var relation, name, method, predicate, definition string
		var keyNames, keyAttnums, options, includeNames []string
		var unique, primary, exclusion, valid, immediate, ready, backedBy bool
		var totalKeys, keyAttrs int
		if err := rows.Scan(&relation, &name, &method, &unique, &primary, &exclusion, &valid, &immediate, &ready,
			&predicate, &keyNames, &keyAttnums, &options, &includeNames, &totalKeys, &keyAttrs, &definition, &backedBy); err != nil {
			return nil, classify(err, "postgres.schemacmp.indexes", req.Secrets)
		}
		index := schemacmp.Index{
			Name: name, Unique: unique, Primary: primary, Method: method,
			Predicate: predicate, Definition: definition,
		}
		var expressions int
		for i, col := range keyNames {
			var opt int
			if i < len(options) {
				opt, _ = strconv.Atoi(options[i])
			}
			key := schemacmp.KeyColumn{Position: i + 1, Descending: opt&1 != 0}
			if i < len(keyAttnums) && keyAttnums[i] == "0" {
				key.Expression = col
				expressions++
			} else {
				key.Name = col
			}
			switch {
			case opt&2 != 0:
				value := true
				key.NullsFirst = &value
			case opt&4 != 0:
				value := false
				key.NullsFirst = &value
			}
			index.Columns = append(index.Columns, key)
		}
		for i, col := range includeNames {
			index.Columns = append(index.Columns, schemacmp.KeyColumn{Name: col, Position: keyAttrs + i + 1, Included: true})
		}
		if expressions > 0 {
			index.Coverage = append(index.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectExpressions, Status: schemacmp.CoveragePartial,
				Reason:  fmt.Sprintf("索引 %s 含 %d 个表达式键列，按目录返回的表达式文本对照", name, expressions),
				Visible: expressions, Total: len(index.Columns)})
		}
		if exclusion {
			index.Coverage = append(index.Coverage, schemacmp.Coverage{Aspect: "exclusion", Status: schemacmp.CoveragePartial,
				Reason: "排除约束仅以索引定义文本对照，谓词等价性未证明"})
		}
		if !valid || !ready || !immediate {
			index.Coverage = append(index.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectIndexes, Status: schemacmp.CoveragePartial,
				Reason: fmt.Sprintf("索引 %s 构建状态不完整（indisvalid=%t indisready=%t indimmediate=%t）", name, valid, ready, immediate)})
		}
		if backedBy {
			index.Coverage = append(index.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectIndexes, Status: schemacmp.CoverageComplete,
				Reason: fmt.Sprintf("索引 %s 由约束支撑，键列以约束为准", name)})
		}
		out[relation] = append(out[relation], index)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "postgres.schemacmp.indexes", req.Secrets)
	}
	return out, nil
}

// applyConstraints 把 pg_constraint 行映射为主键/唯一键/外键/检查约束。
func applyConstraints(rel *schemacmp.Relation, list []schemaConstraint) {
	var inherited, exclusions int
	for _, item := range list {
		if !item.local {
			inherited++
		}
		switch item.kind {
		case "p":
			key := &schemacmp.Key{Name: item.name, Columns: keyColumns(item.columns)}
			rel.PrimaryKey = key
		case "u":
			rel.UniqueKeys = append(rel.UniqueKeys, schemacmp.Key{Name: item.name, Columns: keyColumns(item.columns)})
		case "f":
			inScope := true
			fk := schemacmp.ForeignKey{
				Name: item.name, Columns: keyColumns(item.columns),
				RefSchema: item.refSchema, RefTable: item.refTable, RefColumns: item.refColumns,
				OnDelete: postgresentialAction(item.del), OnUpdate: postgresentialAction(item.update),
				MatchType: postgresMatch(item.match), Deferrable: deferrableText(item.deferrable, item.deferred),
				RefInScope: &inScope,
			}
			if !item.validated {
				fk.Coverage = append(fk.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectForeignKeys, Status: schemacmp.CoveragePartial,
					Reason: fmt.Sprintf("外键 %s 未验证（convalidated=false）", item.name)})
			}
			rel.ForeignKeys = append(rel.ForeignKeys, fk)
		case "c":
			rel.Checks = append(rel.Checks, schemacmp.Check{Name: item.name, Expr: item.definition})
		case "x":
			exclusions++
		}
	}
	if inherited > 0 {
		rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectPrimaryKeys, Status: schemacmp.CoveragePartial,
			Reason: fmt.Sprintf("%d 个约束继承自父表（conislocal=false）", inherited), Visible: len(list) - inherited, Total: len(list)})
	}
	if exclusions > 0 {
		rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: "exclusion", Status: schemacmp.CoveragePartial,
			Reason: fmt.Sprintf("%d 个排除约束只记录在索引侧", exclusions), Visible: exclusions, Total: exclusions})
	}
}

// applyIndexes 追加索引；由约束支撑的索引仍保留，以便观察 USING INDEX 变化。
func applyIndexes(rel *schemacmp.Relation, list []schemacmp.Index) {
	rel.Indexes = append(rel.Indexes, list...)
}

func keyColumns(names []string) []schemacmp.KeyColumn {
	out := make([]schemacmp.KeyColumn, 0, len(names))
	for i, name := range names {
		out = append(out, schemacmp.KeyColumn{Name: name, Position: i + 1})
	}
	return out
}

func postgresentialAction(code string) string {
	switch code {
	case "a":
		return "NO ACTION"
	case "r":
		return "RESTRICT"
	case "c":
		return "CASCADE"
	case "n":
		return "SET NULL"
	case "d":
		return "SET DEFAULT"
	default:
		return code
	}
}

func postgresMatch(code string) string {
	switch code {
	case "f":
		return "FULL"
	case "p":
		return "PARTIAL"
	case "s":
		return "SIMPLE"
	default:
		return code
	}
}

func deferrableText(deferrable, deferred bool) string {
	switch {
	case deferrable && deferred:
		return "DEFERRABLE INITIALLY DEFERRED"
	case deferrable:
		return "DEFERRABLE INITIALLY IMMEDIATE"
	default:
		return "NOT DEFERRABLE"
	}
}
