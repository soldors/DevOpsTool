package main

import (
	"errors"
	"testing"
)

func TestAPIDeleteTreeLive(t *testing.T) {
	for _, mode := range []string{"draft", "saved", "missing"} {
		t.Run(mode, func(t *testing.T) {
			d, b, _ := newLiveSendWindow(t)
			a := &d.app.api
			b.loadIntoUI(a)
			d.addAPICollection()
			cid, rid := a.activeCollectionID(), a.activeRequestID()
			if mode != "draft" {
				a.url = "https://example.test/item"
				d.saveAPIRequest()
				if _, ok := b.store.GetRequest(rid); !ok {
					t.Fatal("save failed")
				}
				if mode == "missing" {
					if err := b.store.DeleteRequest(rid); err != nil {
						t.Fatal(err)
					}
				}
			}
			a.stashWorkingDraft()
			d.apiCtxColl, d.apiCtxReq = cid, rid
			old := apiTreeConfirmHook
			defer func() { apiTreeConfirmHook = old }()
			apiTreeConfirmHook = func(_ *nativeWindow, _, _ string, ok func()) bool { ok(); return true }
			d.handleAPIContextChoice("delete")
			if len(a.collections[0].reqs) != 0 || len(a.apiTreeNodes()) != 1 || len(a.openTabs) != 0 || a.activeTabIndex != -1 || !a.showAPIWelcome() || a.draftsByID[rid] != nil {
				t.Fatal("stale request after deletion")
			}
			if _, ok := b.store.GetRequest(rid); ok {
				t.Fatal("request still saved")
			}
			d.addAPIRequest()
			if a.activeCollectionID() != cid || a.url != "" || a.activeRequestID() == rid {
				t.Fatal("deleted content restored")
			}
		})
	}
}

func TestAPIDeleteLiveNeighbor(t *testing.T) {
	d, b, _ := newLiveSendWindow(t)
	a := &d.app.api
	b.loadIntoUI(a)
	d.addAPICollection()
	cid, first := a.activeCollectionID(), a.activeRequestID()
	a.url = "https://example.test/first"
	d.saveAPIRequest()
	d.addAPIRequest()
	next := a.activeRequestID()
	a.url = "https://example.test/edited"
	d.selectAPIRequest(cid, first)
	b.store.SetReplaceFileForTest(func(string, string) error { return errors.New("disk full") })
	if d.deleteAPIRequest(cid, first) || d.deleteAPICollectionNode(cid) || len(a.openTabs) != 2 || len(a.collections[0].reqs) != 2 || a.activeRequestID() != first {
		t.Fatal("failed write changed UI")
	}
	if _, ok := b.store.GetRequest(first); !ok {
		t.Fatal("failed write removed saved request")
	}
	b.store.SetReplaceFileForTest(nil)
	if !d.deleteAPIRequest(cid, first) || a.activeRequestID() != next || a.url != "https://example.test/edited" || a.orphanDraft != nil {
		t.Fatal("lost adjacent edit")
	}
	d.saveAPIRequest()
	d.addAPIRequest()
	if !d.deleteAPICollectionNode(cid) || len(a.openTabs) != 0 || len(a.collections) != 0 {
		t.Fatal("mixed collection not removed")
	}
	if _, ok := b.store.GetRequest(next); ok {
		t.Fatal("saved request survived collection removal")
	}
}
