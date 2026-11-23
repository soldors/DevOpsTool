package main

// V702 · API 草稿归属与请求编辑（R02 采纳：DevTools api_client 的 tab identity
// ——页签/工作稿以请求 ID 为唯一键；发送前 buildSpec 读取当前工作稿快照，
// 结果按 tabID 归属）。保存、模板与受保护发送继续走 OpsTool 的集合 ID、
// apicfg 与 httpsvc（受保护门禁不变）。
//
// 三层状态（G413）：
//   1. 内存工作稿  draftsByID[请求ID]（含编辑位），切换时自动保存/恢复；
//   2. 已保存请求  collections[c].reqs[r]（demo）或 apicfg store（live）；
//   3. 发送快照    snapshotAPIRequest()（sendID/viewID 归属，与 1/2 解耦）。
//
// 显式保存：saveAPIRequest 成功才把工作稿落到已保存请求并清除工作稿；
// 失败（校验/存储错误）保留工作稿供重试。未挂靠草稿（orphanDraft）语义不变。

import (
	"strings"
)

// apiWorkingDraft 是一个请求的内存工作稿（含编辑位置）。
type apiWorkingDraft struct {
	spec       apiRequestSpec
	editField  string
	editHeader int
}

// stashWorkingDraft 把当前编辑保存到对应请求 ID 的工作稿（切换时调用）。
func (a *apiState) stashWorkingDraft() {
	spec := a.activeRequestSpec()
	if spec == nil {
		// 未挂靠：沿用 orphanDraft（新建请求时继承一次）。
		if a.method != "" || a.url != "" || a.body != "" || len(a.headers) > 0 {
			if a.orphanDraft == nil {
				a.orphanDraft = &apiRequestSpec{}
			}
			a.orphanDraft.method, a.orphanDraft.url, a.orphanDraft.body = a.method, a.url, a.body
			a.orphanDraft.headers = append([]apiHeader(nil), a.headers...)
			a.orphanDraft.auth, a.orphanDraft.credRef = a.authStyle, a.credRef
		}
		return
	}
	if a.draftsByID == nil {
		a.draftsByID = map[string]*apiWorkingDraft{}
	}
	a.draftsByID[spec.id] = &apiWorkingDraft{
		spec: apiRequestSpec{
			id: spec.id, name: spec.name, method: a.method, url: a.url, body: a.body,
			headers: append([]apiHeader(nil), a.headers...), auth: a.authStyle, credRef: a.credRef,
		},
		editField:  a.editField,
		editHeader: a.editHeader,
	}
}

// loadWorkingDraft 按 ID 恢复工作稿到当前编辑字段（无工作稿时回落已保存请求）。
func (a *apiState) loadWorkingDraft(id string) {
	if dr := a.draftsByID[id]; dr != nil {
		a.method, a.url, a.body = dr.spec.method, dr.spec.url, dr.spec.body
		a.headers = append([]apiHeader(nil), dr.spec.headers...)
		a.authStyle, a.credRef = dr.spec.auth, dr.spec.credRef
		a.editField, a.editHeader = dr.editField, dr.editHeader
		return
	}
	a.editField, a.editHeader = "", -1
}

// commitWorkingDraft 显式保存成功：工作稿落为已保存内容并清除。
func (a *apiState) commitWorkingDraft(id string) {
	if a.draftsByID == nil {
		return
	}
	if dr := a.draftsByID[id]; dr != nil {
		if spec := a.activeRequestSpec(); spec != nil && spec.id == id {
			spec.method, spec.url, spec.body = dr.spec.method, dr.spec.url, dr.spec.body
			spec.headers = append([]apiHeader(nil), dr.spec.headers...)
			spec.auth, spec.credRef = dr.spec.auth, dr.spec.credRef
		}
		delete(a.draftsByID, id)
	}
}

// purgeDrafts 清理已删除请求的遗留工作稿（G417）。
func (a *apiState) purgeDrafts() {
	if len(a.draftsByID) == 0 {
		return
	}
	live := map[string]bool{}
	for ci := range a.collections {
		for ri := range a.collections[ci].reqs {
			live[a.collections[ci].reqs[ri].id] = true
		}
	}
	for id := range a.draftsByID {
		if !live[id] {
			delete(a.draftsByID, id)
		}
	}
}

// hasWorkingDraft 报告该请求是否有未保存工作稿（保存按钮/标记可用）。
func (a *apiState) hasWorkingDraft(id string) bool {
	return a.draftsByID != nil && a.draftsByID[id] != nil
}

// draftDirtyID 返回当前编辑字段对应的请求 ID（未选中时为空）。
func (a *apiState) draftDirtyID() string {
	spec := a.activeRequestSpec()
	if spec == nil {
		return ""
	}
	if a.hasWorkingDraft(spec.id) {
		return spec.id
	}
	return ""
}

// applyWorkingDraftToState 把已存工作稿应用到当前编辑（供测试与恢复）。
func (a *apiState) applyWorkingDraftToState(id string) bool {
	dr := a.draftsByID[id]
	if dr == nil {
		return false
	}
	a.method, a.url, a.body = dr.spec.method, dr.spec.url, dr.spec.body
	a.headers = append([]apiHeader(nil), dr.spec.headers...)
	a.authStyle, a.credRef = dr.spec.auth, dr.spec.credRef
	a.editField, a.editHeader = dr.editField, dr.editHeader
	return true
}

// draftOf 返回请求 ID 的工作稿副本（不存在时 nil）。
func (a *apiState) draftOf(id string) *apiRequestSpec {
	if dr := a.draftsByID[id]; dr != nil {
		cp := dr.spec
		return &cp
	}
	return nil
}

// sanitizeDraftKeys 去除工作稿键中的空白包围（G422：裸键/空白键一致性）。
func sanitizeDraftKeys(a *apiState, id string) {
	dr := a.draftsByID[id]
	if dr == nil {
		return
	}
	for i := range dr.spec.headers {
		dr.spec.headers[i].key = strings.TrimSpace(dr.spec.headers[i].key)
	}
}
