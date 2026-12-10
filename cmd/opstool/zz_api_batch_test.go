package main

// zz_api_batch_test.go · 可选项：集合顺序批量执行与取消（模型 + 队列推进）。

import "testing"

func apiBatchWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{
		{id: "c1", name: "集合A", reqs: []apiRequestSpec{
			{id: "r1", name: "a", method: "GET", url: "http://h/1"},
			{id: "r2", name: "b", method: "GET", url: "http://h/2"},
		}},
		{id: "f1", name: "子文件夹", parentID: "c1", reqs: []apiRequestSpec{
			{id: "r3", name: "c", method: "GET", url: "http://h/3"},
		}},
	}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	return d
}

func TestAPIBatchCollectIncludesSubfolders(t *testing.T) {
	d := apiBatchWindow(t)
	items := d.app.api.collectAPIBatch("c1")
	if len(items) != 3 {
		t.Fatalf("batch items=%d want 3 (incl subfolder)", len(items))
	}
	ids := map[string]bool{}
	for _, it := range items {
		ids[it.reqID] = true
	}
	if !ids["r1"] || !ids["r2"] || !ids["r3"] {
		t.Fatalf("missing requests: %+v", items)
	}
}

func TestAPIBatchRunAdvancesAndFinishes(t *testing.T) {
	d := apiBatchWindow(t)
	a := &d.app.api
	// 直接构建批处理状态（不经过 sendAPI，避免依赖网络 mock）。
	a.batch = apiBatchState{active: true, order: a.collectAPIBatch("c1"), scopeID: "c1", label: "集合A"}
	// 将游标推进到最后一条并计成功/失败，模拟逐条终态。
	a.batch.cursor = len(a.batch.order) - 1
	d.onAPIBatchResult(true) // 最后一条成功
	if a.batch.active {
		t.Fatalf("batch should finish after last item: %+v", a.batch)
	}
}

func TestAPIBatchCancelStops(t *testing.T) {
	d := apiBatchWindow(t)
	a := &d.app.api
	a.batch = apiBatchState{active: true, order: a.collectAPIBatch("c1"), scopeID: "c1", label: "集合A"}
	a.pending = false
	d.cancelAPIBatch()
	if a.batch.active {
		t.Fatal("cancel should end batch")
	}
}

func TestAPIBatchEmptyCollection(t *testing.T) {
	d := apiBatchWindow(t)
	d.app.api.collections = append(d.app.api.collections, apiCollection{id: "empty", name: "空集合"})
	d.startAPIBatch("empty")
	if d.app.api.batch.active {
		t.Fatal("empty collection must not start a batch")
	}
}
