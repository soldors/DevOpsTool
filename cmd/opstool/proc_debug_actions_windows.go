package main

// proc_debug_actions_windows.go · 过程调试弹窗的鼠标/键盘交互、执行与关闭。

import (
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"regexp"
)

// procModalClick 处理过程选择、参数和底部按钮。
func (d *nativeWindow) procModalClick(x, y int32) bool {
	st := d.modal.proc
	if st == nil {
		return false
	}
	l := d.procLayout()
	d.procComputeLayout(l)
	if inside(l.search, x, y) {
		d.procShowList(true)
		wapi.SetFocus(d.modal.edit)
		return true
	}
	if inside(l.refresh, x, y) {
		if !st.listLoading {
			st.paramCacheReset(d)
			d.procShowList(true)
			d.procDebugLoadProcs(st)
		}
		return true
	}
	if st.listOpen {
		for i, item := range l.items {
			if inside(item, x, y) {
				d.procChooseMatch(st.listStart + i)
				return true
			}
		}
		// 展开时列表取代参数区；点击空白仅收起列表。
		if inside(l.bodyRect, x, y) {
			d.procShowList(false)
			return true
		}
	}
	if st.paramsErr != "" && inside(l.fields, x, y) && inside(l.retry, x, y) {
		d.procDebugSelectProc(&st.selected)
		return true
	}
	d.procCommitEdits()
	if inside(l.fields, x, y) {
		for i, row := range l.rows {
			if row.nullBox != (wapi.RECT{}) && inside(row.nullBox, x, y) {
				name := st.params[i].Name
				st.nulls[name] = !st.nulls[name]
				d.procApplyNullDisable(name)
				d.procRefreshPreview()
				invalidatePopup(d.modal.hwnd, nil)
				return true
			}
		}
	}
	switch {
	case inside(l.btnExec, x, y):
		if st.listOpen {
			d.procShowList(false)
		}
		d.procDebugExecute(st)
	case inside(l.btnNewTab, x, y):
		if !st.listOpen {
			d.procDebugOpenNewTab(st)
		}
	case inside(l.btnCancel, x, y):
		d.closeModal()
	case inside(l.btnCopy, x, y):
		if !st.listOpen {
			d.procDebugCopy(st)
		}
	default:
		return false
	}
	return true
}

func (d *nativeWindow) procShowList(open bool) {
	st := d.modal.proc
	if st.listOpen != open {
		st.listOpen = open
		d.procLayoutEdits()
	}
}

func (d *nativeWindow) procChooseMatch(index int) {
	st := d.modal.proc
	if index < 0 || index >= len(st.filtered) {
		return
	}
	proc := st.procs[st.filtered[index]]
	st.listOpen = false
	if st.selected == proc && st.paramsErr == "" {
		d.procLayoutEdits()
		return
	}
	d.procDebugSelectProc(&proc)
}

// procApplyNullDisable 勾选 NULL 时禁用对应 EDIT。
func (d *nativeWindow) procApplyNullDisable(name string) {
	for _, r := range procEditsByModal[d.modal.hwnd] {
		if r.name == name && r.edit != 0 {
			procEnableWindow.Call(r.edit, condUint(d.modal.proc.nulls[name], 0, 1))
		}
	}
}

func condUint(b bool, tv, fv uintptr) uintptr {
	if b {
		return tv
	}
	return fv
}

// procModalKey 导航搜索结果，Enter 才提交高亮项。
func (d *nativeWindow) procModalKey(key uintptr) bool {
	st := d.modal.proc
	if st == nil {
		return false
	}
	switch key {
	case vkEscape:
		if st.listOpen {
			d.procShowList(false)
		} else {
			d.closeModal()
		}
	case 0x28, 0x26: // Down / Up
		wasOpen := st.listOpen
		d.procShowList(true)
		l := d.procLayout()
		d.procComputeLayout(l)
		if wasOpen && len(l.items) > 0 {
			step := 1
			if key == 0x26 {
				step = -1
			}
			st.listSel = max(0, min(st.listSel+step, len(st.filtered)-1))
			st.listStart = min(st.listStart, st.listSel)
			st.listStart = max(st.listStart, st.listSel-len(l.items)+1)
			invalidatePopup(d.modal.hwnd, nil)
		}
	case vkReturn:
		if st.listOpen {
			d.procChooseMatch(st.listSel)
		} else {
			d.procShowList(true)
		}
	default:
		return false
	}
	return true
}

func (d *nativeWindow) procModalEditChanged(edit uintptr) {
	st := d.modal.proc
	if edit == d.modal.edit {
		filter := nativeEditText(edit)
		if filter != st.filter {
			st.filter = filter
			d.procDebugApplyFilter()
			d.procShowList(true)
			invalidatePopup(d.modal.hwnd, nil)
		}
		return
	}
	for _, ref := range procEditsByModal[d.modal.hwnd] {
		if edit == ref.edit {
			st.execErr = ""
			st.values[ref.name] = nativeEditText(edit)
			d.procRefreshPreview()
			invalidatePopup(d.modal.hwnd, nil)
			return
		}
	}
}

func (d *nativeWindow) procModalWheel(delta int32) {
	if delta == 0 {
		return
	}
	st, l := d.modal.proc, d.procLayout()
	step := 3
	if delta > 0 {
		step = -step
	}
	if st.listOpen {
		d.procComputeLayout(l)
		if len(l.items) > 0 {
			st.listStart = max(0, min(st.listStart+step, len(st.filtered)-len(l.items)))
			st.listSel = max(st.listStart, min(st.listSel, st.listStart+len(l.items)-1))
			invalidatePopup(d.modal.hwnd, nil)
		}
		return
	}
	l.scrollY += int32(step) * d.px(24)
	d.procLayoutEdits()
}

func (d *nativeWindow) procedureExecutionTarget(st *procDebugState) (core.Target, bool) {
	if d.live == nil || d.live.assets == nil {
		return core.Target{}, false
	}
	record, ok := d.live.assets.Get(core.AssetID(st.assetID))
	if !ok {
		return core.Target{}, false
	}
	t := record.Target()
	t.Database = firstNonEmpty(st.database, t.Database)
	t.Schema = st.schema
	return t, true
}

func (d *nativeWindow) attachProcedureInvocation(s *session, st *procDebugState, proc browse.ProcSummary, sql string) {
	node := explorerNode{asset: st.assetID, entry: browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Schema: proc.Schema, Database: s.queryDatabase, Name: proc.Name, Parent: proc.Package, OID: proc.OID, Signature: proc.Signature}}
	if st.openingNode != nil && proc == procSummaryFromNode(st.openingNode.entry, st.dialect) {
		node = *st.openingNode
	}
	s.routine = &routineDraft{node: node, key: d.routineHistoryKey(&node), invocation: regexp.MustCompile("^" + regexp.QuoteMeta(normalizeRoutineStatement(sql)) + "$")}
}

func (d *nativeWindow) procFailExec(st *procDebugState, msg string) {
	st.execErr = msg
	d.setToast(msg)
	if d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
	d.invalidate()
}

// sameProcExecTarget compares frozen connection identity (ignoring Schema, which
// follows the selected procedure's schema when proc.Schema was initially "").
func sameProcExecTarget(a, b core.Target) bool {
	a.Schema, b.Schema = "", ""
	return a == b
}

// procDebugExecute runs the full generated invocation on its frozen database.
func (d *nativeWindow) procDebugExecute(st *procDebugState) {
	if st == nil {
		return
	}
	st.execErr = ""
	d.procCommitEdits()
	d.procRefreshPreview()
	proc, selected := d.procDebugCurrent(st)
	if !selected || st.preview == "" || st.previewErr != "" {
		msg := "请先选择过程并生成有效 SQL"
		if st.previewErr != "" {
			msg = st.previewErr
		}
		d.procFailExec(st, msg)
		return
	}
	current, ok := d.procedureExecutionTarget(st)
	if !ok || (st.execTarget != (core.Target{}) && !sameProcExecTarget(current, st.execTarget)) {
		d.procFailExec(st, "连接已变化，请重新打开执行面板")
		return
	}
	rec, ok := d.connections().Get(st.assetID)
	if !ok {
		d.procFailExec(st, "连接不可用")
		return
	}
	if d.live == nil || d.live.queries == nil {
		d.procFailExec(st, "执行服务未就绪，请稍后重试")
		return
	}
	owner := d.app.currentSession()
	if owner != nil && owner.assetID != st.assetID {
		owner = nil
	}
	policy := d.ResolveEffectiveReadOnly(owner, rec)
	if st.policy != PolicyWritable || policy != PolicyWritable {
		eff := policy
		if eff == PolicyWritable {
			eff = st.policy
		}
		d.procFailExec(st, policyDeniedMessage(eff))
		return
	}
	sql := st.preview
	// Snapshot all bound values and target fields before closeModal releases dialog maps.
	call := procInvocationSpec(st, proc)
	assetID, dbName := st.assetID, current.Database
	ctxSchema := firstNonEmpty(proc.Schema, st.schema)
	driver := current.Driver
	oid := proc.OID
	if st.openingNode != nil && proc == procSummaryFromNode(st.openingNode.entry, st.dialect) {
		oid = st.openingNode.entry.OID
	}
	d.closeModal()
	s := d.newExplorerQuerySchema(assetID, dbName, ctxSchema, proc.Display()+" 调用", sql)
	if owner != nil {
		s.readOnlyOverride = owner.readOnlyOverride
	}
	d.attachProcedureInvocation(s, st, proc, sql)
	d.beginSQLHistory(s, sql)
	if driver == core.DriverMSSQL || driver == core.DriverPostgres {
		op := browse.ProcedureAction{Verb: "call", Schema: s.ctxSchema, Name: proc.Name, OID: oid, Call: call}
		d.submitLiveProcedure(s, sql, &op)
	} else {
		d.submitLiveQuery(s, sql)
	}
}

// procDebugOpenNewTab 打开到新标签（不自动执行）。
func (d *nativeWindow) procDebugOpenNewTab(st *procDebugState) {
	d.procCommitEdits()
	d.procRefreshPreview()
	sql := st.preview
	if sql == "" {
		return
	}
	proc, _ := d.procDebugCurrent(st)
	name := "procedure"
	if proc.Name != "" {
		name = proc.Display()
	}
	s := d.newExplorerQuerySchema(st.assetID, st.database, firstNonEmpty(proc.Schema, st.schema), name+" 调用", sql)
	d.attachProcedureInvocation(s, st, proc, sql)
	d.setToast("已在只读标签生成调用脚本；可手动执行")
}

// procDebugCopy 复制预览 SQL 到剪贴板。
func (d *nativeWindow) procDebugCopy(st *procDebugState) {
	d.procCommitEdits()
	d.procRefreshPreview()
	if st.preview == "" {
		return
	}
	if clipboardWriter(d.hwnd, st.preview) {
		d.setToast("已复制调用脚本")
	} else {
		d.setToast("无法写入剪贴板")
	}
}

// procDebugClose 在 closeModal 中对 modalProcDebug 清理（由 closeModal 调用）。
func (d *nativeWindow) procDebugOnClose() {
	if st := d.modal.proc; st != nil {
		if st.listCancel != nil {
			st.listCancel()
		}
		if st.paramCancel != nil {
			st.paramCancel()
		}
		st.listRequest++
		st.paramRequest++
		st.listCancel, st.paramCancel = nil, nil
	}
	d.procDestroyEdits()
	if st := d.modal.proc; st != nil {
		st.procs, st.filtered, st.params = nil, nil, nil
		st.procOrder, st.procSource, st.procSearchKeys = nil, nil, nil
		st.values, st.nulls, st.remembered = nil, nil, nil
		st.preview, st.previewErr = "", ""
		st.execErr = ""
	}
	d.modal.proc = nil
	d.modal.procLayout = nil
}

// paramCacheReset 清 workbench 过程缓存（刷新）。
func (st *procDebugState) paramCacheReset(d *nativeWindow) {
	if d.live != nil && d.live.procCache != nil {
		d.live.procCache.Invalidate()
	}
}
