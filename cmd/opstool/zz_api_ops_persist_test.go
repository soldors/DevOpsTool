package main

// zz_api_ops_persist_test.go · 阶段二：改名/删除在 live（store）模式下持久化，重启后恢复。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestAPIOpsPersistAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	ev := core.NewDispatcher()
	b1, err := openAPILive(dir, ev, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := b1.store.SaveCollection(apicfg.Collection{ID: "c1", Name: "集合A"}); err != nil {
		t.Fatal(err)
	}
	if err := b1.store.SaveCollection(apicfg.Collection{ID: "c2", Name: "集合B"}); err != nil {
		t.Fatal(err)
	}
	if err := b1.store.SaveRequest(apicfg.Request{ID: "r1", CollectionID: "c1", Name: "请求一",
		Method: apicfg.MethodGet, URL: "http://127.0.0.1/x"}); err != nil {
		t.Fatal(err)
	}
	b1.close()

	// 重新打开，经 UI 状态 + live 执行改名/移动/删除并落库。
	b2, err := openAPILive(dir, ev, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := apiUXWindow(t)
	d.app.api = newAPIState()
	d.live = &liveWorkbench{}
	d.live.api = b2
	d.app.api.liveMode = true
	b2.loadIntoUI(&d.app.api)
	if ok := d.renameAPICollection("c1", "改名A"); !ok {
		t.Fatal("rename persist failed")
	}
	if ok := d.moveAPIRequest("c1", "r1", "c2"); !ok {
		t.Fatal("move persist failed")
	}
	b2.close()

	// 第三次打开校验落库结果。
	b3, err := openAPILive(dir, ev, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b3.close()
	colls := b3.store.ListCollections()
	nameByID := map[string]string{}
	for _, c := range colls {
		nameByID[c.ID] = c.Name
	}
	if nameByID["c1"] != "改名A" {
		t.Fatalf("collection rename not persisted: %+v", nameByID)
	}
	if reqs := b3.store.ListRequests("c2"); len(reqs) != 1 || reqs[0].ID != "r1" {
		t.Fatalf("move not persisted: c2 reqs=%+v", reqs)
	}
	if reqs := b3.store.ListRequests("c1"); len(reqs) != 0 {
		t.Fatalf("source still has request: %+v", reqs)
	}
}
