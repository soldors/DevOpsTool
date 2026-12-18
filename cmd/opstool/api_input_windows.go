package main

// 只保留当前字段的一次撤销。参数编辑保存原 URL，避免撤销改变原始编码。
type apiInputEdit struct {
	target         composeTarget
	selected, undo bool
	before, after  string
	caret          int32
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
		e.selected = true
		d.setToast("已全选")
	case 3, 24:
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
		if !clipboardWriter(d.hwnd, text) {
			d.setToast("复制失败")
			return true
		}
		if key == 24 {
			return d.apiFieldEdit("", true)
		}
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
