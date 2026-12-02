package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/schemacmp"
	"opstool/internal/core/sqlident"
)

const structureExportMaxBytes = 32 << 20

func (d *nativeWindow) exportSchemaDDL(n *explorerNode) {
	if !d.hasSQLExplorer() || d.live.creds == nil {
		d.setToast("请连接数据库以读取结构")
		return
	}
	scope := n.entry
	if scope.Kind == "" {
		scope = n.request.Parent
	}
	record, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok || scope.Database == "" {
		d.setToast("无法确认导出的数据库")
		return
	}
	target := record.Target()
	target.Database, target.ReadOnly = scope.Database, true
	live := d.live
	path := wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner: d.hwnd, Title: "导出可见表结构", DefFileName: "table-structure.sql", DefExt: "sql",
		Filters: []string{"SQL 文件 (*.sql)", "*.sql"},
		Flags:   wapi.OFN_OVERWRITEPROMPT | wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
	if path == "" {
		return
	}
	d.setToast("正在读取完整分页目录和表结构…")
	go func() {
		ctx, cancel := context.WithTimeout(live.ctx, 3*time.Minute)
		defer cancel()
		secrets, err := live.creds.Resolve(ctx, target.CredentialRef)
		var script string
		var count int
		if err == nil {
			script, count, err = buildStructureExport(ctx, target, secrets, scope)
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = writeExplorerDefinition(path, script)
		}
		d.postToUI(func() {
			if err != nil {
				d.setToast("导出中止，未替换目标文件：" + err.Error())
				return
			}
			d.setToast(fmt.Sprintf("已导出 %d 张可见表的结构脚本", count))
		})
	}()
}

func collectStructureEntries(ctx context.Context, reader browse.ExplorerCatalogReader, target core.Target,
	secrets core.Secrets, request browse.ExplorerRequest) ([]browse.ExplorerEntry, error) {
	var all []browse.ExplorerEntry
	seen := make(map[string]bool)
	expected := int64(-1)
	for {
		rows, page, err := reader.Explore(ctx, target, secrets, request, core.Paging{Limit: 200, Offset: len(all)})
		if err != nil {
			return nil, err
		}
		if page.Offset != len(all) || page.Total < 0 || (expected >= 0 && page.Total != expected) {
			return nil, fmt.Errorf("目录分页证据已变化，请重试")
		}
		expected = page.Total
		if expected > 20000 || int64(len(all)+len(rows)) > expected {
			return nil, fmt.Errorf("目录超出结构导出范围")
		}
		for _, row := range rows {
			key := row.CatalogKey(target.AssetID)
			if seen[key] {
				return nil, fmt.Errorf("目录分页出现重复对象，请重试")
			}
			seen[key] = true
			all = append(all, row)
		}
		if int64(len(all)) == expected {
			return all, nil
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("目录未完整返回，请重试")
		}
	}
}

type structureScript struct {
	ddl, foreignKeys strings.Builder
	count            int
}

func structureSize(ddl string, foreignKeys []string) int {
	bytes := len(ddl) + 2
	for _, key := range foreignKeys {
		bytes += len(key) + 1
	}
	return bytes
}

func (s *structureScript) append(ddl string, foreignKeys []string) error {
	bytes := structureSize(ddl, foreignKeys)
	if strings.TrimSpace(ddl) == "" || s.ddl.Len()+s.foreignKeys.Len()+bytes > structureExportMaxBytes {
		return fmt.Errorf("定义为空或导出脚本超过 32 MiB")
	}
	s.ddl.WriteString(ddl)
	s.ddl.WriteString("\n\n")
	for _, key := range foreignKeys {
		s.foreignKeys.WriteString(key + "\n")
	}
	s.count++
	return nil
}

// Emit partition parents before children, including nested partitions across schemas.
func (s *structureScript) appendPostgresTables(order []uint32, tables map[uint32]postgres.TableStructure) error {
	emitted := make(map[uint32]bool)
	visiting := make(map[uint32]bool)
	var emit func(uint32) error
	emit = func(oid uint32) error {
		table, included := tables[oid]
		if emitted[oid] || !included {
			return nil
		}
		if visiting[oid] {
			return fmt.Errorf("分区父表目录关系不一致")
		}
		visiting[oid] = true
		if err := emit(table.PartitionParent); err != nil {
			return err
		}
		if err := s.append(table.DDL, table.ForeignKeys); err != nil {
			return err
		}
		delete(visiting, oid)
		emitted[oid] = true
		return nil
	}
	for _, oid := range order {
		if err := emit(oid); err != nil {
			return err
		}
	}
	return nil
}

func buildStructureExport(ctx context.Context, target core.Target, secrets core.Secrets, scope browse.ExplorerEntry) (string, int, error) {
	pg, ms := postgres.New(), mssql.New()
	var reader browse.ExplorerCatalogReader = pg
	dialect := sqlident.Postgres
	if target.Driver == core.DriverMSSQL {
		reader, dialect = ms, sqlident.MSSQL
	}
	schemas := []browse.ExplorerEntry{scope}
	if scope.Schema == "" {
		var err error
		schemas, err = collectStructureEntries(ctx, reader, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerSchema, Parent: scope})
		if err != nil {
			return "", 0, err
		}
	}
	var script structureScript
	var pgOrder []uint32
	pgTables := make(map[uint32]postgres.TableStructure)
	pgBytes := 0
	script.ddl.WriteString("-- OpsTool 表结构脚本，仅覆盖当前账号可见的用户表。\n")
	script.ddl.WriteString("-- 文件包含目录可读取的列、键、约束和索引。依赖的架构、类型、序列、权限及物理存储请另外核对。\n\n")
	if dialect == sqlident.MSSQL {
		script.ddl.WriteString("SET ANSI_NULLS ON;\nSET ANSI_PADDING ON;\nSET ANSI_WARNINGS ON;\n" +
			"SET ARITHABORT ON;\nSET CONCAT_NULL_YIELDS_NULL ON;\nSET QUOTED_IDENTIFIER ON;\nSET NUMERIC_ROUNDABORT OFF;\n\n")
	}
	for _, schema := range schemas {
		name := strings.ToLower(schema.Schema)
		if name == "sys" || name == "information_schema" || name == "pg_catalog" ||
			(dialect == sqlident.Postgres && strings.HasPrefix(name, "pg_")) {
			continue
		}
		tables, err := collectStructureEntries(ctx, reader, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: schema})
		if err != nil {
			return "", 0, err
		}
		if len(tables) == 0 {
			continue
		}
		if dialect == sqlident.MSSQL {
			snap, err := ms.CaptureSchemaSnapshot(ctx, schemacmp.CaptureRequest{Target: target, Secrets: secrets, Schema: schema.Schema})
			if err != nil {
				return "", 0, err
			}
			relations := make(map[string]schemacmp.Relation, len(snap.Relations))
			for _, rel := range snap.Relations {
				relations[rel.Name] = rel
			}
			if len(relations) != len(tables) {
				return "", 0, fmt.Errorf("架构 %s 的表清单与结构快照不一致", schema.Schema)
			}
			for _, table := range tables {
				def, keys, err := renderMSSQLTableStructure(relations[table.Name])
				if err != nil {
					return "", 0, fmt.Errorf("%s.%s: %w", table.Schema, table.Name, err)
				}
				if err := script.append(def, keys); err != nil {
					return "", 0, err
				}
			}
			continue
		}
		for _, table := range tables {
			definition, err := pg.TableStructure(ctx, target, secrets, table)
			if err != nil {
				return "", 0, err
			}
			pgBytes += structureSize(definition.DDL, definition.ForeignKeys)
			if pgBytes > structureExportMaxBytes {
				return "", 0, fmt.Errorf("导出脚本超过 32 MiB")
			}
			if _, duplicate := pgTables[table.OID]; duplicate || table.OID == 0 {
				return "", 0, fmt.Errorf("目录返回重复或无效的表身份")
			}
			pgTables[table.OID] = definition
			pgOrder = append(pgOrder, table.OID)
		}
	}
	if err := script.appendPostgresTables(pgOrder, pgTables); err != nil {
		return "", 0, err
	}
	if script.count == 0 {
		return "", 0, fmt.Errorf("当前范围没有可导出的用户表")
	}
	if script.foreignKeys.Len() != 0 {
		script.ddl.WriteString("-- 外键在表创建完成后添加。\n")
		script.ddl.WriteString(script.foreignKeys.String())
	}
	return script.ddl.String(), script.count, nil
}
