package main

import "github.com/twgh/xcgui/wapi"

// 只保留当前字段的一次撤销。参数编辑保存原 URL，避免撤销改变原始编码。
type apiInputEdit struct {
	target         composeTarget
	selected, undo bool
	before, after  string
	caret          int32
}

// apiFieldAllSelected 报告指定自绘输入框是否处于有效全选态。
// 目标必须仍与当前焦点字段一致，因此切标签/换草稿后旧选区自动失效。
func (d *nativeWindow) apiFieldAllSelected(field action) bool {
	e := d.app.api.inputEdit
	if !e.selected || e.target.field != field {
		return false
	}
	// 绘制期间 hits 正逐控件重建，改用外壳提前算好的焦点动作快照。
	if d.paintFocusAction.kind != "" {
		return e.target == d.apiPaintEditTarget()
	}
	return e.target == d.apiEditTarget()
}

// apiPaintEditTarget 由绘制前焦点动作还原对应的编辑目标。
func (d *nativeWindow) apiPaintEditTarget() composeTarget {
	t := composeTarget{module: d.app.module, field: d.paintFocusAction}
	if d.app.module == moduleAPI {
		t.apiView = d.app.api.viewID
		if d.paintFocusAction.kind == "api-sidebar-search" {
			t.apiView = 0
		}
	}
	return t
}

// apiFieldSelectionBg 返回自绘输入框全选高亮的语义混合底色。
// 与 SQL Scintilla 编辑器 mixEditorColor(selBack, caret, 23) 同一视觉家族：
// 浅色下为清晰淡靛蓝，深色下为柔和靛蓝，文字保持 c.Text 高对比。
func apiFieldSelectionBg(c colorToken) uint32 {
	return blendColor(c.AccentSoft, c.Accent, 0.24)
}

// apiFieldSelectionRect 按实测文本宽度给出选区底块矩形（含最小可见宽度）。
func apiFieldSelectionRect(textRect wapi.RECT, textW, padV int32, scale func(int32) int32) wapi.RECT {
	w := min(max(textW+scale(2), scale(6)), max(0, textRect.Right-textRect.Left))
	return box(textRect.Left, textRect.Top+padV, w, max(scale(2), textRect.Bottom-textRect.Top-padV*2))
}

// 集合搜索本身可以切换请求，搜索框始终属于侧栏。
func (d *nativeWindow) apiEditTarget() composeTarget {
	t := d.inputTarget()
	if t.field.kind == "api-sidebar-search" {
		t.apiView = 0
	}
	return t
}

func (a *apiState) inputValue(t composeTarget) (*string, bool) {
	i := t.field.n
	switch t.field.kind {
	case "api-url", "api-pkey", "api-pval":
		return &a.url, false
	case "api-body":
		return &a.body, false
	case "api-resp-find":
		return &a.respFindQuery, false
	case "api-sidebar-search":
		return &a.sidebarSearch, false
	case "api-hkey", "api-hval":
		if i == 0 && len(a.headers) == 0 {
			return new(string), false
		}
		if i >= 0 && i < len(a.headers) {
			if t.field.kind == "api-hkey" {
				return &a.headers[i].key, false
			}
			return &a.headers[i].value, isProtectedAPIHeader(a.headers[i])
		}
	}
	return nil, false
}

func (d *nativeWindow) apiFieldControl(key uintptr) bool {
	if d.app.module != moduleAPI || d.ime.active || d.modal.open || d.popup != 0 || d.explorerMenu.open || d.settingsDlg.open {
		return false
	}
	t := d.apiEditTarget()
	a := &d.app.api
	v, protected := a.inputValue(t)
	if v == nil {
		return false
	}
	if t.field.kind == "api-body" {
		switch key {
		case 26:
			if shiftDown() {
				return d.apiBodyRedo()
			}
			return d.apiBodyUndo()
		case 25:
			return d.apiBodyRedo()
		}
	}
	if protected && key != 1 && key != vkDelete {
		d.setToast("受保护的请求头值不允许复制或撤销")
		return true
	}
	e := &a.inputEdit
	if protected {
		*e = apiInputEdit{target: t, selected: e.selected && e.target == t}
	} else if e.target != t || e.after != *v {
		*e = apiInputEdit{target: t, after: *v}
	}
	switch key {
	case 1:
		// 空文本无内容可选：不置全选态，也不弹无意义的提示。
		if *v != "" {
			e.selected = true
			if t.field.kind == "api-body" {
				ed := a.editor()
				ed.selStart, ed.selEnd, ed.selAnchor = 0, len(a.body), 0
			}
			d.setToast("已全选")
		} else {
			e.selected = false
		}
	case 3, 24:
		if t.field.kind == "api-body" {
			if lo, hi, has := a.bodySelection(); has {
				body := a.body
				d.copyForInput(body[lo:hi], func() {
					if key == 24 {
						x, y, ok := a.bodySelection()
						if !ok || x != lo || y != hi || a.body != body || t != d.apiEditTarget() || d.ime.active {
							d.setToast("选区已变化，仅复制")
							return
						}
						a.replaceBody(lo, hi, "")
						d.invalidate()
					}
				})
				return true
			}
		}
		if !e.selected {
			return false
		}

		text := *v
		if t.field.kind == "api-pkey" || t.field.kind == "api-pval" {
			rows := apiParseParams(a.url)
			i := t.field.n
			if i < 0 || i >= len(rows) {
				return true
			}
			text = rows[i].key
			if t.field.kind == "api-pval" {
				text = rows[i].value
			}
		}
		original := *v
		d.copyForInput(text, func() {
			if key == 24 {
				cur, _ := a.inputValue(t)
				if e.target != t || t != d.apiEditTarget() || cur == nil || *cur != original || !e.selected || d.ime.active {
					d.setToast("选区已变化，仅复制")
					return
				}
				d.apiFieldEdit("", true)
			}
		})
	case 26:
		if e.undo {
			if (t.field.kind == "api-hkey" || t.field.kind == "api-hval") && len(a.headers) == 0 {
				a.headers = append(a.headers, apiHeader{})
				v, _ = a.inputValue(t)
			}
			if t.field.kind != "api-sidebar-search" {
				*v = e.before
			}
			switch t.field.kind {
			case "api-hkey", "api-hval":
				a.dropBlankHeader()
			case "api-body":
				ed := a.editor()
				ed.pos = int(e.caret)
				ed.reveal = true
			case "api-url", "api-pkey", "api-pval":
				a.urlCaret = e.caret
				clampCaretAfterURLRewrite(a)
			case "api-sidebar-search":
				d.setAPISearch(e.before)
			case "api-resp-find":
				d.apiFindRefresh()
			}
		}
		*e = apiInputEdit{}
	case vkDelete:
		if !e.selected {
			return false
		}
		return d.apiFieldEdit("", true)
	default:
		return false
	}
	d.invalidate()
	return true
}

func (d *nativeWindow) apiFieldEdit(text string, back bool) bool {
	if d.app.module != moduleAPI {
		return false
	}
	t := d.apiEditTarget()
	a := &d.app.api
	if (t.field.kind == "api-hkey" || t.field.kind == "api-hval") && t.field.n == 0 && len(a.headers) == 0 {
		if back || text == "" {
			return true
		}
		a.headers = append(a.headers, apiHeader{})
	}
	v, protected := a.inputValue(t)
	if v == nil {
		return false
	}
	e := a.inputEdit
	replace := e.selected && e.target == t && (protected || e.after == *v)
	if t.field.kind == "api-body" {
		a.editBody(text, back, replace)
		d.invalidate()
		return true
	}
	before, caret := *v, a.urlCaret
	if replace {
		switch t.field.kind {
		case "api-pkey", "api-pval":
			rows := apiParseParams(a.url)
			i := t.field.n
			if i == 0 && len(rows) == 0 && len(a.pausedParams) == 0 && text != "" {
				rows = append(rows, apiParamRow{})
			}
			if i < 0 || i >= len(rows) {
				return false
			}
			if t.field.kind == "api-pkey" {
				rows[i].key = text
				rows[i].bare = false
			} else {
				rows[i].value = text
			}
			a.applyEditedParams(rows)
			clampCaretAfterURLRewrite(a)
		default:
			*v = text
			if t.field.kind == "api-url" {
				apiURLCaretEnd(a)
				a.urlView = 0
			}
		}
	} else {
		switch t.field.kind {
		case "api-sidebar-search", "api-resp-find":
			if back {
				*v = trimLastRune(*v)
			} else {
				*v += text
			}
		default:
			a.editField, a.editHeader = t.field.kind[4:], t.field.n
			if back {
				apiBackspace(a)
			} else {
				apiAppendAPI(a, text)
			}
		}
	}
	if t.field.kind == "api-hkey" || t.field.kind == "api-hval" {
		a.dropBlankHeader()
	}
	a.inputEdit = apiInputEdit{}
	if !protected && before != *v {
		a.inputEdit = apiInputEdit{target: t, before: before, after: *v, caret: caret, undo: true}
	}
	switch t.field.kind {
	case "api-sidebar-search":
		next := *v
		a.sidebarSearch = before
		d.setAPISearch(next)
	case "api-resp-find":
		d.apiFindRefresh()
		a.respFindReveal = true
	}
	d.invalidate()
	return true
}

func (a *apiState) dropBlankHeader() {
	if len(a.headers) == 1 && a.headers[0].key == "" && a.headers[0].value == "" {
		a.headers = nil
	}
}
