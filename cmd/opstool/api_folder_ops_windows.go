package main

// api_folder_ops_windows.go · 集合子文件夹操作（阶段二·2）。
//
// 新建/重命名/复制/移动/删除子文件夹；请求可在根与文件夹间移动；阻止循环归属；
// 删除走确认弹窗并说明影响范围（子文件夹数 + 请求数）。写库成功才改内存。

import (
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// addAPIFolder 在 parentID 下新建子文件夹（parentID 空 = 顶层集合）。
func (d *nativeWindow) addAPIFolder(parentID string) {
	a := &d.app.api
	if a.unavailable != "" {
		d.setToast(a.unavailable)
		return
	}
	id := core.NewID("apifolder")
	name := "新建文件夹"
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.SaveCollection(apicfg.Collection{ID: id, Name: name, ParentID: parentID}); err != nil {
			d.setToast(err.Error())
			return
		}
	}
	a.collections = append(a.collections, apiCollection{id: id, name: name, parentID: parentID})
	if a.expandedCollections == nil {
		a.expandedCollections = map[string]bool{}
	}
	if parentID != "" {
		a.expandedCollections[parentID] = true
	}
	d.setToast("已新建子文件夹")
	d.invalidate()
}

// renameAPIFolder 重命名文件夹/集合（沿用 renameAPICollection 的内存+库双写）。
func (d *nativeWindow) renameAPIFolder(collID, name string) bool {
	return d.renameAPICollection(collID, name)
}

// moveAPIFolder 把文件夹移动到 targetParentID（空=顶层）；阻止循环归属。
func (d *nativeWindow) moveAPIFolder(folderID, targetParentID string) bool {
	a := &d.app.api
	ci := a.findCollectionIndex(folderID)
	if ci < 0 {
		d.setToast("文件夹不存在")
		return false
	}
	if targetParentID == folderID {
		d.setToast("不能把文件夹移动到自身之下")
		return false
	}
	if targetParentID != "" && a.isDescendantInUI(targetParentID, folderID) {
		d.setToast("不能把文件夹移动到其子文件夹之下（循环归属）")
		return false
	}
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.MoveFolder(folderID, targetParentID); err != nil {
			d.setToast(err.Error())
			return false
		}
	}
	a.collections[ci].parentID = targetParentID
	d.setToast("已移动文件夹")
	d.invalidate()
	return true
}

// isDescendantInUI 在内存树中判断 candidate 是否是 ancestor 的后代（含自身）。
func (a *apiState) isDescendantInUI(candidate, ancestor string) bool {
	ci := a.findCollectionIndex(candidate)
	if ci < 0 {
		return false
	}
	cur := a.collections[ci].parentID
	guard := 0
	for cur != "" && guard < 10000 {
		guard++
		if cur == ancestor {
			return true
		}
		pi := a.findCollectionIndex(cur)
		if pi < 0 {
			return false
		}
		cur = a.collections[pi].parentID
	}
	return false
}

// folderImpactUI 统计删除 folderID 影响的子文件夹数与请求数（内存视图）。
func (a *apiState) folderImpactUI(folderID string) (subfolders, requests int) {
	desc := map[string]bool{folderID: true}
	changed := true
	for changed {
		changed = false
		for i := range a.collections {
			c := a.collections[i]
			if desc[c.id] {
				continue
			}
			if desc[c.parentID] {
				desc[c.id] = true
				changed = true
			}
		}
	}
	for id := range desc {
		if id != folderID {
			subfolders++
		}
		if ci := a.findCollectionIndex(id); ci >= 0 {
			requests += len(a.collections[ci].reqs)
		}
	}
	return
}

// confirmDeleteAPIFolder 确认后删除文件夹树（要求整树无请求）。
func (d *nativeWindow) confirmDeleteAPIFolder(folderID string) {
	a := &d.app.api
	ci := a.findCollectionIndex(folderID)
	if ci < 0 {
		return
	}
	name := a.collections[ci].name
	subs, reqs := a.folderImpactUI(folderID)
	msg := "确定删除文件夹「" + name + "」吗？"
	if subs > 0 {
		msg += " 将同时删除 " + itoa(subs) + " 个子文件夹。"
	}
	if reqs > 0 {
		msg += " 内含 " + itoa(reqs) + " 个请求，需先删除或移动。"
	}
	d.showConfirmWith("删除文件夹", msg, "删除", func() {
		d.deleteAPIFolderTree(folderID)
	})
}

// deleteAPIFolderTree 删除文件夹及所有子文件夹（整树无请求才允许）。
func (d *nativeWindow) deleteAPIFolderTree(folderID string) bool {
	a := &d.app.api
	if _, reqs := a.folderImpactUI(folderID); reqs > 0 {
		d.setToast("文件夹内仍有请求，请先删除或移动")
		return false
	}
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.DeleteCollectionTree(folderID); err != nil {
			d.setToast(err.Error())
			return false
		}
	}
	desc := map[string]bool{folderID: true}
	changed := true
	for changed {
		changed = false
		for i := range a.collections {
			c := a.collections[i]
			if desc[c.id] || desc[c.parentID] && c.parentID != "" {
				if !desc[c.id] && desc[c.parentID] {
					desc[c.id] = true
					changed = true
				}
			}
		}
	}
	kept := a.collections[:0]
	for _, c := range a.collections {
		if !desc[c.id] {
			kept = append(kept, c)
		}
	}
	a.collections = kept
	if a.activeColl >= len(a.collections) {
		a.activeColl, a.activeReq = -1, -1
		a.resetWorkingFields()
	}
	d.setToast("已删除文件夹")
	d.invalidate()
	return true
}
