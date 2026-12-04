package main

// explorer_category_menus_windows.go · SQL 对象浏览器分类目录右键菜单。
//
// 表分类之外，视图/函数/存储过程/触发器/序列/同义词六个同级目录复用同一套
// 通用命令（刷新、展开/折叠、筛选/清除、名称排序、在该范围新建查询），并按
// 方言能力追加创建草稿、查找和分类定义导出。分类节点的身份只取
// request.Kind + n.asset（连接）以及 request.Parent（库/Schema/父对象），
// 不使用显示标签，避免改名或本地化影响动作路由。

import (
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

var explorerCategoryKinds = []browse.ExplorerKind{
	browse.ExplorerView,
	browse.ExplorerFunction,
	browse.ExplorerProcedure,
	browse.ExplorerTrigger,
	browse.ExplorerSequence,
	browse.ExplorerSynonym,
}

// explorerCategoryKind 识别分类目录节点：entry.Kind 为空且 request.Kind 是
// 六个分类之一。表分类("表")沿用既有专用菜单，不在此列表内。
func explorerCategoryKind(n *explorerNode) (browse.ExplorerKind, bool) {
	if n == nil || n.entry.Kind != "" || n.request.Kind == "" {
		return "", false
	}
	for _, kind := range explorerCategoryKinds {
		if n.request.Kind == kind {
			return kind, true
		}
	}
	return "", false
}

func explorerIsCategoryNode(n *explorerNode) bool {
	_, ok := explorerCategoryKind(n)
	return ok
}

// explorerCategoryScope 返回分类的冻结作用域（库/Schema/父对象）。
func (d *nativeWindow) explorerCategoryScope(s *session, n *explorerNode) browse.ExplorerEntry {
	if n == nil {
		return browse.ExplorerEntry{}
	}
	scope := n.request.Parent
	if s != nil {
		for cur := n; cur != nil; cur = s.explorer.nodes[cur.parent] {
			if scope.Database == "" && cur.entry.Database != "" {
				scope.Database = cur.entry.Database
			}
			if scope.Schema == "" && cur.entry.Schema != "" {
				scope.Schema = cur.entry.Schema
			}
		}
	}
	return scope
}

// explorerCategoryCapabilities 是分类动作的方言能力矩阵。createKind 为空表示
// 该方言没有此对象类型（如 MySQL 序列/同义词）。
func explorerCategoryCapabilities(driver core.Driver, kind browse.ExplorerKind) (createKind string, exportDefinitions bool) {
	switch kind {
	case browse.ExplorerView:
		return "view", true
	case browse.ExplorerFunction:
		return "function", true
	case browse.ExplorerProcedure:
		return "procedure", true
	case browse.ExplorerTrigger:
		return "trigger", driver == core.DriverPostgres || driver == core.DriverMSSQL
	case browse.ExplorerSequence:
		if driver == core.DriverMySQL {
			return "", false
		}
		return "sequence", driver == core.DriverPostgres || driver == core.DriverMSSQL
	case browse.ExplorerSynonym:
		if driver == core.DriverMSSQL || driver == core.DriverOracle {
			return "synonym", driver == core.DriverMSSQL
		}
		return "", false
	}
	return "", false
}

func explorerCategoryCreateLabel(kind browse.ExplorerKind) string {
	switch kind {
	case browse.ExplorerView:
		return "新建视图…"
	case browse.ExplorerFunction:
		return "新建函数…"
	case browse.ExplorerProcedure:
		return "新建存储过程…"
	case browse.ExplorerTrigger:
		return "新建触发器…"
	case browse.ExplorerSequence:
		return "新建序列…"
	case browse.ExplorerSynonym:
		return "新建同义词…"
	}
	return "新建…"
}

func explorerCategoryCreateIcon(kind browse.ExplorerKind) int {
	switch kind {
	case browse.ExplorerView:
		return menuIconView
	case browse.ExplorerFunction:
		return menuIconFunction
	case browse.ExplorerProcedure:
		return menuIconProcedure
	case browse.ExplorerTrigger:
		return menuIconTrigger
	}
	return menuIconPlus
}

// explorerCategoryMenuItems 组装六个分类目录的完整菜单。
func (d *nativeWindow) explorerCategoryMenuItems(s *session, n *explorerNode) []explorerMenuEntry {
	kind, ok := explorerCategoryKind(n)
	if !ok {
		return nil
	}
	var items []explorerMenuEntry
	sec := func(title string) {
		if len(items) > 0 && !items[len(items)-1].sep {
			items = append(items, explorerMenuEntry{sep: true})
		}
		items = append(items, explorerMenuEntry{section: true, label: title})
	}
	driver := d.explorerDriver(n.asset)
	createKind, exportDefinitions := explorerCategoryCapabilities(driver, kind)

	sec("常用")
	if createKind != "" {
		items = append(items, explorerMenuEntry{
			label: explorerCategoryCreateLabel(kind), kind: "create-" + createKind + "-category",
			icon: explorerCategoryCreateIcon(kind),
		})
	}
	items = append(items, explorerMenuEntry{label: "在此范围新建查询", kind: "new-query-category", icon: menuIconPlus, shortcut: "Ctrl+N"})
	items = append(items, explorerMenuEntry{label: "刷新", kind: "refresh", icon: menuIconRefresh, shortcut: "F5"})

	sec("浏览与分析")
	items = append(items, explorerMenuEntry{label: "筛选本分类…", kind: "filter-category", icon: menuIconFilter})
	if strings.TrimSpace(n.request.Search) != "" {
		items = append(items, explorerMenuEntry{label: "清除分类筛选", kind: "clear-category-filter", icon: menuIconFilter})
	}
	items = append(items, explorerMenuEntry{label: "展开本分类", kind: "expand-category", icon: menuIconExpand, disabled: n.open})
	items = append(items, explorerMenuEntry{label: "折叠本分类", kind: "collapse-subtree", icon: menuIconCollapse, disabled: !n.open})
	items = append(items, explorerMenuEntry{label: "排序方式", icon: menuIconSortAsc, children: []explorerMenuEntry{
		{label: "名称升序 (A–Z)", kind: "sort-name", icon: menuIconSortAsc, checked: !n.request.Descending},
		{label: "名称降序 (Z–A)", kind: "sort-name-desc", icon: menuIconSortDesc, checked: n.request.Descending},
	}})
	if kind == browse.ExplorerView {
		items = append(items, explorerMenuEntry{label: "查找视图…", kind: "find-view-category", icon: menuIconSearch})
	}
	if exportDefinitions {
		sec("导出")
		items = append(items, explorerMenuEntry{
			label: "导出本分类定义 (.sql)…", kind: "export-category-definitions", icon: menuIconExport,
		})
	}

	return items
}

// promptCategoryFilter 打开分类筛选输入框（与表分类同一套通用分组刷新）。
func (d *nativeWindow) promptCategoryFilter(s *session, n *explorerNode, title string) {
	if s == nil || n == nil {
		return
	}
	if title == "" {
		title = "筛选本分类"
	}
	d.showModal(modalInput, title, d.nodeContextLabel(n), n.request.Search, "", false,
		"输入名称的一部分，留空显示整个分类。", "", "应用", func(value string, _ bool) {
			if d.app.currentSession() == s && s.explorer.nodes[n.id] == n {
				d.changeExplorerGroup(s, n, value, n.request.Descending)
			}
		})
}

// newCategoryQuery 在当前分类冻结的库/Schema 范围内新建查询标签。
func (d *nativeWindow) newCategoryQuery(s *session, n *explorerNode) {
	kind, _ := explorerCategoryKind(n)
	scope := d.explorerCategoryScope(s, n)
	d.newExplorerQuerySchema(n.asset, scope.Database, scope.Schema, explorerKindLabel(kind)+" 查询", "")
}

// promptCategoryDraft 生成分类对象的创建草稿：只打开新标签，不执行。
func (d *nativeWindow) promptCategoryDraft(s *session, n *explorerNode, kind browse.ExplorerKind) {
	if s == nil || n == nil {
		return
	}
	scope := d.explorerCategoryScope(s, n)
	dialect := d.nodeDialect(n)
	title := strings.TrimSuffix(explorerCategoryCreateLabel(kind), "…")
	defaultName := "new_" + string(kind)

	build := func(name, parent, target string) string {
		switch kind {
		case browse.ExplorerView:
			table := parent
			if table == "" {
				table = "source_table"
			}
			return sqlidentViewTemplate(dialect, scope.Schema, name, table)
		case browse.ExplorerFunction:
			return sqlidentRoutineTemplate(dialect, "function", scope.Schema, name)
		case browse.ExplorerProcedure:
			return sqlidentRoutineTemplate(dialect, "procedure", scope.Schema, name)
		case browse.ExplorerSequence:
			return sqlidentSequenceTemplate(dialect, scope.Schema, name)
		case browse.ExplorerSynonym:
			return sqlidentSynonymTemplate(dialect, scope.Schema, name, target)
		case browse.ExplorerTrigger:
			return sqlidentTriggerTemplate(dialect, scope.Schema, name, scope.Schema, parent)
		}
		return ""
	}

	switch kind {
	case browse.ExplorerTrigger:
		// 触发器先选父表/视图，再命名，避免生成无归属的草稿。
		d.showModal(modalInput, title, d.nodeContextLabel(n), "", "", false,
			"触发器关联的表或视图名称（当前 Schema）。", "", "下一步", func(parent string, _ bool) {
				parent = strings.TrimSpace(parent)
				if parent == "" {
					d.setToast("请选择触发器所属的表或视图")
					return
				}
				d.showModal(modalInput, title, d.nodeContextLabel(n), defaultName, "", false,
					"触发器名称。", build(defaultName, parent, ""), "生成 SQL", func(name string, _ bool) {
						name = strings.TrimSpace(name)
						if name == "" {
							d.setToast("请输入对象名称")
							return
						}
						d.runMaintenance(n, title+" "+name, build(name, parent, ""), false)
					})
			})
	case browse.ExplorerSynonym:
		// 同义词先命名，再填目标对象，保留目标身份。
		d.showModal(modalInput, title, d.nodeContextLabel(n), defaultName, "", false,
			"同义词名称。", "", "下一步", func(name string, _ bool) {
				name = strings.TrimSpace(name)
				if name == "" {
					d.setToast("请输入对象名称")
					return
				}
				target := strings.TrimSpace(scope.Schema)
				if target != "" {
					target += ".target_object"
				} else {
					target = "target_object"
				}
				d.showModal(modalInput, title, d.nodeContextLabel(n), target, "", false,
					"同义词指向的目标对象（可含 Schema）。", build(name, "", target), "生成 SQL", func(value string, _ bool) {
						value = strings.TrimSpace(value)
						if value == "" {
							d.setToast("请输入目标对象")
							return
						}
						d.runMaintenance(n, title+" "+name, build(name, "", value), false)
					})
			})
	default:
		d.showModal(modalInput, title, d.nodeContextLabel(n), defaultName, "", false,
			"对象名称。", build(defaultName, "", ""), "生成 SQL", func(name string, _ bool) {
				name = strings.TrimSpace(name)
				if name == "" {
					d.setToast("请输入对象名称")
					return
				}
				sql := build(name, "", "")
				if strings.TrimSpace(sql) == "" {
					d.setToast("当前方言不支持该对象类型")
					return
				}
				d.runMaintenance(n, title+" "+name, sql, false)
			})
	}
}

// 以下薄包装让分类菜单文件不直接依赖 sqlident 的导出细节，便于测试替换。
func sqlidentViewTemplate(dialect, schema, name, table string) string {
	return sqlident.CreateViewTemplateSQL(dialect, schema, name, table, nil)
}
func sqlidentRoutineTemplate(dialect, kind, schema, name string) string {
	return sqlident.CreateRoutineTemplateSQL(dialect, kind, schema, name)
}
func sqlidentSequenceTemplate(dialect, schema, name string) string {
	return sqlident.CreateSequenceTemplateSQL(dialect, schema, name)
}
func sqlidentSynonymTemplate(dialect, schema, name, target string) string {
	return sqlident.CreateSynonymTemplateSQL(dialect, schema, name, target)
}
func sqlidentTriggerTemplate(dialect, schema, name, parentSchema, parent string) string {
	return sqlident.CreateTriggerTemplateSQL(dialect, schema, name, parentSchema, parent)
}
