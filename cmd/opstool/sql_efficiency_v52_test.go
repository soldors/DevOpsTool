package main

import (
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core/sqltext"
	"opstool/internal/sqlstore"
)

func TestToggleSQLCommentsSingleAndMultiLine(t *testing.T) {
	in := "  SELECT 1;\n  SELECT 2;\n\n  SELECT 3;"
	got, start, end := ToggleSQLComments(in, 0, len(in))
	want := "  -- SELECT 1;\n  -- SELECT 2;\n\n  -- SELECT 3;"
	if got != want || start != 0 || end != len(want) {
		t.Fatalf("add comments got=%q span=%d/%d", got, start, end)
	}
	back, _, _ := ToggleSQLComments(got, start, end)
	if back != in {
		t.Fatalf("remove comments got=%q want=%q", back, in)
	}
}

func TestToggleSQLCommentsLineSelectionAndTab(t *testing.T) {
	in := "\tSELECT 1;\n\tSELECT 2;"
	got, _, _ := ToggleSQLComments(in, 0, 0)
	if got != "\t-- SELECT 1;\n\tSELECT 2;" {
		t.Fatalf("cursor line only=%q", got)
	}
	got, _, _ = ToggleSQLComments("\tSELECT 1;\n\tSELECT 2;", 0, len("\tSELECT 1;\n\tSELECT 2;"))
	if got != "\t-- SELECT 1;\n\t-- SELECT 2;" {
		t.Fatalf("tab indent=%q", got)
	}
	// 选区终点正好在下一行行首时，不包含下一行。
	got, _, _ = ToggleSQLComments("a\nb\n", 0, 2)
	if got != "-- a\nb\n" {
		t.Fatalf("next-line boundary=%q", got)
	}
}

func TestToggleSQLCommentsAllBlankUnchanged(t *testing.T) {
	in := "  \n\t\n"
	got, start, end := ToggleSQLComments(in, 0, len(in))
	if got != in || start != 0 || end != len(in) {
		t.Fatalf("blank changed: %q %d/%d", got, start, end)
	}
}

func TestCycleSQLTextCase(t *testing.T) {
	if got := CycleSQLTextCase("BIZ_VISIT_INFO"); got != "biz_visit_info" {
		t.Fatalf("upper->lower=%q", got)
	}
	if got := CycleSQLTextCase("biz_visit_info"); got != "Biz_Visit_Info" {
		t.Fatalf("lower->title=%q", got)
	}
	if got := CycleSQLTextCase("Biz_Visit_Info"); got != "BIZ_VISIT_INFO" {
		t.Fatalf("title->upper=%q", got)
	}
	if got := CycleSQLTextCase("门诊挂号"); got != "门诊挂号" {
		t.Fatalf("Chinese changed=%q", got)
	}
	if got := CycleSQLTextCase("biz_visit_info_2"); got != "Biz_Visit_Info_2" {
		t.Fatalf("digits title=%q", got)
	}
}

func TestExpandSnippetSQLCursorMarker(t *testing.T) {
	got, cursor := expandSnippetSQL("SELECT TOP 100 * FROM $CURSOR")
	if got != "SELECT TOP 100 * FROM " || cursor != len(got) {
		t.Fatalf("expand=%q cursor=%d", got, cursor)
	}
	got, cursor = expandSnippetSQL("SELECT $0, 1")
	if got != "SELECT , 1" || cursor != len("SELECT ") {
		t.Fatalf("expand zero=%q cursor=%d", got, cursor)
	}
}

func TestSnippetCompletionItemsAndFavoriteTriggerRoundTrip(t *testing.T) {
	store := sqlstore.OpenFavorites(filepath.Join(t.TempDir(), "favorites.json"))
	t.Cleanup(func() { _ = store.Remove("snippet-v100") })
	if err := store.Upsert(sqlstore.FavoriteItem{
		ID: "snippet-v100", Kind: sqlstore.FavoriteKindSnippet, Title: "查询前 100 行",
		Dialect: "mssql", Trigger: " v100 ", SQL: "SELECT TOP 100 * FROM $CURSOR",
	}); err != nil {
		t.Fatal(err)
	}
	items := store.Items()
	if len(items) != 1 || items[0].Trigger != "v100" {
		t.Fatalf("trigger did not persist/trim: %+v", items)
	}
	candidates := snippetCompletionItems(store, "mssql", "v10")
	if len(candidates) != 1 || candidates[0].Kind != "snippet" || candidates[0].Name != "v100" {
		t.Fatalf("snippet candidates=%+v", candidates)
	}
	if candidates := snippetCompletionItems(store, "postgres", "v10"); len(candidates) != 0 {
		t.Fatalf("dialect mismatch leaked candidates: %+v", candidates)
	}
	if label := sqlCompletionLabel(candidates[0]); !strings.Contains(label, "[片段]") || !strings.Contains(label, "v100") {
		t.Fatalf("snippet label=%q", label)
	}
}

func TestSeedDefaultSnippetTriggers(t *testing.T) {
	dir := t.TempDir()
	store, err := sqlstore.OpenShortcuts(filepath.Join(dir, "sql_shortcuts.json"), filepath.Join(dir, "favorites.json"), defaultSQLShortcuts())
	if err != nil {
		t.Fatal(err)
	}
	triggers := map[string]bool{}
	for _, item := range store.Items() {
		triggers[item.Trigger] = true
	}
	for _, want := range []string{"top100", "cnt", "grp"} {
		if !triggers[want] {
			t.Fatalf("missing seed trigger %q: %v", want, triggers)
		}
	}
}

func TestToggleCommentsAndCaseOnScintillaOneUndo(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	text := "  SELECT 1;\n  SELECT 2;"
	pane.SetText(text)
	pane.SetSelection(0, len(text))
	if !d.toggleCurrentSQLComments() {
		t.Fatal("toggle comment returned false")
	}
	want := "  -- SELECT 1;\n  -- SELECT 2;"
	if got := pane.GetText(); got != want {
		t.Fatalf("toggle text=%q", got)
	}
	if s.text != want {
		t.Fatalf("session text not synced: %q", s.text)
	}
	pane.Undo()
	if got := pane.GetText(); got != text {
		t.Fatalf("single undo did not restore: %q", got)
	}
	pane.SetText("biz_visit_info")
	pane.SetSelection(0, len("biz_visit_info"))
	if !d.cycleCurrentSQLCase() || pane.GetText() != "Biz_Visit_Info" {
		t.Fatalf("case cycle=%q", pane.GetText())
	}
	if start, end := pane.Selection(); start != 0 || end != len("Biz_Visit_Info") {
		t.Fatalf("case selection=%d/%d", start, end)
	}
}

func TestFormatUppercasesKeywordsButKeepsRelationCase(t *testing.T) {
	got, err := sqltext.FormatSQLRange("select * from biz_visit_info", 0, len("select * from biz_visit_info"), sqltext.FormatSQLServer)
	if err != nil {
		t.Fatal(err)
	}
	if got != "SELECT *\nFROM biz_visit_info" {
		t.Fatalf("format=%q", got)
	}
}

func TestSnippetTriggerExpandsAndPlacesCursor(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	d.shortcutStore = sqlstore.OpenFavorites("")
	if err := d.shortcutStore.Upsert(sqlstore.FavoriteItem{
		ID: "snippet-v100", Kind: sqlstore.FavoriteKindSnippet, Title: "查询前 100 行",
		Dialect: "any", Trigger: "v100", SQL: "SELECT TOP 100 * FROM $CURSOR",
	}); err != nil {
		t.Fatal(err)
	}
	pane.SetText("v10")
	pane.SetCaret(3)
	d.updateSQLCompletion(s, pane, true)
	if d.sqlCompletion.view == nil {
		t.Fatal("completion view missing")
	}
	label := ""
	for _, candidate := range d.sqlCompletion.view.labels {
		if strings.Contains(candidate, "[片段]") && strings.Contains(candidate, "v100") {
			label = candidate
			break
		}
	}
	if label == "" {
		t.Fatalf("snippet candidate missing: %+v", d.sqlCompletion.view.labels)
	}
	d.acceptSQLCompletion(d.sqlCompletion.view, label)
	want := "SELECT TOP 100 * FROM "
	if got := pane.GetText(); got != want {
		t.Fatalf("expanded=%q want=%q", got, want)
	}
	if _, caret := pane.SelectionEndpoints(); caret != len(want) {
		t.Fatalf("cursor=%d want=%d", caret, len(want))
	}
	pane.Undo()
	if got := pane.GetText(); got != "v10" {
		t.Fatalf("single undo did not revert snippet: %q", got)
	}
}

func TestOpenHistorySearchFocusesHistoryTab(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s.explorer.tab = v4TabObjects
	d.app.filterHistory = "needle"
	d.openHistorySearch()
	if s.explorer.tab != v4TabHistory {
		t.Fatal("history tab not selected")
	}
	if d.app.sidebarFilter != "needle" || d.focusAfterPaint.kind != "explorer-search" {
		t.Fatalf("history focus state: filter=%q action=%+v", d.app.sidebarFilter, d.focusAfterPaint)
	}
}
