package main

// explorer_maintenance_windows.go · 对象维护动作（备份/重命名/清空/删除/建库建表）。

import (
	"strings"
	"time"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

func (d *nativeWindow) nodeDialect(n *explorerNode) string {
	if n == nil {
		return sqlident.Postgres
	}
	driver := ""
	if a := d.app.assetFor(n.asset); a != nil {
		driver = a.driver
	}
	return sqlident.Normalize(driver)
}

func (d *nativeWindow) nodeContextLabel(n *explorerNode) string {
	parts := []string{}
	if a := d.app.assetFor(n.asset); a != nil {
		parts = append(parts, a.name)
	}
	db, schema := d.nodeScope(n)
	if db != "" {
		parts = append(parts, db)
	}
	if schema != "" {
		parts = append(parts, schema)
	}
	return strings.Join(parts, " / ")
}

// nodeScope 返回节点所属库/Schema：普通对象取 entry，分类节点取冻结的
// request.Parent（缺失时沿父链补齐身份）。
func (d *nativeWindow) nodeScope(n *explorerNode) (database, schema string) {
	if n == nil {
		return "", ""
	}
	database, schema = n.entry.Database, n.entry.Schema
	if n.request.Kind != "" {
		if n.request.Parent.Database != "" {
			database = n.request.Parent.Database
		}
		if n.request.Parent.Schema != "" {
			schema = n.request.Parent.Schema
		}
	}
	if database == "" || schema == "" {
		s := d.app.currentSession()
		if s != nil {
			for cur := n; cur != nil && (database == "" || schema == ""); cur = s.explorer.nodes[cur.parent] {
				if database == "" && cur.entry.Database != "" {
					database = cur.entry.Database
				}
				if schema == "" && cur.entry.Schema != "" {
					schema = cur.entry.Schema
				}
			}
		}
	}
	return database, schema
}

// runMaintenance 在绑定该对象上下文的新标签中执行/生成 SQL（标签默认干净态）。
func (d *nativeWindow) runMaintenance(n *explorerNode, title, sql string, execute bool) {
	if n == nil || strings.TrimSpace(sql) == "" {
		return
	}
	database, schema := d.nodeScope(n)
	s := d.newExplorerQuerySchema(n.asset, database, schema, title, sql)
	if execute {
		if d.live == nil {
			d.setToast("演示模式已生成 SQL 草稿")
			return
		}
		if len(sqltext.SplitSQLStatements(sql, d.executionDialect(s))) != 1 {
			d.setToast("已生成多语句草稿，请逐条核对")
			return
		}
		d.runCurrent()
		if s.runID != "" {
			refresh := firstNonEmpty(n.parent, n.id)
			s.maintenance = &maintenanceRun{runID: s.runID, title: title, refresh: refresh}
			d.setToast("已提交执行：" + title)
		}
	} else if s != nil {
		// 仅生成 SQL 的草稿标签是干净态：保存点即当前文本。
		s.savedHash = sessionTextHash(s.text)
		s.savedEmpty = strings.TrimSpace(s.text) == ""
		s.dirty = false
	}
}

type maintenanceRun struct{ runID, title, refresh string }

func (d *nativeWindow) finishMaintenance(s *session, e runEvent) {
	run := s.maintenance
	if run == nil || run.runID != e.runID {
		return
	}
	s.maintenance = nil
	if e.status != statusDone {
		return
	}
	if node := s.explorer.nodes[run.refresh]; node != nil && node.request.Kind != "" && d.hasSQLExplorer() {
		d.loadExplorer(s, node, 0, "")
	}
	d.setToast(run.title + "成功")
}

func (d *nativeWindow) refreshNodeParent(n *explorerNode) {
	if n == nil || n.parent == "" {
		return
	}
	s := d.visibleExplorerSession()
	if s == nil {
		return
	}
	if parent := s.explorer.nodes[n.parent]; parent != nil {
		d.loadExplorer(s, parent, 0, "")
	}
}

func (d *nativeWindow) promptCloneTable(s *session, n *explorerNode) {
	if n == nil {
		return
	}
	dialect := d.nodeDialect(n)
	defaultName := n.entry.Name + "_bak_" + time.Now().Format("20060102")
	preview := strings.Join(sqlident.CloneTableSQL(dialect, n.entry.Schema, n.entry.Name, defaultName, true), "\n")
	d.showModal(modalInput, "复制 / 备份表", d.nodeContextLabel(n)+" · 源表 "+n.entry.Name,
		defaultName, "同时复制表数据", true, preview, "", "立即执行", func(value string, checked bool) {
			name := strings.TrimSpace(value)
			if name == "" {
				d.setToast("请输入新表名")
				return
			}
			sqls := sqlident.CloneTableSQL(dialect, n.entry.Schema, n.entry.Name, name, checked)
			d.runMaintenance(n, "备份 "+name, strings.Join(sqls, "\n"), true)
		})
	if d.modal.open {
		d.modal.altLabel = "仅生成 SQL"
		d.modal.onAlt = func(value string) {
			name := strings.TrimSpace(value)
			if name == "" {
				name = defaultName
			}
			sqls := sqlident.CloneTableSQL(dialect, n.entry.Schema, n.entry.Name, name, true)
			d.runMaintenance(n, "备份 "+name, strings.Join(sqls, "\n"), false)
		}
	}
}

func (d *nativeWindow) promptRenameTable(s *session, n *explorerNode) {
	if n == nil {
		return
	}
	dialect := d.nodeDialect(n)
	preview := sqlident.RenameSQL(dialect, n.entry.Schema, n.entry.Name, n.entry.Name)
	d.showModal(modalInput, "重命名表", d.nodeContextLabel(n)+" · 当前表 "+n.entry.Name,
		n.entry.Name, "", false, preview, "", "执行重命名", func(value string, _ bool) {
			name := strings.TrimSpace(value)
			if name == "" || name == n.entry.Name {
				d.setToast("请输入新的表名")
				return
			}
			d.runMaintenance(n, "重命名 "+n.entry.Name, sqlident.RenameSQL(dialect, n.entry.Schema, n.entry.Name, name), true)
		})
}

func (d *nativeWindow) promptTruncateTable(s *session, n *explorerNode) {
	if n == nil {
		return
	}
	dialect := d.nodeDialect(n)
	sql := sqlident.TruncateSQL(dialect, n.entry.Schema, n.entry.Name)
	d.showModal(modalStrong, "清空表数据 (TRUNCATE)", d.nodeContextLabel(n)+" · "+n.entry.Name,
		"", "", false, sql, n.entry.Name, "清空数据", func(_ string, _ bool) {
			d.runMaintenance(n, "清空 "+n.entry.Name, sql, true)
		})
}

func (d *nativeWindow) promptDropObject(s *session, n *explorerNode, kind string) {
	if n == nil {
		return
	}
	dialect := d.nodeDialect(n)
	objectKind := "table"
	title := "删除表 (DROP)"
	switch kind {
	case "drop-view":
		objectKind, title = "view", "删除视图 (DROP)"
	case "drop-procedure":
		if procSummaryFromNode(n.entry, dialect).Package != "" {
			d.setToast("请在包定义中移除包内过程")
			d.loadExplorer(s, n, 0, "read-definition")
			return
		}
		objectKind, title = "procedure", "删除存储过程 (DROP)"
	case "drop-function":
		objectKind, title = "function", "删除函数 (DROP)"
	case "drop-trigger":
		objectKind, title = "trigger", "删除触发器 (DROP)"
	}
	sql := sqlident.DropSQL(dialect, objectKind, n.entry.Schema, n.entry.Name)
	if dialect == sqlident.Postgres {
		switch objectKind {
		case "function", "procedure":
			sql = "DROP " + strings.ToUpper(objectKind) + " " + sqlident.QuoteQualified(dialect, n.entry.Schema, n.entry.Name) + "(" + n.entry.Signature + ");"
		case "trigger":
			if n.entry.Parent == "" {
				d.setToast("无法确认触发器所属关系")
				return
			}
			sql = "DROP TRIGGER " + sqlident.QuoteIdent(dialect, n.entry.Name) + " ON " +
				sqlident.QuoteQualified(dialect, firstNonEmpty(n.entry.ParentSchema, n.entry.Schema), n.entry.Parent) + ";"
		}
	}
	node := *n
	target, valid := d.nodeReadTarget(&node)
	d.showModal(modalStrong, title, d.nodeContextLabel(&node)+" · "+node.entry.Name,
		"", "", false, sql, node.entry.Name, "删除", func(_ string, _ bool) {
			if objectKind == "procedure" && (dialect == sqlident.MSSQL || dialect == sqlident.Postgres) {
				current, ok := d.nodeReadTarget(&node)
				if !valid || !ok || current != target {
					d.setToast("连接已变化，请重新打开菜单")
					return
				}
				d.startProcedureMaintenance(nil, &node, "drop", "", "")
				return
			}
			d.runMaintenance(&node, "删除 "+node.entry.Name, sql, true)
		})
}

func (d *nativeWindow) promptCreateDatabase(s *session, n *explorerNode) {
	dialect := d.nodeDialect(n)
	sql := sqlident.CreateDatabaseSQL(dialect, "new_database")
	d.showModal(modalInput, "新建数据库", d.nodeContextLabel(n), "new_database", "", false, sql, "", "创建", func(value string, _ bool) {
		name := strings.TrimSpace(value)
		if name == "" {
			d.setToast("请输入数据库名")
			return
		}
		d.runMaintenance(n, "新建数据库 "+name, sqlident.CreateDatabaseSQL(dialect, name), true)
	})
}

func (d *nativeWindow) promptCreateTable(s *session, n *explorerNode) {
	dialect := d.nodeDialect(n)
	name := "new_table"
	schema := n.entry.Schema
	preview := sqlident.CreateTableTemplateSQL(dialect, schema, name)
	d.showModal(modalInput, "新建表", d.nodeContextLabel(n), name, "", false, preview, "", "生成 SQL", func(value string, _ bool) {
		table := strings.TrimSpace(value)
		if table == "" {
			d.setToast("请输入表名")
			return
		}
		d.runMaintenance(n, "新建表 "+table, sqlident.CreateTableTemplateSQL(dialect, schema, table), false)
	})
}

func (d *nativeWindow) createObjectTemplate(s *session, n *explorerNode, kind string) {
	dialect := d.nodeDialect(n)
	name := "new_" + kind
	var sql string
	switch kind {
	case "view":
		sql = sqlident.CreateViewTemplateSQL(dialect, n.entry.Schema, name, n.entry.Name, nil)
	case "procedure":
		sql = sqlident.CreateRoutineTemplateSQL(dialect, "procedure", n.entry.Schema, name)
	default:
		sql = sqlident.CreateRoutineTemplateSQL(dialect, "function", n.entry.Schema, name)
	}
	d.runMaintenance(n, "新建"+kind, sql, false)
}

var _ = browse.ExplorerTable
