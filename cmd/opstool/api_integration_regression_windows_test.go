package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/audit"
)

func TestCodexPreflightCollectionCreation(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	before := len(d.app.api.collections)
	d.dispatch(act("api-coll-new", "", 0))
	if len(d.app.api.collections) == before {
		t.Fatal("new collection action did not change collections")
	}
}

func TestLiveAPIDraftSaveAndSend(t *testing.T) {
	received := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	dir := t.TempDir()
	open := func() *liveWorkbench {
		t.Helper()
		b, err := openLiveWorkbench(dir, func(core.Event) {})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open()
	d := &nativeWindow{dpi: 96, app: newAppState(), live: b}
	b.api.loadIntoUI(&d.app.api)
	d.dispatch(act("api-coll-new", "", 0))
	selected := d.app.api.activeRequestSpec()
	if selected == nil {
		b.close()
		t.Fatal("new collection did not select a request draft")
	}
	id := selected.id
	d.app.api.url = server.URL + "/smoke?private=fixture"
	d.dispatch(act("api-req-save", "", 0))
	b.close()

	b = open()
	defer b.close()
	saved, ok := b.api.store.GetRequest(id)
	if !ok || saved.URL != server.URL+"/smoke?private=fixture" {
		t.Fatal("request changes were not saved across restart")
	}
	d.live = b
	b.api.loadIntoUI(&d.app.api)
	d.selectAPIRequest(saved.CollectionID, saved.ID)
	d.sendAPI()
	b.api.wg.Wait()
	select {
	case path := <-received:
		if path != "/smoke" {
			t.Fatalf("sent an unexpected request: %q", path)
		}
	default:
		t.Fatal("anonymous request never reached the fixture")
	}
	records, _, err := b.history.ReadAll()
	if err != nil || len(records) != 1 {
		t.Fatalf("expected one audit record: %d, %v", len(records), err)
	}
	rec := records[0]
	if rec.Module != audit.ModuleAPI || rec.Target != "GET "+server.URL || rec.Counts["status"] != http.StatusNoContent {
		t.Fatalf("unexpected API audit summary: %+v", rec)
	}
}

func TestCodexPreflightAPIResponseOwnership(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	a := &d.app.api
	a.collections = []apiCollection{{id: "c", reqs: []apiRequestSpec{
		{id: "a", url: "https://example.test/a"},
		{id: "b", url: "https://example.test/b"},
	}}}
	d.selectAPIRequest("c", "a")
	a.activeSendID, a.pending = 23, true
	a.response = nil
	d.selectAPIRequest("c", "b")
	d.onAPIEvent(apiEvent{reqID: 23, kind: apiEvtDone, resp: &apiResponse{code: 200, body: "A result"}}, 23)
	if a.activeRequestSpec().id == "b" && a.response != nil && a.response.body == "A result" {
		t.Fatal("response from A is displayed while B is selected")
	}
}

func TestCodexPreflightAPIConfigFailureDoesNotDisableSQL(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "api.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := openLiveWorkbench(dir, func(core.Event) {})
	if err != nil {
		t.Fatalf("malformed optional API file prevented startup of SQL workbench: %v", err)
	}
	defer b.close()
}
