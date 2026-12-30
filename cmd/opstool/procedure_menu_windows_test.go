package main

import (
	"slices"
	"testing"

	"opstool/internal/core/browse"
)

func TestProcedureMenuLeavesAndPinnedOrdering(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	first := &explorerNode{id: "one", asset: s.assetID, entry: browse.ExplorerEntry{OID: 1, Kind: browse.ExplorerProcedure, Database: "db", Schema: "dbo", Name: "one"}}
	second := &explorerNode{id: "two", asset: s.assetID, entry: browse.ExplorerEntry{OID: 2, Kind: browse.ExplorerProcedure, Database: "db", Schema: "dbo", Name: "two"}}
	s.explorer.nodes = map[string]*explorerNode{"one": first, "two": second}
	parent := &explorerNode{children: []string{"one", "two"}}
	d.procedurePrefs = map[string]procedurePreference{procedurePreferenceKey(second): {Pinned: true, Open: "exec"}}
	if got := d.procedureChildren(s, parent); !slices.Equal(got, []string{"two", "one"}) || parent.children[0] != "one" {
		t.Fatalf("pin order: %v, original %v", got, parent.children)
	}
	items := d.explorerMenuItems(s, second)
	leaves := map[string]explorerMenuEntry{}
	for _, item := range items {
		if item.kind != "" {
			leaves[item.kind] = item
		}
		for _, child := range item.children {
			leaves[child.kind] = child
		}
	}
	for _, name := range []string{"proc-debug-node", "routine-history", "proc-diagnostics", "proc-source", "read-definition", "dependencies", "export-definition", "proc-gen-call", "proc-gen-create", "proc-gen-drop", "view-ddl", "proc-rename", "proc-clone", "proc-pin", "proc-open-source", "proc-open-ddl", "proc-open-exec", "drop-procedure", "copy-name", "call-template", "refresh-parent"} {
		item, ok := leaves[name]
		if !ok || item.disabled {
			t.Fatalf("missing or disabled action %q", name)
		}
	}
	if !leaves["proc-open-exec"].checked || leaves["proc-pin"].label != "取消置顶" {
		t.Fatal("menu ignored procedure preference")
	}
}
