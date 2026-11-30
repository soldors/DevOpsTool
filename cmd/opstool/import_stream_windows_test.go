package main

import (
	"testing"

	"opstool/internal/core/browse"
)

func wizardColumnFixture(t *testing.T) (*nativeWindow, *explorerNode) {
	t.Helper()
	d := &nativeWindow{app: newAppState()}
	s := d.app.currentSession()
	if s == nil {
		t.Skip("no SQL session")
	}
	e := s.explorerState()
	table := &explorerNode{id: "table", children: []string{"table/columns"}}
	group := &explorerNode{id: "table/columns", parent: table.id,
		request: browse.ExplorerRequest{Kind: browse.ExplorerColumn}, children: []string{"table/col-id", "table/col-name"}}
	id := &explorerNode{id: "table/col-id", parent: group.id, entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Name: "id"}}
	name := &explorerNode{id: "table/col-name", parent: group.id, entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Name: "name"}}
	table.entry.Kind = browse.ExplorerTable
	for _, n := range []*explorerNode{table, group, id, name} {
		e.nodes[n.id] = n
	}
	return d, table
}

func TestWizardTableColumnsResolvesGroupedColumns(t *testing.T) {
	d, table := wizardColumnFixture(t)
	got := d.wizardTableColumns(table)
	if len(got) != 2 || got[0] != "id" || got[1] != "name" {
		t.Fatalf("columns=%v want [id name]", got)
	}
}

func TestResetWizardMappingAppendMatchesHeaders(t *testing.T) {
	d, table := wizardColumnFixture(t)
	m := &modalDialog{wizardAppend: true, wizardNode: table, wizardHeaders: []string{"Name", "ID", "Extra"}}
	d.resetWizardMapping(m)
	if len(m.wizardTargets) != 2 || m.wizardTargets[0] != "id" || m.wizardTargets[1] != "name" {
		t.Fatalf("targets=%v", m.wizardTargets)
	}
	if len(m.wizardMap) != 2 || m.wizardMap[0] != 1 || m.wizardMap[1] != 0 {
		t.Fatalf("map=%v", m.wizardMap)
	}
	if len(m.wizardInclude) != 2 || !m.wizardInclude[0] || !m.wizardInclude[1] {
		t.Fatalf("include=%v", m.wizardInclude)
	}
	if len(m.wizardTypes) != 2 || m.wizardTypes[0] != "TEXT" {
		t.Fatalf("types=%v", m.wizardTypes)
	}
}

func TestResetWizardMappingNewTableKeepsHeaderOrder(t *testing.T) {
	d, table := wizardColumnFixture(t)
	m := &modalDialog{wizardAppend: false, wizardNode: table, wizardHeaders: []string{"a", "b"},
		wizardTypes: []string{"BIGINT", "TEXT"}}
	d.resetWizardMapping(m)
	if len(m.wizardTargets) != 2 || m.wizardTargets[0] != "a" || m.wizardMap[0] != 0 || m.wizardMap[1] != 1 {
		t.Fatalf("targets=%v map=%v", m.wizardTargets, m.wizardMap)
	}
	if m.wizardTypes[0] != "BIGINT" {
		t.Fatalf("new table types must not be overwritten: %v", m.wizardTypes)
	}
}

func TestRevealPendingFindSelectsMatchedSourceLine(t *testing.T) {
	d, _, pane := completionTestWindow(t)
	text := "CREATE VIEW v AS\nSELECT 'needle' FROM t;\n"
	pane.SetText(text)
	d.pendingFind, d.pendingFindNode = "needle", "node-1"
	d.revealPendingFind("other")
	if d.pendingFind == "" {
		t.Fatal("pending find must survive a different node")
	}
	d.revealPendingFind("node-1")
	if d.pendingFind != "" || d.pendingFindNode != "" {
		t.Fatal("pending find not cleared after reveal")
	}
	anchor, caret := pane.SelectionEndpoints()
	if anchor > caret {
		anchor, caret = caret, anchor
	}
	if anchor < 0 || caret > len(text) || text[anchor:caret] != "needle" {
		t.Fatalf("selection=%d..%d want needle", anchor, caret)
	}
}
