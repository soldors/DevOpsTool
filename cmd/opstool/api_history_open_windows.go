package main

// api_history_open_windows.go · 历史记录：单击选中、双击打开独立请求草稿（阶段二）。
//
// 归属按发送时快照（collID/reqID/envID）。恢复时用原请求/环境 ID 定位：
//   - 原请求仍存在：在对应标签打开（草稿与当前标签隔离，不影响其它标签的认证/头）；
//   - 原请求已删除：回填一个独立草稿（不落库），提示原因；
//   - 原环境已删除：仍可打开，提示环境缺失（变量预览会标红）。
// 历史本身只含脱敏摘要，本文件不写入正文、头值或凭据。

import (
	"opstool/internal/core"
	"strings"
)

// selectAPIHistory 单击历史项：仅高亮选中，不改变当前请求视图。
func (d *nativeWindow) selectAPIHistory(index int) {
	a := &d.app.api
	entries := a.historyEntries()
	if index < 0 || index >= len(entries) {
		return
	}
	a.historySel = index
	d.invalidate()
}

// openAPIHistoryDraft 双击历史项：打开独立请求草稿。
func (d *nativeWindow) openAPIHistoryDraft(index int) {
	a := &d.app.api
	entries := a.historyEntries()
	if index < 0 || index >= len(entries) {
		return
	}
	if a.pending {
		d.setToast("请求进行中，无法打开历史草稿")
		return
	}
	e := entries[index]
	a.historySel = index
	envOK := e.envID == "" || a.findEnvIndex(e.envID) >= 0
	reqOK := e.reqID != "" && a.findRequestIndex(e.collID, e.reqID) >= 0
	if reqOK {
		// 原请求仍在：打开其标签（工作稿按请求 ID 隔离）。
		d.selectAPIRequest(e.collID, e.reqID)
		// 用历史快照覆盖方法与 URL（请求可能已被改过，历史是发送时快照）。
		a.method, a.url = e.method, e.url
		apiURLCaretEnd(a)
		a.viewID++
		if !envOK {
			d.setToast("已打开历史请求（原环境已删除，变量可能缺失）")
		} else {
			d.setToast("已打开历史请求：" + e.label)
		}
		d.invalidate()
		return
	}
	// 原请求已删除：建立独立未挂靠草稿，不落库、不影响任何已保存请求。
	d.apiPruneTabs()
	for i, tab := range a.openTabs {
		if tab.history == nil || tab.historyEntryID != e.id {
			continue
		}
		if !a.apiTabDirty(tab) {
			d.activateCurrentAPITab(i)
			d.setToast("已切换到已有历史草稿")
			d.invalidate()
			return
		}
	}
	// 创建独立历史草稿标签（可见、不影响任何已保存请求）。
	base := &apiRequestSpec{id: core.NewID("history"), name: "历史 · " + firstNonEmptyString(e.label, e.method), method: e.method, url: e.url, auth: "none"}
	a.openTabs = append(a.openTabs, apiRequestTab{history: base, historyEntryID: e.id})
	d.activateCurrentAPITab(len(a.openTabs) - 1)
	if !envOK {
		d.setToast("已打开历史草稿：原请求与环境均已删除，仅回填方法与地址")
	} else {
		d.setToast("已打开历史草稿：原请求已删除，仅回填方法与地址")
	}
	d.invalidate()
}

// findEnvIndex 返回环境在内存中的下标（不存在 -1）。
func (a *apiState) findEnvIndex(id string) int {
	for i, e := range a.environments {
		if e.id == id {
			return i
		}
	}
	return -1
}

// resetWorkingFieldsKeepMethodURL 清空编辑字段但保留方法与 URL。
func (a *apiState) resetWorkingFieldsKeepMethodURL(method, url string) {
	a.resetWorkingFields()
	a.method = strings.ToUpper(strings.TrimSpace(method))
	if a.method == "" {
		a.method = "GET"
	}
	a.url = url
}

func (a *apiState) fileDraftKey() string {
	if a.activeHistory != nil {
		return a.activeHistory.id
	}
	return a.activeRequestID()
}

func (a *apiState) forgetHistoryDraft(base *apiRequestSpec) {
	delete(a.draftsByID, base.id)
	delete(a.fileDrafts, base.id)
	delete(a.fileScopes, base.id)
	if a.activeHistory == base {
		a.activeHistory = nil
	}
}
