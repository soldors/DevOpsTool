package main

import (
	"context"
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

func (d *nativeWindow) fetchForeignKeyRelations(s *session, n *explorerNode) {
	if !d.hasSQLExplorer() || n.entry.OID == 0 {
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
	d.clearInspectorSelection()
	d.deps = dependencyState{Active: true, Loading: true, ForeignKeys: true, epoch: epoch,
		Object: n.label, NodeID: n.id, AssetID: n.asset, Database: n.entry.Database, Schema: n.entry.Schema}
	d.app.inspector = true
	d.relayout()
	d.invalidate()
	node, dialect := *n, sqlident.Normalize(string(target.Driver))
	ctx, cancel := context.WithTimeout(d.live.ctx, 25*time.Second)
	go func() {
		defer cancel()
		var inbound, outbound []dependencyRow
		err := live.streamCatalogRows(ctx, target, foreignKeyRelationsSQL(dialect, node.entry.OID), func(_ []string, row []string) error {
			if len(row) != 5 {
				return fmt.Errorf("外键目录没有返回完整身份")
			}
			id, err := strconv.ParseUint(row[3], 10, 32)
			if err != nil || id == 0 {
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
			if d.app.currentSession() != s || !d.deps.Active || d.deps.epoch != epoch {
				return
			}
			d.deps.Loading = false
			current, ok := d.nodeReadTarget(&node)
			if !ok || targetIdentity(current) != targetIdentity(target) {
				d.deps.Message = "连接已变化，请重新读取外键关系"
				d.invalidate()
				return
			}
			if err != nil {
				d.deps.Message = "读取外键关系失败：" + err.Error()
				d.invalidate()
				return
			}
			d.deps.ReferencedBy, d.deps.DependsOn = inbound, outbound
			d.deps.Message = "范围：当前账号可见的目录对象"
			d.invalidate()
		})
	}()
}

func (d *nativeWindow) openForeignKeyRelation(side string, index int) {
	if !d.deps.Active || !d.deps.ForeignKeys {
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
	d.locateCatalogRelation(d.app.currentSession(), d.deps.AssetID, e.Database, e.Schema, e.Name, e.OID)
}
