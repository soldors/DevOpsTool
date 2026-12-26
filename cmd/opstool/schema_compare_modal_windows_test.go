package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/schemacmp"
)

func scTestColumn(name string, position int, dataType string, nullable bool, def string) schemacmp.Column {
	return schemacmp.Column{Name: name, Position: position, DataType: dataType, Nullable: nullable, DefaultRaw: def}
}

func scTestRelation(schema, name string, cols ...schemacmp.Column) schemacmp.Relation {
	return schemacmp.Relation{Schema: schema, Name: name, Kind: "table", Readable: true, Columns: cols}
}

func scTestSnapshot(driver core.Driver, database, schema string, rels []schemacmp.Relation) *schemacmp.Snapshot {
	s := &schemacmp.Snapshot{
		FormatVersion: schemacmp.FormatVersion,
		SnapshotID:    fmt.Sprintf("%s-%s", database, schema),
		CapturedAt:    time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
		Source: schemacmp.Source{
			Driver: driver, EngineVersion: "16.0", Database: database,
			IdentifierRule: schemacmp.RuleExact,
		},
		Scope: schemacmp.Scope{
			Mode: "fixture", Schema: schema,
			Relations: schemacmp.CoverageComplete, RelationTotal: len(rels), RelationVisible: len(rels),
		},
		Relations: rels,
	}
	s.Stats.Relations = len(rels)
	s.Sort()
	return s
}

func schemaCompareTestFixture(driver core.Driver, schema string) (*schemacmp.Snapshot, *schemacmp.Snapshot, *schemacmp.Diff) {
	idType, textType, smallType := "int", "nvarchar(100)", "nvarchar(20)"
	if driver == core.DriverPostgres {
		idType, textType, smallType = "integer", "character varying(100)", "character varying(20)"
	}
	leftNew := scTestRelation(schema, "new_table",
		scTestColumn("id", 1, idType, false, ""),
		scTestColumn("title", 2, textType, true, ""),
	)
	leftNew.PrimaryKey = &schemacmp.Key{Name: "pk_new_table", Columns: []schemacmp.KeyColumn{{Name: "id", Position: 1}}}
	rightOld := scTestRelation(schema, "old_table",
		scTestColumn("id", 1, idType, false, ""),
	)
	ordersLeft := scTestRelation(schema, "orders",
		scTestColumn("id", 1, idType, false, ""),
		scTestColumn("code", 2, textType, true, ""),
		scTestColumn("new_col", 3, smallType, true, ""),
	)
	ordersRight := scTestRelation(schema, "orders",
		scTestColumn("id", 1, idType, false, ""),
		scTestColumn("code", 2, "nvarchar(50)", true, ""),
		scTestColumn("legacy_col", 3, smallType, false, ""),
	)
	if driver == core.DriverPostgres {
		ordersRight.Columns[1].DataType = "character varying(50)"
	}
	ordersLeft.Indexes = []schemacmp.Index{{Name: "ix_orders_code", Unique: false, Method: "NONCLUSTERED",
		Columns: []schemacmp.KeyColumn{{Name: "code", Position: 1}}}}
	ordersRight.Indexes = []schemacmp.Index{{Name: "ix_orders_code", Unique: true, Method: "NONCLUSTERED",
		Columns: []schemacmp.KeyColumn{{Name: "code", Position: 1}}}}

	uncertainLeft := scTestRelation(schema, "uncertain_log",
		scTestColumn("id", 1, idType, false, ""),
		scTestColumn("extra", 2, smallType, true, ""),
	)
	uncertainLeft.Coverage = []schemacmp.Coverage{{Aspect: schemacmp.AspectColumns, Status: schemacmp.CoverageLimited,
		Reason: "列级权限受限：部分列不可观测"}}
	uncertainRight := scTestRelation(schema, "uncertain_log",
		scTestColumn("id", 1, idType, true, ""),
	)

	left := scTestSnapshot(driver, "IcsHis6_2025", schema, []schemacmp.Relation{leftNew, ordersLeft, uncertainLeft})
	right := scTestSnapshot(driver, "IcsHis6_2026", schema, []schemacmp.Relation{rightOld, ordersRight, uncertainRight})
	diff, err := schemacmp.Compare(left, right)
	if err != nil {
		panic(err)
	}
	return left, right, diff
}

func scUncommentedHas(draft, needle string) bool {
	for _, line := range strings.Split(draft, "\n") {
		if strings.Contains(line, needle) && !strings.HasPrefix(strings.TrimSpace(line), "--") {
			return true
		}
	}
	return false
}

func TestSchemaCompareMarkdownAndSafeDDLDraft(t *testing.T) {
	for _, driver := range []core.Driver{core.DriverMSSQL, core.DriverPostgres} {
		left, right, diff := schemaCompareTestFixture(driver, map[core.Driver]string{
			core.DriverMSSQL: "dbo", core.DriverPostgres: "public",
		}[driver])
		if diff.Summary.Modified == 0 || diff.Summary.Indeterminate == 0 {
			t.Fatalf("%s fixture lost modified/indeterminate: %+v", driver, diff.Summary)
		}
		md := renderSchemaCompareMarkdown(diff)
		for _, want := range []string{"新增（仅源有）", "缺失（仅目标有）", "不确定", "new_table", "old_table", "orders",
			"new_col", "legacy_col", "code", "索引", "列级权限受限"} {
			if !strings.Contains(md, want) {
				t.Fatalf("%s markdown missing %q:\n%s", driver, want, md)
			}
		}
		for _, rd := range diff.Relations {
			if rd.Kind == schemacmp.ChangeIndeterminate {
				if len(rd.Reasons) == 0 || !strings.Contains(md, rd.Reasons[0]) {
					t.Fatalf("%s markdown missing indeterminate reason: %+v", driver, rd.Reasons)
				}
			}
		}
		draft := renderSchemaSyncDDLDraft(string(driver), left, right, diff)
		// Added table + added column are executable (not commented out).
		if driver == core.DriverMSSQL {
			if !scUncommentedHas(draft, "CREATE TABLE [dbo].[new_table]") {
				t.Fatalf("mssql missing executable CREATE TABLE:\n%s", draft)
			}
			if !scUncommentedHas(draft, "ALTER TABLE [dbo].[orders] ADD [new_col]") {
				t.Fatalf("mssql missing executable ADD column:\n%s", draft)
			}
		} else {
			if !scUncommentedHas(draft, `CREATE TABLE "public"."new_table"`) {
				t.Fatalf("postgres missing executable CREATE TABLE:\n%s", draft)
			}
			if !scUncommentedHas(draft, `ALTER TABLE "public"."orders" ADD "new_col"`) {
				t.Fatalf("postgres missing executable ADD column:\n%s", draft)
			}
		}
		// Destructive or type-changing statements must only exist in comments.
		for _, dangerous := range []string{"DROP TABLE", "DROP COLUMN", "TYPE "} {
			for _, line := range strings.Split(draft, "\n") {
				if strings.Contains(line, dangerous) && !strings.HasPrefix(strings.TrimSpace(line), "--") {
					t.Fatalf("%s unsafe uncommented %q line: %s", driver, dangerous, line)
				}
			}
		}
		if !strings.Contains(draft, "-- [需人工复核]") || !strings.Contains(draft, "禁止盲跑") {
			t.Fatalf("%s draft missing review warning:\n%s", driver, draft)
		}
		if !strings.Contains(draft, "目标多余表") || !strings.Contains(draft, "DROP COLUMN") {
			t.Fatalf("%s draft missing guarded destructive reference:\n%s", driver, draft)
		}
		if !strings.Contains(draft, "[不确定] uncertain_log") && !strings.Contains(draft, "[不确定]") {
			t.Fatalf("%s draft missing indeterminate comment:\n%s", driver, draft)
		}
	}
}

func schemaCompareTestWidgetWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := detailModalWindow(t)
	d.app.assets = []asset{
		{id: "ms-src", name: "SQL Server 源", driver: "mssql", db: "IcsHis6_2025", kind: moduleSQL},
		{id: "ms-tgt", name: "SQL Server 目标", driver: "mssql", db: "IcsHis6_2026", kind: moduleSQL},
	}
	return d
}

func schemaCompareTestPrefill() schemaComparePrefill {
	return schemaComparePrefill{
		sourceAssetID: "ms-src", sourceDB: "IcsHis6_2025", sourceSchema: "dbo",
		targetAssetID: "ms-tgt", targetDB: "IcsHis6_2026", targetSchema: "dbo",
	}
}

func TestSchemaCompareModalLifecycleFilterAndGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := schemaCompareTestWidgetWindow(t)
	defer d.painter.release()
	defer d.closeModal()

	if !d.openSchemaCompareModal(schemaCompareTestPrefill()) || !d.modal.open || d.modal.kind != modalSchemaCompare {
		t.Fatal("modalSchemaCompare did not open")
	}
	st := d.modal.schemaCompare
	if st == nil || len(st.edits) != 5 || st.edits[0] == 0 || st.edits[4] == 0 {
		t.Fatalf("schema compare native edits missing: %+v", st)
	}
	left, right, diff := schemaCompareTestFixture(core.DriverMSSQL, "dbo")
	st.leftSnap, st.rightSnap, st.diff, st.selected = left, right, diff, -1
	st.elapsed = 12 * time.Millisecond
	buf := testOffscreenSurface(t, d.modal.width)
	paint := func() {
		d.hits.reset()
		d.paintSchemaCompareModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	}
	paint()
	if len(st.rowRects) != len(diff.Relations) || len(st.rowIndexes) != len(diff.Relations) {
		t.Fatalf("initial all filter rows=%d want %d", len(st.rowRects), len(diff.Relations))
	}
	if st.selected < 0 {
		t.Fatal("default selected relation not chosen")
	}
	// Flip all five filter capsules by click, verifying filtered indices.
	counts := []int{len(diff.Relations), diff.Summary.Removed, diff.Summary.Added, diff.Summary.Modified, diff.Summary.Indeterminate}
	for i := 0; i < schemaCompareFilterCount; i++ {
		r := st.filterRects[i]
		if r.Right <= r.Left {
			t.Fatalf("filter rect %d missing: %+v", i, r)
		}
		if !d.schemaCompareClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) || st.filterMode != i {
			t.Fatalf("filter click %d failed: mode=%d", i, st.filterMode)
		}
		paint()
		if len(st.rowIndexes) != counts[i] {
			t.Fatalf("filter %d rows=%d want %d", i, len(st.rowIndexes), counts[i])
		}
	}
	// Select a row by click and verify the detail selection changes.
	d.schemaCompareSelectFilter(st, schemaCompareFilterAll)
	paint()
	if len(st.rowRects) == 0 {
		t.Fatal("no row to click")
	}
	target := st.rowIndexes[len(st.rowIndexes)-1]
	r := st.rowRects[len(st.rowRects)-1]
	if !d.schemaCompareClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) || st.selected != target {
		t.Fatalf("row click selection=%d want %d", st.selected, target)
	}
	// Generate DDL draft: modal closes and opens a new, non-executed SQL tab.
	ddlR := st.ddlR
	if !d.schemaCompareClick((ddlR.Left+ddlR.Right)/2, (ddlR.Top+ddlR.Bottom)/2) {
		t.Fatal("ddl button click failed")
	}
	if d.modal.open {
		t.Fatal("DDL draft click did not close modal")
	}
	ns := d.app.currentSession()
	if ns == nil || !strings.Contains(ns.text, "请人工复核") || !strings.Contains(ns.text, "CREATE TABLE") {
		t.Fatalf("DDL draft not opened in new SQL tab: %q", sessionTextForSchemaCompareTest(ns))
	}

	// 3 open/close cycles: all native EDIT children destroyed and GDI does not grow.
	runtime.GC()
	beforeGDI := gdiHandleCount()
	for i := 0; i < 3; i++ {
		if !d.openSchemaCompareModal(schemaCompareTestPrefill()) {
			t.Fatalf("cycle %d open failed", i)
		}
		hwnd := d.modal.hwnd
		cur := d.modal.schemaCompare
		if cur == nil || countNativeEditsUnder(hwnd) != 5 {
			t.Fatalf("cycle %d native edits: %d", i, countNativeEditsUnder(hwnd))
		}
		edits := cur.edits
		d.closeModal()
		for _, e := range edits {
			if e != 0 && wapi.IsWindow(e) {
				t.Fatalf("cycle %d native EDIT leaked: %#x", i, e)
			}
		}
		if wapi.IsWindow(hwnd) {
			t.Fatalf("cycle %d modal window leaked: %#x", i, hwnd)
		}
	}
	runtime.GC()
	afterGDI := gdiHandleCount()
	if afterGDI > beforeGDI {
		t.Fatalf("schema compare modal GDI grew: before=%d after=%d", beforeGDI, afterGDI)
	}
	t.Logf("schema compare modal 3 cycles GDI before=%d after=%d", beforeGDI, afterGDI)
}

func sessionTextForSchemaCompareTest(s *session) string {
	if s == nil {
		return "<nil>"
	}
	return s.text
}

func TestSchemaCompareSameServerCrossDatabaseAllowed(t *testing.T) {
	d, s := v4TestSession()
	d.app.assets = []asset{
		{id: "ics", name: "IcsHis6", driver: "mssql", db: "IcsHis6_2025", kind: moduleSQL},
		{id: "pg", name: "PG", driver: "postgres", db: "postgres", kind: moduleSQL},
	}
	n := &explorerNode{asset: "ics", entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "IcsHis6_2025", Name: "IcsHis6_2025"}}
	p := d.schemaComparePrefillForNode(n)
	if p.sourceAssetID != "ics" || p.sourceDB != "IcsHis6_2025" || p.sourceSchema != "dbo" {
		t.Fatalf("prefill source=%+v", p)
	}
	if p.targetAssetID != "ics" {
		t.Fatalf("same connection must be allowable target for another db: %+v", p)
	}
	// Simulate comparing IcsHis6_2025.dbo -> IcsHis6_2026.dbo on the same connection.
	p.targetDB = "IcsHis6_2026"
	if p.sourceAssetID != p.targetAssetID || p.sourceDB == p.targetDB {
		t.Fatalf("cross-database same-connection prefill lost: %+v", p)
	}
	if schemaCompareDriver(d.app.assets[0]) != schemaCompareDriver(d.app.assets[0]) || !schemaCompareSupportedDriver("mssql") {
		t.Fatal("same server SQL Server should be supported")
	}
	menuFound := false
	for _, it := range d.explorerMenuItems(s, n) {
		if it.kind == "schema-compare" {
			menuFound = it.label == "结构比对…" && it.icon == menuIconCompare
		}
	}
	if !menuFound {
		t.Fatal("database explorer menu missing 结构比对… entry")
	}
	// The source chooser lists both engines; the target chooser is filtered to source engine and includes itself.
	srcOpts := d.schemaCompareSourceOptions()
	tgtOpts := d.schemaCompareTargetOptions("ics")
	if len(srcOpts) != 2 || len(tgtOpts) != 1 || tgtOpts[0].id != "ics" {
		t.Fatalf("connection option filtering wrong: source=%d target=%d", len(srcOpts), len(tgtOpts))
	}
	// A schema node prefills its schema and defaults its database to the parent database.
	sn := &explorerNode{asset: "ics", entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "IcsHis6_2025", Schema: "sales", Name: "sales"}}
	sp := d.schemaComparePrefillForNode(sn)
	if sp.sourceDB != "IcsHis6_2025" || sp.sourceSchema != "sales" {
		t.Fatalf("schema node prefill=%+v", sp)
	}
}

func TestSchemaCompareHeaderSpacing(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		d := &nativeWindow{dpi: dpi}
		l := d.schemaCompareLayout()
		closeR := box(l.width-d.px(38), d.px(14), d.px(28), d.px(28))
		if closeR.Left-l.runR.Right < d.px(12) || l.runR.Left-l.swapR.Right != d.px(8) || l.runR.Top != closeR.Top || l.runR.Bottom != closeR.Bottom || l.swapR.Top != closeR.Top || l.swapR.Bottom != closeR.Bottom {
			t.Fatalf("dpi %d: swap=%v run=%v close=%v", dpi, l.swapR, l.runR, closeR)
		}
	}
}
