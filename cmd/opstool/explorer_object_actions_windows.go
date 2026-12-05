package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

type objectSourceState struct {
	node     explorerNode
	target   core.Target
	original string
}

func (d *nativeWindow) openObjectSource(n *explorerNode, definition string) {
	target, ok := d.nodeReadTarget(n)
	if !ok {
		d.setToast("无法确认定义所属连接")
		return
	}
	previous := d.app.currentSession()
	s := d.newExplorerQuerySchema(n.asset, target.Database, n.entry.Schema, "编辑 "+n.entry.Name, definition)
	if previous != nil && previous.assetID == s.assetID && previous.queryDatabase == s.queryDatabase {
		s.readOnlyOverride = previous.readOnlyOverride
	}
	s.objectSource = &objectSourceState{node: *n, target: target, original: definition}
	d.setToast("修改定义后按 F5 确认应用")
}

func (d *nativeWindow) applyObjectSource(s *session, definition string) {
	state := s.objectSource
	if strings.TrimSpace(definition) == "" || strings.TrimSpace(definition) == strings.TrimSpace(state.original) {
		d.setToast("定义没有可应用的修改")
		return
	}
	if policy := d.readOnlyPolicyForSession(s); policy != PolicyWritable {
		d.setToast(policyDeniedMessage(policy))
		return
	}
	n := &state.node
	sameScope := func() bool {
		return s.assetID == n.asset && s.queryDatabase == state.target.Database && s.ctxSchema == n.entry.Schema
	}
	if !sameScope() {
		d.setToast("执行目标已变化，请从对象树重新打开定义")
		return
	}
	d.showModal(modalInput, "应用对象定义", d.nodeContextLabel(n)+" · "+n.entry.Name,
		"", "", false, definition, "", "应用", func(_ string, _ bool) {
			current := s.text
			if pane := d.panes[s.id]; pane != nil {
				current = pane.GetText()
			}
			if d.app.currentSession() != s || s.running || !sameScope() || current != definition {
				d.setToast("目标或定义已变化，请重新确认")
				return
			}
			d.startObjectAction(s, n, state.target, "更新定义", browse.ObjectAction{Verb: "replace", Original: state.original, Definition: definition})
		})
}

func (d *nativeWindow) startObjectAction(s *session, n *explorerNode, bound core.Target, title string, op browse.ObjectAction) {
	current, ok := d.nodeReadTarget(n)
	if !ok || current != bound {
		d.setToast("对象所属连接已变化，请重新打开菜单")
		return
	}
	rec, ok := d.connections().Get(n.asset)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	owner := s
	if owner == nil {
		owner = d.app.currentSession()
	}
	if owner != nil && (owner.assetID != n.asset || owner.queryDatabase != current.Database) {
		owner = nil
	}
	if policy := d.ResolveEffectiveReadOnly(owner, rec); policy != PolicyWritable {
		d.setToast(policyDeniedMessage(policy))
		return
	}
	a := n.entry
	a.Database = current.Database
	op.Entry = a
	q := sqlident.QuoteQualified(string(current.Driver), a.Schema, a.Name)
	message := title + " " + q
	if op.Column != "" {
		message += " · " + op.Column
	}
	if op.Name != "" {
		message += " → " + op.Name
	}
	if s == nil {
		s = d.newExplorerQuerySchema(n.asset, current.Database, a.Schema, title+" "+a.Name, "-- "+message)
		if owner != nil {
			s.readOnlyOverride = owner.readOnlyOverride
		}
	}
	if s.running || s.assetID != n.asset || s.queryDatabase != current.Database || s.ctxSchema != a.Schema || d.readOnlyPolicyForSession(s) != PolicyWritable {
		d.setToast("当前标签的目标或运行状态已变化")
		return
	}
	d.beginSQLHistory(s, message)
	d.submitLiveSQL(s, message, nil, &op)
	if s.runID == "" {
		s.runSQL, s.runStartedAt, s.runRoutineKey = "", time.Time{}, ""
		return
	}
	refresh := firstNonEmpty(n.parent, n.id)
	switch op.Verb {
	case "add-column", "rename-column", "drop-column":
		refresh = n.id
	}
	s.maintenance = &maintenanceRun{runID: s.runID, title: title, refresh: refresh}
	if op.Verb == "replace" {
		s.maintenance.reloadDefinition = n.id
	}
}

func (d *nativeWindow) promptObjectRename(n *explorerNode) {
	node := *n
	target, ok := d.nodeReadTarget(&node)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	dialect := string(target.Driver)
	if node.entry.Kind == browse.ExplorerFunction && (dialect == sqlident.MySQL || dialect == sqlident.Oracle) {
		d.loadExplorer(d.visibleExplorerSession(), &node, 0, "object-function-migration")
		return
	}
	d.showModal(modalInput, "重命名"+explorerKindLabel(node.entry.Kind), d.nodeContextLabel(&node)+" · "+node.entry.Name,
		node.entry.Name, "", false, "名称变更后请检查引用该对象的 SQL。", "", "重命名", func(value string, _ bool) {
			name := strings.TrimSpace(value)
			if !browse.ValidObjectName(dialect, name) || name == node.entry.Name {
				d.setToast("请输入不同的有效名称")
				return
			}
			d.startObjectAction(nil, &node, target, "重命名", browse.ObjectAction{Verb: "rename", Name: name})
		})
}

func (d *nativeWindow) promptFunctionCopy(n *explorerNode, definition string, migration bool) {
	node := *n
	target, ok := d.nodeReadTarget(&node)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	title, hint, button := "复制函数", "使用同一份定义创建独立函数。原函数会保留。", "创建副本"
	if migration {
		title, hint, button = "生成函数改名脚本", "先创建并验证新函数，再确认删除旧函数。", "生成脚本"
	}
	d.showModal(modalInput, title, d.nodeContextLabel(&node)+" · "+node.entry.Name, node.entry.Name+"_copy",
		"", false, hint, "", button, func(value string, _ bool) {
			name := strings.TrimSpace(value)
			dialect := string(target.Driver)
			if !browse.ValidObjectName(dialect, name) || name == node.entry.Name {
				d.setToast("请输入不同的有效名称")
				return
			}
			if migration {
				current, valid := d.nodeReadTarget(&node)
				if !valid || current != target {
					d.setToast("连接已变化，请重新生成")
					return
				}
				plan, err := browse.ObjectStatements(dialect, browse.ObjectAction{Entry: node.entry, Verb: "clone", Name: name}, definition)
				if err != nil {
					d.setToast(err.Error())
					return
				}
				d.newExplorerQuerySchema(node.asset, target.Database, node.entry.Schema, title, strings.Join(plan, "\n"))
				return
			}
			d.startObjectAction(nil, &node, target, "复制函数", browse.ObjectAction{Verb: "clone", Name: name})
		})
}

func (d *nativeWindow) promptObjectOperation(n *explorerNode, verb, title string) {
	node := *n
	target, ok := d.nodeReadTarget(&node)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	op := browse.ObjectAction{Entry: node.entry, Verb: verb}
	plan, err := browse.ObjectStatements(string(target.Driver), op, "")
	if err != nil {
		d.setToast(err.Error())
		return
	}
	kind, match := modalInput, ""
	if verb == "drop" || verb == "truncate" || verb == "disable" {
		kind, match = modalStrong, node.entry.Name
	}
	d.showModal(kind, title, d.nodeContextLabel(&node)+" · "+node.entry.Name, "", "", false,
		strings.Join(plan, "\n"), match, "执行", func(_ string, _ bool) {
			d.startObjectAction(nil, &node, target, title, op)
		})
}

func (d *nativeWindow) promptTableColumn(n *explorerNode, verb string) {
	node := *n
	target, ok := d.nodeReadTarget(&node)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	dialect := string(target.Driver)
	title := map[string]string{"add-column": "添加列", "rename-column": "重命名列", "drop-column": "删除列"}[verb]
	subtitle := d.nodeContextLabel(&node) + " · " + node.entry.Name
	d.showModal(modalInput, title, subtitle, "", "", false, "输入列名称。", "", "下一步", func(value string, _ bool) {
		column := strings.TrimSpace(value)
		if !browse.ValidObjectName(dialect, column) {
			d.setToast("列名称无效")
			return
		}
		op := browse.ObjectAction{Entry: node.entry, Verb: verb, Column: column}
		run := func() {
			if _, err := browse.ObjectStatements(dialect, op, ""); err != nil {
				d.setToast(err.Error())
				return
			}
			d.startObjectAction(nil, &node, target, title, op)
		}
		switch verb {
		case "add-column":
			d.showModal(modalInput, title, subtitle+" · "+column, "int", "", false,
				"填写数据类型，如 int、varchar(100)、decimal(18,2)。新增列允许 NULL。", "", "添加", func(typ string, _ bool) {
					op.ColumnType = strings.TrimSpace(typ)
					run()
				})
		case "rename-column":
			d.showModal(modalInput, title, subtitle+" · "+column, column, "", false, "输入新列名。", "", "重命名", func(name string, _ bool) {
				op.Name = strings.TrimSpace(name)
				if op.Name == column {
					d.setToast("请输入不同的列名")
					return
				}
				run()
			})
		case "drop-column":
			d.showModal(modalStrong, title, subtitle+" · "+column, "", "", false,
				"删除字段会同时移除该列中的数据。输入列的完整名称确认。", column, "删除列", func(_ string, _ bool) { run() })
		}
	})
}

func (d *nativeWindow) generateObjectSQL(n *explorerNode, verb string) {
	if verb == "create" {
		d.loadExplorer(d.visibleExplorerSession(), n, 0, "object-copy-definition")
		return
	}
	if n.entry.Kind == browse.ExplorerTrigger && n.entry.ParentSchema == "" {
		copy := *n
		copy.entry.ParentSchema = copy.entry.Schema
		n = &copy
	}
	statements, err := browse.ObjectStatements(d.nodeDialect(n), browse.ObjectAction{Entry: n.entry, Verb: verb}, "")
	if err != nil {
		d.setToast(err.Error())
		return
	}
	d.copyWithToast(strings.Join(statements, ";\n")+";", "已复制 SQL")
}

func (d *nativeWindow) generateTableSample(n *explorerNode) {
	d.readObjectMenuText(n, func(ctx context.Context, live *liveWorkbench, target core.Target, secrets core.Secrets, e browse.ExplorerEntry) (string, error) {
		columns, err := live.safeUpdateColumns(ctx, target, secrets, e.Schema, e.Name)
		if err != nil {
			return "", err
		}
		return tableSampleSQL(string(target.Driver), e, columns)
	}, func(node explorerNode, target core.Target, text string) {
		d.newExplorerQuerySchema(node.asset, target.Database, node.entry.Schema, "测试数据 "+node.entry.Name, text)
	})
}

func tableSampleSQL(dialect string, e browse.ExplorerEntry, columns []browse.ColumnDetail) (string, error) {
	var names []string
	var selected []browse.ColumnDetail
	for _, c := range columns {
		if c.Generated || c.Default != "" {
			continue
		}
		names, selected = append(names, c.Name), append(selected, c)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("该表没有无需数据库生成的普通列")
	}
	var sql strings.Builder
	sql.WriteString("-- 测试数据草稿。执行前检查唯一键、外键和其他约束。\n")
	q := sqlident.QuoteQualified(dialect, e.Schema, e.Name)
	for i := 1; i <= 10; i++ {
		var values []string
		for _, c := range selected {
			typ := strings.ToLower(c.TypeName)
			value := "NULL"
			switch {
			case strings.Contains(typ, "int") || strings.HasPrefix(typ, "number") || strings.HasPrefix(typ, "decimal") ||
				strings.HasPrefix(typ, "numeric") || strings.HasPrefix(typ, "float"):
				value = fmt.Sprint(i)
			case strings.Contains(typ, "char") || strings.Contains(typ, "text"):
				value = fmt.Sprintf("'%c'", 'A'+i-1)
			case typ == "boolean" || typ == "bool":
				value = "FALSE"
			case typ == "bit":
				value = "0"
			case typ == "date":
				value = "'2000-01-01'"
				if dialect == sqlident.Oracle {
					value = "DATE " + value
				}
			}
			if value == "NULL" && !c.Nullable {
				return "", fmt.Errorf("必填字段 %s 的类型 %s 无法自动生成，请手动填写", c.Name, c.TypeName)
			}
			values = append(values, value)
		}
		fmt.Fprintf(&sql, "INSERT INTO %s (%s) VALUES (%s);\n", q, sqlident.ColumnList(dialect, names), strings.Join(values, ", "))
	}
	return sql.String(), nil
}
