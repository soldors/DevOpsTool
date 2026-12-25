package main

// api_context_menu_windows.go · API 集合树右键菜单与改名/移动弹窗（阶段二）。
//
// 右键集合行 → 重命名 / 删除；右键请求行 → 重命名 / 移动 / 删除。
// 改名走通用输入弹窗；移动走目标集合选择弹窗；删除走确认弹窗。

import (
	"strings"
)

// openAPIContextMenu 打开集合树右键菜单（节点优先，其次空白区）。
func (d *nativeWindow) openAPIContextMenu(x, y int32) bool {
	return d.openAPIContextMenuEx(x, y)
}

// isFolderLike 报告节点是否为子文件夹（parentID 非空）或含子文件夹。
func (a *apiState) isFolderLike(collID string) bool {
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		return false
	}
	return a.collections[ci].parentID != "" || a.apiFolderHasChildren(collID)
}

// apiMoveTargetItems 返回可移动的目标集合（排除当前集合）。
func (d *nativeWindow) apiMoveTargetItems() []explorerMenuEntry {
	var items []explorerMenuEntry
	for _, c := range d.app.api.collections {
		if c.id == d.apiCtxColl {
			continue
		}
		items = append(items, explorerMenuEntry{icon: menuIconFolder, label: strings.TrimSpace(c.name), kind: "target:" + c.id})
	}
	if len(items) == 0 {
		items = append(items, explorerMenuEntry{icon: menuIconFolder, label: "没有其它集合可移动", disabled: true})
	}
	return items
}

// apiFolderMoveTargetItems 返回文件夹移动目标（所有其它集合/文件夹 + 顶层）。
func (d *nativeWindow) apiFolderMoveTargetItems() []explorerMenuEntry {
	items := []explorerMenuEntry{{icon: menuIconFolder, label: "（顶层）", kind: "target:"}}
	for _, c := range d.app.api.collections {
		if c.id == d.apiCtxColl {
			continue
		}
		// 排除自身后代（循环归属）。
		if d.app.api.isDescendantInUI(c.id, d.apiCtxColl) {
			continue
		}
		items = append(items, explorerMenuEntry{icon: menuIconFolder, label: strings.TrimSpace(c.name), kind: "target:" + c.id})
	}
	return items
}
