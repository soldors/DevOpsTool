package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func foreignKeyRelationsSQL(dialect string, oid uint32) string {
	if dialect == sqlident.MSSQL {
		return fmt.Sprintf(`SELECT edge.direction, s.name, o.name, o.object_id, fk.name
FROM sys.foreign_keys fk
CROSS APPLY (VALUES ('out', fk.parent_object_id, fk.referenced_object_id),
                    ('in', fk.referenced_object_id, fk.parent_object_id)) edge(direction, source_id, target_id)
JOIN sys.objects o ON o.object_id=edge.target_id
JOIN sys.schemas s ON s.schema_id=o.schema_id
WHERE edge.source_id=%d ORDER BY edge.direction, s.name, o.name, fk.name`, oid)
	}
	return fmt.Sprintf(`SELECT edge.direction, n.nspname, c.relname, c.oid, fk.conname
FROM pg_catalog.pg_constraint fk
CROSS JOIN LATERAL (VALUES ('out',fk.conrelid,fk.confrelid),
                           ('in',fk.confrelid,fk.conrelid)) edge(direction,source_id,target_id)
JOIN pg_catalog.pg_class c ON c.oid=edge.target_id
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE fk.contype='f' AND edge.source_id=%d
  AND pg_catalog.has_schema_privilege(n.oid,'USAGE') AND pg_catalog.has_table_privilege(c.oid,'SELECT')
ORDER BY edge.direction,n.nspname,c.relname,fk.conname`, oid)
}

func scopedForeignKeyRelationsSQL(dialect string, e browse.ExplorerEntry) string {
	switch dialect {
	case sqlident.MySQL:
		encode := func(s string) string { return "CONVERT(0x" + hex.EncodeToString([]byte(s)) + " USING utf8mb4)" }
		schema, name := encode(e.Schema), encode(e.Name)
		return "SELECT DISTINCT 'out',REFERENCED_TABLE_SCHEMA,REFERENCED_TABLE_NAME,0,CONSTRAINT_NAME FROM information_schema.KEY_COLUMN_USAGE " +
			"WHERE TABLE_SCHEMA=" + schema + " AND TABLE_NAME=" + name + " AND REFERENCED_TABLE_NAME IS NOT NULL " +
			"UNION SELECT DISTINCT 'in',TABLE_SCHEMA,TABLE_NAME,0,CONSTRAINT_NAME FROM information_schema.KEY_COLUMN_USAGE " +
			"WHERE REFERENCED_TABLE_SCHEMA=" + schema + " AND REFERENCED_TABLE_NAME=" + name
	case sqlident.Oracle:
		schema, name := sqlident.EscapeLiteral(e.Schema), sqlident.EscapeLiteral(e.Name)
		return fmt.Sprintf(`SELECT 'out', par.owner,par.table_name,o.object_id,fk.constraint_name
			FROM ALL_CONSTRAINTS fk JOIN ALL_CONSTRAINTS par ON par.owner=fk.r_owner AND par.constraint_name=fk.r_constraint_name
			JOIN ALL_OBJECTS o ON o.owner=par.owner AND o.object_name=par.table_name AND o.object_type='TABLE'
			WHERE fk.constraint_type='R' AND fk.owner='%s' AND fk.table_name='%s'
			UNION ALL
			SELECT 'in',fk.owner,fk.table_name,o.object_id,fk.constraint_name
			FROM ALL_CONSTRAINTS fk JOIN ALL_CONSTRAINTS par ON par.owner=fk.r_owner AND par.constraint_name=fk.r_constraint_name
			JOIN ALL_OBJECTS o ON o.owner=fk.owner AND o.object_name=fk.table_name AND o.object_type='TABLE'
			WHERE fk.constraint_type='R' AND par.owner='%s' AND par.table_name='%s'`, schema, name, schema, name)
	default:
		if e.OID != 0 {
			return foreignKeyRelationsSQL(dialect, e.OID)
		}
		return ""
	}
}

func (d *nativeWindow) fetchForeignKeyRelations(s *session, n *explorerNode) {
	if !d.hasSQLExplorer() {
		d.setToast("无法读取外键关系，请连接并刷新对象目录")
		return
	}
	target, ok := d.nodeReadTarget(n)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	live := d.live
	d.dependencyEpoch++
	epoch := d.dependencyEpoch
	if d.modal.kind != modalDeps {
		d.closeModal()
	}
	d.clearInspectorSelection()
	d.deps = dependencyState{Active: true, Loading: true, ForeignKeys: true, epoch: epoch,
		Object: n.label, NodeID: n.id, AssetID: n.asset, Database: n.entry.Database, Schema: n.entry.Schema}
	if !d.openDepsModal() {
		d.invalidate()
	}
	node, dialect := *n, sqlident.Normalize(string(target.Driver))
	query := scopedForeignKeyRelationsSQL(dialect, node.entry)
	if query == "" {
		d.deps.Loading = false
		d.deps.Message = "缺少当前表的目录身份，请刷新对象目录"
		d.invalidateDepsModal()
		return
	}
	ctx, cancel := context.WithTimeout(d.live.ctx, 25*time.Second)
	go func() {
		defer cancel()
		var inbound, outbound []dependencyRow
		err := live.streamCatalogRows(ctx, target, query, func(_ []string, row []string) error {
			if len(row) != 5 {
				return fmt.Errorf("外键目录没有返回完整身份")
			}
			id, err := strconv.ParseUint(row[3], 10, 32)
			if err != nil || id == 0 && dialect != sqlident.MySQL {
				return fmt.Errorf("无法读取关联表身份")
			}
			e := browse.ExplorerEntry{Database: node.entry.Database, Schema: row[1], Name: row[2], OID: uint32(id)}
			item := dependencyRow{Type: row[4], Name: sqlident.QuoteQualified(dialect, e.Schema, e.Name), Relation: e}
			if row[0] == "in" {
				inbound = append(inbound, item)
			} else {
				outbound = append(outbound, item)
			}
			return nil
		})
		d.postToUI(func() {
			if d.visibleExplorerSession() != s || !d.deps.Active || d.deps.epoch != epoch {
				return
			}
			d.deps.Loading = false
			current, ok := d.nodeReadTarget(&node)
			if !ok || targetIdentity(current) != targetIdentity(target) {
				d.deps.Message = "连接已变化，请重新读取外键关系"
				d.invalidateDepsModal()
				return
			}
			if err != nil {
				d.deps.Message = "读取外键关系失败：" + err.Error()
				d.invalidateDepsModal()
				return
			}
			d.deps.ReferencedBy, d.deps.DependsOn = inbound, outbound
			d.deps.Message = "范围：当前账号可见的目录对象"
			d.invalidateDepsModal()
		})
	}()
}

func (d *nativeWindow) openForeignKeyRelation(side string, index int) {
	if !d.deps.ForeignKeys {
		return
	}
	rows := d.deps.DependsOn
	if side == "in" {
		rows = d.deps.ReferencedBy
	}
	if index < 0 || index >= len(rows) {
		return
	}
	e := rows[index].Relation
	d.locateCatalogRelation(d.visibleExplorerSession(), d.deps.AssetID, e.Database, e.Schema, e.Name, e.OID)
}
