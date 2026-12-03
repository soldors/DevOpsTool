package main

// proc_debug_actions_windows.go · 过程调试弹窗的鼠标/键盘交互、执行与关闭。

// procModalClick 处理 modalProcDebug 的点击；返回是否消费。
func (d *nativeWindow) procModalClick(x, y int32) bool {
	l := d.procLayout()
	d.procCommitEdits()
	st := d.modal.proc
	if st == nil {
		return false
	}
	// 展开列表优先。
	if st.listOpen {
		for i, ir := range l.items {
			if inside(ir, x, y) && i < len(l.itemIdx) {
				st.listSel = l.itemIdx[i]
				st.listOpen = false
				proc, ok := d.procDebugCurrent(st)
				if ok {
					d.procDebugSelectProc(&proc)
				}
				invalidatePopup(d.modal.hwnd, nil)
				return true
			}
		}
		st.listOpen = false
		invalidatePopup(d.modal.hwnd, nil)
		return true
	}
	// 选择器展开。
	if inside(l.list, x, y) {
		st.listOpen = true
		if len(st.filtered) > 0 && st.listSel < 0 {
			st.listSel = 0
		}
		invalidatePopup(d.modal.hwnd, nil)
		return true
	}
	// 刷新。
	if inside(l.refresh, x, y) {
		st.paramCacheReset(d)
		d.procDebugLoadProcs(st)
		return true
	}
	// 搜索框：聚焦（输入走 WM_CHAR）。
	if inside(l.search, x, y) {
		st.filterFocus = true
		invalidatePopup(d.modal.hwnd, nil)
		return true
	}
	// NULL 复选框。
	for i, p := range st.params {
		if procParamIsOutput(p) {
			continue
		}
		if nb, ok := l.nullBoxes[p.Name]; ok && inside(nb, x, y) {
			st.nulls[p.Name] = !st.nulls[p.Name]
			_ = i
			d.procApplyNullDisable(p.Name)
			d.procRefreshPreview()
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
	}
	// Footer 按钮。
	switch {
	case inside(l.btnExec, x, y):
		d.procDebugExecute(st)
		return true
	case inside(l.btnNewTab, x, y):
		d.procDebugOpenNewTab(st)
		return true
	case inside(l.btnCancel, x, y):
		d.closeModal()
		return true
	case inside(l.btnCopy, x, y):
		d.procDebugCopy(st)
		return true
	}
	return false
}

// procApplyNullDisable 勾选 NULL 时禁用对应 EDIT。
func (d *nativeWindow) procApplyNullDisable(name string) {
	for _, r := range procEditsByModal[d.modal.hwnd] {
		if r.name == name && r.edit != 0 {
			enableWindow.Call(r.edit, condUint(d.modal.proc.nulls[name], 0, 1))
		}
	}
}

func condUint(b bool, tv, fv uintptr) uintptr {
	if b {
		return tv
	}
	return fv
}

// procModalKey 处理键盘（搜索/列表导航/Enter/Esc）。
func (d *nativeWindow) procModalKey(wParam uintptr) bool {
	st := d.modal.proc
	if st == nil {
		return false
	}
	l := d.procLayout()
	switch wParam {
	case vkEscape:
		if st.listOpen {
			st.listOpen = false
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
		d.closeModal()
		return true
	case 0x28, 0x26: // Down / Up
		if len(st.filtered) > 0 {
			if wParam == 0x28 {
				st.listSel = (st.listSel + 1) % len(st.filtered)
			} else {
				st.listSel = (st.listSel - 1 + len(st.filtered)) % len(st.filtered)
			}
			st.listOpen = true
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
	case vkReturn:
		if st.listOpen {
			st.listOpen = false
			proc, ok := d.procDebugCurrent(st)
			if ok {
				d.procDebugSelectProc(&proc)
			}
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
	}
	_ = l
	return false
}

// procModalChar 处理搜索框字符输入。
func (d *nativeWindow) procModalChar(wParam uintptr) bool {
	st := d.modal.proc
	if st == nil || !st.filterFocus {
		return false
	}
	switch {
	case wParam == 0x08: // backspace
		if st.filter != "" {
			r := []rune(st.filter)
			st.filter = string(r[:len(r)-1])
		}
	case wParam >= 0x20:
		st.filter += string(rune(wParam))
	default:
		return false
	}
	d.procDebugApplyFilter()
	if len(st.filtered) > 0 {
		st.listSel = 0
	}
	invalidatePopup(d.modal.hwnd, nil)
	return true
}

// procDebugExecute 立即执行（仅可写策略）。
func (d *nativeWindow) procDebugExecute(st *procDebugState) {
	if st.policy != PolicyWritable {
		d.setToast(policyDeniedMessage(st.policy))
		return
	}
	d.procCommitEdits()
	d.procRefreshPreview()
	if st.previewErr != "" || st.preview == "" {
		d.setToast("请先选择过程并生成有效 SQL")
		return
	}
	sql := st.preview
	d.closeModal()
	if s := d.app.currentSession(); s != nil {
		d.saveSessionView()
		s.text = sql
		s.runSQL = ""
		d.syncEditorHeaderFromTab(s)
		if pane := d.panes[s.id]; pane != nil {
			pane.SetText(sql)
		}
	}
	d.runCurrent()
}

// procDebugOpenNewTab 打开到新标签（不自动执行）。
func (d *nativeWindow) procDebugOpenNewTab(st *procDebugState) {
	d.procCommitEdits()
	d.procRefreshPreview()
	sql := st.preview
	if sql == "" && st.previewErr != "" {
		sql = "-- " + st.previewErr
	}
	proc, _ := d.procDebugCurrent(st)
	name := "procedure"
	if proc.Name != "" {
		name = proc.Display()
	}
	d.newExplorerQuerySchema(st.assetID, st.database, st.schema, name+" 调试", sql)
	d.setToast("已在只读标签生成调用脚本；可手动执行")
}

// procDebugCopy 复制预览 SQL 到剪贴板。
func (d *nativeWindow) procDebugCopy(st *procDebugState) {
	d.procCommitEdits()
	d.procRefreshPreview()
	if clipboardWriter(d.hwnd, st.preview) {
		d.setToast("已复制调用脚本")
	} else {
		d.setToast("无法写入剪贴板")
	}
}

// procDebugClose 在 closeModal 中对 modalProcDebug 清理（由 closeModal 调用）。
func (d *nativeWindow) procDebugOnClose() {
	d.procDestroyEdits()
	d.modal.proc = nil
	d.modal.procLayout = nil
}

// paramCacheReset 清 workbench 过程缓存（刷新）。
func (st *procDebugState) paramCacheReset(d *nativeWindow) {
	if d.live != nil && d.live.procCache != nil {
		d.live.procCache.Invalidate()
	}
}
