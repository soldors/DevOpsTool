package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/schemacmp"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

func (d *nativeWindow) readObjectMenuText(n *explorerNode, read func(context.Context, *liveWorkbench, core.Target, core.Secrets, browse.ExplorerEntry) (string, error), show func(explorerNode, core.Target, string)) {
	target, ok := d.nodeReadTarget(n)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	source, node, live := d.visibleExplorerSession(), *n, d.live
	d.setToast("正在读取对象目录…")
	go func() {
		ctx, cancel := context.WithTimeout(live.ctx, 30*time.Second)
		defer cancel()
		secret, err := live.creds.Resolve(ctx, target.CredentialRef)
		var text string
		if err == nil {
			text, err = read(ctx, live, target, secret, node.entry)
		}
		d.postToUI(func() {
			current, valid := d.nodeReadTarget(&node)
			if !valid || current != target || source != d.visibleExplorerSession() || d.app.module != moduleSQL {
				return
			}
			if err != nil {
				d.setToast("读取对象目录失败：" + err.Error())
				return
			}
			show(node, target, text)
		})
	}()
}

func (d *nativeWindow) copyObjectColumns(n *explorerNode) {
	d.readObjectMenuText(n, func(ctx context.Context, live *liveWorkbench, target core.Target, secret core.Secrets, e browse.ExplorerEntry) (string, error) {
		columns, err := live.safeUpdateColumns(ctx, target, secret, e.Schema, e.Name)
		if err != nil {
			return "", err
		}
		if len(columns) == 0 {
			return "", fmt.Errorf("没有可读取的列")
		}
		names := make([]string, 0, len(columns))
		for _, c := range columns {
			names = append(names, c.Name)
		}
		return sqlident.ColumnList(string(target.Driver), names), nil
	}, func(_ explorerNode, _ core.Target, text string) { d.copyWithToast(text, "已复制全部可见列名") })
}

func (d *nativeWindow) generateRelationSQL(n *explorerNode, action string) {
	title := map[string]string{"gen-select": "查询", "gen-insert": "插入", "gen-update": "更新", "gen-delete": "删除"}[action]
	d.readObjectMenuText(n, func(ctx context.Context, live *liveWorkbench, target core.Target, secrets core.Secrets, e browse.ExplorerEntry) (string, error) {
		dialect := string(target.Driver)
		if action == "gen-delete" {
			return sqlident.DeleteTemplateSQL(dialect, e.Schema, e.Name), nil
		}
		cols, err := live.safeUpdateColumns(ctx, target, secrets, e.Schema, e.Name)
		if err != nil {
			return "", err
		}
		var names []string
		for _, col := range cols {
			if action == "gen-select" || !col.Generated && (action != "gen-update" || !col.PrimaryKey) {
				names = append(names, col.Name)
			}
		}
		if len(names) == 0 {
			return "", fmt.Errorf("该对象没有符合此模板的可见字段")
		}
		switch action {
		case "gen-insert":
			return "-- 将 :v1 等占位改为实际值后执行。\n" + sqlident.InsertTemplateSQL(dialect, e.Schema, e.Name, names), nil
		case "gen-update":
			return sqlident.UpdateTemplateSQL(dialect, e.Schema, e.Name, names), nil
		default:
			return sqlident.SelectAllColumnsSQL(dialect, e.Schema, e.Name, names), nil
		}
	}, func(node explorerNode, target core.Target, text string) {
		d.newExplorerQuerySchema(node.asset, target.Database, node.entry.Schema, title+" "+node.entry.Name, text)
	})
}

func (d *nativeWindow) openTableStructure(n *explorerNode, export bool) {
	d.readObjectMenuText(n, readTableStructure, func(node explorerNode, target core.Target, text string) {
		if export {
			d.consumeExplorerDefinition(&node, text, "export-definition")
			return
		}
		d.consumeExplorerDefinition(&node, text, "read-definition")
	})
}

func readTableStructure(ctx context.Context, live *liveWorkbench, target core.Target, secret core.Secrets, e browse.ExplorerEntry) (string, error) {
	switch target.Driver {
	case core.DriverPostgres:
		structure, err := live.pg.TableStructure(ctx, target, secret, e)
		if err != nil {
			return "", err
		}
		return structure.DDL + "\n" + strings.Join(structure.ForeignKeys, "\n"), nil
	case core.DriverMSSQL:
		snapshot, err := live.ms.CaptureSchemaSnapshot(ctx, schemacmp.CaptureRequest{Target: target, Secrets: secret, Schema: e.Schema})
		if err != nil {
			return "", err
		}
		for _, r := range snapshot.Relations {
			if r.Name == e.Name {
				ddl, fks, err := renderMSSQLTableStructure(r)
				return ddl + "\n" + strings.Join(fks, "\n"), err
			}
		}
	default:
		reader := live.explorers[target.Driver]
		items, _, err := reader.Explore(ctx, target, secret, browse.ExplorerRequest{Kind: browse.ExplorerDefinition, Parent: e}, core.Paging{Limit: 1})
		if err != nil {
			return "", err
		}
		if len(items) == 1 {
			return items[0].Detail, nil
		}
	}
	return "", fmt.Errorf("表不存在或没有读取完整结构的权限")
}

func objectExportSQL(e browse.ExplorerEntry, dialect, definition string) (string, error) {
	if e.RelationKind != browse.ObjectMaterializedView {
		kind := strings.ToUpper(string(e.Kind))
		ddl, err := sqltext.ObjectReplacementSQL(definition, definition, dialect, kind, e.Schema, e.Name, e.Name,
			firstNonEmpty(e.ParentSchema, e.Schema), e.Parent, true)
		if err == nil {
			definition = ddl
		} else if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(definition)), "ALTER ") {
			return "", err
		}
	}
	definition = strings.TrimSpace(definition)
	if dialect == sqlident.MySQL && (e.Kind == browse.ExplorerTrigger || e.Kind == browse.ExplorerFunction) {
		delimiter := "$$"
		for strings.Contains(definition, delimiter) {
			delimiter += "$"
		}
		return "DELIMITER " + delimiter + "\n" + strings.TrimSuffix(definition, ";") + delimiter + "\nDELIMITER ;\n", nil
	}
	if dialect == sqlident.Oracle && (e.Kind == browse.ExplorerTrigger || e.Kind == browse.ExplorerFunction) {
		definition += "\n/"
	}
	if dialect == sqlident.MSSQL {
		definition += "\nGO"
	}
	if e.Kind == browse.ExplorerTrigger && e.Parent != "" && dialect != sqlident.MySQL {
		verb := ""
		switch e.TriggerStatus {
		case "已禁用", "DISABLED", "D":
			verb = "disable"
		case "仅复制模式启用", "始终启用", "R", "A":
			verb = "enable"
		}
		if verb != "" {
			e.ParentSchema = firstNonEmpty(e.ParentSchema, e.Schema)
			statements, err := browse.ObjectStatements(dialect, browse.ObjectAction{Entry: e, Verb: verb}, "")
			if err != nil {
				return "", err
			}
			definition = strings.TrimSpace(definition) + "\n" + strings.Join(statements, ";\n") + ";"
		}
	}
	return definition + "\n", nil
}

var functionLiteral = regexp.MustCompile("(?i)^" + routineLiteral + "$")

// functionArguments accepts SQL literals only. Quoted comma and doubled quote
// stay inside the same argument. Expressions belong in a query draft.
func functionArguments(input string) ([]string, bool) {
	var values []string
	var quoted bool
	start := 0
	for i := 0; i < len(input); i++ {
		if input[i] == '\'' {
			if quoted && i+1 < len(input) && input[i+1] == '\'' {
				i++
			} else {
				quoted = !quoted
			}
		}
		if !quoted && input[i] == ',' {
			values = append(values, strings.TrimSpace(input[start:i]))
			start = i + 1
		}
	}
	values = append(values, strings.TrimSpace(input[start:]))
	for _, value := range values {
		if !functionLiteral.MatchString(value) {
			return nil, false
		}
	}
	return values, !quoted
}

func (d *nativeWindow) promptFunctionArguments(n *explorerNode, target core.Target, kind string, params []routineParameter, draft string) {
	node := *n
	run := func(values []string) {
		current, ok := d.nodeReadTarget(&node)
		if !ok || current != target {
			d.setToast("函数所属连接已变化，请重新选择")
			return
		}
		text, invocation, match := routineTemplateValues(string(target.Driver), node.entry, kind, params, values)
		s := d.newExplorerQuerySchema(node.asset, target.Database, node.entry.Schema, "测试 "+node.entry.Name, text)
		s.routine = &routineDraft{node: node, key: d.routineHistoryKey(&node), invocation: match}
		d.beginSQLHistory(s, invocation)
		d.submitLiveQuery(s, invocation)
		if s.runID == "" {
			s.runSQL, s.runStartedAt, s.runRoutineKey = "", time.Time{}, ""
		}
	}
	if len(params) == 0 {
		run(nil)
		return
	}
	defaults := make([]string, len(params))
	for i, p := range params {
		if p.mode == "OUT" || p.mode == "IN/OUT" {
			d.setToast("含输出参数的函数已生成调用草稿")
			d.newExplorerQuerySchema(node.asset, target.Database, node.entry.Schema, "调用 "+node.entry.Name, draft)
			return
		}
		defaults[i] = "NULL"
	}
	d.showModal(modalInput, "测试函数", d.nodeContextLabel(&node)+" · "+node.entry.Name, strings.Join(defaults, ", "), "", false,
		"按顺序输入数值、'文本' 或 NULL，用逗号分隔。\n\n"+draft, "", "执行", func(input string, _ bool) {
			values, ok := functionArguments(input)
			if !ok || len(values) != len(params) {
				d.setToast(fmt.Sprintf("请输入 %d 个有效 SQL 字面量", len(params)))
				return
			}
			run(values)
		})
}
