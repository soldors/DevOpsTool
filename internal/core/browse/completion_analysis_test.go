package browse

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

func TestAnalyzeCompletionBindsTargetAndDialect(t *testing.T) {
	for _, test := range []struct {
		name    string
		driver  core.Driver
		text    string
		dialect sqltext.Dialect
		prefix  string
		quoted  bool
		bracket bool
	}{
		{name: "postgres", driver: core.DriverPostgres, text: `SELECT * FROM public."ord`, dialect: sqltext.DialectPostgres, prefix: "ord", quoted: true},
		{name: "tsql", driver: core.DriverMSSQL, text: `SELECT * FROM [sales].[or]]d]`, dialect: sqltext.DialectTSQL, prefix: "or]d", quoted: true, bracket: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := core.Target{AssetID: "asset", Driver: test.driver, Database: "demo"}
			analysis, ok := AnalyzeCompletion(target, test.text, len(test.text))
			if !ok || analysis.Target != target || analysis.Site.Dialect != test.dialect || analysis.Site.Prefix != test.prefix || analysis.Site.Quoted != test.quoted || analysis.Site.BracketQuoted != test.bracket {
				t.Fatalf("analysis=%+v ok=%v", analysis, ok)
			}
		})
	}
	if _, ok := AnalyzeCompletion(core.Target{Driver: core.DriverHTTP}, "SELECT ", 7); ok {
		t.Fatal("unknown driver fell back to a SQL dialect")
	}
	if _, ok := AnalyzeCompletion(core.Target{Driver: core.DriverPostgres}, "SELECT 中", len("SELECT 中")+1); ok {
		t.Fatal("invalid caret was accepted")
	}
}

func TestCompletionCatalogRequestUsesBoundSources(t *testing.T) {
	mssqlTarget := core.Target{AssetID: "asset", Driver: core.DriverMSSQL, Database: "demo"}
	relation, ok := AnalyzeCompletion(mssqlTarget, "SELECT * FROM [sales].[ord", len("SELECT * FROM [sales].[ord"))
	if !ok {
		t.Fatal("relation analysis failed")
	}
	request, ok := relation.CatalogRequest(CompletionRelations)
	if !ok || request.Schema != "sales" || request.Prefix != "ord" {
		t.Fatalf("relation request=%+v ok=%v", request, ok)
	}
	member, ok := AnalyzeCompletion(mssqlTarget, "SELECT o.[id] FROM [sales].[orders] AS o WHERE o.[id", len("SELECT o.[id] FROM [sales].[orders] AS o WHERE o.[id"))
	if !ok {
		t.Fatal("member analysis failed")
	}
	columns, ok := member.CatalogRequest(CompletionColumns)
	if !ok || columns.Schema != "sales" || columns.Table != "orders" || columns.Prefix != "id" {
		t.Fatalf("column request=%+v ok=%v", columns, ok)
	}
	local, ok := AnalyzeCompletion(core.Target{Driver: core.DriverPostgres, Database: "demo"}, "WITH cte AS (SELECT 1) SELECT * FROM cte WHERE cte.", len("WITH cte AS (SELECT 1) SELECT * FROM cte WHERE cte."))
	if !ok {
		t.Fatal("local source analysis failed")
	}
	if _, ok := local.CatalogRequest(CompletionColumns); ok {
		t.Fatal("local source was sent to the catalog as a real table")
	}
}

func TestCatalogKeyReconcilesTreeSearchAndCompletion(t *testing.T) {
	asset := core.AssetID("asset")
	tree := ExplorerEntry{Kind: ExplorerTable, Database: "demo", Schema: "sales", Name: "orders", Parent: "sales", OID: 42}
	search := tree
	search.Parent = ""
	completion := search
	if tree.Key(asset) == search.Key(asset) {
		t.Fatal("legacy keys should remain unchanged")
	}
	if tree.CatalogKey(asset) != search.CatalogKey(asset) || tree.CatalogKey(asset) != completion.CatalogKey(asset) {
		t.Fatal("top-level tree/search/completion catalog keys differ")
	}
	view := tree
	view.Kind = ExplorerView
	if view.CatalogKey(asset) == tree.CatalogKey(asset) {
		t.Fatal("same-name table and view shared a catalog key")
	}
	column := ExplorerEntry{Kind: ExplorerColumn, Database: "demo", Schema: "sales", Name: "id", Parent: "orders", ParentOID: 42, OID: 42, Ordinal: 1}
	legacyKey, firstCatalogKey := column.Key(asset), column.CatalogKey(asset)
	column.Ordinal = 2
	if column.Key(asset) != legacyKey || column.CatalogKey(asset) == firstCatalogKey {
		t.Fatal("column ordinal changed the legacy key or failed to change the catalog key")
	}
	recreated := column
	recreated.ParentOID = 43
	if column.CatalogKey(asset) == recreated.CatalogKey(asset) {
		t.Fatal("recreated parent object reused a column catalog key")
	}
}

func TestCompletionConsumerExample(t *testing.T) {
	target := core.Target{AssetID: "asset-example", Driver: core.DriverMSSQL, Host: "fixture", Database: "demo", CredentialRef: "cred"}
	text := "SELECT * FROM [sales].[ord"
	analysis, ok := AnalyzeCompletion(target, text, len(text))
	if !ok {
		t.Fatal("MSSQL analysis failed")
	}
	request, ok := analysis.CatalogRequest(CompletionRelations)
	if !ok {
		t.Fatal("MSSQL catalog request failed")
	}
	items := []sqltext.CompletionItem{
		{Name: "orders", Kind: sqltext.CompletionTable, Schema: "sales", Database: "demo", ObjectOID: 42,
			Key: (ExplorerEntry{Kind: ExplorerTable, Database: "demo", Schema: "sales", Name: "orders", OID: 42}).CatalogKey(target.AssetID)},
		{Name: "orders", Kind: sqltext.CompletionTable, Schema: "sales", Database: "demo", ObjectOID: 43,
			Key: (ExplorerEntry{Kind: ExplorerView, Database: "demo", Schema: "sales", Name: "orders", OID: 43}).CatalogKey(target.AssetID)},
	}
	reader := &completionReader{complete: func(_ context.Context, gotTarget core.Target, _ core.Secrets, gotRequest CompletionRequest) ([]sqltext.CompletionItem, error) {
		if gotTarget != target || gotRequest != request {
			t.Fatalf("metadata target/request changed: target=%+v request=%+v", gotTarget, gotRequest)
		}
		return items, nil
	}}
	syncItems, err := reader.Complete(context.Background(), analysis.Target, core.Secrets{}, request)
	if err != nil {
		t.Fatal(err)
	}
	ranked := analysis.Site.Suggest(syncItems, 10)
	if len(ranked) != 2 || ranked[0].Key == ranked[1].Key {
		t.Fatalf("same-name identities were collapsed: %+v", ranked)
	}
	if got := analysis.Site.Identifier("order]s", false); got != "[order]]s]" {
		t.Fatalf("T-SQL identifier insertion=%q", got)
	}

	events, service := completionService(t, reader)
	defer service.Close()
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), analysis.Target, "session", 7, BrowseRequest{Kind: KindCompletion, Completion: &request})
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	result, ok := terminal.Payload.(*BrowseResult)
	if terminal.State != string(core.BrowseReady) || !ok || result.Target != target || result.Generation != 7 || len(result.Suggestions) != 2 || len(result.Identities) != 2 {
		t.Fatalf("async metadata ownership=%+v result=%+v", terminal, result)
	}

	background := make(chan CompletionAnalysis, 1)
	go func() {
		analyzed, valid := AnalyzeCompletion(target, text, len(text))
		if !valid {
			background <- CompletionAnalysis{}
			return
		}
		background <- analyzed
	}()
	select {
	case analyzed := <-background:
		if analyzed.Target != target || analyzed.Site.Dialect != sqltext.DialectTSQL {
			t.Fatalf("background analysis changed target/dialect: %+v", analyzed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("background analysis did not finish")
	}

	pgTarget := core.Target{AssetID: "asset-pg", Driver: core.DriverPostgres, Database: "demo"}
	pgAnalysis, ok := AnalyzeCompletion(pgTarget, `SELECT "na`, len(`SELECT "na`))
	if !ok || pgAnalysis.Site.Dialect != sqltext.DialectPostgres {
		t.Fatalf("PostgreSQL analysis=%+v ok=%v", pgAnalysis, ok)
	}
	if got := pgAnalysis.Site.Identifier(`na"me`, false); got != `"na""me"` {
		t.Fatalf("PostgreSQL identifier insertion=%q", got)
	}
	t.Log("sync, background and async completion consumers retained target, dialect and catalog identity")
}
