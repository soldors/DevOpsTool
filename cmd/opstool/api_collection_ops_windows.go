package main

// api_collection_ops_windows.go · 集合 / 请求的改名、移动与删除（阶段二）。
//
// 契约：写库成功才同步内存树；失败保留原状态并提示原因。
// 删除走现有确认弹窗（showConfirmWith → 通用 onOK 回调）。

import (
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// findCollectionIndex 返回集合在内存树中的下标。
func (a *apiState) findCollectionIndex(id string) int {
	for i, c := range a.collections {
		if c.id == id {
			return i
		}
	}
	return -1
}

// findRequestIndex 返回某集合内请求的下标。
func (a *apiState) findRequestIndex(collID, reqID string) int {
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		return -1
	}
	for i, r := range a.collections[ci].reqs {
		if r.id == reqID {
			return i
		}
	}
	return -1
}

// renameAPICollection 改名集合；空名或重名由 store 拒绝，失败不改内存。
func (d *nativeWindow) renameAPICollection(collID, name string) bool {
	a := &d.app.api
	name = strings.TrimSpace(name)
	if name == "" {
		d.setToast("集合名称不能为空")
		return false
	}
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		d.setToast("集合不存在")
		return false
	}
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.SaveCollection(apicfg.Collection{ID: collID, Name: name, ParentID: a.collections[ci].parentID}); err != nil {
			d.setToast(err.Error())
			return false
		}
	}
	a.collections[ci].name = name
	if d.app.module == moduleAssets {
		d.refreshAssetsFromModules()
	}
	d.setToast("已重命名集合：" + name)
	d.invalidate()
	return true
}

// renameAPIRequest 改名请求；写库成功后再改内存。
func (d *nativeWindow) renameAPIRequest(collID, reqID, name string) bool {
	a := &d.app.api
	name = strings.TrimSpace(name)
	if name == "" {
		d.setToast("请求名称不能为空")
		return false
	}
	ci := a.findCollectionIndex(collID)
	ri := a.findRequestIndex(collID, reqID)
	if ci < 0 || ri < 0 {
		d.setToast("请求不存在")
		return false
	}
	if d.live != nil && a.liveMode {
		spec := a.collections[ci].reqs[ri]
		spec.name = name
		req := apiConfigFromSpec(collID, spec)
		if err := d.live.api.store.SaveRequest(req); err != nil {
			d.setToast(err.Error())
			return false
		}
	}
	a.collections[ci].reqs[ri].name = name
	d.setToast("已重命名请求：" + name)
	d.invalidate()
	return true
}

// moveAPIRequest 把请求移动到目标集合；写库成功后再改内存。
func (d *nativeWindow) moveAPIRequest(fromCollID, reqID, toCollID string) bool {
	a := &d.app.api
	if fromCollID == toCollID {
		return false
	}
	from := a.findCollectionIndex(fromCollID)
	ri := a.findRequestIndex(fromCollID, reqID)
	to := a.findCollectionIndex(toCollID)
	if from < 0 || ri < 0 || to < 0 {
		d.setToast("移动失败：集合或请求不存在")
		return false
	}
	spec := a.collections[from].reqs[ri]
	prev := spec.id
	if d.live != nil && a.liveMode {
		spec.id = prev
		req := apiConfigFromSpec(toCollID, spec)
		if err := d.live.api.store.SaveRequest(req); err != nil {
			d.setToast(err.Error())
			return false
		}
	}
	a.collections[from].reqs = append(a.collections[from].reqs[:ri], a.collections[from].reqs[ri+1:]...)
	a.collections[to].reqs = append(a.collections[to].reqs, spec)
	if a.activeColl == from && a.activeReq == ri {
		a.activeColl, a.activeReq = to, len(a.collections[to].reqs)-1
	} else if a.activeColl == from && a.activeReq > ri {
		a.activeReq--
	}
	for i, tab := range a.openTabs {
		if tab.collID == fromCollID && tab.reqID == reqID {
			a.openTabs[i].collID = toCollID
		}
	}
	d.setToast("已移动请求到：" + a.collections[to].name)
	d.invalidate()
	return true
}

// deleteAPIRequest 删除请求（写库成功后再改内存；附确认回调由调用方包装）。
func (d *nativeWindow) deleteAPIRequest(collID, reqID string) bool {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	ri := a.findRequestIndex(collID, reqID)
	if ci < 0 || ri < 0 {
		d.setToast("请求不存在")
		return false
	}
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.DeleteRequestIfPresent(collID, reqID); err != nil {
			d.setToast(err.Error())
			return false
		}
	}
	activeRemoved := a.activeColl == ci && a.activeReq == ri
	if a.activeColl == ci && a.activeReq > ri {
		a.activeReq--
	}
	reqs := a.collections[ci].reqs
	copy(reqs[ri:], reqs[ri+1:])
	reqs[len(reqs)-1] = apiRequestSpec{}
	a.collections[ci].reqs = reqs[:len(reqs)-1]
	d.finishAPIRequestDeletion(map[string]bool{reqID: true}, activeRemoved)
	d.setToast("已删除请求")
	d.invalidate()
	return true
}

// deleteAPICollection 删除集合（要求集合为空；写库成功后再改内存）。
func (d *nativeWindow) deleteAPICollection(collID string) bool {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		d.setToast("集合不存在")
		return false
	}
	if len(a.collections[ci].reqs) > 0 {
		d.setToast("集合内仍有请求，请先删除或移动")
		return false
	}
	return d.deleteAPICollectionNode(collID)
}

// confirmDeleteAPICollection / confirmDeleteAPIRequest：弹确认再执行。
func (d *nativeWindow) confirmDeleteAPICollection(collID string) {
	ci := d.app.api.findCollectionIndex(collID)
	if ci < 0 {
		return
	}
	name := d.app.api.collections[ci].name
	d.showConfirmWith("删除集合", "确定删除集合「"+name+"」吗？集合需为空。", "删除", func() {
		d.deleteAPICollection(collID)
	})
}

func (d *nativeWindow) confirmDeleteAPIRequest(collID, reqID string) {
	ci := d.app.api.findCollectionIndex(collID)
	ri := d.app.api.findRequestIndex(collID, reqID)
	if ci < 0 || ri < 0 {
		return
	}
	name := d.app.api.collections[ci].reqs[ri].name
	d.showConfirmWith("删除请求", "确定删除请求「"+name+"」吗？", "删除", func() {
		d.deleteAPIRequest(collID, reqID)
	})
}

var _ = core.NewID

// finishAPIRequestDeletion 在集合索引调整后统一清理，避免把被删请求的工作稿写入相邻请求。
func (d *nativeWindow) finishAPIRequestDeletion(removed map[string]bool, editorRemoved bool) {
	a := &d.app.api
	for id := range removed {
		delete(a.draftsByID, id)
		delete(a.fileDrafts, id)
		delete(a.fileScopes, id)
	}
	if editorRemoved {
		a.activeReq = -1
		a.viewID++
		a.resetWorkingFields()
		d.dropAPIResponse(a, true)
	}
	kept := a.openTabs[:0]
	removedBefore := 0

	for i, tab := range a.openTabs {
		if removed[tab.reqID] {
			if i < a.activeTabIndex {
				removedBefore++
			}
			continue
		}
		kept = append(kept, tab)
	}
	clear(a.openTabs[len(kept):])
	a.openTabs = kept
	a.activeTabIndex = min(a.activeTabIndex-removedBefore, len(kept)-1)
	if editorRemoved && len(kept) > 0 {
		a.activeTabIndex = max(0, a.activeTabIndex)
		tab := kept[a.activeTabIndex]
		if tab.history != nil {
			d.activateAPITab(a.activeTabIndex)
		} else if !tab.isDraft() {
			d.selectAPIRequest(tab.collID, tab.reqID)
		}
	}
}
