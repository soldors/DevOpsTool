package main

import (
	"opstool/internal/core/apicfg"
	"testing"
)

func TestAPIStartupMissingParent(t *testing.T) {
	d, b, _ := newLiveSendWindow(t)
	for _, c := range []apicfg.Collection{{ID: "folder", Name: "A", ParentID: "gone"}, {ID: "empty", Name: "B"}} {
		if err := b.store.SaveCollection(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.store.SaveRequest(apicfg.Request{ID: "saved", Name: "saved", CollectionID: "folder", Method: "GET", URL: "https://example.test/old"}); err != nil {
		t.Fatal(err)
	}
	a := &d.app.api
	b.loadIntoUI(a)
	if !a.showAPIWelcome() || a.url != "" || a.activeTabIndex != -1 || a.activeReq != -1 {
		t.Fatal("unexpected editor restored")
	}
	if len(a.apiChildCollections("")) != 2 {
		t.Fatal("folder missing")
	}
	d.dispatch(act("api-coll", "", a.findCollectionIndex("empty")))
	if !a.showAPIWelcome() {
		t.Fatal("opened an empty collection as request")
	}
	d.toggleAPICollection("folder")
	found := false
	for _, node := range a.apiTreeNodes() {
		if node.reqID == "saved" {
			found = true
		}
	}
	if !found {
		t.Fatal("saved request inaccessible")
	}
	d.selectAPIRequestOnly("folder", "saved")
	d.selectAPIRequest("folder", "saved")
	if len(a.openTabs) != 1 || a.url != "https://example.test/old" {
		t.Fatal("double click did not open a tab")
	}
	a.url = "https://example.test/edited"
	resp := &apiResponse{code: 200}
	a.response = resp
	d.dispatch(act("api-coll", "", a.findCollectionIndex("empty")))
	d.toggleAPICollection("folder")
	if a.activeRequestID() != "saved" || a.response != resp || a.url != "https://example.test/edited" || a.selectedAPICollectionID() != "empty" {
		t.Fatal("sidebar replaced the active editor")
	}
	d.addAPIRequest()
	if a.activeCollectionID() != "empty" || a.url != "" {
		t.Fatal("new request not in selected collection")
	}
	d.activateAPITab(0)
	if a.url != "https://example.test/edited" {
		t.Fatal("lost draft")
	}
	for _, c := range b.store.ListCollections() {
		if c.ID == "folder" && c.ParentID != "gone" {
			t.Fatal("startup rewrote config")
		}
	}
}

func TestAPIStartupDeleteParent(t *testing.T) {
	d, b, _ := newLiveSendWindow(t)
	for _, c := range []apicfg.Collection{{ID: "parent", Name: "parent"}, {ID: "child", Name: "child", ParentID: "parent"}} {
		if err := b.store.SaveCollection(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.store.SaveRequest(apicfg.Request{ID: "saved", Name: "saved", CollectionID: "child", Method: "GET", URL: "https://example.test"}); err != nil {
		t.Fatal(err)
	}
	b.loadIntoUI(&d.app.api)
	if !d.deleteAPICollectionNode("parent") {
		t.Fatal("delete failed")
	}
	if len(d.app.api.apiChildCollections("")) != 1 {
		t.Fatal("lost child in UI")
	}
	if err := b.store.Reload(); err != nil {
		t.Fatal(err)
	}
	cs := b.store.ListCollections()
	if len(cs) != 1 || cs[0].ParentID != "" || len(b.store.ListRequests("child")) != 1 {
		t.Fatal("lost child after reload")
	}
}
