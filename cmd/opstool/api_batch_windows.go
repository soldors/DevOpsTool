package main

// api_batch_windows.go · 集合顺序批量执行与取消（可选项，阶段四）。
//
// 逐条顺序执行某个集合（含其子文件夹）内的请求，复用既有发送/断言/审计链路：
//   - 开始：记录待执行请求清单（有序）、游标、取消标志；选中第一条并发送；
//   - 完成：onLiveAPIResult 终态后，若属于批处理则推进到下一请求；
//   - 取消：翻取消标志并中止当前发送；不再推进；
//   - 单条失败不中断（继续下一条），汇总通过/失败计数。

import (
	"errors"
	"opstool/internal/core/apicfg"
	"sort"
	"strings"
	"time"
)

// apiBatchState 是一次集合顺序执行的状态。
type apiBatchState struct {
	report    apiRunReport
	failed    map[string]bool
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
	collID       string
	reqID        string
	name         string
	dependencies []string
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
		rootCollID = a.selectedAPICollectionID()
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
	ordered, e := a.orderAPIFlow(items)
	if e != nil {
		d.setToast(e.Error())
		return
	}
	items = ordered
	a.inputEdit = apiInputEdit{}
	a.batch = apiBatchState{failed: map[string]bool{}, active: true, order: items, envID: a.activeEnvironmentID(), scopeID: rootCollID,
		label: a.collectionNameByID(rootCollID)}
	a.batch.report = apiRunReport{start: time.Now(), label: a.batch.label}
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
		if b.failed == nil {
			b.failed = map[string]bool{}
		}
		blocked := false
		for _, dep := range item.dependencies {
			if b.failed[dep] {
				blocked = true
				break
			}
		}
		if blocked {
			b.record("跳过", "依赖未成功", nil)
			b.failed[item.reqID] = true
			b.failCount++
			b.cursor++
			continue
		}
		if a.findCollectionIndex(item.collID) >= 0 && a.findRequestIndex(item.collID, item.reqID) >= 0 {
			d.selectAPIRequest(item.collID, item.reqID)
			if a.activeCollectionID() == item.collID && a.activeRequestID() == item.reqID {
				d.sendAPI()
				if a.pending {
					return
				}
			}
		}
		b.record("失败", "请求不可用或校验未通过", nil)
		// 删除或同步校验失败时没有异步终态，直接推进，避免递归。
		b.failed[item.reqID] = true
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
		a.batch.record("成功", "", a.response)
		a.batch.okCount++
	} else {
		a.batch.record("失败", "", a.response)
		if a.batch.failed != nil && a.batch.cursor < len(a.batch.order) {
			a.batch.failed[a.batch.order[a.batch.cursor].reqID] = true
		}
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
	b := &a.batch
	first := b.cursor
	for b.cursor < len(b.order) {
		status := "未执行"
		if b.cursor == first && reason == "请求已切换，批量停止" {
			status = "中断"
		}
		if b.cancel && b.cursor == first {
			status = "取消"
		}
		b.record(status, reason, nil)
		b.cursor++
	}
	b.report.end = time.Now()
	b.report.reason = reason
	a.lastReport = b.report
	a.batch = apiBatchState{}
	d.setToast(reason + " · " + a.lastReport.summary() + "（联调 → 批量报告）")
	d.invalidate()
}

// collectionNameByID 返回集合显示名（不存在返回空）。
func (a *apiState) collectionNameByID(id string) string {
	if i := a.findCollectionIndex(id); i >= 0 {
		return a.collections[i].name
	}
	return ""
}

// 保持原有无依赖请求的顺序。只在相同环境、目标和路由内连接生产者与消费者。
func (a *apiState) orderAPIFlow(items []apiBatchItem) ([]apiBatchItem, error) {
	type key struct {
		scope apiSessionKey
		name  string
	}
	producers := map[key]int{}
	readers := make([][]key, len(items))
	env := a.flowEnvironment()
	for i, it := range items {
		ci, ri := a.findCollectionIndex(it.collID), a.findRequestIndex(it.collID, it.reqID)
		if ci < 0 || ri < 0 {
			continue
		}
		spec := a.collections[ci].reqs[ri]
		if dr := a.draftsByID[it.reqID]; dr != nil {
			spec = dr.spec
		}
		if it.reqID == a.activeRequestID() {
			spec.flow = a.flow
			spec.url = a.url
			spec.body = a.body
			spec.headers = a.headers
			spec.sshRoute = a.sshRoute
		}
		scope, _, err := apiFlowURL(apiSendSnapshot{url: spec.url, envID: a.activeEnvironmentID(), sshRoute: spec.sshRoute}, env)
		if err != nil && spec.flow != (apiFlow{}) {
			return nil, err
		}
		rules, e := apiRules(spec.flow.Extract)
		if e != nil {
			return nil, e
		}
		for name := range rules {
			k := key{scope, name}
			if _, dup := producers[k]; dup {
				return nil, errors.New("批量中有重复提取变量：" + name)
			}
			producers[k] = i
		}
		text := spec.url + "\n" + spec.body
		for _, h := range spec.headers {
			if h.disabled {
				continue
			}
			text += "\n" + h.value
		}
		refs := apicfg.MissingVars(text, nil)
		if spec.flow.Bearer != "" {
			refs = append(refs, spec.flow.Bearer)
		}
		for _, name := range refs {
			readers[i] = append(readers[i], key{scope, name})
		}
	}
	var out []apiBatchItem
	states := make([]byte, len(items))
	var visit func(int) error
	visit = func(i int) error {
		if states[i] == 1 {
			return errors.New("接口变量存在循环依赖，已停止批量执行")
		}
		if states[i] == 2 {
			return nil
		}
		states[i] = 1
		item := items[i]
		for _, k := range readers[i] {
			if j, ok := producers[k]; ok {
				if err := visit(j); err != nil {
					return err
				}
				item.dependencies = append(item.dependencies, items[j].reqID)
			}
		}
		states[i] = 2
		out = append(out, item)
		return nil
	}
	for i := range items {
		if e := visit(i); e != nil {
			return nil, e
		}
	}
	return out, nil
}
func (a *apiState) flowEnvironment() *apicfg.Environment {
	env := &apicfg.Environment{}
	if e := a.activeEnvironment(); e != nil {
		for _, v := range e.vars {
			if !v.secret {
				env.Variables = append(env.Variables, apicfg.Variable{Key: strings.TrimSpace(v.key), Value: v.value})
			}
		}
	}
	return env
}
