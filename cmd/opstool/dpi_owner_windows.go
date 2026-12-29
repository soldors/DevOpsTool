//go:build windows

package main

import "github.com/twgh/xcgui/wapi"

// Owner-bound cards use the main painter. Recompute their client geometry only
// after Windows has applied the suggested owner bounds (including negative X).
func (d *nativeWindow) syncOwnedGeometry(old int32) {
	if d.applyingDPI {
		return
	}
	if !d.settingsDlg.open && !d.modal.open && !d.snippetMgr.open && !d.confirm.open {
		return
	}
	var client wapi.RECT
	if old <= 0 || d.hwnd == 0 || !wapi.GetClientRect(d.hwnd, &client) || client.Right <= 0 || client.Bottom <= 0 {
		return
	}
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	if s := &d.settingsDlg; s.open && s.hwnd != 0 {
		s.originX, s.originY = origin.X, origin.Y
		s.width, s.height = client.Right, client.Bottom
		d.settingsModalRender()
	}
	scale := func(n int32) int32 { return int32((int64(n)*int64(d.dpi) + int64(old)/2) / int64(old)) }
	place := func(hwnd, backdrop uintptr, w, h *int32) {
		*w, *h = scale(*w), scale(*h)
		x, y := clampRectToMonitorWork(d.hwnd, origin.X+(client.Right-*w)/2, origin.Y+(client.Bottom-*h)/2, *w, *h)
		if backdrop != 0 {
			d.submitModalBackdrop(backdrop, box(x-origin.X, y-origin.Y, *w, *h), client.Right, client.Bottom, origin.X, origin.Y, true)
		}
		wapi.MoveWindow(hwnd, x, y, *w, *h, false)
		applyPopupRegion(hwnd, *w, *h, d.px(10))
		invalidatePopup(hwnd, nil)
	}
	if s := &d.snippetMgr; s.open && s.hwnd != 0 {
		place(s.hwnd, 0, &s.width, &s.height)
		d.layoutFlatSingleLineEdit(s.filterHwnd, insetRect(d.snippetManagerLayout().filterShell, d.px(8), d.px(3)), flatEditUI, 0)
	}
	if m := &d.modal; m.open && m.winuiWin == nil && m.hwnd != 0 {
		m.networkScrollY = scale(m.networkScrollY)
		m.connScrollY = scale(m.connScrollY)
		place(m.hwnd, m.backdrop, &m.width, &m.height)
		switch m.kind {
		case modalConn:
			d.connRelayoutModalEdits()
		case modalSSHHost:
			d.sshHostRelayoutEdits()
		case modalSSHConfigImport:
			d.sshConfigRelayoutEdits()
		case modalAPIAuth:
			d.apiAuthRelayoutEdits()
		case modalAPINetwork:
			d.apiNetworkRelayoutEdits(m.hwnd)
		case modalAPIEnvBulk:
			if st := m.apiEnvBulk; st != nil && st.edit != 0 {
				editR, cancelR, saveR := d.apiEnvBulkLayout()
				st.editR, st.cancelR, st.saveR = editR, cancelR, saveR
				d.layoutFlatMultiLineEdit(st.edit, editR)
			}
		case modalProcDebug:
			d.procLayoutEdits()
		case modalSafeUpdate:
			d.safeLayoutEdits()
		case modalSchemaCompare:
			if st := m.schemaCompare; st != nil {
				l := d.schemaCompareLayout()
				st.editShells = [5]wapi.RECT{l.sourceDB, l.sourceSchema, l.targetDB, l.targetSchema, l.searchR}
				for i, e := range st.edits {
					d.layoutFlatSingleLineEdit(e, st.editShells[i], flatEditUI, 0)
				}
			}
		case modalRowDetail:
			if st := m.rowDetail; st != nil {
				st.filterShell = d.rowDetailModalLayout().filterShell
				st.filterInner = d.layoutFlatSingleLineEdit(st.filterEdit, st.filterShell, flatEditUI, 0)
			}
		case modalScopeFilter:
			l := d.scopeFilterLayoutOf()
			d.scopeFilterLayoutCalc(l)
			d.layoutFlatSingleLineEdit(m.edit, l.search, flatEditUI, 0)
		case modalSSHSnippetVars:
			if st := m.snippetVars; st != nil {
				for i, e := range st.edits {
					st.editRects[i] = d.sshSnippetVarsEditRect(i, len(st.edits), m.width)
					d.layoutFlatSingleLineEdit(e, st.editRects[i], flatEditUI, 0)
				}
			}
		default:
			resize := func(r wapi.RECT) wapi.RECT {
				return wapi.RECT{Left: scale(r.Left), Top: scale(r.Top), Right: scale(r.Right), Bottom: scale(r.Bottom)}
			}
			m.editRect = resize(m.editRect)
			m.snippetRect = resize(m.snippetRect)
			m.snippetGroupRect = resize(m.snippetGroupRect)
			m.snippetAutoRect = resize(m.snippetAutoRect)
			d.layoutFlatSingleLineEdit(m.edit, m.editRect, flatEditUI, 0)
			d.layoutFlatSingleLineEdit(m.snippetGroupEdit, m.snippetGroupRect, flatEditUI, 0)
			if m.snippetEdit != 0 {
				d.layoutFlatMultiLineEdit(m.snippetEdit, m.snippetRect)
			}
		}
	}
	if c := &d.confirm; c.open && c.hwnd != 0 {
		place(c.hwnd, c.backdrop, &c.w, &c.h)
	}
}
