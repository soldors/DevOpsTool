package main

// zz_api_collection_ops_test.go · 阶段二：集合/请求的改名、移动、删除（含确认）。

import (
	"testing"
)

func apiOpsWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{
		{id: "c1", name: "集合A", reqs: []apiRequestSpec{
			{id: "r1", name: "请求一", method: "GET"},
			{id: "r2", name: "请求二", method: "POST"},
		}},
		{id: "c2", name: "集合B"},
	}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	return d
}

func TestAPIRenameCollectionAndRequest(t *testing.T) {
	d := apiOpsWindow(t)
	if ok := d.renameAPICollection("c1", "新集合名"); !ok {
		t.Fatal("rename collection failed")
	}
	if d.app.api.collections[0].name != "新集合名" {
		t.Fatalf("collection name=%q", d.app.api.collections[0].name)
	}
	// 空名拒绝、不改内存
	if ok := d.renameAPICollection("c1", "  "); ok {
		t.Fatal("empty collection name should be rejected")
	}
	if d.app.api.collections[0].name != "新集合名" {
		t.Fatal("rejected rename must not change memory")
	}
	if ok := d.renameAPIRequest("c1", "r1", "改名请求"); !ok {
		t.Fatal("rename request failed")
	}
	if d.app.api.collections[0].reqs[0].name != "改名请求" {
		t.Fatalf("request name=%q", d.app.api.collections[0].reqs[0].name)
	}
}

func TestAPIMoveRequest(t *testing.T) {
	d := apiOpsWindow(t)
	if ok := d.moveAPIRequest("c1", "r2", "c2"); !ok {
		t.Fatal("move request failed")
	}
	if len(d.app.api.collections[0].reqs) != 1 || len(d.app.api.collections[1].reqs) != 1 {
		t.Fatalf("counts after move: c1=%d c2=%d",
			len(d.app.api.collections[0].reqs), len(d.app.api.collections[1].reqs))
	}
	if d.app.api.collections[1].reqs[0].id != "r2" {
		t.Fatal("moved request not in target")
	}
	// 同名集合移动无效
	if ok := d.moveAPIRequest("c1", "r1", "c1"); ok {
		t.Fatal("same-collection move should be a no-op false")
	}
}

func TestAPIDeleteRequestAndCollection(t *testing.T) {
	d := apiOpsWindow(t)
	if ok := d.deleteAPIRequest("c1", "r1"); !ok {
		t.Fatal("delete request failed")
	}
	if len(d.app.api.collections[0].reqs) != 1 {
		t.Fatal("request not removed")
	}
	// 非空集合不能删
	if ok := d.deleteAPICollection("c1"); ok {
		t.Fatal("non-empty collection must not be deleted")
	}
	// 删除剩余请求后可删集合
	if ok := d.deleteAPIRequest("c1", "r2"); !ok {
		t.Fatal("delete second request failed")
	}
	if ok := d.deleteAPICollection("c1"); !ok {
		t.Fatal("empty collection should delete")
	}
	if len(d.app.api.collections) != 1 || d.app.api.collections[0].id != "c2" {
		t.Fatalf("collections after delete: %+v", d.app.api.collections)
	}
}

func TestAPIContextMenuItemsAndConfirm(t *testing.T) {
	d := apiOpsWindow(t)
	// 集合右键：重命名/删除
	d.apiCtxColl, d.apiCtxReq = "c1", ""
	items := d.apiContextItems()
	// 集合/文件夹右键：新建请求 / 新建子文件夹 / 重命名 / 移动文件夹 / 删除（阶段二·2）
	hasNewFolder, hasRename := false, false
	for _, it := range items {
		if it.kind == "new-folder" {
			hasNewFolder = true
		}
		if it.kind == "rename" {
			hasRename = true
		}
	}
	if !hasNewFolder || !hasRename || len(items) < 4 {
		t.Fatalf("collection ctx items=%+v", items)
	}
	// 请求右键：打开/复制 cURL/重命名/创建副本/移动/删除（含两条分隔线）
	d.apiCtxColl, d.apiCtxReq = "c1", "r1"
	items = d.apiContextItems()
	for _, want := range []string{"open", "curl", "rename", "duplicate", "move", "delete"} {
		has := false
		for _, it := range items {
			if it.kind == want {
				has = true
			}
		}
		if !has {
			t.Fatalf("request ctx 缺 %q：%+v", want, items)
		}
	}
	sep := 0
	for _, it := range items {
		if it.sep {
			sep++
		}
	}
	if sep != 2 {
		t.Fatalf("request ctx 分隔线=%d want 2", sep)
	}
	// 移动目标不含当前集合
	targets := d.apiMoveTargetItems()
	if len(targets) != 1 || targets[0].kind != "target:c2" || targets[0].icon != menuIconFolder {
		t.Fatalf("move targets=%+v", targets)
	}
	// 删除确认走自绘确认（在无窗口环境下 showConfirm 直接返回，不影响内存）
	before := len(d.app.api.collections[0].reqs)
	d.confirmDeleteAPIRequest("c1", "r1")
	if len(d.app.api.collections[0].reqs) != before {
		t.Fatal("confirm must not delete before user accepts")
	}
}
