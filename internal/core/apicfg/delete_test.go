package apicfg

import (
	"path/filepath"
	"testing"
)

func TestDeleteScopedRequests(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Collection{{ID: "a", Name: "A"}, {ID: "b", Name: "B", ParentID: "a"}} {
		if err := s.SaveCollection(c); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveRequest(Request{ID: "r" + c.ID, Name: "test", CollectionID: c.ID, Method: "GET", URL: "https://example.test"}); err != nil {
			t.Fatal(err)
		}
	}
	if s.DeleteRequestIfPresent("a", "rb") == nil || s.DeleteCollectionWithRequests("a", map[string]bool{"draft": true}) == nil {
		t.Fatal("accepted stale selection")
	}
	if err := s.DeleteCollectionWithRequests("a", map[string]bool{"draft": true, "ra": true, "rb": true}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cs := reopened.ListCollections()
	if len(cs) != 1 || cs[0].ID != "b" || cs[0].ParentID != "" {
		t.Fatalf("unexpected surviving collections: %+v", cs)
	}
	if _, ok := reopened.GetRequest("ra"); ok {
		t.Fatal("deleted request survived restart")
	}
	if _, ok := reopened.GetRequest("rb"); !ok {
		t.Fatal("unrelated request lost")
	}
}
