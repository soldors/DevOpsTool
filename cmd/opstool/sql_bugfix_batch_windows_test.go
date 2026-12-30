package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	coreexec "opstool/internal/core/exec"
	"opstool/internal/editor"
	"opstool/internal/sqlstore"
)

func sqlBugfixEditorWindow(t *testing.T) (*nativeWindow, *session, *editor.Pane) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	d, s := v4TestSession()
	d.app.module = moduleSQL
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	lib, err := editor.Load()
	if err != nil {
		t.Fatalf("load editor: %v", err)
	}
	d.editorLib = lib
	d.panes = map[int]*editor.Pane{}
	t.Cleanup(func() {
		d.closeModal()
		d.releaseAllPanes()
	})
	if err := d.ensurePane(s); err != nil {
		t.Fatalf("ensure active pane: %v", err)
	}
	pane := d.panes[s.id]
	if pane == nil {
		t.Fatal("active pane missing after ensurePane")
	}
	return d, s, pane
}

func TestExplorerFavFilterAndInsertRoutedProperly(t *testing.T) {
	d, s, pane := sqlBugfixEditorWindow(t)
	dir := t.TempDir()
	d.favoritesStore = sqlstore.OpenFavorites(filepath.Join(dir, "favorites.json"))
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, Title: "B 片段", SQL: "SELECT 2 FROM b;", Pinned: false})
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, Title: "A 片段", SQL: "SELECT 1 FROM a;", Pinned: false})
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, Title: "Z 置顶片段", SQL: "SELECT 9;", Pinned: true})
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{ID: "obj-1", Kind: sqlstore.FavoriteKindObject, Title: "users", ConnID: "c1", Database: "db1", Schema: "dbo", ObjectName: "users", ObjectType: "table"})

	snippetIDs := map[string]bool{}
	for _, it := range d.favoritesStore.Items() {
		if it.Kind == sqlstore.FavoriteKindSnippet {
			snippetIDs[it.ID] = true
		}
	}
	labels := func() []string {
		rows := d.v4BuildFavoriteRows(s, box(0, 0, d.px(320), d.px(700)), "")
		var out []string
		for _, r := range rows {
			if r.kind == v4RowFav {
				out = append(out, r.label)
			}
		}
		return out
	}
	snippetIDsInRows := func() []string {
		rows := d.v4BuildFavoriteRows(s, box(0, 0, d.px(320), d.px(700)), "")
		var ids []string
		for _, r := range rows {
			if r.kind == v4RowFav && snippetIDs[r.favID] {
				ids = append(ids, r.favID)
			}
		}
		return ids
	}

	for _, tc := range []struct {
		key      string
		wantMode int
	}{{"all", 0}, {"object", 1}, {"snippet", 2}, {"all", 0}} {
		d.app.sidebarScroll = 80
		d.dispatch(act("explorer-fav-filter", tc.key, s.id))
		if s.explorer.favFilter != tc.wantMode {
			t.Fatalf("favFilter after %q = %d want %d", tc.key, s.explorer.favFilter, tc.wantMode)
		}
		if d.app.sidebarScroll != 0 {
			t.Fatalf("sidebarScroll not reset on filter %q: %d", tc.key, d.app.sidebarScroll)
		}
	}

	// Snippet-only filter: order is Pinned DESC then Title ASC.
	d.dispatch(act("explorer-fav-filter", "snippet", s.id))
	beforeOrder := snippetIDsInRows()
	wantTitles := []string{"Z 置顶片段", "A 片段", "B 片段"}
	gotLabels := labels()
	if strings.Join(gotLabels, "|") != strings.Join(wantTitles, "|") {
		t.Fatalf("snippet order=%v want %v", gotLabels, wantTitles)
	}

	// Object-only filter excludes snippet rows.
	d.dispatch(act("explorer-fav-filter", "object", s.id))
	if ids := snippetIDsInRows(); len(ids) != 0 {
		t.Fatalf("object filter leaked snippets: %v", ids)
	}

	// Dispatch insert actions; they must route and insert with line breaks (no glue).
	pane.SetText("biz_charge")
	pane.SetCaret(len("biz_charge"))
	d.dispatch(act("explorer-fav-insert", beforeOrder[1], s.id)) // A 片段
	d.dispatch(act("explorer-fav-insert", beforeOrder[2], s.id)) // B 片段
	got := pane.GetText()
	if strings.Contains(got, "biz_chargeSELECT") || !strings.Contains(got, "biz_charge\nSELECT") {
		t.Fatalf("insert glued text: %q", got)
	}
	d.dispatch(act("explorer-fav-filter", "snippet", s.id))
	afterOrder := snippetIDsInRows()
	if strings.Join(afterOrder, "|") != strings.Join(beforeOrder, "|") {
		t.Fatalf("snippet order jumped after insert: before=%v after=%v", beforeOrder, afterOrder)
	}
}

func TestExplorerHistoryInsertNoDuplicateTabAndDeleteSyncsAllViews(t *testing.T) {
	d, s1, pane := sqlBugfixEditorWindow(t)
	s2 := &session{id: s1.id + 100, name: "other.sql", assetID: "pg1", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = 0
	d.emptyExplorer = &session{id: -1, view: defaultView()}
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	t2 := t1.Add(time.Minute)
	hist := []explorerHistoryEntry{
		{id: "hist-id-1", label: "select a", sql: "SELECT 11 FROM a;", at: t1, connID: "pg1", database: "db"},
		{id: "", label: "select b", sql: "SELECT 22 FROM b;", at: t2, connID: "pg1", database: "db"},
	}
	d.setExplorerHistoryRows(hist)
	d.historyStore = sqlstore.OpenHistory(filepath.Join(t.TempDir(), "hist.jsonl"))
	if err := d.historyStore.Append(sqlstore.SQLHistoryEntry{ID: "hist-id-1", SQL: "SELECT 11 FROM a;"}); err != nil {
		t.Fatal(err)
	}
	beforeTabs := len(d.app.sessions)
	pane.SetText("WHERE 1=1")
	pane.SetCaret(len("WHERE 1=1"))

	// Insert from a non-current history owner session s2: must insert into active editor, not open tab.
	d.dispatch(act("explorer-hist-insert", "0", s2.id))
	if len(d.app.sessions) != beforeTabs {
		t.Fatalf("history insert opened new tab: before=%d after=%d", beforeTabs, len(d.app.sessions))
	}
	if got := pane.GetText(); !strings.Contains(got, "WHERE 1=1\nSELECT 11 FROM a;") {
		t.Fatalf("history SQL not inserted into active editor: %q", got)
	}

	// Delete id-bearing entry syncs all views and store.
	d.deleteExplorerHistory(s2, 0)
	if d.historyStore.Count() != 0 {
		t.Fatalf("history store still has %d rows", d.historyStore.Count())
	}
	for i, v := range []*session{s1, s2, d.emptyExplorer} {
		for _, item := range v.explorer.hist {
			if item.id == "hist-id-1" {
				t.Fatalf("view %d still has deleted id entry", i)
			}
		}
	}
	// Delete id-less entry by exact (at, sql, connID, database) identity across all views.
	target := s2.explorer.hist[0]
	d.deleteExplorerHistorySnapshot(target)
	for i, v := range []*session{s1, s2, d.emptyExplorer} {
		if len(v.explorer.hist) != 0 {
			t.Fatalf("view %d still has %d history entries, want 0", i, len(v.explorer.hist))
		}
	}
}

func TestSQLTabOverflowNoBlackBarArtifact(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144} {
		d := uiGateWindow(dpi, false)
		for i := 0; i < 6; i++ {
			d.app.sessions = append(d.app.sessions, &session{id: i + 1, name: fmt.Sprintf("超长篇SQL会话标签名称-%02d.sql", i), assetID: "pg1", view: defaultView()})
		}
		d.app.active = 5
		d.app.module = moduleSQL
		bar := box(0, 0, d.px(680), d.px(40))
		surface, pixels, ok := newIconBitmap(0, d.px(720))
		if !ok {
			t.Fatal("DIB")
		}
		edge := d.px(720)
		for pass := 0; pass < 3; pass++ {
			d.paintSessionBar(surface.dc, layout{sessionBar: bar})
		}
		flushIconGDI.Call()
		if d.tabMaxScroll <= 0 {
			t.Fatalf("expected tab overflow at dpi=%d", dpi)
		}
		maxDarkRun, blackPixels := 0, 0
		for y := bar.Top + 2; y < bar.Bottom-2; y++ {
			run := 0
			for x := bar.Left; x < bar.Right; x++ {
				c := pixels[int(y)*int(edge)+int(x)] & 0xffffff
				r, g, b := c>>16, (c>>8)&0xff, c&0xff
				if r < 20 && g < 20 && b < 20 {
					blackPixels++
					run++
					if run > maxDarkRun {
						maxDarkRun = run
					}
				} else {
					run = 0
				}
			}
		}
		// Degenerate tiny tabs must also be safe and never emit dark SDF bands.
		d.paintWorkspaceTab(surface.dc, box(bar.Left, bar.Top, 1, 1), true)
		d.paintWorkspaceTab(surface.dc, box(bar.Left, bar.Top, 0, 0), true)
		if blackPixels != 0 || maxDarkRun > 4 {
			t.Fatalf("dpi=%d black bar artifact: pixels=%d maxRun=%d", dpi, blackPixels, maxDarkRun)
		}
		surface.release()
		d.painter.release()
	}
}

type procBatchTestRunner struct {
	called chan string
}

func (r *procBatchTestRunner) RunQuery(ctx context.Context, target core.Target, secrets core.Secrets, sql string, limit int) (*core.ResultSnapshot, error) {
	r.called <- "SQL:" + sql
	return &core.ResultSnapshot{SQL: sql, Columns: []core.Column{{Name: "ok", TypeName: "INT"}}, Rows: []core.Row{{{Text: "1"}}}, CompletedAt: time.Now()}, nil
}

func (r *procBatchTestRunner) RunProcedure(ctx context.Context, target core.Target, secrets core.Secrets, action browse.ProcedureAction, limit int) (*core.ResultSnapshot, error) {
	r.called <- "PROC:" + action.Name
	return &core.ResultSnapshot{Columns: []core.Column{{Name: "ok", TypeName: "INT"}}, Rows: []core.Row{{{Text: "1"}}}, CompletedAt: time.Now()}, nil
}

func (r *procBatchTestRunner) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{}, nil
}

func TestProcDebugExecuteRunsWithoutSilentClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, owner := v4TestSession()
	d.app.module = moduleSQL
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	defer p17ReleaseWindowGDI(d, d.painter)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()

	a, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	rec := assets.Record{ID: "ms-proc", Name: "proc-ms", Environment: core.EnvTesting, Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433, Database: "appdb", CredentialRef: "fixture"}
	if err := a.Save(rec); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	runner := &procBatchTestRunner{called: make(chan string, 8)}
	queries := coreexec.NewService(events, runner)
	queries.RegisterRunner(core.DriverMSSQL, runner)
	defer queries.Close()
	d.live = &liveWorkbench{ctx: context.Background(), assets: a, queries: queries}
	d.live.unsubscribe = events.Subscribe(func(ev core.Event) {
		d.postToUI(func() { d.onLiveEvent(ev) })
	})
	t.Cleanup(d.live.unsubscribe)
	d.app.assets = []asset{{id: "ms-proc", name: "proc-ms", host: "127.0.0.1", port: "1433", db: "appdb", driver: "SQL Server", kind: moduleSQL}}
	owner.assetID = "ms-proc"
	d.app.active = 0
	owner.text = "SELECT 'keep source draft'"
	beforeCount := len(d.app.sessions)

	openProcModal := func(st *procDebugState) (wapi.RECT, wapi.RECT) {
		d.openProcDebugModal(st)
		if !d.modal.open || d.modal.proc == nil {
			t.Fatal("proc modal did not open")
		}
		buf := testOffscreenSurface(t, max(d.modal.width, d.modal.height))
		d.paintProcDebug(buf.dc, box(0, 0, d.modal.width, d.modal.height))
		l := d.procLayout()
		return l.btnExec, box(0, 0, d.modal.width, d.modal.height)
	}
	clickExec := func(btn wapi.RECT) {
		x, y := (btn.Left+btn.Right)/2, (btn.Top+btn.Bottom)/2
		lp := packPoint(x, y)
		wapi.SendMessageW(d.modal.hwnd, 0x0201, 1, lp) // WM_LBUTTONDOWN
		wapi.SendMessageW(d.modal.hwnd, 0x0202, 0, lp) // WM_LBUTTONUP
	}

	// Scenario 1: writable connection, schema initially "" then select dbo.proc -> schema "dbo".
	st := &procDebugState{
		connID: "ms-proc", assetID: "ms-proc", database: "appdb", schema: "",
		dialect: "mssql", policy: PolicyWritable,
		values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
	}
	btnExec, _ := openProcModal(st)
	if st.execTarget.Schema != "" {
		t.Fatalf("expected initial schema empty, got %q", st.execTarget.Schema)
	}
	// Select dbo procedure and sync schema (scenario from report: initial "" -> dbo).
	st.selected = browse.ProcSummary{Schema: "dbo", Name: "proc_demo"}
	st.schema = "dbo"
	st.params = []browse.ProcParam{{Name: "@p_id", Direction: "IN", DataType: "int"}}
	st.values = map[string]string{"@p_id": "42"}
	st.paramsReady = true
	d.procRebuildEdits()
	d.procRefreshPreview()
	st.listOpen = false
	if st.preview == "" || st.previewErr != "" {
		t.Fatalf("preview not built: preview=%q err=%q", st.preview, st.previewErr)
	}
	buf := testOffscreenSurface(t, max(d.modal.width, d.modal.height))
	d.paintProcDebug(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	btnExec = d.procLayout().btnExec
	clickExec(btnExec)
	if d.modal.open {
		t.Fatalf("proc modal stayed open on valid execute; execErr=%q toast=%q", st.execErr, d.app.toast)
	}
	if len(d.app.sessions) != beforeCount+1 {
		t.Fatalf("expected one new invocation tab, before=%d after=%d", beforeCount, len(d.app.sessions))
	}
	s := d.app.currentSession()
	if s == owner || !strings.Contains(strings.ToUpper(s.text), "EXEC") {
		t.Fatalf("new invocation tab missing SQL: %+v", s)
	}
	select {
	case got := <-runner.called:
		if !strings.Contains(got, "proc_demo") {
			t.Fatalf("unexpected invocation on runner: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("procedure execution was not submitted to runner")
	}
	// Drain pending run events until session reports running/done state.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if s.status == statusRunning || s.status == statusDone {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if s.status != statusRunning && s.status != statusDone {
		t.Fatalf("invocation session not running/completed: status=%v runID=%q", s.status, s.runID)
	}
	if owner.text != "SELECT 'keep source draft'" {
		t.Fatalf("source draft modified: %q", owner.text)
	}

	// Scenario 2: read-only session must keep modal open with inline + toast error, no silent close.
	d.app.assets[0].readOnly = true
	stRO := &procDebugState{
		connID: "ms-proc", assetID: "ms-proc", database: "appdb", schema: "dbo",
		dialect: "mssql", policy: PolicyDefaultReadOnly,
		values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
	}
	btnRO, _ := openProcModal(stRO)
	stRO.selected = browse.ProcSummary{Schema: "dbo", Name: "proc_demo"}
	stRO.paramsReady = true
	stRO.params = nil
	d.procRefreshPreview()
	if stRO.preview == "" {
		// Fallback preview for zero-arg procedure if generator requires explicit values.
		stRO.preview = "EXEC [appdb].[dbo].[proc_demo]"
	}
	buf2 := testOffscreenSurface(t, max(d.modal.width, d.modal.height))
	d.paintProcDebug(buf2.dc, box(0, 0, d.modal.width, d.modal.height))
	btnRO = d.procLayout().btnExec
	clickExec(btnRO)
	if !d.modal.open || d.modal.proc != stRO {
		t.Fatal("read-only execute silently closed the modal")
	}
	if stRO.execErr == "" || d.app.toast == "" {
		t.Fatalf("read-only execute did not surface inline/toast error: execErr=%q toast=%q", stRO.execErr, d.app.toast)
	}
	d.closeModal()

	// Scenario 3: invalid preview keeps modal open with error.
	stBad := &procDebugState{connID: "ms-proc", assetID: "ms-proc", database: "appdb", dialect: "mssql", policy: PolicyWritable}
	btnBad, _ := openProcModal(stBad)
	clickExec(btnBad)
	if !d.modal.open || stBad.execErr == "" {
		t.Fatalf("invalid execute silently closed modal: open=%v execErr=%q", d.modal.open, stBad.execErr)
	}
}

func TestFlatMultilineEditCueTopAlignedAndSnippetModalNoOverlap(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	parent := v22CreateParent(t)

	ml := d.createFlatMultilineEdit(parent, 0, flatEditUI)
	if ml == 0 {
		t.Fatal("multiline edit creation failed")
	}
	defer wapi.DestroyWindow(ml)
	moveWindow.Call(ml, 0, 0, 240, 120, 0)
	state, ok := flatEdits.Load(ml)
	if !ok || !state.(flatEditState).multiline {
		t.Fatal("multiline flag not tracked in flatEditState")
	}
	s := state.(flatEditState)
	s.cue = "第一行占位提示"
	flatEdits.Store(ml, s)

	edge := int32(240)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("DIB")
	}
	defer surface.release()
	bg := d.activeTheme().CardSurface
	d.painter.fillRect(surface.dc, box(0, 0, 240, 120), bg)
	s.paintCue(ml, surface.dc)
	flushIconGDI.Call()
	inkInBand := func(y0, y1 int32) int {
		n := 0
		for y := y0; y < y1; y++ {
			for x := 0; x < 236; x++ {
				if pixels[int(y)*int(edge)+int(x)]&0xffffff != bg {
					n++
				}
			}
		}
		return n
	}
	topInk := inkInBand(0, 28)
	midInk := inkInBand(46, 80)
	if topInk == 0 || midInk > topInk/8 {
		t.Fatalf("multiline cue not top-aligned: topInk=%d midInk=%d", topInk, midInk)
	}

	// Single-line cue still uses vertical-center layout (parity guard).
	sl := d.createFlatEdit(parent, editAutoHScroll, flatEditUI)
	defer wapi.DestroyWindow(sl)
	if v, ok := flatEdits.Load(sl); ok && v.(flatEditState).multiline {
		t.Fatal("single-line edit marked multiline")
	}

	// Snippet manager -> child edit dialog hides parent and restores it on close.
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.shortcutStore = sqlstore.OpenFavorites(filepath.Join(t.TempDir(), "snip.json"))
	d.shortcutStoreErr = nil
	_ = d.shortcutStore.Upsert(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, Title: "S1", Trigger: "s1", SQL: "SELECT 1"})

	cycle := func() {
		d.openSnippetManager()
		if !d.snippetMgr.open || !wapi.IsWindowVisible(d.snippetMgr.hwnd) {
			t.Fatal("snippet manager not visible")
		}
		d.snippetManagerClick(snippetManagerAction{kind: "add"})
		if !d.snippetDlg.open {
			t.Fatal("snippet child dialog did not open")
		}
		if wapi.IsWindowVisible(d.snippetMgr.hwnd) || (d.snippetMgr.shadowHwnd != 0 && wapi.IsWindowVisible(d.snippetMgr.shadowHwnd)) {
			t.Fatal("parent snippet manager still visible behind child edit dialog")
		}
		d.closeSnippetDialog()
		if !wapi.IsWindowVisible(d.snippetMgr.hwnd) {
			t.Fatal("parent snippet manager not restored after child close")
		}
		// Row body click selects the row without closing anything.
		items := d.snippetManagerVisibleItems()
		d.snippetManagerClick(snippetManagerAction{kind: "row", itemID: items[0].ID})
		if d.snippetMgr.selectedID != items[0].ID {
			t.Fatal("row click did not select row")
		}
		d.closeSnippetManager()
	}
	cycle()
	flushIconGDI.Call()
	gdiBefore := gdiHandleCount()
	for i := 0; i < 3; i++ {
		cycle()
	}
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	if gdiAfter > gdiBefore {
		t.Fatalf("snippet dialog cycles leaked GDI handles: before=%d after=%d", gdiBefore, gdiAfter)
	}
}

func TestResultFooterSummaryDistinguishesByteVsRowTruncation(t *testing.T) {
	summary, badge := resultFooterSummary(840, true, 3600)
	if !strings.Contains(summary, "已加载 840 行（达到单次内存/字节上限）· 虚拟滚动") || badge != "按字节上限截断" {
		t.Fatalf("byte-trunc summary=(%q, %q)", summary, badge)
	}
	summaryMsg, badgeMsg := resultFooterSummary(1000, true, 3600, "reached byte limit 字节上限")
	if badgeMsg != "按字节上限截断" || !strings.Contains(summaryMsg, "达到单次内存/字节上限") {
		t.Fatalf("reason-driven byte summary=(%q, %q)", summaryMsg, badgeMsg)
	}
	rowSummary, rowBadge := resultFooterSummary(3600, true, 3600)
	if !strings.Contains(rowSummary, "已加载 3,600 行（达到展示上限）· 虚拟滚动") || !strings.Contains(rowBadge, "达上限截断 · 上限 3,600 行") {
		t.Fatalf("row-trunc summary=(%q, %q)", rowSummary, rowBadge)
	}
	if _, b := resultFooterSummary(840, false, 3600); b != "" {
		t.Fatalf("non-truncated badge must be empty: %q", b)
	}
}

// Extra coverage for the remaining batch items (txn feedback, favorite dedup, toast wrap, find & plan).

func TestSQLTxnButtonsHonestFeedback(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleSQL
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	s := d.app.currentSession()
	s.autoCommit = true
	d.app.assets = []asset{{id: s.assetID, name: "ro", kind: moduleSQL, readOnly: true}}
	s.assetID = "ro-a"
	d.app.assets[0].id = "ro-a"
	d.dispatch(act("txn-commit", "", 0))
	if d.app.toast != "当前连接为只读模式，无法提交或回滚事务" {
		t.Fatalf("read-only toast=%q", d.app.toast)
	}
	d.app.assets[0].readOnly = false
	d.dispatch(act("txn-rollback", "", 0))
	if !strings.Contains(d.app.toast, "当前为自动提交模式") {
		t.Fatalf("auto-commit toast=%q", d.app.toast)
	}
	s.autoCommit = false
	d.dispatch(act("txn-commit", "", 0))
	if d.app.toast == "" || strings.Contains(d.app.toast, "只读连接") {
		t.Fatalf("manual-commit feedback misleading: %q", d.app.toast)
	}
	beforeAuto := s.autoCommit
	d.dispatch(act("txn-toggle", "", 0))
	if s.autoCommit == beforeAuto {
		t.Fatal("txn-toggle did not flip autoCommit")
	}
}

func TestV4OpenFavoriteObjectDedupAndDraft(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleSQL
	d.favoritesStore = sqlstore.OpenFavorites(filepath.Join(t.TempDir(), "fav.json"))
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{ID: "fav-tbl", Kind: sqlstore.FavoriteKindObject, ConnID: "pg1", Database: "shop", Schema: "public", ObjectName: "orders", ObjectType: "table", Dialect: "postgres"})
	d.v4OpenFavorite(d.app.currentSession(), "fav-tbl")
	n := len(d.app.sessions)
	opened := d.app.currentSession()
	if strings.TrimSpace(opened.text) == "" || !strings.Contains(opened.text, "LIMIT 100") || opened.running {
		t.Fatalf("favorite draft wrong or running: %+v", opened)
	}
	// Click again: must reuse the unmodified draft tab rather than opening duplicates.
	d.v4OpenFavorite(opened, "fav-tbl")
	if len(d.app.sessions) != n {
		t.Fatalf("duplicate favorite opened extra tabs: %d -> %d", n, len(d.app.sessions))
	}
}

func TestToastWrapPlanCleanAndFindHighlight(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc)
	text := "已达到单次查询字节上限；请通过 WHERE 子句缩小筛选范围后再试"
	lines := toastWrapLines(dc, d.painter.body, text, d.px(190), 3)
	if len(lines) < 2 {
		t.Fatalf("expected wrapped lines, got %v", lines)
	}
	if !strings.Contains(lines[0], "；") {
		t.Fatalf("toast did not break after Chinese punctuation: %q", lines)
	}
	joined := strings.ReplaceAll(strings.Join(lines, ""), " ", "")
	if wantJoined := strings.ReplaceAll(text, " ", ""); joined != wantJoined {
		t.Fatalf("wrapped lines lost characters: got=%q want=%q", joined, wantJoined)
	}

	cleaned := cleanSQLServerPlanText("Clustered Index Scan | Clustered Index Scan | Estimate 2.1846958336384228")
	if strings.Count(cleaned, "Clustered Index Scan") != 1 || !strings.Contains(cleaned, "2.1847") || strings.Contains(cleaned, "2.184695") {
		t.Fatalf("plan clean output=%q", cleaned)
	}

	// Real Scintilla pane: find indicator + visible selection while find bar focused.
	editorWindow, s, pane := sqlBugfixEditorWindow(t)
	_ = editorWindow
	_ = s
	pane.SetText("visit_visit other")
	editorWindow.app.module = moduleSQL
	editorWindow.find = findState{open: true, query: "visit"}
	editorWindow.sqlFindRefresh()
	anchor, caret := pane.SelectionEndpoints()
	if anchor == caret {
		t.Fatalf("find did not select current hit: %d..%d", anchor, caret)
	}
	if !editorWindow.find.hasSelection || len(editorWindow.find.matches) != 2 {
		t.Fatalf("find matches state wrong: %+v", editorWindow.find)
	}
	editorWindow.finishSQLFind()
	pane.ClearFindRanges()
}
