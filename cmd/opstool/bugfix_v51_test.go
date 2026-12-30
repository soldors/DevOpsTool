package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

func TestSnippetTextForSaveUsesLiveScintillaBuffer(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	pane.SetText("SELECT *\nFROM biz_visit_info;")
	s.text = "SELECT * FROM old_table;"
	if got := d.snippetTextForSave(s); got != "SELECT *\nFROM biz_visit_info;" {
		t.Fatalf("snippet text=%q", got)
	}
	pane.SetSelection(0, len("SELECT *"))
	if got := d.snippetTextForSave(s); got != "SELECT *" {
		t.Fatalf("selected snippet text=%q", got)
	}
}

func TestFindCaseToggleUpdatesMatches(t *testing.T) {
	d, _, pane := completionTestWindow(t)
	pane.SetText("SELECT select")
	pane.SetCaret(0)
	d.sqlFindOpen()
	d.sqlFindAppend("select")
	if len(d.find.matches) != 2 || d.sqlFindCount() == "0/0" {
		t.Fatalf("case-insensitive matches=%d count=%q", len(d.find.matches), d.sqlFindCount())
	}
	d.sqlFindToggleCase()
	if len(d.find.matches) != 1 {
		t.Fatalf("case-sensitive matches=%d", len(d.find.matches))
	}
	d.sqlFindClose()
}

func TestCompletionRelationMetadataOpensTablePopup(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "completion", Name: "fixture", Environment: core.EnvTesting,
		Driver: core.DriverMSSQL, Host: "localhost", Port: 1433, Database: "IcsHis6", CredentialRef: "fixture",
		ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	dispatcher := core.NewDispatcher()
	results := make(chan core.Event, 4)
	defer dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventBrowse && core.BrowseState(ev.State).Terminal() {
			results <- ev
		}
	})()
	reader := completionRelationReader{}
	catalog := browse.NewService(dispatcher, v7CatalogCredentials{})
	catalog.RegisterReader(core.DriverMSSQL, reader)
	t.Cleanup(func() {
		d.dismissSQLCompletion()
		catalog.Close()
	})
	d.live = &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}
	s.assetID, s.queryDatabase = "completion", "IcsHis6"
	pane.SetText("SELECT * from biz")
	pane.SetCaret(len("SELECT * from biz"))
	d.updateSQLCompletion(s, pane, true)
	select {
	case event := <-results:
		d.onLiveBrowse(event)
	case <-time.After(3 * time.Second):
		t.Fatal("relation metadata did not return")
	}
	if !d.completionPopup.open || d.sqlCompletion.view == nil {
		t.Fatal("FROM table completion popup did not open")
	}
	joined := strings.Join(d.sqlCompletion.view.labels, "\n")
	if !strings.Contains(joined, "biz_visit_info") {
		t.Fatalf("table candidate missing: %q", joined)
	}
}

type completionRelationReader struct{}

func (completionRelationReader) Complete(_ context.Context, _ core.Target, _ core.Secrets,
	req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	if req.List != browse.CompletionRelations && req.List != browse.CompletionColumns {
		return nil, nil
	}
	if req.List == browse.CompletionColumns {
		return []sqltext.CompletionItem{{Name: "visit_no", Kind: sqltext.CompletionColumn, Detail: "varchar"}}, nil
	}
	return []sqltext.CompletionItem{{Name: "biz_visit_info", Kind: sqltext.CompletionTable, Detail: "dbo"}}, nil
}

func (completionRelationReader) Databases(context.Context, core.Target, core.Secrets, core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}
func (completionRelationReader) Schemas(context.Context, core.Target, core.Secrets, string, core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}
func (completionRelationReader) Relations(context.Context, core.Target, core.Secrets, string, string, core.Paging) ([]core.RelationInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}
func (completionRelationReader) Columns(context.Context, core.Target, core.Secrets, string, string, string, core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func TestToColorRefDropsAlphaAndUsesBGR(t *testing.T) {
	got := toColorRef(0xA1D4A3B2) // AARRGGBB -> RR=D4 GG=A3 BB=B2
	if got != 0x00B2A3D4 {
		t.Fatalf("toColorRef=%#x want 0x00B2A3D4", got)
	}
	if toColorRef(0x112233) != 0x00332211 {
		t.Fatalf("RGB->BGR conversion failed")
	}
}

func TestRunCurrentCollapsesFullSelection(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	d.app.settings = defaultSettings()
	d.app.theme = newTheme(false)
	d.mock = newMockService()
	s.assetID, s.queryDatabase = "orders-prod", "orders"
	text := "SELECT 1;"
	s.text = text
	pane.SetText(text)
	pane.SetSelection(0, len(text))
	d.runCurrent()
	start, end := pane.Selection()
	if start != end || start == 0 || start >= len(text) {
		t.Fatalf("full selection not collapsed after execute: %d/%d", start, end)
	}
}

func TestNormalizeResultLimitTrimsProbeRow(t *testing.T) {
	res := &resultSnapshot{
		rows:      make([]cellRow, 3601),
		truncated: false,
		raw:       &core.ResultSnapshot{Rows: make([]core.Row, 3601), ReadRows: 3601},
	}
	for i := range res.rows {
		res.rows[i] = cellRow{"0": "x"}
	}
	normalizeResultLimit(res, 3600)
	if len(res.rows) != 3600 || len(res.raw.Rows) != 3600 || res.eivedRows != 3600 || !res.truncated {
		t.Fatalf("trim failed rows=%d raw=%d eived=%d truncated=%v", len(res.rows), len(res.raw.Rows), res.eivedRows, res.truncated)
	}
	summary, badge := resultFooterSummary(res.eivedRows, res.truncated, 3600)
	if strings.Contains(summary, "已全部加载") || !strings.Contains(summary, "已加载 3,600 行") {
		t.Fatalf("truncated footer summary=%q", summary)
	}
	if !strings.Contains(badge, "达上限截断") || !strings.Contains(badge, "3,600") {
		t.Fatalf("truncated badge=%q", badge)
	}
}

func TestToastTTLAndErrorDuration(t *testing.T) {
	var a appState
	a.setToast("已格式化 SQL")
	now := time.Now()
	if !a.toastVisible(now.Add(1900 * time.Millisecond)) {
		t.Fatal("normal toast expired before 2s")
	}
	if a.toastVisible(now.Add(2100 * time.Millisecond)) {
		t.Fatal("normal toast stayed longer than 2s")
	}
	a.setToast("执行失败：连接超时")
	if !a.toastVisible(now.Add(3 * time.Second)) {
		t.Fatal("error toast should stay about 3.2s")
	}
	if a.toastVisible(now.Add(3300 * time.Millisecond)) {
		t.Fatal("error toast stayed beyond 3.2s")
	}
	a.clearToast()
	if a.toastVisible(now) {
		t.Fatal("clearToast did not clear")
	}
	var hover appState
	hover.setToast("已格式化 SQL")
	hover.toastHover = true
	if !hover.toastVisible(time.Now().Add(10 * time.Second)) {
		t.Fatal("hovering toast did not pause TTL")
	}
}

func TestSuggestSnippetTitle(t *testing.T) {
	cases := map[string]string{
		"-- 门诊挂号对账\nSELECT * FROM [dbo].[biz_visit_info];": "门诊挂号对账",
		"SELECT * FROM [dbo].[biz_visit_info];":            "biz_visit_info 查询",
		"select * from biz_visit_info b where b.id > 0":    "biz_visit_info 查询",
		"UPDATE [dbo].[orders] SET status = 'x'":           "orders 更新",
		"INSERT INTO dbo.orders(id) VALUES(1)":             "orders 插入",
		"DELETE FROM dbo.orders WHERE id=1":                "orders 删除",
		"VALUES (1), (2)":                                  "VALUES (1), (2)",
	}
	for input, want := range cases {
		if got := suggestSnippetTitle(input); got != want {
			t.Fatalf("suggestSnippetTitle(%q)=%q want %q", input, got, want)
		}
	}
	if got := suggestSnippetTitle("SELECT"); got == "SELECT" {
		t.Fatal("single keyword should not become snippet title")
	}
}

func TestDetectCompletionContextLowercaseFromAndQualifiers(t *testing.T) {
	ctx, ok := detectCompletionContext("SELECT * from biz", len("SELECT * from biz"), sqltext.DialectTSQL)
	if !ok || ctx.Mode != sqltext.CompleteRelation || ctx.Prefix != "biz" {
		t.Fatalf("lowercase from context: ok=%v ctx=%+v", ok, ctx)
	}
	ctx, ok = detectCompletionContext("SELECT * FROM dbo.", len("SELECT * FROM dbo."), sqltext.DialectTSQL)
	if !ok || ctx.Mode != sqltext.CompleteRelation || len(ctx.Qualifiers) != 1 || ctx.Qualifiers[0] != "dbo" {
		t.Fatalf("schema dot context: %+v", ctx)
	}
	ctx, ok = detectCompletionContext("SELECT * FROM biz_visit_info v WHERE v.", len("SELECT * FROM biz_visit_info v WHERE v."), sqltext.DialectTSQL)
	if !ok || ctx.Mode != sqltext.CompleteMember || len(ctx.Qualifiers) != 1 || ctx.Qualifiers[0] != "v" {
		t.Fatalf("alias dot context: %+v", ctx)
	}
	updateCtx, ok := detectCompletionContext("UPDATE orders", len("UPDATE orders"), sqltext.DialectTSQL)
	if !ok || updateCtx.Mode != sqltext.CompleteRelation || updateCtx.Prefix != "orders" {
		t.Fatalf("update relation context: %+v", updateCtx)
	}
	intoCtx, ok := detectCompletionContext("INSERT INTO ord", len("INSERT INTO ord"), sqltext.DialectTSQL)
	if !ok || intoCtx.Mode != sqltext.CompleteRelation {
		t.Fatalf("insert into relation context: %+v", intoCtx)
	}
	target := core.Target{Driver: core.DriverMSSQL, Database: "IcsHis6"}
	reqs := sqlCompletionRequests(ctx, target, false)
	if len(reqs) == 0 {
		t.Fatal("member completion produced no metadata requests")
	}
}

func TestFormatPlanSnapshotShowsStructuredColumns(t *testing.T) {
	snap := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "PhysicalOp"}, {Name: "EstimateRows"}, {Name: "TotalSubtreeCost"}},
		Rows: []core.Row{{
			{Text: "Clustered Index Scan"}, {Text: "3600"}, {Text: "0.42"},
		}},
	}
	text := formatPlanSnapshot(snap)
	if !strings.Contains(text, "算子") || !strings.Contains(text, "Clustered Index Scan") ||
		!strings.Contains(text, "0.42") {
		t.Fatalf("plan text=%q", text)
	}
}

func TestFindMatchesCaseSensitive(t *testing.T) {
	if got := findMatchesCase("SELECT select", "select", true); len(got) != 1 {
		t.Fatalf("case-sensitive matches=%v", got)
	}
	if got := findMatchesCase("SELECT select", "select", false); len(got) != 2 {
		t.Fatalf("case-insensitive matches=%v", got)
	}
}

func TestCompletionExplorerFallback(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s.explorer.nodes = map[string]*explorerNode{
		"t": {id: "t", label: "biz_visit_info", entry: browse.ExplorerEntry{
			Kind: browse.ExplorerTable, Database: "IcsHis6", Schema: "dbo", Name: "biz_visit_info"}},
	}
	ctx := sqltext.CompletionContext{Mode: sqltext.CompleteRelation, Prefix: "biz"}
	items := completionExplorerItems(s, ctx)
	if len(items) != 1 || items[0].Name != "biz_visit_info" {
		t.Fatalf("explorer fallback=%+v", items)
	}
}
