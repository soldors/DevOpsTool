package main

// api_batch_windows.go · 集合顺序批量执行与取消（可选项，阶段四）。
//
// 逐条顺序执行某个集合（含其子文件夹）内的请求，复用既有发送/断言/审计链路：
//   - 开始：记录待执行请求清单（有序）、游标、取消标志；选中第一条并发送；
//   - 完成：onLiveAPIResult 终态后，若属于批处理则推进到下一请求；
//   - 取消：翻取消标志并中止当前发送；不再推进；
//   - 单条失败不中断（继续下一条），汇总通过/失败计数。

import (
	"sort"
)

// apiBatchState 是一次集合顺序执行的状态。
type apiBatchState struct {
	active    bool
	cancel    bool
	order     []apiBatchItem // 有序执行队列
	cursor    int
	okCount   int
	failCount int
	envID     string
	scopeID   string // 集合/文件夹 ID（含子文件夹）
	label     string
}

type apiBatchItem struct {
	collID string
	reqID  string
	name   string
}

// collectAPIBatch 按集合（含子文件夹，按名称排序）收集待执行请求。
func (a *apiState) collectAPIBatch(rootCollID string) []apiBatchItem {
	// 该集合及其后代文件夹。
	desc := map[string]bool{rootCollID: true}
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
	var items []apiBatchItem
	for i := range a.collections {
		c := a.collections[i]
		if !desc[c.id] {
			continue
		}
		for _, r := range c.reqs {
			items = append(items, apiBatchItem{collID: c.id, reqID: r.id, name: r.name})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].collID != items[j].collID {
			return items[i].collID < items[j].collID
		}
		return items[i].name < items[j].name
	})
	return items
}

// startAPIBatch 开始对一个集合顺序执行（rootCollID 为空则用当前集合）。
func (d *nativeWindow) startAPIBatch(rootCollID string) {
	a := &d.app.api
	if a.pending || a.batch.active {
		d.setToast("有请求进行中，无法开始批量执行")
		return
	}
	if rootCollID == "" {
		rootCollID = a.activeCollectionID()
	}
	if rootCollID == "" {
		d.setToast("请先选择一个集合")
		return
	}
	items := a.collectAPIBatch(rootCollID)
	if len(items) == 0 {
		d.setToast("该集合内没有请求")
		return
	}
	a.inputEdit = apiInputEdit{}
	a.batch = apiBatchState{active: true, order: items, envID: a.activeEnvironmentID(), scopeID: rootCollID,
		label: a.collectionNameByID(rootCollID)}
	d.setToast("开始顺序执行：" + a.batch.label + "（" + itoa(len(items)) + " 个请求）")
	d.apiBatchRunNext()
}

// apiBatchRunNext 执行队列中的下一条（或结束）。
func (d *nativeWindow) apiBatchRunNext() {
	a := &d.app.api
	for a.batch.active && !a.pending {
		b := &a.batch
		if b.cancel {
			d.finishAPIBatch("已取消")
			return
		}
		if b.cursor >= len(b.order) {
			d.finishAPIBatch("完成")
			return
		}
		if a.activeEnvironmentID() != b.envID {
			d.finishAPIBatch("环境已切换，批量停止")
			return
		}
		item := b.order[b.cursor]
		if a.findCollectionIndex(item.collID) >= 0 && a.findRequestIndex(item.collID, item.reqID) >= 0 {
			d.selectAPIRequest(item.collID, item.reqID)
			if a.activeCollectionID() == item.collID && a.activeRequestID() == item.reqID {
				d.sendAPI()
				if a.pending {
					return
				}
			}
		}
		// 删除或同步校验失败时没有异步终态，直接推进，避免递归。
		b.failCount++
		b.cursor++
	}
}

func apiBatchSuccess(r *apiResponse) bool {
	if r == nil || r.err != "" || r.code < 200 || r.code >= 400 {
		return false
	}
	for _, v := range r.assertResults {
		if !v.Pass {
			return false
		}
	}
	return true
}

// onAPIBatchResult 在一条请求终态后推进队列（由 onLiveAPIResult 调用）。
func (d *nativeWindow) onAPIBatchResult(success bool) {
	a := &d.app.api
	if !a.batch.active {
		return
	}
	if a.batch.cancel {
		d.finishAPIBatch("已取消")
		return
	}
	if success {
		a.batch.okCount++
	} else {
		a.batch.failCount++
	}
	a.batch.cursor++
	d.apiBatchRunNext()
}

// cancelAPIBatch 取消顺序执行：翻标志并中止当前发送。
func (d *nativeWindow) cancelAPIBatch() {
	a := &d.app.api
	if !a.batch.active {
		return
	}
	a.batch.cancel = true
	if a.pending {
		d.cancelAPI()
	}
	// 若当前没有在途请求（等待推进），直接收尾。
	if !a.pending {
		d.finishAPIBatch("已取消")
	}
}

// finishAPIBatch 结束批处理并汇总。
func (d *nativeWindow) finishAPIBatch(reason string) {
	a := &d.app.api
	if !a.batch.active {
		return
	}
	label := a.batch.label
	ok, fail := a.batch.okCount, a.batch.failCount
	a.batch = apiBatchState{}
	d.setToast(reason + "：" + label + " 成功 " + itoa(ok) + "、失败 " + itoa(fail))
	d.invalidate()
}

// collectionNameByID 返回集合显示名（不存在返回空）。
func (a *apiState) collectionNameByID(id string) string {
	if i := a.findCollectionIndex(id); i >= 0 {
		return a.collections[i].name
	}
	return ""
}
