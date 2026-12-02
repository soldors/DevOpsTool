package main

// explorer_maintenance_windows.go · 对象维护动作（备份/重命名/清空/删除/建库建表）。

import (
	"strings"
	"time"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func dialectLabel(dialect string) string {
	switch sqlident.Normalize(dialect) {
	case sqlident.MSSQL:
		return "SQL Server"
	case sqlident.MySQL:
		return "MySQL"
	case sqlident.Oracle:
		return "Oracle"
	default:
		return "PostgreSQL"
	}
}

// modalContextPill 拼出“连接 / 库 / 架构 · 方言”的确认胶囊。
func (d *nativeWindow) modalContextPill(n *explorerNode) string {
	ctx := strings.TrimSpace(d.nodeContextLabel(n))
	if ctx == "" {
		ctx = n.label
	}
	return ctx + " · " + dialectLabel(d.nodeDialect(n))
}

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
	if n.entry.Database != "" {
		parts = append(parts, n.entry.Database)
	}
	if n.entry.Schema != "" {
		parts = append(parts, n.entry.Schema)
	}
	return strings.Join(parts, " / ")
}

// runMaintenance 在绑定该对象上下文的新标签中执行/生成 SQL（标签默认干净态）。
func (d *nativeWindow) runMaintenance(n *explorerNode, title, sql string, execute bool) {
	if n == nil || strings.TrimSpace(sql) == "" {
		return
	}
	d.newExplorerQuery(n.asset, n.entry.Database, title, sql)
	if execute {
		d.runCurrent()
		d.setToast("已提交执行：" + title)
	} else if s := d.app.currentSession(); s != nil {
		// 生成脚本的新标签是干净草稿：保存点即当前文本。
		s.savedHash = sessionTextHash(s.text)
		s.savedEmpty = strings.TrimSpace(s.text) == ""
		s.dirty = false
	}
}

func (d *nativeWindow) refreshNodeParent(n *explorerNode) {
	if n == nil || n.parent == "" {
		return
	}
	s := d.app.currentSession()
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
	d.showModal(modalInput, "复制 / 备份表", d.modalContextPill(n)+" · 源表 "+n.entry.Name,
		defaultName, "同时复制表数据", true, preview, "", "立即执行", func(value string, checked bool) {
			name := strings.TrimSpace(value)
			if name == "" {
				d.setToast("请输入新表名")
				return
			}
			sqls := sqlident.CloneTableSQL(dialect, n.entry.Schema, n.entry.Name, name, checked)
			d.runMaintenance(n, "备份 "+name, strings.Join(sqls, "\n"), true)
			d.refreshNodeParent(n)
		})
	if d.modal.open {
		d.modal.validateIdent = true
		d.modal.altLabel = "仅生成 SQL"
		d.modal.previewFor = func(value string) string {
			name := strings.TrimSpace(value)
			if name == "" {
				name = defaultName
			}
			return strings.Join(sqlident.CloneTableSQL(dialect, n.entry.Schema, n.entry.Name, name, d.modal.checked), "\n")
		}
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
	d.showModal(modalInput, "重命名表", d.modalContextPill(n)+" · 当前表 "+n.entry.Name,
		n.entry.Name, "", false, preview, "", "执行重命名", func(value string, _ bool) {
			name := strings.TrimSpace(value)
			if name == "" || name == n.entry.Name {
				d.setToast("请输入新的表名")
				return
			}
			d.runMaintenance(n, "重命名 "+n.entry.Name, sqlident.RenameSQL(dialect, n.entry.Schema, n.entry.Name, name), true)
			d.setToast("已重命名 " + n.entry.Name + " → " + name)
			d.refreshNodeParent(n)
		})
	if d.modal.open {
		d.modal.validateIdent = true
		d.modal.previewFor = func(value string) string {
			name := strings.TrimSpace(value)
			if name == "" {
				name = n.entry.Name
			}
			return sqlident.RenameSQL(dialect, n.entry.Schema, n.entry.Name, name)
		}
	}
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
			d.setToast("已清空 " + n.entry.Name)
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
		objectKind, title = "procedure", "删除存储过程 (DROP)"
	case "drop-function":
		objectKind, title = "function", "删除函数 (DROP)"
	case "drop-trigger":
		objectKind, title = "trigger", "删除触发器 (DROP)"
	}
	sql := sqlident.DropSQL(dialect, objectKind, n.entry.Schema, n.entry.Name)
	d.showModal(modalStrong, title, d.nodeContextLabel(n)+" · "+n.entry.Name,
		"", "", false, sql, n.entry.Name, "删除", func(_ string, _ bool) {
			d.runMaintenance(n, "删除 "+n.entry.Name, sql, true)
			d.setToast("已删除 " + n.entry.Name)
			if s != nil && s.object == n.entry.Name {
				s.object = ""
				if d.app.inspector {
					d.closeInspector()
				}
			}
			d.refreshNodeParent(n)
		})
}

func (d *nativeWindow) promptCreateDatabase(s *session, n *explorerNode) {
	dialect := d.nodeDialect(n)
	sql := sqlident.CreateDatabaseSQL(dialect, "new_database")
	d.showModal(modalInput, "新建数据库", d.modalContextPill(n), "new_database", "", false, sql, "", "创建", func(value string, _ bool) {
		name := strings.TrimSpace(value)
		if name == "" {
			d.setToast("请输入数据库名")
			return
		}
		d.runMaintenance(n, "新建数据库 "+name, sqlident.CreateDatabaseSQL(dialect, name), true)
		d.setToast("已创建数据库 " + name)
		d.loadExplorer(s, n, 0, "")
	})
	if d.modal.open {
		d.modal.validateIdent = true
		d.modal.previewFor = func(value string) string {
			name := strings.TrimSpace(value)
			if name == "" {
				name = "new_database"
			}
			return sqlident.CreateDatabaseSQL(dialect, name)
		}
	}
}

func (d *nativeWindow) promptCreateTable(s *session, n *explorerNode) {
	dialect := d.nodeDialect(n)
	name := "new_table"
	schema := n.entry.Schema
	preview := sqlident.CreateTableTemplateSQL(dialect, schema, name)
	d.showModal(modalInput, "新建表", d.modalContextPill(n), name, "", false, preview, "", "生成 SQL", func(value string, _ bool) {
		table := strings.TrimSpace(value)
		if table == "" {
			d.setToast("请输入表名")
			return
		}
		d.runMaintenance(n, "新建表 "+table, sqlident.CreateTableTemplateSQL(dialect, schema, table), false)
	})
	if d.modal.open {
		d.modal.validateIdent = true
		d.modal.previewFor = func(value string) string {
			table := strings.TrimSpace(value)
			if table == "" {
				table = name
			}
			return sqlident.CreateTableTemplateSQL(dialect, schema, table)
		}
	}
}

func (d *nativeWindow) createObjectTemplate(s *session, n *explorerNode, kind string) {
	d.promptCreateObject(s, n, kind)
}

func (d *nativeWindow) promptCreateObject(s *session, n *explorerNode, kind string) {
	dialect := d.nodeDialect(n)
	label, name := "新建视图", "new_view"
	switch kind {
	case "procedure":
		label, name = "新建存储过程", "new_procedure"
	case "function":
		label, name = "新建函数", "new_function"
	}
	template := func(object string) string {
		if kind == "view" {
			return sqlident.CreateViewTemplateSQL(dialect, n.entry.Schema, object, n.entry.Name, nil)
		}
		return sqlident.CreateRoutineTemplateSQL(dialect, kind, n.entry.Schema, object)
	}
	d.showModal(modalInput, label, d.modalContextPill(n), name, "", false, template(name), "", "生成 SQL", func(value string, _ bool) {
		object := strings.TrimSpace(value)
		if object == "" {
			d.setToast("请输入对象名称")
			return
		}
		d.runMaintenance(n, label+" "+object, template(object), false)
	})
	if d.modal.open {
		d.modal.validateIdent = true
		d.modal.previewFor = func(value string) string {
			object := strings.TrimSpace(value)
			if object == "" {
				object = name
			}
			return template(object)
		}
	}
}

var _ = browse.ExplorerTable
