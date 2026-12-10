package apicfg

// hierarchy_test.go · 子文件夹层级、循环归属、级联删除（阶段二·2）。

import (
	"path/filepath"
	"testing"
)

func newHierStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "api.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestFolderHierarchyPersist(t *testing.T) {
	s, path := newHierStore(t)
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.SaveCollection(Collection{ID: "root", Name: "集合"}))
	must(s.SaveCollection(Collection{ID: "f1", Name: "文件夹1", ParentID: "root"}))
	must(s.SaveCollection(Collection{ID: "f2", Name: "子文件夹", ParentID: "f1"}))
	must(s.SaveRequest(Request{ID: "r1", CollectionID: "f2", Name: "请求", Method: MethodGet, URL: "http://h/x"}))

	s2, _ := Open(path)
	colls := s2.ListCollections()
	parent := map[string]string{}
	for _, c := range colls {
		parent[c.ID] = c.ParentID
	}
	if parent["f1"] != "root" || parent["f2"] != "f1" {
		t.Fatalf("parent restored wrong: %+v", parent)
	}
	if reqs := s2.ListRequests("f2"); len(reqs) != 1 {
		t.Fatalf("request归属 not restored: %d", len(reqs))
	}
}

func TestFolderCycleRejected(t *testing.T) {
	s, _ := newHierStore(t)
	_ = s.SaveCollection(Collection{ID: "root", Name: "集合"})
	_ = s.SaveCollection(Collection{ID: "f1", Name: "f1", ParentID: "root"})
	_ = s.SaveCollection(Collection{ID: "f2", Name: "f2", ParentID: "f1"})
	// 把 f1 移到它的后代 f2 下 → 拒绝
	if err := s.MoveFolder("f1", "f2"); err == nil {
		t.Fatal("cycle move must be rejected")
	}
	// 移到自身 → 拒绝
	if err := s.MoveFolder("f1", "f1"); err == nil {
		t.Fatal("move to self must be rejected")
	}
	// 合法移动：f2 移到顶层
	if err := s.MoveFolder("f2", ""); err != nil {
		t.Fatalf("legal move failed: %v", err)
	}
}

func TestFolderDeleteCascadeRules(t *testing.T) {
	s, _ := newHierStore(t)
	_ = s.SaveCollection(Collection{ID: "root", Name: "集合"})
	_ = s.SaveCollection(Collection{ID: "f1", Name: "f1", ParentID: "root"})
	_ = s.SaveCollection(Collection{ID: "f2", Name: "f2", ParentID: "f1"})
	_ = s.SaveRequest(Request{ID: "r1", CollectionID: "f1", Name: "r", Method: MethodGet, URL: "http://h/x"})
	subs, reqs := s.FolderImpact("root")
	if subs != 2 || reqs != 1 {
		t.Fatalf("impact subs=%d reqs=%d want 2/1", subs, reqs)
	}
	// 含请求 → 删除整树被拒
	if err := s.DeleteCollectionTree("root"); err == nil {
		t.Fatal("delete tree with requests must be rejected")
	}
	// 删请求后可删整树
	if err := s.DeleteRequest("r1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCollectionTree("root"); err != nil {
		t.Fatalf("delete empty tree failed: %v", err)
	}
	if len(s.ListCollections()) != 0 {
		t.Fatalf("tree not deleted: %d", len(s.ListCollections()))
	}
}
