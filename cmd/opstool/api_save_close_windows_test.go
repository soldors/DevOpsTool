package main

import (
	"errors"
	"testing"
)

func TestAPISaveCloseFailureRetainsTab(t *testing.T) {
	d, b, _ := newLiveSendWindow(t)
	a := &d.app.api
	b.loadIntoUI(a)
	d.addAPICollection()
	tab := a.openTabs[0]
	a.url = "https://example.test/"
	a.headers = []apiHeader{{value: "edited"}}
	d.saveAndCloseAPITab(0, tab)
	if len(a.openTabs) != 1 || a.activeRequestID() != tab.reqID || len(a.headers) != 1 || a.headers[0].value != "edited" {
		t.Fatal("invalid header lost edits")
	}
	a.headers[0].key = "X-Example"
	b.store.SetReplaceFileForTest(func(string, string) error { return errors.New("disk full") })
	d.saveAndCloseAPITab(0, tab)
	if len(a.openTabs) != 1 || a.activeRequestID() != tab.reqID {
		t.Fatal("write failure closed tab")
	}
	b.store.SetReplaceFileForTest(nil)
	d.saveAndCloseAPITab(0, tab)
	if _, ok := b.store.GetRequest(tab.reqID); !ok || len(a.openTabs) != 0 {
		t.Fatal("successful retry failed")
	}
}
