package main

import (
	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
	"strings"
)

var (
	uiaWindowEnabled = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowEnabled")
	uiaNativeFocus   = windows.NewLazySystemDLL("user32.dll").NewProc("GetFocus")
	uiaIsIconic      = windows.NewLazySystemDLL("user32.dll").NewProc("IsIconic")
)

type uiaSQLRegions struct {
	run, stop, readOnly wapi.RECT
}

func (d *nativeWindow) refreshUIA() {
	if d.uiaRoot == nil {
		return
	}
	var outer, client wapi.RECT
	var origin wapi.POINT
	if !wapi.GetWindowRect(d.hwnd, &outer) || !wapi.GetClientRect(d.hwnd, &client) ||
		!wapi.ClientToScreen(d.hwnd, &origin) {
		return
	}
	view := &uiaView{bounds: uiaScreenRect(outer, wapi.POINT{})}
	if d.uiaAllowsActions() {
		view.items = d.uiaVisibleItems(client, origin)
	}
	d.uiaRoot.window.publish(view)
}

func (d *nativeWindow) uiaAllowsActions() bool {
	if d.closed || d.popup != 0 || d.queryClosePrompt || d.connPicker.open {
		return false
	}
	if d.app.module == moduleAPI && d.app.api.authModal ||
		d.app.module == moduleSSH && d.app.ssh.prompt.open {
		return false
	}
	enabled, _, _ := uiaWindowEnabled.Call(d.hwnd)
	iconic, _, _ := uiaIsIconic.Call(d.hwnd)
	return enabled != 0 && iconic == 0
}

func (d *nativeWindow) uiaVisibleItems(client wapi.RECT, origin wapi.POINT) []uiaItem {
	items := make([]uiaItem, 0, len(moduleOrder)+3)
	focused, _ := d.hits.focusRect(d.focusIndex)
	hwndFocus, _, _ := uiaNativeFocus.Call()
	add := func(rect wapi.RECT, item uiaItem) {
		rect.Left, rect.Top = max(rect.Left, client.Left), max(rect.Top, client.Top)
		rect.Right, rect.Bottom = min(rect.Right, client.Right), min(rect.Bottom, client.Bottom)
		if rect.Left >= rect.Right || rect.Top >= rect.Bottom {
			return
		}
		item.bounds = uiaScreenRect(rect, origin)
		item.focused = item.enabled && hwndFocus == d.hwnd && d.keyboardFocus && focused.action == item.key.action
		items = append(items, item)
	}
	for _, hit := range d.hits.regions {
		if hit.action.kind == "module" {
			add(hit.rect, uiaItem{key: uiaItemKey{action: hit.action}, name: hit.label, controlType: childControlType(roleTab), enabled: true})
		}
	}
	if d.app.module == moduleSQL {
		session := d.app.currentSession()
		if session != nil {
			run := uiaItemKey{action: act("run", "", 0), session: session.id}
			stop := uiaItemKey{action: act("stop", "", 0), session: session.id, runID: session.runID}
			add(d.uiaSQL.run, uiaItem{key: run, name: "执行查询", controlType: childControlType(roleButton),
				enabled: session.assetID != "" && d.app.runningSession == -1})
			add(d.uiaSQL.stop, uiaItem{key: stop, name: "停止", controlType: childControlType(roleButton),
				enabled: session.runID != "" && (session.status == statusRunning || session.status == statusConnecting)})
			add(d.uiaSQL.readOnly, uiaItem{key: uiaItemKey{session: session.id}, name: "只读连接",
				controlType: childControlType(roleText), enabled: true})
			// D34-04：对象详情限定名与只读预览入口纳入白名单（仅名称，不含草稿）。
			if d.app.inspector {
				meta := v34ObjectMetaFor(d)
				if meta.Qualified != "" {
					r := d.layout.inspector
					r.Bottom = r.Top + d.px(44)
					add(r, uiaItem{key: uiaItemKey{session: session.id}, name: "限定名 " + meta.Qualified,
						controlType: childControlType(roleText), enabled: true})
				}
				for _, hit := range d.hits.regions {
					if strings.HasPrefix(hit.action.kind, "insp-preview") {
						add(hit.rect, uiaItem{key: uiaItemKey{action: hit.action}, name: hit.label,
							controlType: childControlType(roleButton), enabled: true})
					}
				}
			}
			// 导出状态：结果集可用时以按钮名暴露（原始文件路径不入树）。
			for _, hit := range d.hits.regions {
				if hit.action.kind == "export" {
					add(hit.rect, uiaItem{key: uiaItemKey{action: hit.action}, name: hit.label,
						controlType: childControlType(roleButton), enabled: true})
					break
				}
			}
		}
	}
	return items
}

func uiaScreenRect(rect wapi.RECT, origin wapi.POINT) [4]float64 {
	child := a11yExposedChild{Rect: [4]int32{rect.Left, rect.Top, rect.Right - rect.Left, rect.Bottom - rect.Top}}
	return exposedChildScreenRect(child, origin.X, origin.Y)
}

func (d *nativeWindow) applyUIA(item uiaItem, focus bool) {
	if d.uiaRoot == nil || !d.uiaAllowsActions() {
		return
	}
	if focus && item.id == 0 {
		wapi.SetFocus(d.hwnd)
		return
	}
	view := d.uiaRoot.window.view.Load()
	if view == nil {
		return
	}
	for _, entry := range view.items {
		if entry.id == item.id && entry.key == item.key && entry.enabled {
			d.applyVisibleUIA(item, focus)
			return
		}
	}
}

func (d *nativeWindow) applyVisibleUIA(item uiaItem, focus bool) {
	key := item.key
	switch key.action.kind {
	case "module":
	case "run", "stop":
		current := d.app.currentSession()
		if d.app.module != moduleSQL || current == nil || current.id != key.session {
			return
		}
		if key.action.kind == "run" && (current.assetID == "" || d.app.runningSession != -1) {
			return
		}
		if key.action.kind == "stop" && (current.runID != key.runID ||
			(current.status != statusRunning && current.status != statusConnecting)) {
			return
		}
	default:
		return
	}
	for i := 0; i < d.hits.focusCount(); i++ {
		hit, _ := d.hits.focusRect(i)
		if hit.action == key.action {
			if focus {
				wapi.SetFocus(d.hwnd)
				d.focusIndex, d.keyboardFocus = i, true
				d.refreshUIA()
				d.invalidate()
			} else {
				d.dispatch(key.action)
				d.refreshUIA()
			}
			return
		}
	}
}
