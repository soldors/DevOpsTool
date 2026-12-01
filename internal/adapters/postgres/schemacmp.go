package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/schemacmp"
)

// schemaProviderRelations 在 schema 内枚举关系，同时给出「目录可见总数」与
// 「当前账号可访问数」，用于如实声明低权限下清单并不等于全库清单。
const schemaProviderRelations = `
SELECT c.oid, c.relname::text, c.relkind::text, c.relispartition,
       (` + explorerRelationAccess + `) AS accessible,
       COUNT(*) OVER ()::int AS total_relations,
       COUNT(*) FILTER (WHERE ` + explorerRelationAccess + `) OVER ()::int AS accessible_relations
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind IN ('r','p','v','m','f')
ORDER BY c.relname, c.oid`

const schemaProviderProvenance = `
SELECT current_database()::text,
       pg_catalog.version()::text,
       EXISTS (SELECT 1 FROM pg_catalog.pg_namespace n WHERE n.nspname = $1) AS schema_exists,
       COALESCE((SELECT pg_catalog.has_schema_privilege($1, 'USAGE')
                   FROM pg_catalog.pg_namespace n WHERE n.nspname = $1 LIMIT 1), false) AS schema_usage,
       pg_catalog.current_setting('is_superuser')::text,
       pg_catalog.current_setting('server_version')::text`

// schemaProviderColumns 读取列结构（仅目录元数据，不含数据行）。
const schemaProviderColumns = `
SELECT c.relname::text, a.attnum::int, a.attname::text,
       pg_catalog.format_type(a.atttypid, a.atttypmod)::text,
       t.typname::text,
       a.attnotnull,
       a.attidentity::text, a.attgenerated::text,
       COALESCE(pg_catalog.pg_get_expr(d.adbin, d.adrelid), '')::text,
       COALESCE((SELECT co.collname::text FROM pg_catalog.pg_collation co WHERE co.oid = a.attcollation AND a.attcollation <> 0), '')::text,
       a.attstorage::text,
       COALESCE(pg_catalog.pg_get_serial_sequence(c.oid::regclass::text, a.attname), '')::text,
       COALESCE(pg_catalog.col_description(c.oid, a.attnum), '')::text
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_type t ON t.oid = a.atttypid
LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
WHERE n.nspname = $1 AND a.attnum > 0 AND NOT a.attisdropped AND c.relkind IN ('r','p','v','m','f')
  AND ` + explorerRelationAccess + `
ORDER BY c.relname, a.attnum`

// schemaProviderConstraints 一次读取主键/唯一/外键/检查/排除约束。
const schemaProviderConstraints = `
SELECT c.relname::text, x.conname::text, x.contype::text,
       COALESCE(pg_catalog.pg_get_constraintdef(x.oid, false), '')::text,
       x.condeferrable, x.condeferred, x.convalidated,
       COALESCE(rn.nspname::text, ''), COALESCE(r.relname::text, ''),
       COALESCE((SELECT pg_catalog.array_agg(pa.attname::text ORDER BY k.ord)
                   FROM unnest(x.conkey) WITH ORDINALITY AS k(attnum, ord)
                   JOIN pg_catalog.pg_attribute pa ON pa.attrelid = x.conrelid AND pa.attnum = k.attnum), '{}')::text[],
       COALESCE((SELECT pg_catalog.array_agg(pa.attname::text ORDER BY k.ord)
                   FROM unnest(x.confkey) WITH ORDINALITY AS k(attnum, ord)
                   JOIN pg_catalog.pg_attribute pa ON pa.attrelid = x.confrelid AND pa.attnum = k.attnum), '{}')::text[],
       x.confupdtype::text, x.confdeltype::text, x.confmatchtype::text,
       x.conislocal
FROM pg_catalog.pg_constraint x
JOIN pg_catalog.pg_class c ON c.oid = x.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_catalog.pg_class r ON r.oid = x.confrelid
LEFT JOIN pg_catalog.pg_namespace rn ON rn.oid = r.relnamespace
WHERE n.nspname = $1 AND x.contype IN ('p','u','f','c','x') AND ` + explorerRelationAccess + `
ORDER BY c.relname, x.conname`

// schemaProviderIndexAccess 与 explorerRelationAccess 判定同一件事，但按索引查询的
// 表别名 cl（被索引表）与 ic（索引本身）书写。
const schemaProviderIndexAccess = `pg_catalog.has_schema_privilege(n.oid, 'USAGE')
 AND (pg_catalog.has_table_privilege(cl.oid, 'SELECT') OR pg_catalog.has_any_column_privilege(cl.oid, 'SELECT'))`

// schemaProviderIndexes 一次读取全部索引（含键列顺序、方向、INCLUDE 与部分索引谓词）。
//
// 表达式索引的 indkey 为 0，此时键列没有列名可引用：用
// pg_get_indexdef(indexrelid, ord, false) 取该位置的表达式文本，并另行返回 attnum
// 供适配器区分「列名」与「表达式」，避免把表达式键错认成第 0 号列。
const schemaProviderIndexes = `
SELECT cl.relname::text, ic.relname::text, am.amname::text,
       i.indisunique, i.indisprimary, i.indisexclusion, i.indisvalid, i.indimmediate, i.indisready,
       COALESCE(pg_catalog.pg_get_expr(i.indpred, i.indrelid), '')::text,
       COALESCE((SELECT pg_catalog.array_agg(
                     CASE WHEN k.attnum = 0
                          THEN pg_catalog.pg_get_indexdef(i.indexrelid, k.ord::int, false)
                          ELSE (SELECT pa.attname::text
                                  FROM pg_catalog.pg_attribute pa
                                 WHERE pa.attrelid = i.indrelid AND pa.attnum = k.attnum) END
                     ORDER BY k.ord)
                   FROM unnest(i.indkey, i.indoption) WITH ORDINALITY AS k(attnum, opt, ord)
                  WHERE k.ord <= i.indnkeyatts), '{}')::text[],
       COALESCE((SELECT pg_catalog.array_agg(k.attnum::int ORDER BY k.ord)
                   FROM unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord)
                  WHERE k.ord <= i.indnkeyatts), '{}')::int[],
       COALESCE((SELECT pg_catalog.array_agg(k.opt::int::text ORDER BY k.ord)
                   FROM unnest(i.indkey, i.indoption) WITH ORDINALITY AS k(attnum, opt, ord)
                  WHERE k.ord <= i.indnkeyatts), '{}')::text[],
       COALESCE((SELECT pg_catalog.array_agg(pa.attname::text ORDER BY k.ord)
                   FROM unnest(i.indkey, i.indoption) WITH ORDINALITY AS k(attnum, opt, ord)
                   JOIN pg_catalog.pg_attribute pa ON pa.attrelid = i.indrelid AND pa.attnum = k.attnum
                  WHERE k.ord > i.indnkeyatts), '{}')::text[],
       i.indnatts::int, i.indnkeyatts::int,
       COALESCE(pg_catalog.pg_get_indexdef(i.indexrelid), '')::text,
       EXISTS (SELECT 1 FROM pg_catalog.pg_constraint x WHERE x.conindid = i.indexrelid AND x.conrelid = i.indrelid)
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ic ON ic.oid = i.indexrelid
JOIN pg_catalog.pg_class cl ON cl.oid = i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid = cl.relnamespace
JOIN pg_catalog.pg_am am ON am.oid = ic.relam
WHERE n.nspname = $1 AND ` + schemaProviderIndexAccess + `
ORDER BY cl.relname, ic.relname`

// schemaProvider 实现 schemacmp.Provider。
type schemaProvider struct{ adapter *Adapter }

// SchemaProvider 返回可传给 schemacmp.Capture 的 PostgreSQL 目录 provider。
func (a *Adapter) SchemaProvider() schemacmp.Provider { return schemaProvider{adapter: a} }

// CaptureSchemaSnapshot 从冻结目标与显式 schema 读取结构快照（只读目录访问）。
func (a *Adapter) CaptureSchemaSnapshot(ctx context.Context, req schemacmp.CaptureRequest) (*schemacmp.Snapshot, error) {
	return schemacmp.Capture(ctx, a.SchemaProvider(), req)
}

func (p schemaProvider) Capture(ctx context.Context, req schemacmp.CaptureRequest, col *schemacmp.Collector) error {
	target := req.Target
	if target.Driver != core.DriverPostgres {
		return core.NewError(core.ErrInvalid, "postgres.schemacmp", "目标驱动不是 PostgreSQL", nil)
	}
	conn, _, err := p.adapter.openConn(ctx, target, req.Secrets, int(req.Budget.Timeout()/time.Millisecond))
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())

	// PostgreSQL 的只读事务在第一条语句建立一致性快照：本次目录全部来自同一时刻，
	// 不会把不同时刻的对象拼成一份快照。
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return classify(err, "postgres.schemacmp.begin", req.Secrets)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()
	queries := 0

	var database, version, superuser, serverVersion string
	var schemaExists, schemaUsage bool
	if err := tx.QueryRow(ctx, schemaProviderProvenance, req.Schema).Scan(&database, &version, &schemaExists, &schemaUsage, &superuser, &serverVersion); err != nil {
		return classify(err, "postgres.schemacmp.provenance", req.Secrets)
	}
	queries++
	if strings.TrimSpace(database) != strings.TrimSpace(req.Target.Database) {
		return core.NewError(core.ErrState, "postgres.schemacmp", fmt.Sprintf("连接落在数据库 %q，与冻结目标 %q 不一致", database, req.Target.Database), nil)
	}
	if !schemaExists {
		return core.NewError(core.ErrNotFound, "postgres.schemacmp", fmt.Sprintf("数据库 %q 中不存在架构 %q，未生成快照", database, req.Schema), nil)
	}
	if !schemaUsage {
		return core.NewError(core.ErrPermission, "postgres.schemacmp", fmt.Sprintf("当前账号对架构 %q 缺少 USAGE 权限，无法读取目录", req.Schema), nil)
	}
	col.SetSource(schemacmp.SourceUpdate{
		EngineVersion:   strings.TrimSpace(serverVersion),
		Database:        database,
		CatalogIdentity: "pg_catalog (identifiers are byte-exact, quotes preserve case)",
		// PostgreSQL 目录名保留引号大小写，标识符按原始字节匹配。
		IdentifierRule: schemacmp.RuleExact,
		Collation:      "",
		Consistency:    "read-only-repeatable-read-transaction",
	})
	if strings.EqualFold(superuser, "on") {
		col.Note(schemacmp.Coverage{Aspect: "privilege-perspective", Status: schemacmp.CoverageComplete,
			Reason: "以超级用户目录视角采集，普通账号可能看不到同样的对象"})
	}

	relRows, err := tx.Query(ctx, schemaProviderRelations, req.Schema)
	if err != nil {
		return classify(err, "postgres.schemacmp.relations", req.Secrets)
	}
	type relationEntry struct {
		oid           uint32
		name          string
		relKind       string
		partition     bool
		accessible    bool
		total         int
		accessibleCnt int
	}
	var entries []relationEntry
	var total, accessible int
	for relRows.Next() {
		var item relationEntry
		if err := relRows.Scan(&item.oid, &item.name, &item.relKind, &item.partition, &item.accessible, &item.total, &item.accessibleCnt); err != nil {
			relRows.Close()
			return classify(err, "postgres.schemacmp.relations", req.Secrets)
		}
		entries = append(entries, item)
		total = item.total
		accessible = item.accessibleCnt
	}
	if err := relRows.Err(); err != nil {
		relRows.Close()
		return classify(err, "postgres.schemacmp.relations", req.Secrets)
	}
	relRows.Close()
	queries++

	columns, err := p.readColumns(ctx, tx, req)
	if err != nil {
		return err
	}
	queries++
	constraints, err := p.readConstraints(ctx, tx, req)
	if err != nil {
		return err
	}
	queries++
	indexes, err := p.readIndexes(ctx, tx, req)
	if err != nil {
		return err
	}
	queries++

	// 到这里账号一定有 USAGE（上方已拒绝无权限目标），因此清单缺口只来自对象级权限。
	status := schemacmp.CoverageComplete
	reason := "PostgreSQL 目录视图对该账号完整可见，且已按表级/列级 SELECT 权限过滤可访问对象"
	if total != accessible {
		status = schemacmp.CoverageLimited
		reason = fmt.Sprintf("架构内 %d 个关系中仅 %d 个对当前账号可访问；不可访问对象不写入清单，未观测不等于不存在", total, accessible)
	}
	if !req.IncludeViews {
		col.Note(schemacmp.RelationKindCoverage(schemacmp.CoveragePartial,
			"按要求仅采集表，视图/物化视图未纳入；外部表随表一起枚举",
			map[string]bool{"table": true, "foreign-table": true, "view": false, "materialized-view": false},
			len(entries), total))
	} else {
		col.Note(schemacmp.RelationKindCoverage(schemacmp.CoverageComplete,
			"表/视图/物化视图/外部表均已纳入枚举",
			map[string]bool{"table": true, "foreign-table": true, "view": true, "materialized-view": true},
			len(entries), total))
	}
	col.Scope(schemacmp.ScopeObservation{Enumeration: status, Total: total, Visible: accessible, Reason: reason})
	col.Note(schemacmp.Coverage{Aspect: schemacmp.AspectConsistency, Status: schemacmp.CoverageComplete,
		Reason: "所有目录读取在同一 PostgreSQL 只读可重复读事务内完成，一致性快照固定于事务首个语句"})

	for _, e := range entries {
		if !kindSelected(e.relKind, req.IncludeViews) {
			continue
		}
		rel := schemacmp.Relation{Schema: req.Schema, Name: e.name, Readable: e.accessible}
		switch e.relKind {
		case "r", "p":
			rel.Kind = "table"
		case "v":
			rel.Kind = "view"
		case "m":
			rel.Kind = "materialized-view"
		case "f":
			rel.Kind = "foreign-table"
		}
		rel.RelKind = e.relKind
		if e.partition {
			rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: "partition", Status: schemacmp.CoverageComplete, Reason: "分区子表，结构独立于父表"})
		}
		if e.relKind == "p" {
			rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: "partition", Status: schemacmp.CoveragePartial, Reason: "分区父表：仅记录父表结构与约束，分区子表作为独立关系采集"})
		}
		if !e.accessible {
			rel.Coverage = append(rel.Coverage,
				schemacmp.Coverage{Aspect: schemacmp.AspectColumns, Status: schemacmp.CoverageUnavailable, Reason: "无表级或列级 SELECT 权限，列结构不可观测"},
				schemacmp.Coverage{Aspect: schemacmp.AspectIndexes, Status: schemacmp.CoverageUnavailable, Reason: "无表级 SELECT 权限，索引不可观测"},
				schemacmp.Coverage{Aspect: schemacmp.AspectPrimaryKeys, Status: schemacmp.CoverageUnavailable, Reason: "无表级 SELECT 权限，约束不可观测"})
			if !col.Relation(rel) {
				break
			}
			continue
		}
		rel.Columns = columns[e.name]
		if len(rel.Columns) == 0 {
			rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectColumns, Status: schemacmp.CoveragePartial,
				Reason: fmt.Sprintf("关系 %s 未返回任何列，目录读取可能不完整", e.name), Visible: 0, Total: -1})
		}
		applyConstraints(&rel, constraints[e.name])
		applyIndexes(&rel, indexes[e.name])
		if relKindSupportsIndexes(e.relKind) && !hasAspect(rel.Coverage, schemacmp.AspectIndexes) {
			if _, ok := indexes[e.name]; !ok {
				rel.Coverage = append(rel.Coverage, schemacmp.Coverage{Aspect: schemacmp.AspectIndexes, Status: schemacmp.CoverageComplete, Reason: "该关系没有用户索引"})
			}
		}
		if !col.Relation(rel) {
			break
		}
	}
	col.QueryCount(queries)
	if err := tx.Commit(ctx); err != nil {
		return classify(err, "postgres.schemacmp.commit", req.Secrets)
	}
	committed = true
	return nil
}

type schemaColumn = schemacmp.Column

func kindSelected(relKind string, includeViews bool) bool {
	if includeViews {
		return true
	}
	return relKind == "r" || relKind == "p" || relKind == "f"
}

func relKindSupportsIndexes(relKind string) bool {
	return relKind == "r" || relKind == "p" || relKind == "m" || relKind == "f"
}

func hasAspect(list []schemacmp.Coverage, aspect string) bool {
	for _, c := range list {
		if c.Aspect == aspect {
			return true
		}
	}
	return false
}
