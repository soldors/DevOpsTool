package main

// zz_api_folder_ui_test.go · 阶段二·2：树层级扁平化、请求在根/文件夹间移动、循环阻止。

import "testing"

func apiFolderWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{
		{id: "root", name: "集合A", reqs: []apiRequestSpec{{id: "r0", name: "根请求", method: "GET"}}},
		{id: "f1", name: "文件夹1", parentID: "root"},
		{id: "f2", name: "子文件夹", parentID: "f1", reqs: []apiRequestSpec{{id: "r1", name: "子请求", method: "POST"}}},
	}
	d.app.api.expandedCollections = map[string]bool{"root": true, "f1": true, "f2": true}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	return d
}

func TestAPITreeNodesHierarchy(t *testing.T) {
	d := apiFolderWindow(t)
	nodes := d.app.api.apiTreeNodes()
	// 期望顺序：集合A(depth0) → 根请求(depth1) → 文件夹1(depth1) → 子文件夹(depth2) → 子请求(depth3)
	type row struct {
		name  string
		depth int
		isReq bool
	}
	var got []row
	for _, n := range nodes {
		if n.reqIdx >= 0 {
			got = append(got, row{n.reqName, n.depth, true})
		} else {
			got = append(got, row{n.name, n.depth, false})
		}
	}
	want := []row{{"集合A", 0, false}, {"根请求", 1, true}, {"文件夹1", 1, false}, {"子文件夹", 2, false}, {"子请求", 3, true}}
	if len(got) != len(want) {
		t.Fatalf("nodes=%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("node %d=%+v want %+v", i, got[i], want[i])
		}
	}
}

func TestAPITreeCollapsedHidesChildren(t *testing.T) {
	d := apiFolderWindow(t)
	d.app.api.expandedCollections = map[string]bool{"root": false}
	nodes := d.app.api.apiTreeNodes()
	// 折叠 root 后只剩集合A一行
	if len(nodes) != 1 || nodes[0].name != "集合A" {
		t.Fatalf("collapsed nodes=%+v", nodes)
	}
}

func TestAPIMoveRequestRootToFolder(t *testing.T) {
	d := apiFolderWindow(t)
	// 把根请求 r0 移到子文件夹 f2
	if !d.moveAPIRequest("root", "r0", "f2") {
		t.Fatal("move request to folder failed")
	}
	if ri := d.app.api.findRequestIndex("f2", "r0"); ri < 0 {
		t.Fatal("request not in folder f2")
	}
	if ri := d.app.api.findRequestIndex("root", "r0"); ri >= 0 {
		t.Fatal("request still in root")
	}
}

func TestAPIMoveFolderCycleBlocked(t *testing.T) {
	d := apiFolderWindow(t)
	// 把 f1 移到它的子文件夹 f2 下 → 阻止
	if d.moveAPIFolder("f1", "f2") {
		t.Fatal("cycle move must be blocked")
	}
	// 合法：f2 移到顶层
	if !d.moveAPIFolder("f2", "") {
		t.Fatal("legal move failed")
	}
	if d.app.api.collections[d.app.api.findCollectionIndex("f2")].parentID != "" {
		t.Fatal("f2 not moved to root")
	}
}

func TestAPIFolderImpactAndDelete(t *testing.T) {
	d := apiFolderWindow(t)
	subs, reqs := d.app.api.folderImpactUI("root")
	if subs != 2 || reqs != 2 {
		t.Fatalf("impact subs=%d reqs=%d want 2/2", subs, reqs)
	}
	// 有请求 → 删整树被拒
	if d.deleteAPIFolderTree("root") {
		t.Fatal("delete tree with requests must be blocked")
	}
}
