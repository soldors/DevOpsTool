package main

import "testing"

func TestV14ExplorerStateInitializesMapsIndependently(t *testing.T) {
	d, _ := v4TestSession()
	d.emptyExplorer = &session{id: -1, view: defaultView()}
	d.emptyExplorer.explorer.nodes = map[string]*explorerNode{}
	e := d.emptyExplorer.explorerState()
	if e.pending == nil {
		t.Fatal("已有 nodes 时 pending 未初始化（空态建连会 panic）")
	}
}
