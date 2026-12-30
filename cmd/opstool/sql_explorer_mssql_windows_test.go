package main

// SQL 对象浏览器 · SQL Server 接入与截图导出（v4 DeepSeek）。
//
// 覆盖：连接弹窗驱动映射、驱动相关的标识符转义与只读预览模板、MSSQL 资产可展开、
// 以及生产 GDI 绘制路径的侧栏截图（GLM_EXPLORER_SHOT=目录 时启用）。

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

func explorerTestAssets(t *testing.T) *assets.Store {
	t.Helper()
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "pg", Name: "PG 只读", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "127.0.0.1", Port: 5432, Database: "demo", CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "ms", Name: "SQL Server 只读", Environment: core.EnvTesting, Driver: core.DriverMSSQL,
		Host: `np:\\.\pipe\MSSQLSERVER\sql\query`, Port: 1433, Database: "master", CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	return store
}

// TestExplorerDialectTemplates 驱动相关转义与只读模板：SQL Server 用 []/TOP，PostgreSQL 不回退。
func TestExplorerDialectTemplates(t *testing.T) {
	d := &nativeWindow{app: newAppState(), live: &liveWorkbench{assets: explorerTestAssets(t)}}
	table := browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "Sales", Schema: "dbo", Name: "Order.Detail]"}
	if got := d.explorerQualifiedFor("ms", table); got != "[Sales].[dbo].[Order.Detail]]]" {
		t.Fatalf("mssql qualified=%q", got)
	}
	if got := d.explorerQualifiedFor("pg", table); got != `"dbo"."Order.Detail]"` {
		t.Fatalf("pg qualified=%q", got)
	}
	if got := d.explorerSQLTemplateFor("ms", table, "open"); got != "SELECT TOP 100 * FROM [Sales].[dbo].[Order.Detail]]];\n" {
		t.Fatalf("mssql template=%q", got)
	}
	column := browse.ExplorerEntry{Kind: browse.ExplorerColumn, Schema: "dbo", Parent: "订单 表", Name: "金额"}
	if got := d.explorerSQLTemplateFor("ms", column, "rename"); got != "SELECT TOP 100 [金额] FROM [dbo].[订单 表];\n" {
		t.Fatalf("mssql column template=%q", got)
	}
	proc := browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Schema: "dbo", Name: "usp_Do"}
	if got := d.explorerSQLTemplateFor("ms", proc, "call"); !containsAll(got, "只读", "[dbo].[usp_Do]") {
		t.Fatalf("mssql proc template=%q", got)
	}
	for _, item := range explorerNodeMenuFor(&explorerNode{entry: proc}, core.DriverMSSQL) {
		if item.command == "run-call" || item.command == "call" || item.command == "rename" {
			t.Fatalf("unexpected SQL Server catalog action %q", item.command)
		}
	}
	pgTemplate := d.explorerSQLTemplateFor("pg", table, "rename")
	if !containsAll(pgTemplate, "ALTER TABLE", "RENAME TO") {
		t.Fatalf("pg template changed: %q", pgTemplate)
	}
}

func containsAll(s string, wants ...string) bool {
	for _, w := range wants {
		if !strings.Contains(strings.ToLower(s), strings.ToLower(w)) {
			return false
		}
	}
	return true
}

// TestConnDialogMSSQLDriver 连接弹窗把“SQL Server”映射为 mssql 驱动、默认 master 库。
func TestConnDialogMSSQLDriver(t *testing.T) {
	c := &connDialogState{name: "本机实例", driver: "SQL Server", host: "127.0.0.1", port: "1433",
		db: "", readOnly: true, username: "sa", password: "secret"}
	rec, secrets, err := c.connectionInput()
	if err != nil {
		t.Fatalf("input: %v", err)
	}
	if rec.Driver != core.DriverMSSQL || rec.Database != "master" || !rec.ReadOnly {
		t.Fatalf("record=%+v", rec)
	}
	if secrets["password"] != "secret" {
		t.Fatalf("secrets lost")
	}
	pg := &connDialogState{name: "pg", driver: "PostgreSQL", host: "127.0.0.1", port: "5432",
		db: "demo", readOnly: true, username: "u", password: "p"}
	pgRec, _, err := pg.connectionInput()
	if err != nil || pgRec.Driver != core.DriverPostgres {
		t.Fatalf("pg record=%+v err=%v", pgRec, err)
	}
	pg.live = true
	d := &nativeWindow{conn: pg}
	for i, field := range connFields(pg) {
		if field.key == "driver" {
			d.popupFocus = i
			break
		}
	}
	pg.driverOpen = true
	d.dispatchPopup(act("conn-driver-pick", "SQL Server", 1))
	pg.host, pg.port = `np:\\.\pipe\sql\query`, ""
	pipe, _, err := pg.connectionInput()
	if err != nil || pipe.Driver != core.DriverMSSQL || pipe.Port != 1433 {
		t.Fatalf("select SQL Server and save a named pipe: %+v, %v", pipe, err)
	}
}

type explorerMSReader struct{ core.CatalogReader }

func (explorerMSReader) Explore(_ context.Context, target core.Target, _ core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	var rows []browse.ExplorerEntry
	switch req.Kind {
	case browse.ExplorerDatabase:
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Name: "Sales", Database: "Sales"}}
	case browse.ExplorerSchema:
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Name: "dbo", Database: req.Parent.Database, Schema: "dbo"}}
	case browse.ExplorerTable:
		rows = []browse.ExplorerEntry{
			{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "Order.Detail", RelationKind: browse.ObjectTable, OID: 1},
			{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "订单 明细", RelationKind: browse.ObjectTable, OID: 2},
			{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "dbo.Audit]", RelationKind: browse.ObjectTable, OID: 3},
		}
	case browse.ExplorerView:
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "v_Order", RelationKind: browse.ObjectView, OID: 4}}
	case browse.ExplorerColumn:
		rows = []browse.ExplorerEntry{
			{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "Id", Parent: req.Parent.Name, Detail: "int NOT NULL IDENTITY", OID: 1},
			{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "金额", Parent: req.Parent.Name, Detail: "decimal(18,2) NULL", OID: 2},
		}
	}
	page.Total = int64(len(rows))
	return rows, page, nil
}

func (explorerMSReader) ColumnsForRef(_ context.Context, _ core.Target, _ core.Secrets, ref browse.ObjectRef, page core.Paging) (browse.ColumnPage, error) {
	page.Total = 2
	return browse.ColumnPage{Object: ref, Page: page, Columns: []browse.ColumnDetail{
		{Object: ref, ColumnInfo: core.ColumnInfo{Name: "Id", Position: 1, TypeName: "int"}},
		{Object: ref, ColumnInfo: core.ColumnInfo{Name: "金额", Position: 2, TypeName: "decimal(18,2)"}},
	}}, nil
}

// mssqlExplorerFixture 构造带 MSSQL 资产的窗口与目录服务。
func mssqlExplorerFixture(t *testing.T) (*nativeWindow, *session, *browse.Service, func() core.Event) {
	t.Helper()
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 16)
	t.Cleanup(events.Subscribe(func(e core.Event) {
		if e.Kind == core.EventBrowse && core.BrowseState(e.State).Terminal() {
			terminal <- e
		}
	}))
	catalog := browse.NewService(events, v7CatalogCredentials{})
	t.Cleanup(catalog.Close)
	catalog.RegisterReader(core.DriverMSSQL, explorerMSReader{})
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{ctx: context.Background(), assets: explorerTestAssets(t), catalog: catalog}}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &d.windowHover
	s := d.app.currentSession()
	s.assetID = "ms"
	d.reloadLiveAssets()
	wait := func() core.Event {
		t.Helper()
		select {
		case ev := <-terminal:
			d.onLiveBrowse(ev)
			if ev.Err != nil {
				t.Fatal(ev.Err)
			}
			return ev
		case <-time.After(3 * time.Second):
			t.Fatal("missing browse terminal event")
		}
		return core.Event{}
	}
	return d, s, catalog, wait
}

// TestExplorerMSSQLAssetExpand MSSQL 资产可展开到数据库与对象分类。
func TestExplorerMSSQLAssetExpand(t *testing.T) {
	d, s, _, wait := mssqlExplorerFixture(t)
	d.dispatch(act("browse", "ms", 0))
	wait()
	root := s.explorer.nodes[explorerRootID("ms")]
	if root == nil || !root.open || len(root.children) == 0 {
		t.Fatalf("mssql root not expanded: %+v", root)
	}
	// 新交互：单击只选中，展开走左侧箭头（explorer-toggle）。
	d.dispatch(d.explorerHit(s, "explorer-toggle", root.children[0]))
	wait()
	if db := s.explorer.nodes[root.children[0]]; db == nil || len(db.children) == 0 {
		t.Fatalf("database children missing")
	}
}

func TestLiveMSSQLObjectBrowser(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 to run the SQL Server workbench check")
	}
	host, database := os.Getenv("OPSTOOL_MSSQL_HOST"), os.Getenv("OPSTOOL_MSSQL_DB")
	if host == "" || database == "" {
		t.Fatal("set OPSTOOL_MSSQL_HOST and OPSTOOL_MSSQL_DB to a local database with a dbo table")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	events := make(chan core.Event, 32)
	b, err := openLiveWorkbench(t.TempDir(), func(ev core.Event) {
		if ev.Kind == core.EventBrowse && core.BrowseState(ev.State).Terminal() ||
			ev.Kind == core.EventConnectTest && core.TestState(ev.State).Terminal() {
			events <- ev
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	d := &nativeWindow{dpi: 96, app: newAppState(), live: b}
	d.conn = &connDialogState{live: true, name: "Local SQL Server test", driver: "SQL Server", host: host, port: "1433", db: database,
		username: os.Getenv("OPSTOOL_MSSQL_USER"), password: os.Getenv("OPSTOOL_MSSQL_PASSWORD")}
	wait := func(kind core.EventKind) {
		t.Helper()
		select {
		case ev := <-events:
			if ev.Err != nil || ev.Kind != kind {
				t.Fatalf("terminal event %s: %v", ev.Kind, ev.Err)
			}
			d.onLiveEvent(ev)
		case <-time.After(10 * time.Second):
			t.Fatalf("%s did not finish", kind)
		}
	}
	d.dispatchPopup(act("conn-test", "", 0))
	wait(core.EventConnectTest)
	if !strings.Contains(d.conn.tested, "目录可读") {
		t.Fatal(d.conn.tested)
	}
	record, secrets, err := d.conn.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	record.ID = "ms-live"
	if err := b.persistConnection(record, secrets); err != nil {
		t.Fatal(err)
	}
	d.conn = nil
	d.reloadLiveAssets()
	s := d.app.currentSession()
	originalTarget := s.assetID
	pick := func(parent, name string) *explorerNode {
		t.Helper()
		n := s.explorer.nodes[parent]
		if n != nil {
			for _, id := range n.children {
				if child := s.explorer.nodes[id]; child.label == name || child.entry.Name == name {
					return child
				}
			}
		}
		t.Fatalf("node %q missing", name)
		return nil
	}
	expand := func(n *explorerNode) {
		t.Helper()
		d.dispatch(d.explorerHit(s, "explorer-node", n.id))
		wait(core.EventBrowse)
	}
	d.dispatch(act("browse", string(record.ID), 0))
	wait(core.EventBrowse)
	db := pick(explorerRootID(string(record.ID)), database)
	expand(db)
	schema := pick(db.id, "dbo")
	d.dispatch(d.explorerHit(s, "explorer-node", schema.id))
	tables := pick(schema.id, "表")
	expand(tables)
	if len(tables.children) == 0 {
		t.Fatal("the test database must have a dbo table")
	}
	table := s.explorer.nodes[tables.children[0]]
	d.explorerCommand(s, table, "details")
	wait(core.EventBrowse)
	preview := d.v34PreviewSQLFor(v34ObjectMetaFor(d))
	if s.assetID != originalTarget || len(s.catalog.columns) == 0 || !strings.Contains(preview, "SELECT TOP 100") {
		t.Fatal("table details or preview were missing, or browsing changed the execution target")
	}
	d.app.sidebarFilter = table.entry.Name
	s.explorer.scope = 2
	d.startExplorerSearch(s)
	wait(core.EventBrowse)
	match := pick(explorerSearchID, table.entry.Name)
	if match.entry.OID != table.entry.OID {
		t.Fatalf("search changed object identity: %s", strconv.FormatUint(uint64(match.entry.OID), 10))
	}
	d.explorerAction(d.explorerHit(s, "explorer-open", match.id))
	draft := d.app.currentSession()
	if draft == s || draft.queryDatabase != database || draft.assetID != string(record.ID) || draft.text != preview || draft.runID != "" {
		t.Fatal("opening a SQL Server object must create its preview SQL draft")
	}
}

// TestExplorerShot 生产绘制路径截图：浅色/深色、常规/窄窗、展开到列并选中表。
func TestExplorerShot(t *testing.T) {
	outDir := os.Getenv("GLM_EXPLORER_SHOT")
	if outDir == "" {
		t.Skip("GLM_EXPLORER_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, dark := range []bool{false, true} {
		for _, width := range []int32{1440, 760} {
			d, s, _, wait := mssqlExplorerFixture(t)
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(96, d.app.theme)
			defer p17ReleaseWindowGDI(d, d.painter)
			d.dispatch(act("browse", "ms", 0))
			wait()
			root := s.explorer.nodes[explorerRootID("ms")]
			// 新交互：单击只选中，展开走左侧箭头（explorer-toggle）。
			d.dispatch(d.explorerHit(s, "explorer-toggle", root.children[0])) // Sales
			wait()
			db := s.explorer.nodes[root.children[0]]
			if len(db.children) == 0 {
				t.Fatal("no schema")
			}
			d.dispatch(d.explorerHit(s, "explorer-node", db.children[0])) // dbo（本地分组，无浏览请求）
			schema := s.explorer.nodes[db.children[0]]
			if len(schema.children) == 0 {
				t.Fatal("no category groups")
			}
			d.dispatch(d.explorerHit(s, "explorer-node", schema.children[0])) // 表分组 → 浏览
			wait()
			tables := s.explorer.nodes[schema.children[0]]
			if len(tables.children) == 0 {
				t.Fatal("no tables")
			}
			d.dispatch(d.explorerHit(s, "explorer-node", tables.children[0])) // 表 → 本地分组
			table := s.explorer.nodes[tables.children[0]]
			if len(table.children) == 0 {
				t.Fatal("no table groups")
			}
			d.dispatch(d.explorerHit(s, "explorer-node", table.children[0])) // 列分组 → 浏览
			wait()
			s.explorer.selected = tables.children[0]
			edge := d.px(width)
			l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(720)})
			d.layout = l
			surface, pixels, ok := newIconBitmap(0, edge)
			if !ok {
				t.Skip("no memory DIB")
			}
			d.paintFrame(surface.dc, l.client, false)
			flushIconGDI.Call()
			img := image.NewRGBA(image.Rect(0, 0, int(l.sidebar.Right-l.sidebar.Left), int(l.sidebar.Bottom-l.sidebar.Top)))
			for y := 0; y < img.Bounds().Dy(); y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					v := pixels[(int(l.sidebar.Top)+y)*int(edge)+int(l.sidebar.Left)+x]
					img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
				}
			}
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := filepath.Join(outDir, fmt.Sprintf("%s-%d.png", theme, width))
			f, err := os.Create(name)
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if err := png.Encode(f, img); err != nil {
				f.Close()
				t.Fatalf("encode: %v", err)
			}
			f.Close()
			surface.release()
			t.Logf("saved %s (%dx%d)", name, img.Bounds().Dx(), img.Bounds().Dy())
		}
	}
}
