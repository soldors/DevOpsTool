package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/soldors/winui/uitest"
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/credentials"
)

func p19ScopeWindow(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.app.sidebarFilter = "KEEP-ME"
	d.dpi = 96
	return d, s
}

func p19ScopeFixture(n int) []scopeFilterItem {
	items := make([]scopeFilterItem, 0, n+5)
	for i := 0; i < n; i++ {
		items = append(items, scopeFilterItem{
			name: fmt.Sprintf("tbl_%04d", i), schema: "public", database: "orders",
			kind: browse.ExplorerTable, detail: "1.0k 行",
		})
	}
	items = append(items,
		scopeFilterItem{nodeID: "n_biz", name: "biz_visit_info", schema: "public", database: "orders", kind: browse.ExplorerTable, detail: "1.2k 行"},
		scopeFilterItem{nodeID: "n_biz_v", name: "BIZ_VISIT_INFO_V", schema: "public", database: "orders", kind: browse.ExplorerView},
		scopeFilterItem{nodeID: "n_cn", name: "患者信息", schema: "public", database: "orders", kind: browse.ExplorerView, detail: "中文"},
		scopeFilterItem{name: "biz_visit_info", schema: "other_schema", database: "orders", kind: browse.ExplorerTable},
		scopeFilterItem{nodeID: "n_target", name: "zz_target", schema: "public", database: "orders", kind: browse.ExplorerTable},
	)
	return items
}

func p19ScopeState(n int) *scopeFilterState {
	return &scopeFilterState{
		connID: "pg1", connName: "orders-prod", database: "orders", schema: "public",
		all: p19ScopeFixture(n), sel: -1,
	}
}

func p19ScopeRowIndex(st *scopeFilterState, name string) int {
	for i := 0; i < len(st.ui.rowKeys); i++ {
		mi := st.matched[st.scroll.scroll+i]
		if mi >= 0 && mi < len(st.all) && st.all[mi].name == name {
			return i
		}
	}
	return -1
}

func TestP19ScopeFilter960VirtualSearchMultiSelectAndLocate(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := p19ScopeWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	s.explorer.nodes["n_target"] = &explorerNode{
		id: "n_target", asset: s.assetID, label: "zz_target",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: "zz_target"},
	}
	st := p19ScopeState(960)
	p19ActivateOwner(d.hwnd)
	d.openScopeFilterModal(st)
	if !d.modal.open || d.modal.kind != modalScopeFilter || d.modal.winuiWin == nil || st.ui == nil {
		t.Fatal("scope filter modal did not open as a WinUI owned window")
	}
	if d.modal.title != "筛选对象" || d.modal.width != d.px(600) {
		t.Fatalf("scope modal geometry/title changed: %q %d", d.modal.title, d.modal.width)
	}
	h := snapshotOwnedModal(t, d)
	// Force a deterministic 600x460 logical owned window so at least four
	// rows are visible regardless of the test desktop work area.
	mdpi := d.modal.winuiWin.DPI()
	wapi.MoveWindow(h, 0, 0, (600*mdpi+48)/96, (460*mdpi+48)/96, false)
	if d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("resize scope modal failed")
	}
	ui := st.ui
	if len(st.matched) != 964 || len(st.all) != 965 {
		t.Fatalf("initial 960+ scope counts: matched=%d all=%d", len(st.matched), len(st.all))
	}
	if ui.visible < 1 || len(ui.rowRects) != ui.visible || len(ui.rowRects) >= 100 {
		t.Fatalf("list was not virtualized: visible=%d rows=%d", ui.visible, len(ui.rowRects))
	}
	if ui.visible < 5 {
		t.Fatalf("scope modal too short to exercise row selection: visible=%d", ui.visible)
	}
	if ui.rowKeys[0] != st.itemKey(st.all[st.matched[st.scroll.scroll]]) {
		t.Fatal("first rendered row is not keyed by the stable object key")
	}
	edits := p19OwnedModalEdits(t, d)
	if len(edits) != 1 || p19FocusWindow() != edits[0] {
		t.Fatalf("search native edit/focus missing: edits=%d focus=%x", len(edits), p19FocusWindow())
	}
	search := edits[0]
	// Tab moves from the native search to focusable custom controls;
	// Shift+Tab returns to the search edit.
	p19SendKey(search, vkTabKey, 0)
	_ = d.modal.winuiWin.Snapshot()
	if p19FocusWindow() == search {
		t.Fatal("Tab did not leave the search edit")
	}
	p19SetShiftState(true)
	p19SendKey(h, vkTabKey, 0)
	p19SetShiftState(false)
	_ = d.modal.winuiWin.Snapshot()
	if p19FocusWindow() != search {
		t.Fatalf("Shift+Tab did not return to search edit: focus=%x want=%x", p19FocusWindow(), search)
	}

	// Chinese search through the native edit, strict schema and kind counts.
	p19SetEditText(search, "患者")
	if d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("snapshot after Chinese search failed")
	}
	if st.filter != "患者" || len(st.matched) != 1 || st.all[st.matched[0]].name != "患者信息" {
		t.Fatalf("Chinese search failed: filter=%q matched=%d", st.filter, len(st.matched))
	}
	p19SetEditText(search, "biz_visit_info")
	if d.modal.winuiWin.Snapshot() == nil || len(st.matched) != 2 {
		t.Fatalf("same-name multi-schema search failed: matched=%d", len(st.matched))
	}
	for _, mi := range st.matched {
		if st.all[mi].schema != "public" {
			t.Fatalf("cross-schema item leaked: %+v", st.all[mi])
		}
	}
	// Type capsule filters to the single public table.
	clickOwnedModal(t, d, ui.chipRects[scopeKindTable])
	if d.modal.winuiWin.Snapshot() == nil || st.kindIdx != scopeKindTable || len(st.matched) != 1 || st.all[st.matched[0]].kind != browse.ExplorerTable {
		t.Fatalf("table capsule filter failed: kind=%d matched=%d", st.kindIdx, len(st.matched))
	}
	clickOwnedModal(t, d, ui.chipRects[scopeKindAll])
	p19SetEditText(search, "")
	if d.modal.winuiWin.Snapshot() == nil || st.kindIdx != scopeKindAll || len(st.matched) != 964 {
		t.Fatalf("clear filters failed: kind=%d matched=%d", st.kindIdx, len(st.matched))
	}
	// No match: empty state, no active item, disabled action clicks do nothing.
	p19SetEditText(search, "zzz_no_such_object")
	if d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("snapshot after no-match filter failed")
	}
	if len(st.matched) != 0 || st.sel != -1 || len(ui.rowRects) != 0 {
		t.Fatalf("no-match state wrong: matched=%d sel=%d rows=%d", len(st.matched), st.sel, len(ui.rowRects))
	}
	locateR := ui.btnLocate
	clickOwnedModal(t, d, locateR)
	if !d.modal.open || d.focusAfterPaint.kind != "" {
		t.Fatalf("disabled locate acted without an active item: open=%v action=%+v", d.modal.open, d.focusAfterPaint)
	}
	p19SetEditText(search, "")
	if d.modal.winuiWin.Snapshot() == nil || len(st.matched) != 964 {
		t.Fatal("restore list after no-match failed")
	}

	// Mouse selection: plain, Ctrl toggle/desel, Shift range; stable keys.
	clickOwnedModal(t, d, ui.rowRects[0])
	_ = d.modal.winuiWin.Snapshot()
	if st.sel != 0 || len(st.selectedKeys) != 1 || !st.selectedKeys[st.itemKey(st.all[st.matched[0]])] {
		t.Fatalf("plain row click state=%d keys=%v", st.sel, st.selectedKeys)
	}
	row2 := ui.rowRects[2]
	p19ClickOwnedModalMods(t, d, row2, true, false)
	_ = d.modal.winuiWin.Snapshot()
	if st.sel != 2 || len(st.selectedKeys) != 2 {
		t.Fatalf("Ctrl-click multi-select failed: sel=%d keys=%d", st.sel, len(st.selectedKeys))
	}
	active2 := st.itemKey(st.all[st.matched[2]])
	p19ClickOwnedModalMods(t, d, row2, true, false)
	_ = d.modal.winuiWin.Snapshot()
	if st.sel != -1 || len(st.selectedKeys) != 1 || st.selectedKeys[active2] {
		t.Fatalf("Ctrl deselect active failed: sel=%d keys=%v", st.sel, st.selectedKeys)
	}
	if _, ok := d.scopeFilterCurrent(); ok {
		t.Fatal("deselected list still reported a current item")
	}
	clickOwnedModal(t, d, ui.btnLocate)
	if !d.modal.open || d.focusAfterPaint.kind != "" {
		t.Fatal("locate acted when no current item was active")
	}
	clickOwnedModal(t, d, ui.rowRects[0])
	_ = d.modal.winuiWin.Snapshot()
	p19ClickOwnedModalMods(t, d, ui.rowRects[3], false, true)
	_ = d.modal.winuiWin.Snapshot()
	if len(st.selectedKeys) != 4 || st.sel != 3 {
		t.Fatalf("Shift range selection failed: sel=%d selected=%d", st.sel, len(st.selectedKeys))
	}
	for i := 0; i < 4; i++ {
		if !st.selectedKeys[st.itemKey(st.all[st.matched[i]])] {
			t.Fatalf("Shift range missing row %d", i)
		}
	}
	if d.app.sidebarFilter != "KEEP-ME" {
		t.Fatalf("sidebar filter mutated: %q", d.app.sidebarFilter)
	}
	// Re-clicking the active category keeps the old behavior: clear the active
	// item and all list selection.
	clickOwnedModal(t, d, ui.chipRects[scopeKindAll])
	_ = d.modal.winuiWin.Snapshot()
	if st.kindIdx != scopeKindAll || st.sel != -1 || len(st.selectedKeys) != 0 {
		t.Fatalf("clicking active category did not clear selection: kind=%d sel=%d selected=%d", st.kindIdx, st.sel, len(st.selectedKeys))
	}

	// Scroll to the last item, locate the explicit current item after scroll.
	for range 500 {
		p19Wheel(h, -120)
	}
	if d.modal.winuiWin.Snapshot() == nil || st.scroll.scroll != st.scroll.maxScroll || st.scroll.scroll <= 0 {
		t.Fatalf("wheel did not reach list end: scroll=%d max=%d", st.scroll.scroll, st.scroll.maxScroll)
	}
	targetRow := p19ScopeRowIndex(st, "zz_target")
	if targetRow < 0 || targetRow >= len(ui.rowRects) {
		t.Fatalf("target not visible after scroll: row=%d rows=%d", targetRow, len(ui.rowRects))
	}
	clickOwnedModal(t, d, ui.rowRects[targetRow])
	_ = d.modal.winuiWin.Snapshot()
	cur, ok := d.scopeFilterCurrent()
	if !ok || cur.name != "zz_target" || st.sel != len(st.matched)-1 || len(st.selectedKeys) != 1 {
		t.Fatalf("scrolled current item wrong: ok=%v cur=%+v sel=%d selected=%d", ok, cur, st.sel, len(st.selectedKeys))
	}
	// Focus returns to the native search edit after mouse selection.
	if p19FocusWindow() != search {
		t.Fatalf("focus after row click=%x want search edit %x", p19FocusWindow(), search)
	}
	p19SendKey(search, vkReturn, 0)
	if d.modal.open || !isWindowEnabledTest(d.hwnd) || d.focusAfterPaint.kind != "explorer-select" || d.focusAfterPaint.a != "n_target" {
		t.Fatalf("Enter locate failed: open=%v enabled=%v action=%+v", d.modal.open, isWindowEnabledTest(d.hwnd), d.focusAfterPaint)
	}
	if d.app.toast != "已定位对象 zz_target" {
		t.Fatalf("locate toast=%q", d.app.toast)
	}
	if p19FocusWindow() != d.hwnd {
		t.Fatalf("focus after locate close=%x want owner=%x", p19FocusWindow(), d.hwnd)
	}

	// IME priority on the native search edit: composition consumes arrows,
	// Enter and the first Esc; the second non-composing Esc closes.
	d.focusAfterPaint = action{}
	st = p19ScopeState(20)
	p19ActivateOwner(d.hwnd)
	d.openScopeFilterModal(st)
	if !d.modal.open || st.ui == nil {
		t.Fatal("IME reopen failed")
	}
	edits = p19OwnedModalEdits(t, d)
	if len(edits) != 1 {
		t.Fatalf("IME reopen native edits=%d", len(edits))
	}
	search = edits[0]
	p19SetEditText(search, "biz_visit_info")
	_ = d.modal.winuiWin.Snapshot()
	if len(st.matched) != 2 || st.sel != -1 {
		t.Fatalf("IME premise wrong: matched=%d sel=%d", len(st.matched), st.sel)
	}
	wapi.SendMessageW(search, 0x010D, 0, 0) // WM_IME_STARTCOMPOSITION
	p19SendKey(search, vkDown, 0)
	wapi.SendMessageW(search, wapi.WM_KEYDOWN, vkReturn, 0)
	p19SendKey(search, vkEscape, 0)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || st.sel != -1 || nativeEditText(search) != "biz_visit_info" || d.focusAfterPaint.kind != "" {
		t.Fatalf("composing keys leaked to list: open=%v sel=%d text=%q action=%+v", d.modal.open, st.sel, nativeEditText(search), d.focusAfterPaint)
	}
	wapi.SendMessageW(search, 0x010E, 0, 0) // WM_IME_ENDCOMPOSITION
	p19SendKey(search, vkDown, 0)
	_ = d.modal.winuiWin.Snapshot()
	if st.sel != 0 {
		t.Fatalf("non-composing Down did not select first match: sel=%d", st.sel)
	}
	p19SendKey(search, vkEscape, 0)
	if d.modal.open || !isWindowEnabledTest(d.hwnd) || p19FocusWindow() != d.hwnd {
		t.Fatalf("non-composing Esc did not close/restore owner: open=%v enabled=%v focus=%x", d.modal.open, isWindowEnabledTest(d.hwnd), p19FocusWindow())
	}
}

func TestP19ScopeFilterOpenPreservesContextAndPolicy(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := p19ScopeWindow(t)
	defer d.closeModal()
	db := s.explorer.nodes[explorerRootID("pg1")+"/db:orders"]
	schema := db
	if db == nil {
		t.Fatal("test session database node missing")
	}
	if kids := db.children; len(kids) > 0 {
		if sch := s.explorer.nodes[kids[0]]; sch != nil {
			schema = sch
		}
	}
	schema.entry.Name = "public"
	db.open = true
	if schema != db {
		schema.open = true
	}
	rec, ok := d.connections().Get("pg1")
	if !ok {
		t.Fatal("test connection asset missing")
	}
	wantPolicy := d.ResolveEffectiveReadOnly(s, rec)
	p19ActivateOwner(d.hwnd)
	d.openScopeFilter(s, schema)
	if !d.modal.open || d.modal.winuiWin == nil || d.modal.scopeFilter == nil {
		t.Fatal("openScopeFilter did not open WinUI modal")
	}
	st := d.modal.scopeFilter
	if st.connID != "pg1" || st.connName != "orders-prod" || st.database != "orders" || st.schema != "public" || st.policy != wantPolicy {
		t.Fatalf("scope context/policy changed: %+v wantPolicy=%v", st, wantPolicy)
	}
	if d.app.sidebarFilter != "KEEP-ME" {
		t.Fatalf("openScopeFilter touched sidebar filter: %q", d.app.sidebarFilter)
	}
	if len(st.matched) == 0 {
		t.Fatal("loaded explorer nodes were not collected into the scope list")
	}
	for _, mi := range st.matched {
		if st.all[mi].database != "orders" {
			t.Fatalf("collected scope item lost database identity: %+v", st.all[mi])
		}
	}
}

func TestP19ScopeFilterClosePathsAndOwnerReset(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p19ScopeWindow(t)
	defer d.closeModal()
	for _, mode := range []string{"wmClose", "scClose", "closeButton", "esc"} {
		st := p19ScopeState(12)
		p19ActivateOwner(d.hwnd)
		d.openScopeFilterModal(st)
		if !d.modal.open || st.ui == nil {
			t.Fatalf("%s: reopen failed", mode)
		}
		h := snapshotOwnedModal(t, d)
		switch mode {
		case "wmClose":
			wapi.SendMessageW(h, wmClose, 0, 0)
		case "scClose":
			wapi.SendMessageW(h, 0x0112, 0xF060, 0)
		case "closeButton":
			clickOwnedModal(t, d, st.ui.btnClose)
		case "esc":
			p19SendKey(h, vkEscape, 0)
		}
		if d.modal.open || d.modal.winuiWin != nil || !isWindowEnabledTest(d.hwnd) || p19FocusWindow() != d.hwnd {
			t.Fatalf("%s: close/focus restore failed: open=%v enabled=%v focus=%x", mode, d.modal.open, isWindowEnabledTest(d.hwnd), p19FocusWindow())
		}
	}
	// Owner destruction resets state even without an explicit Close.
	od, _ := polishModalWindow(t)
	st := &scopeFilterState{connName: "c", database: "db", schema: "dbo", all: scopeTestItems(), sel: -1}
	od.openScopeFilterModal(st)
	if !od.modal.open || st.ui == nil {
		t.Fatal("owner-close fixture did not open")
	}
	snapshotOwnedModal(t, od)
	wapi.DestroyWindow(od.hwnd)
	if od.modal.open || od.modal.winuiWin != nil || od.modal.scopeFilter != nil {
		t.Fatalf("owner destruction left scope state: open=%v state=%v", od.modal.open, od.modal.scopeFilter != nil)
	}
}

type p19ScopeCatalogFake struct {
	mu      sync.Mutex
	gate    <-chan struct{}
	entries map[browse.ExplorerKind][]browse.ExplorerEntry
	err     error
	calls   int
}

func (f *p19ScopeCatalogFake) Explore(ctx context.Context, _ core.Target, _ core.Secrets, req browse.ExplorerRequest, paging core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, core.Paging{}, ctx.Err()
		}
	}
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if f.err != nil {
		return nil, core.Paging{}, f.err
	}
	list := f.entries[req.Kind]
	off, limit := paging.Offset, paging.Limit
	if limit <= 0 {
		limit = 1000
	}
	if off < 0 {
		off = 0
	}
	if off >= len(list) {
		return nil, core.Paging{}, nil
	}
	end := min(len(list), off+limit)
	return append([]browse.ExplorerEntry(nil), list[off:end]...), core.Paging{}, nil
}

func p19ScopeEntries(kind browse.ExplorerKind, names ...string) []browse.ExplorerEntry {
	out := make([]browse.ExplorerEntry, 0, len(names))
	for _, name := range names {
		out = append(out, browse.ExplorerEntry{
			Kind: kind, Name: name, Schema: "dbo", Database: "db", Detail: "catalog",
		})
	}
	return out
}

func p19ScopeInstallLive(t *testing.T, d *nativeWindow) *liveWorkbench {
	t.Helper()
	dir := t.TempDir()
	assetsStore, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := assetsStore.Save(assets.Record{
		ID: "c1", Name: "conn", Environment: core.EnvTesting, Driver: core.DriverMSSQL, Host: "db.test", Port: 1433,
		Database: "db", CredentialRef: "cred://scope",
	}); err != nil {
		t.Fatal(err)
	}
	credsStore, err := credentials.Open(filepath.Join(dir, "creds.json"), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if err := credsStore.Put("cred://scope", credentials.KindPassword, map[string]string{"password": "scope-secret"}); err != nil {
		t.Fatal(err)
	}
	wb := &liveWorkbench{assets: assetsStore, creds: credsStore, explorers: map[core.Driver]browse.ExplorerCatalogReader{}}
	d.live = wb
	d.app.assets = []asset{{id: "c1", name: "conn", driver: "SQL Server", kind: moduleSQL, readOnly: true}}
	return wb
}

func p19DrainScopePosted(t *testing.T, d *nativeWindow) {
	t.Helper()
	p19WaitUntil(t, 2*time.Second, func() bool {
		d.eventMu.Lock()
		n := len(d.pending)
		d.eventMu.Unlock()
		return n > 0
	}, "scope catalog result was not posted to the owner UI queue")
	d.drainPending()
}

func p19ScopeNames(items []scopeFilterItem) map[string]scopeFilterItem {
	out := make(map[string]scopeFilterItem, len(items))
	for _, it := range items {
		out[it.schema+"."+it.name] = it
	}
	return out
}

func TestP19ScopeFilterCatalogLateSupersedeFailureRetry(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p19ScopeWindow(t)
	defer d.closeModal()
	wb := p19ScopeInstallLive(t, d)
	drv := core.DriverMSSQL
	st := &scopeFilterState{
		connID: "c1", connName: "conn", database: "db", schema: "dbo", sel: -1,
		all: []scopeFilterItem{{nodeID: "n1", name: "shared_table", schema: "dbo", database: "db", kind: browse.ExplorerTable, detail: "tree"}},
	}
	gate1 := make(chan struct{})
	slow1 := &p19ScopeCatalogFake{gate: gate1, entries: map[browse.ExplorerKind][]browse.ExplorerEntry{
		browse.ExplorerTable: p19ScopeEntries(browse.ExplorerTable, "shared_table", "stale_only"),
	}}
	wb.explorers[drv] = slow1
	p19ActivateOwner(d.hwnd)
	d.openScopeFilterModal(st)
	if !d.modal.open || st.ui == nil {
		t.Fatal("catalog fixture modal did not open")
	}
	d.scopeFilterLoadCatalog(st)
	// Late result after close must not touch the closed state.
	d.closeModal()
	close(gate1)
	p19DrainScopePosted(t, d)
	if names := p19ScopeNames(st.all); names["dbo.stale_only"].name != "" || names["dbo.shared_table"].nodeID != "n1" {
		t.Fatalf("late result after close polluted state: %+v", st.all)
	}

	// Reopen, start slow load, supersede with a fast load; the stale completion
	// must not merge after the newer generation already completed.
	p19ActivateOwner(d.hwnd)
	d.openScopeFilterModal(st)
	if !d.modal.open {
		t.Fatal("catalog reopen failed")
	}
	gate2 := make(chan struct{})
	slow2 := &p19ScopeCatalogFake{gate: gate2, entries: map[browse.ExplorerKind][]browse.ExplorerEntry{
		browse.ExplorerTable: p19ScopeEntries(browse.ExplorerTable, "late_after_reopen"),
	}}
	wb.explorers[drv] = slow2
	d.scopeFilterLoadCatalog(st)
	fast := &p19ScopeCatalogFake{entries: map[browse.ExplorerKind][]browse.ExplorerEntry{
		browse.ExplorerTable: p19ScopeEntries(browse.ExplorerTable, "shared_table", "fresh_table"),
		browse.ExplorerView:  p19ScopeEntries(browse.ExplorerView, "fresh_view"),
	}}
	wb.explorers[drv] = fast
	d.scopeFilterLoadCatalog(st)
	p19DrainScopePosted(t, d)
	if st.loadingCatalog {
		t.Fatal("loadingCatalog remained true after fast catalog result")
	}
	names := p19ScopeNames(st.all)
	if names["dbo.shared_table"].nodeID != "n1" || names["dbo.fresh_table"].name == "" ||
		names["dbo.fresh_view"].name == "" || names["dbo.late_after_reopen"].name != "" {
		t.Fatalf("superseded merge wrong: %+v", st.all)
	}
	if d.modal.winuiWin.Snapshot() == nil || len(st.matched) != 3 {
		t.Fatalf("fresh catalog did not refresh list: matched=%d", len(st.matched))
	}
	close(gate2)
	p19DrainScopePosted(t, d)
	if names := p19ScopeNames(st.all); names["dbo.late_after_reopen"].name != "" || st.loadingCatalog {
		t.Fatalf("stale generation polluted newer window: %+v loading=%v", st.all, st.loadingCatalog)
	}

	// Failure keeps existing items and clears loading; a retry succeeds.
	before := len(st.all)
	wb.explorers[drv] = &p19ScopeCatalogFake{err: errors.New("catalog offline")}
	d.scopeFilterLoadCatalog(st)
	p19DrainScopePosted(t, d)
	if st.loadingCatalog || len(st.all) != before || d.modal.winuiWin.Snapshot() == nil {
		t.Fatalf("failed catalog changed state or loading: loading=%v all=%d want=%d", st.loadingCatalog, len(st.all), before)
	}
	wb.explorers[drv] = &p19ScopeCatalogFake{entries: map[browse.ExplorerKind][]browse.ExplorerEntry{
		browse.ExplorerTable: p19ScopeEntries(browse.ExplorerTable, "retry_table"),
	}}
	d.scopeFilterLoadCatalog(st)
	p19DrainScopePosted(t, d)
	names = p19ScopeNames(st.all)
	if st.loadingCatalog || names["dbo.retry_table"].name == "" || names["dbo.late_after_reopen"].name != "" {
		t.Fatalf("retry catalog merge wrong: %+v loading=%v", st.all, st.loadingCatalog)
	}
	if !d.modal.open || d.modal.winuiWin.Snapshot() == nil || len(st.matched) != 4 {
		t.Fatalf("retry did not keep modal/list healthy: open=%v matched=%d", d.modal.open, len(st.matched))
	}
}

func TestP19ScopeFilterThemesDPIAndHandles(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p19ScopeWindow(t)
	defer d.closeModal()
	oldDPI := gDPI
	defer func() { gDPI = oldDPI }()
	d.app.settings.UIScale = 100
	corner := map[bool][4]uint8{}

	open := func(dark bool) (*scopeFilterState, uintptr) {
		t.Helper()
		d.app.theme = newTheme(dark)
		st := p19ScopeState(12)
		p19ActivateOwner(d.hwnd)
		d.openScopeFilterModal(st)
		if !d.modal.open || st.ui == nil || d.modal.winuiWin == nil {
			t.Fatalf("dark=%v: scope open failed", dark)
		}
		h := snapshotOwnedModal(t, d)
		edits := p19OwnedModalEdits(t, d)
		if len(edits) != 1 {
			t.Fatalf("dark=%v: search edits=%d", dark, len(edits))
		}
		p19SetEditText(edits[0], "患者")
		shot := d.modal.winuiWin.Snapshot()
		if shot == nil {
			t.Fatalf("dark=%v: snapshot nil", dark)
		}
		if corner[dark] == [4]uint8{} {
			r, g, b, _ := shot.RGBAAt(2, 2).RGBA()
			corner[dark] = [4]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0}
		}
		if len(st.matched) != 1 || st.all[st.matched[0]].name != "患者信息" {
			t.Fatalf("dark=%v: Chinese filter drifted: %d", dark, len(st.matched))
		}
		// Narrow reflow: chips and footer actions stay inside the window without overlap.
		mdpi := d.modal.winuiWin.DPI()
		wapi.MoveWindow(h, 0, 0, (360*mdpi+48)/96, (360*mdpi+48)/96, false)
		narrow := d.modal.winuiWin.Snapshot()
		if narrow == nil {
			t.Fatalf("dark=%v: narrow snapshot nil", dark)
		}
		nW := int32(narrow.Bounds().Dx())
		if st.ui.btnLocate.Left < 0 || st.ui.btnClose.Right > nW || st.ui.btnLocate.Right > st.ui.btnPreview.Left ||
			st.ui.btnPreview.Right > st.ui.btnDDL.Left || st.ui.btnDDL.Right > st.ui.btnClose.Left ||
			len(st.ui.chipRects) != len(scopeFilterKindLabels) || st.ui.chipRects[len(st.ui.chipRects)-1].Right > nW {
			t.Fatalf("dark=%v: narrow scope layout overflow/overlap: W=%d locate=%+v preview=%+v ddl=%+v close=%+v chips=%+v",
				dark, nW, st.ui.btnLocate, st.ui.btnPreview, st.ui.btnDDL, st.ui.btnClose, st.ui.chipRects)
		}
		wapi.MoveWindow(h, 0, 0, (600*mdpi+48)/96, (scopeFilterHeightDip(d)*mdpi+48)/96, false)
		if d.modal.winuiWin.Snapshot() == nil {
			t.Fatalf("dark=%v: restore snapshot nil", dark)
		}
		return st, h
	}
	for _, dark := range []bool{false, true} {
		st, h := open(dark)
		w := d.modal.winuiWin
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.MoveWindow(h, 0, 0, d.px(600), d.px(scopeFilterHeightDip(d)), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			if w.DPI() != dpi || d.dpi != dpi || w.Snapshot() == nil {
				t.Fatalf("dark=%v dpi=%d: host did not rescale: %d/%d", dark, dpi, w.DPI(), d.dpi)
			}
			edits := p19OwnedModalEdits(t, d)
			if len(edits) != 1 || !wapi.IsWindowVisible(edits[0]) || nativeEditText(edits[0]) != "患者" || st.ui.search.Value != "患者" {
				t.Fatalf("dark=%v dpi=%d: search draft lost: edits=%d text=%q", dark, dpi, len(edits), nativeEditText(edits[0]))
			}
			if flatEditBoundFont(edits[0]) == 0 {
				t.Fatalf("dark=%v dpi=%d: search edit has no font", dark, dpi)
			}
			if st.ui.searchR.Left != d.px(24) || st.ui.searchR.Right <= st.ui.searchR.Left {
				t.Fatalf("dark=%v dpi=%d: stale search rect=%+v", dark, dpi, st.ui.searchR)
			}
			x, y, cw, ch := p19ControlRect(edits[0], h)
			r := st.ui.searchR
			if int32(x) < r.Left || int32(y) < r.Top || int32(x)+int32(cw) > r.Right || int32(y)+int32(ch) > r.Bottom || cw <= 0 || ch <= 0 {
				t.Fatalf("dark=%v dpi=%d: native search rect %d,%d %dx%d outside shell %+v", dark, dpi, x, y, cw, ch, r)
			}
			if p19FocusWindow() != edits[0] {
				t.Fatalf("dark=%v dpi=%d: focus lost from search edit: focus=%x want=%x", dark, dpi, p19FocusWindow(), edits[0])
			}
		}
		d.closeModal()
	}
	if corner[false] == corner[true] {
		t.Fatalf("scope light/dark snapshots identical: %v", corner)
	}

	cycle := func(i int) {
		t.Helper()
		dark := i%2 == 1
		d.app.theme = newTheme(dark)
		st := p19ScopeState(12)
		p19ActivateOwner(d.hwnd)
		d.openScopeFilterModal(st)
		if !d.modal.open || st.ui == nil {
			t.Fatalf("cycle %d: open failed", i)
		}
		h := snapshotOwnedModal(t, d)
		w := d.modal.winuiWin
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.MoveWindow(h, 0, 0, d.px(600), d.px(scopeFilterHeightDip(d)), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			if w.Snapshot() == nil {
				t.Fatalf("cycle %d dpi %d: snapshot nil", i, dpi)
			}
		}
		for range 30 {
			p19Wheel(h, -120)
		}
		_ = w.Snapshot()
		clickOwnedModal(t, d, st.ui.btnClose)
		if d.modal.open || !isWindowEnabledTest(d.hwnd) {
			t.Fatalf("cycle %d: close failed", i)
		}
	}
	for i := range 4 {
		cycle(i)
	}
	flushIconGDI.Call()
	beforeG, beforeU, err := uitest.StableHandleBaseline(func() (int, int) { return gdiHandleCount(), userHandleCount() })
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		cycle(i)
	}
	flushIconGDI.Call()
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("P19 scope filter 10 cycles: GDI %d -> %d, USER %d -> %d", beforeG, afterG, beforeU, afterU)
	if beforeG <= 0 || beforeU <= 0 || afterG > beforeG || afterU > beforeU {
		t.Fatalf("P19 scope filter handle growth: GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	}
}

func TestP19ScopeFilterStaleSessionAndReusedNode(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := p19ScopeWindow(t)
	defer d.closeModal()
	st := p19ScopeState(0)
	d.openScopeFilterModal(st)
	st.sel = 0
	item, ok := d.scopeFilterCurrent()
	if !ok || item.nodeID == "" {
		t.Fatal("missing initial selection")
	}
	idx := d.app.active
	d.app.sessions[idx] = &session{assetID: s.assetID}
	defer func() { d.app.sessions[idx] = s }()
	if _, ok = d.scopeFilterCurrent(); ok {
		t.Fatal("selection escaped to another session")
	}
	d.closeAndLocateScopeItem(item)
	if !d.modal.open {
		t.Fatal("stale Enter closed the modal")
	}
	d.app.sessions[idx] = s
	s.explorer.nodes[item.nodeID] = &explorerNode{asset: "ms1", id: item.nodeID}
	if _, ok = d.scopeFilterCurrent(); ok {
		t.Fatal("resolved a node on another connection")
	}
	d.closeAndLocateScopeItem(item)
	if !d.modal.open || d.focusAfterPaint.kind == "explorer-select" {
		t.Fatal("located a node on a different connection")
	}
}
