package main

// api_context_menu_windows.go · API 集合树右键菜单与改名/移动弹窗（阶段二）。
//
// 右键集合行 → 重命名 / 删除；右键请求行 → 重命名 / 移动 / 删除。
// 改名走通用输入弹窗；移动走目标集合选择弹窗；删除走确认弹窗。

import (
	"strings"
)

// apiSidebarContextAt 根据坐标返回右键命中的集合/请求（API 侧栏）。
func (d *nativeWindow) apiSidebarContextAt(x, y int32) (collID, reqID string) {
	hit, ok := d.hits.at(x, y)
	if !ok {
		return "", ""
	}
	switch hit.action.kind {
	case "api-coll":
		return hit.action.a, ""
	case "api-req":
		return hit.action.a, hit.action.b
	}
	return "", ""
}

// openAPIContextMenu 打开集合/请求右键菜单。
func (d *nativeWindow) openAPIContextMenu(x, y int32) bool {
	collID, reqID := d.apiSidebarContextAt(x, y)
	if collID == "" {
		return false
	}
	d.apiCtxColl, d.apiCtxReq = collID, reqID
	d.apiCtxAnchor = box(x, y, 1, 1)
	d.openToolPopup("api-context", box(x-1, y-1, 2, 2))
	return true
}

// apiContextItems 返回右键菜单项。
func (d *nativeWindow) apiContextItems() []toolPopupItem {
	if d.apiCtxReq == "" {
		return []toolPopupItem{
			{title: "重命名集合", value: "rename"},
			{title: "删除集合", value: "delete"},
		}
	}
	return []toolPopupItem{
		{title: "重命名请求", value: "rename"},
		{title: "移动到集合…", value: "move"},
		{title: "删除请求", value: "delete"},
	}
}

// handleAPIContextChoice 处理右键菜单选择。
func (d *nativeWindow) handleAPIContextChoice(value string) {
	a := &d.app.api
	collID, reqID := d.apiCtxColl, d.apiCtxReq
	switch value {
	case "rename":
		if reqID == "" {
			ci := a.findCollectionIndex(collID)
			if ci < 0 {
				return
			}
			d.showModal(modalInput, "重命名集合", "集合名称", a.collections[ci].name, "", false,
				"集合名称不能为空且不可与现有集合重名。", "", "保存", func(name string, _ bool) {
					d.renameAPICollection(collID, name)
				})
		} else {
			ri := a.findRequestIndex(collID, reqID)
			if ri < 0 {
				return
			}
			d.showModal(modalInput, "重命名请求", "请求名称", a.collections[a.findCollectionIndex(collID)].reqs[ri].name, "", false,
				"请求名称不能为空。", "", "保存", func(name string, _ bool) {
					d.renameAPIRequest(collID, reqID, name)
				})
		}
	case "delete":
		if reqID == "" {
			d.confirmDeleteAPICollection(collID)
		} else {
			d.confirmDeleteAPIRequest(collID, reqID)
		}
	case "move":
		a := d.apiCtxAnchor
		d.openToolPopup("api-move-target", box(a.Left-1, a.Top-1, 2, 2))
	}
}

// apiMoveTargetItems 返回可移动的目标集合（排除当前集合）。
func (d *nativeWindow) apiMoveTargetItems() []toolPopupItem {
	var items []toolPopupItem
	for _, c := range d.app.api.collections {
		if c.id == d.apiCtxColl {
			continue
		}
		items = append(items, toolPopupItem{title: strings.TrimSpace(c.name), value: c.id})
	}
	if len(items) == 0 {
		items = append(items, toolPopupItem{title: "没有其它集合可移动", value: "", disabled: true})
	}
	return items
}
