package main

import (
	"strings"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func hasObjectMenu(n *explorerNode) bool {
	switch n.entry.Kind {
	case browse.ExplorerTable, browse.ExplorerView, browse.ExplorerFunction, browse.ExplorerTrigger:
		return !explorerIsCategoryNode(n)
	}
	return false
}

func (d *nativeWindow) objectMenuItems(n *explorerNode, favorite explorerMenuEntry) []explorerMenuEntry {
	var out []explorerMenuEntry
	add := func(entries ...explorerMenuEntry) { out = append(out, entries...) }
	item := func(label, action string, icon int) explorerMenuEntry {
		return explorerMenuEntry{label: label, kind: action, icon: icon}
	}
	group := func(label string) {
		if len(out) > 0 {
			add(explorerMenuEntry{sep: true})
		}
		add(explorerMenuEntry{section: true, label: label})
	}
	sub := func(label string, icon int, children ...explorerMenuEntry) {
		add(explorerMenuEntry{label: label, icon: icon, children: children})
	}
	dialect, entry := d.nodeDialect(n), n.entry
	drop := "drop-" + string(entry.Kind)
	materialized := entry.RelationKind == browse.ObjectMaterializedView
	foreign := entry.RelationKind == browse.ObjectForeignTable
	canEditSource := !materialized && (entry.Kind == browse.ExplorerView || dialect != sqlident.MySQL)
	switch entry.Kind {
	case browse.ExplorerTable, browse.ExplorerView:
		group("数据")
		add(item("预览前 100 行", "preview100", menuIconPreview))
		if entry.Kind == browse.ExplorerTable && !foreign && dialect != sqlident.MySQL {
			add(item("编辑数据", "edit-data-node", menuIconEdit))
		}
		add(item("新建查询", "object-query", menuIconPlus), item("行数统计", "count", menuIconCount))
		if entry.Kind == browse.ExplorerTable {
			sub("生成 SQL", menuIconCode, item("SELECT 模板", "gen-select", menuIconCode),
				item("INSERT 模板", "gen-insert", menuIconPlus), item("UPDATE 模板", "gen-update", menuIconEdit),
				item("DELETE 模板", "gen-delete", menuIconTrash), item("DROP 语句（复制）", "object-gen-drop", menuIconTrash))
		} else {
			sub("生成 SQL", menuIconCode, item("SELECT 模板", "gen-select", menuIconCode),
				item("CREATE 定义（复制）", "object-gen-create", menuIconCopy), item("DROP 语句（复制）", "object-gen-drop", menuIconTrash))
		}
		group("结构与分析")
		if entry.Kind == browse.ExplorerTable {
			add(item("查看表结构 / 详情", "table-details", menuIconInfo),
				explorerMenuEntry{label: "查看建表 DDL", kind: "view-ddl", icon: menuIconCode, shortcut: "Alt+双击"},
				item("查看依赖关系", "dependencies", menuIconInfo))
			if !foreign {
				add(item("复制 / 备份表…", "clone-table", menuIconCopy))
			}
			add(item("查看外键关系", "foreign-keys", menuIconInfo),
				explorerMenuEntry{label: "重命名…", kind: "rename-table", icon: menuIconEdit, shortcut: "F2"})
			if !foreign {
				sub("编辑表结构", menuIconEdit, item("添加列…", "object-add-column", menuIconPlus),
					item("重命名列…", "object-rename-column", menuIconEdit), item("删除列…", "object-drop-column", menuIconTrash))
			}
			add(item("导出结构 (.sql)…", "object-table-export", menuIconExport))
		} else {
			if canEditSource {
				add(item("查看 / 编辑视图源码…", "object-source", menuIconEdit))
			}
			add(item("查看 DDL", "read-definition", menuIconCode), item("导出结构 (.sql)…", "export-definition", menuIconExport),
				item("刷新视图目录", "refresh-object", menuIconRefresh))
			if dialect == sqlident.MSSQL || materialized {
				label := "刷新视图元数据"
				if materialized {
					label = "刷新物化视图数据"
				}
				add(item(label, "object-refresh", menuIconRefresh))
			} else if dialect == sqlident.Oracle {
				add(item("编译视图", "object-compile", menuIconRefresh))
			}
			add(item("查看依赖关系", "dependencies", menuIconInfo))
		}
		group("导入导出")
		formats := []explorerMenuEntry{item("CSV…", "export-csv", menuIconExport), item("Excel (.xlsx)…", "export-xlsx", menuIconExport), item("JSON…", "export-json", menuIconExport)}
		if entry.Kind == browse.ExplorerTable {
			formats = append(formats, item("INSERT SQL…", "export-insert", menuIconCode))
		}
		sub("导出数据", menuIconExport, formats...)
		if entry.Kind == browse.ExplorerTable && !foreign {
			add(item("导入数据…", "import-data", menuIconInsert), item("生成测试数据 SQL…", "object-sample", menuIconPlus))
		}
	case browse.ExplorerFunction:
		group("执行与排查")
		add(item("测试 / 执行函数…", "object-function-exec", menuIconPlay),
			item("执行历史…", "routine-history", menuIconInfo), item("查看依赖关系", "dependencies", menuIconInfo))
		group("定义")
		if canEditSource {
			add(item("查看 / 编辑源码…", "object-source", menuIconEdit))
		}
		add(item("查看 DDL", "read-definition", menuIconCode), item("导出结构 (.sql)…", "export-definition", menuIconExport))
		sub("生成 SQL", menuIconCode, item("调用模板（复制）", "object-function-copy-call", menuIconCopy),
			item("CREATE 定义（复制）", "object-gen-create", menuIconCopy), item("DROP 语句（复制）", "object-gen-drop", menuIconTrash))
		if dialect == sqlident.Oracle {
			add(item("编译函数", "object-compile", menuIconRefresh))
		}
	case browse.ExplorerTrigger:
		group("定义")
		if canEditSource && entry.Parent != "" {
			add(item("查看 / 编辑源码…", "object-source", menuIconEdit))
		}
		add(item("查看 DDL", "read-definition", menuIconCode), item("导出结构 (.sql)…", "export-definition", menuIconExport))
		gen := []explorerMenuEntry{item("CREATE 定义（复制）", "object-gen-create", menuIconCopy), item("DROP 语句（复制）", "object-gen-drop", menuIconTrash)}
		if entry.Parent != "" && dialect != sqlident.MySQL {
			gen = append(gen, item("ENABLE 语句（复制）", "object-gen-enable", menuIconCopy), item("DISABLE 语句（复制）", "object-gen-disable", menuIconCopy))
		}
		sub("生成 SQL", menuIconCode, gen...)
		if entry.Parent != "" {
			add(item("定位关联表 / 视图", "trigger-parent", menuIconInfo))
		}
		add(item("查看依赖关系", "dependencies", menuIconInfo))
		if entry.Parent != "" && dialect != sqlident.MySQL {
			group("触发器状态 · " + firstNonEmpty(entry.TriggerStatus, "未知"))
			add(item("启用触发器…", "object-enable", menuIconPlay))
			disable := item("禁用触发器…", "object-disable", menuIconDisconnect)
			disable.danger = true
			add(disable)
		}
		if dialect == sqlident.Oracle {
			add(item("编译触发器", "object-compile", menuIconRefresh))
		}
	}
	group("对象操作")
	if entry.Kind != browse.ExplorerTable {
		open := item("新标签页查看 DDL", "view-ddl", menuIconCode)
		open.shortcut = "Alt+双击"
		add(open)
	}
	if entry.Kind != browse.ExplorerTable && (entry.Kind != browse.ExplorerTrigger || dialect != sqlident.MySQL) && !(materialized && dialect == sqlident.Oracle) {
		rename := item("重命名…", "object-rename", menuIconEdit)
		rename.shortcut = "F2"
		if entry.Kind == browse.ExplorerFunction && (dialect == sqlident.MySQL || dialect == sqlident.Oracle) {
			rename.label = "生成改名脚本…"
		}
		add(rename)
	}
	if entry.Kind == browse.ExplorerFunction {
		add(item("复制函数…", "object-clone-function", menuIconCopy))
	}
	pref := d.procedurePreference(n)
	pin := "置顶"
	if pref.Pinned {
		pin = "取消置顶"
	}
	add(item(pin, "object-pin", menuIconSortAsc), favorite)
	defaultMode := "ddl"
	if explorerIsRelation(n) {
		defaultMode = "data"
	} else if canEditSource && (entry.Kind != browse.ExplorerTrigger || entry.Parent != "") {
		defaultMode = "source"
	}
	mode := firstNonEmpty(pref.Open, defaultMode)
	modes := []explorerMenuEntry{{label: "只读 DDL", kind: "object-open-ddl", checked: mode == "ddl"}}
	if explorerIsRelation(n) {
		modes = append(modes, explorerMenuEntry{label: "查看数据", kind: "object-open-data", checked: mode == "data"})
	}
	if canEditSource && entry.Kind != browse.ExplorerTable && (entry.Kind != browse.ExplorerTrigger || entry.Parent != "") {
		modes = append(modes, explorerMenuEntry{label: "源码编辑", kind: "object-open-source", checked: mode == "source"})
	}
	if entry.Kind == browse.ExplorerFunction {
		modes = append(modes, explorerMenuEntry{label: "测试函数", kind: "object-open-exec", checked: mode == "exec"})
		add(item("新建查询（调用模板）", "call-template", menuIconCode))
	}
	if len(modes) > 1 {
		sub("双击打开方式", menuIconInfo, modes...)
	}
	copyName := item("复制名称", "copy-name", menuIconCopy)
	copyName.shortcut = "Ctrl+C"
	refresh := item("刷新目录", "refresh-parent", menuIconRefresh)
	refresh.shortcut = "F5"
	qualified := item("复制全限定名", "copy-qualified", menuIconCopy)
	if entry.Kind == browse.ExplorerTable {
		sub("复制", menuIconCopy, copyName, qualified, item("复制全部列名", "copy-columns", menuIconCopy))
	} else {
		add(copyName, qualified)
	}
	add(refresh)
	group("危险操作")
	if entry.Kind == browse.ExplorerTable && !foreign {
		add(explorerMenuEntry{label: "清空表数据 (TRUNCATE)", kind: "truncate-table", icon: menuIconDisconnect, danger: true})
	}
	label := "删除" + explorerKindLabel(entry.Kind) + " (DROP)"
	add(explorerMenuEntry{label: label, kind: drop, icon: menuIconTrash, danger: true, shortcut: "Del"})
	return out
}

func (d *nativeWindow) handleObjectMenu(s *session, n *explorerNode, action string) bool {
	if strings.HasPrefix(action, "object-open-") || action == "object-pin" {
		pref := d.procedurePreference(n)
		if action == "object-pin" {
			pref.Pinned = !pref.Pinned
		} else {
			pref.Open = strings.TrimPrefix(action, "object-open-")
		}
		d.saveExplorerPreference(n, pref)
		return true
	}
	switch action {
	case "object-query":
		d.newExplorerQuerySchema(n.asset, n.entry.Database, n.entry.Schema, d.nextQueryTabTitle(), "")
	case "object-read", "view-ddl":
		if n.entry.Kind == browse.ExplorerTable {
			d.openTableStructure(n, false)
		} else {
			d.loadExplorer(s, n, 0, "read-definition")
		}
	case "object-source", "object-clone-function":
		d.loadExplorer(s, n, 0, action)
	case "object-function-exec":
		d.loadRoutineInvocation(n, "execute")
	case "object-function-copy-call":
		d.loadRoutineInvocation(n, "copy")
	case "object-rename":
		d.promptObjectRename(n)
	case "object-refresh":
		d.promptObjectOperation(n, "refresh", "刷新视图")
	case "object-compile":
		d.promptObjectOperation(n, "compile", "编译"+explorerKindLabel(n.entry.Kind))
	case "object-enable":
		d.promptObjectOperation(n, "enable", "启用触发器")
	case "object-disable":
		d.promptObjectOperation(n, "disable", "禁用触发器")
	case "object-add-column", "object-rename-column", "object-drop-column":
		d.promptTableColumn(n, strings.TrimPrefix(action, "object-"))
	case "object-sample":
		d.generateTableSample(n)
	case "copy-columns":
		d.copyObjectColumns(n)
	case "gen-select", "gen-insert", "gen-update", "gen-delete":
		d.generateRelationSQL(n, action)
	case "object-table-export":
		d.openTableStructure(n, true)
	case "object-gen-create", "object-gen-drop", "object-gen-enable", "object-gen-disable":
		d.generateObjectSQL(n, strings.TrimPrefix(action, "object-gen-"))
	default:
		return false
	}
	return true
}

func (d *nativeWindow) openPreferredTreeObject(s *session, n *explorerNode, alt bool) {
	mode := d.procedurePreference(n).Open
	switch {
	case alt || mode == "ddl":
		d.handleObjectMenu(s, n, "object-read")
	case mode == "exec":
		d.loadRoutineInvocation(n, "execute")
	case mode == "source":
		d.loadExplorer(s, n, 0, "object-source")
	default:
		d.explorerOpenNode(s, n)
	}
}
