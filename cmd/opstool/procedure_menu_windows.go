package main

import (
	"context"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

type procedurePreference struct {
	Pinned bool   `json:"pinned,omitempty"`
	Open   string `json:"open,omitempty"`
}

func procedurePreferenceKey(n *explorerNode) string {
	return n.entry.CatalogKey(core.AssetID(n.asset))
}

func (d *nativeWindow) procedurePreference(n *explorerNode) procedurePreference {
	return d.procedurePrefs[procedurePreferenceKey(n)]
}

func (d *nativeWindow) saveExplorerPreference(n *explorerNode, pref procedurePreference) {
	if d.procedurePrefs == nil {
		d.procedurePrefs = make(map[string]procedurePreference)
	}
	d.procedurePrefs[procedurePreferenceKey(n)] = pref
	d.saveUIConfig()
	d.invalidate()
}

func (d *nativeWindow) procedureChildren(s *session, n *explorerNode) []string {
	if len(d.procedurePrefs) == 0 {
		return n.children
	}
	pinned := func(key string) bool {
		child := s.explorer.nodes[key]
		return child != nil && (child.entry.Kind == browse.ExplorerProcedure || hasObjectMenu(child)) && d.procedurePreference(child).Pinned
	}
	var ordered []string
	for _, key := range n.children {
		if pinned(key) {
			ordered = append(ordered, key)
		}
	}
	if len(ordered) == 0 {
		return n.children
	}
	for _, key := range n.children {
		if !pinned(key) {
			ordered = append(ordered, key)
		}
	}
	return ordered
}

func (d *nativeWindow) openProcedureOnDoubleClick(s *session, n *explorerNode, alt bool) {
	if alt || d.procedurePreference(n).Open == "ddl" {
		d.loadExplorer(s, n, 0, "read-definition")
	} else if d.procedurePreference(n).Open == "exec" {
		d.procDebugOpenNode(s, n)
	} else {
		d.handleProcedureMenu(s, n, "proc-source")
	}
}

func (d *nativeWindow) handleProcedureMenu(s *session, n *explorerNode, kind string) {
	if s == nil || n == nil || n.entry.Kind != browse.ExplorerProcedure {
		return
	}
	dialect := d.nodeDialect(n)
	switch kind {
	case "proc-diagnostics":
		d.showRoutineHistory(s, n)
		d.fetchDependencies(n)
	case "proc-source":
		command := "source"
		if dialect == sqlident.MySQL {
			command = "proc-source-original"
		}
		d.loadExplorer(s, n, 0, command)
	case "proc-clone":
		d.loadExplorer(s, n, 0, "proc-clone")
	case "proc-rename":
		d.promptProcedureRename(s, n)
	case "proc-pin", "proc-open-source", "proc-open-ddl", "proc-open-exec":
		pref := d.procedurePreference(n)
		if kind == "proc-pin" {
			pref.Pinned = !pref.Pinned
		} else {
			pref.Open = strings.TrimPrefix(kind, "proc-open-")
		}
		d.saveExplorerPreference(n, pref)
	case "proc-gen-create":
		d.copyWithToast(sqlident.CreateRoutineTemplateSQL(dialect, "procedure", n.entry.Schema, n.entry.Name), "已复制 CREATE 模板")
	case "proc-gen-drop":
		if procSummaryFromNode(n.entry, dialect).Package != "" {
			d.setToast("包内过程请在包定义中移除")
			d.loadExplorer(s, n, 0, "read-definition")
			return
		}
		text := "DROP PROCEDURE " + sqlident.QuoteQualified(dialect, n.entry.Schema, n.entry.Name)
		if dialect == sqlident.Postgres {
			text += "(" + n.entry.Signature + ")"
		}
		d.copyWithToast(text+";", "已复制 DROP 语句")
	case "proc-gen-call", "call-template":
		if n.entry.OID != 0 && (dialect == sqlident.MSSQL || dialect == sqlident.Postgres) {
			d.generateTypedRoutineCall(n, kind == "proc-gen-call")
		} else {
			d.procedureCallSQL(n, kind == "proc-gen-call")
		}
	}
}

func (d *nativeWindow) procedureCallSQL(n *explorerNode, copySQL bool) {
	target, ok := d.nodeReadTarget(n)
	if !ok {
		d.setToast("连接不可用，无法读取调用参数")
		return
	}
	live, source := d.live, d.app.currentSession()
	node := *n
	name := procSummaryFromNode(node.entry, string(target.Driver))
	go func() {
		ctx, cancel := context.WithTimeout(live.ctx, 8*time.Second)
		defer cancel()
		secret, err := live.creds.Resolve(ctx, target.CredentialRef)
		var params []browse.ProcParam
		if err == nil {
			params, err = live.ProcedureParams(ctx, target, secret, browse.ProcRequest{OID: node.entry.OID, Database: target.Database, Schema: name.Schema, Package: name.Package, Name: name.Name})
		}
		d.postToUI(func() {
			current, valid := d.nodeReadTarget(&node)
			if !valid || current != target || d.app.currentSession() != source || d.app.module != moduleSQL {
				return
			}
			if err != nil {
				d.setToast("读取调用参数失败：" + err.Error())
				return
			}
			spec := sqlident.ProcCallSpec{Dialect: string(target.Driver), Schema: name.Schema, Package: name.Package, Name: name.Name, Values: map[string]sqlident.ProcArgValue{}}
			for _, p := range params {
				spec.Params = append(spec.Params, sqlident.ProcParamSpec{Name: p.Name, Direction: string(p.Direction), DataType: p.DataType})
				spec.Values[p.Name] = sqlident.ProcArgValue{Name: p.Name, Null: true}
			}
			sql, err := sqlident.BuildProcExecSQL(spec)
			if err != nil {
				d.setToast("无法生成调用模板：" + err.Error())
				return
			}
			sql = "-- 核对参数后执行，将输入参数的 NULL 替换为实际值。\n" + sql
			if copySQL {
				d.copyWithToast(sql, "已复制调用模板")
			} else {
				d.newExplorerQuerySchema(node.asset, target.Database, name.Schema, "调用 "+name.Display(), sql)
			}
		})
	}()
}

type procedureSourceState struct {
	confirm func(title, message, action string) bool
	node    explorerNode
	target  core.Target
}

func (d *nativeWindow) startProcedureMaintenance(s *session, n *explorerNode, verb, newName, definition string) {
	target, valid := d.nodeReadTarget(n)
	if !valid {
		d.setToast("连接不可用")
		return
	}
	dialect := string(target.Driver)
	q := sqlident.QuoteQualified(dialect, n.entry.Schema, n.entry.Name)
	title, statement := "存储过程 "+n.entry.Name, strings.ToUpper(verb)+" PROCEDURE "+q
	if newName != "" {
		statement += " → " + sqlident.QuoteIdent(dialect, newName)
	}
	if s == nil {
		owner := d.app.currentSession()
		rec, ok := d.connections().Get(n.asset)
		if !ok {
			d.setToast("连接不可用")
			return
		}
		if owner != nil && (owner.assetID != n.asset || owner.queryDatabase != target.Database) {
			owner = nil
		}
		if policy := d.ResolveEffectiveReadOnly(owner, rec); policy != PolicyWritable {
			d.setToast(policyDeniedMessage(policy))
			return
		}
		s = d.newExplorerQuerySchema(n.asset, target.Database, n.entry.Schema, title, "-- "+statement)
		if owner != nil {
			s.readOnlyOverride = owner.readOnlyOverride
		}
	}
	if policy := d.readOnlyPolicyForSession(s); policy != PolicyWritable {
		d.setToast(policyDeniedMessage(policy))
		return
	}
	op := &browse.ProcedureAction{Verb: verb, Schema: n.entry.Schema, Name: n.entry.Name, NewName: newName, OID: n.entry.OID, Definition: definition}
	d.beginSQLHistory(s, statement)
	d.submitLiveProcedure(s, statement, op)
	if s.runID != "" {
		s.maintenance = &maintenanceRun{runID: s.runID, title: title, refresh: firstNonEmpty(n.parent, n.id)}
	} else {
		s.runSQL, s.runStartedAt, s.runRoutineKey = "", time.Time{}, ""
	}
}

func (d *nativeWindow) applyProcedureSource(s *session, definition string) {
	state := s.procedureSource
	validTarget := func() bool {
		target, ok := d.nodeReadTarget(&state.node)
		return ok && target == state.target && s.assetID == state.node.asset &&
			s.queryDatabase == target.Database && s.ctxSchema == state.node.entry.Schema
	}
	if !validTarget() {
		d.setToast("过程定义的目标已变化，请从对象树重新打开")
		return
	}
	if policy := d.readOnlyPolicyForSession(s); policy != PolicyWritable {
		d.setToast(policyDeniedMessage(policy))
		return
	}
	n := &state.node
	if _, err := sqltext.ProcedureCloneSQL(definition, string(state.target.Driver), n.entry.Schema, n.entry.Name, n.entry.Name); err != nil {
		d.setToast("无法核对修改后的过程声明，请检查名称及 SQL")
		return
	}
	confirm := state.confirm
	if confirm == nil {
		confirm = d.confirmAction
	}
	if !confirm("应用存储过程定义", "保存对 "+d.nodeContextLabel(n)+" · "+n.entry.Name+" 的修改？", "应用") {
		return
	}
	currentText := s.text
	if pane := d.panes[s.id]; pane != nil {
		currentText = pane.GetText()
	}
	if d.app.currentSession() != s || s.running || currentText != definition || !validTarget() {
		d.setToast("定义或目标已变化，请重新确认")
		return
	}
	d.startProcedureMaintenance(s, n, "alter", "", definition)
}

func (d *nativeWindow) promptProcedureCopy(n *explorerNode, text string, rename bool) {
	node := *n
	dialect := d.nodeDialect(&node)
	if procSummaryFromNode(node.entry, dialect).Package != "" {
		d.newExplorerQuerySchema(node.asset, node.entry.Database, node.entry.Schema, "包定义 "+node.entry.Name, text)
		d.setToast("包内过程请在包定义草稿中复制或重命名")
		return
	}
	target, ok := d.nodeReadTarget(&node)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	title, hint, button := "复制存储过程", "生成新名称的 CREATE 脚本。", "生成草稿"
	if dialect == sqlident.MSSQL || dialect == sqlident.Postgres {
		hint, button = "在当前库创建独立存储过程，原过程会保留。", "复制"
	}
	if rename {
		title = "重命名存储过程"
		hint += "先验证新对象，再单独删除旧过程。"
	}
	d.showModal(modalInput, title, d.nodeContextLabel(&node), node.entry.Name+"_copy", "", false, hint, "", button, func(value string, _ bool) {
		name := strings.TrimSpace(value)
		if !validProcedureNewName(dialect, name, node.entry.Name) {
			d.setToast("请输入与原对象不同的有效名称")
			return
		}
		current, valid := d.nodeReadTarget(&node)
		if !valid || current != target {
			d.setToast("连接已变化，请重新打开菜单")
			return
		}
		if dialect == sqlident.MSSQL || dialect == sqlident.Postgres {
			d.startProcedureMaintenance(nil, &node, "clone", name, "")
			return
		}
		sql, err := sqltext.ProcedureCloneSQL(text, dialect, node.entry.Schema, node.entry.Name, name)
		if err != nil {
			d.setToast(err.Error())
			return
		}
		d.newExplorerQuerySchema(node.asset, target.Database, node.entry.Schema, title+" "+name, sql)
	})
}

func validProcedureNewName(dialect, name, old string) bool {
	if name == "" || strings.ContainsAny(name, "\x00\r\n") {
		return false
	}
	if dialect == sqlident.Postgres {
		return len(name) <= 63 && name != old
	}
	limit := 64
	if dialect == sqlident.MSSQL {
		limit = 128
	}
	return len([]rune(name)) <= limit && !strings.EqualFold(name, old)
}

func (d *nativeWindow) promptProcedureRename(s *session, n *explorerNode) {
	node := *n
	dialect := d.nodeDialect(&node)
	if dialect == sqlident.Oracle || dialect == sqlident.MySQL {
		d.loadExplorer(s, n, 0, "proc-move-draft")
		return
	}
	target, ok := d.nodeReadTarget(&node)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	d.showModal(modalInput, "重命名存储过程", d.nodeContextLabel(&node)+" · "+node.entry.Name,
		node.entry.Name+"_new", "", false, "改名后请检查已引用此过程的调用方。", "", "重命名", func(value string, _ bool) {
			name := strings.TrimSpace(value)
			if !validProcedureNewName(dialect, name, node.entry.Name) {
				d.setToast("请输入与原对象不同的有效名称")
				return
			}
			current, valid := d.nodeReadTarget(&node)
			if !valid || current != target {
				d.setToast("连接已变化，请重新打开菜单")
				return
			}
			d.startProcedureMaintenance(nil, &node, "rename", name, "")
		})
}
