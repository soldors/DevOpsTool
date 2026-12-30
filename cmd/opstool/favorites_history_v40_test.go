package main

// favorites_history_v40_test.go · 收藏/历史高密度行、筛选、状态落盘与片段弹窗几何。

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	coreexec "opstool/internal/core/exec"
	"opstool/internal/sqlstore"
)

func TestV40HistoryStatusesAndMetricsAtTerminal(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	dir := t.TempDir()
	d.historyStore = sqlstore.OpenHistory(filepath.Join(dir, "sql_history.jsonl"))
	run := func(runID string, status status, result *resultSnapshot, msg string, diag *coreexec.Diagnostic) {
		s.runID = runID
		d.beginSQLHistory(s, "SELECT "+runID)
		d.onRunEvent(runEvent{sessionID: s.id, runID: runID, kind: evtResult, status: status,
			result: result, message: msg, diagnostic: diag})
	}
	run("ok", statusDone, &resultSnapshot{eivedRows: 7, elapsed: 42 * time.Millisecond}, "", nil)
	run("blocked", statusFailed, nil, "permission denied", &coreexec.Diagnostic{
		ErrorKind: core.ErrPermission, Message: "数据库拒绝本次只读操作"})
	run("cancel", statusCanceled, nil, "已取消本次查询", nil)
	entries := d.historyStore.Entries()
	if len(entries) != 3 {
		t.Fatalf("history entries=%d", len(entries))
	}
	if entries[0].Status != sqlstore.HistorySuccess || entries[0].RowCount != 7 || entries[0].DurationMs != 42 {
		t.Fatalf("success entry=%+v", entries[0])
	}
	if entries[1].Status != sqlstore.HistoryBlockedRO || !strings.Contains(entries[1].ErrorMsg, "只读") {
		t.Fatalf("blocked entry=%+v", entries[1])
	}
	if entries[2].Status != sqlstore.HistoryCanceled || entries[2].DurationMs < 0 {
		t.Fatalf("cancel entry=%+v", entries[2])
	}
	if s.runSQL != "" {
		t.Fatalf("run snapshot not cleared: %q", s.runSQL)
	}
}

func TestV40DenseFavoriteRowsAndSubfilters(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	dir := t.TempDir()
	d.favoritesStore = sqlstore.OpenFavorites(filepath.Join(dir, "favorites.json"))
	if err := d.favoritesStore.Upsert(sqlstore.FavoriteItem{
		Kind: sqlstore.FavoriteKindObject, ID: "obj-persist", Title: "orders", Pinned: true,
		ConnID: "pg1", Database: "orders", Schema: "public", ObjectName: "orders", ObjectType: "table",
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.favoritesStore.Upsert(sqlstore.FavoriteItem{
		Kind: sqlstore.FavoriteKindSnippet, ID: "snip-1", Title: "本周订单", Group: "常用",
		Dialect: "postgres", SQL: "SELECT * FROM public.orders WHERE created_at > now();",
	}); err != nil {
		t.Fatal(err)
	}
	e := &s.explorer
	e.tab = v4TabFavorites
	// 节点还没加载：持久化对象仍必须显示，不能重启后消失。
	e.nodes = map[string]*explorerNode{}
	content := d.v4VisibleContent(wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}, s)
	rows := d.v4BuildRows(s, content)
	var objects, snippets int
	for _, r := range rows {
		if r.kind == v4RowFav {
			if r.h != d.px(v4FavRowH) {
				t.Fatalf("favorite row height=%d want %d", r.h, d.px(v4FavRowH))
			}
			if r.favID == "snip-1" {
				snippets++
			} else {
				objects++
			}
		}
	}
	if objects != 1 || snippets != 1 {
		t.Fatalf("all filter objects=%d snippets=%d rows=%+v", objects, snippets, rows)
	}
	e.favFilter = 1
	rows = d.v4BuildRows(s, content)
	for _, r := range rows {
		if r.kind == v4RowFav && r.favID == "snip-1" {
			t.Fatal("object filter still shows snippet")
		}
	}
	e.favFilter = 2
	rows = d.v4BuildRows(s, content)
	for _, r := range rows {
		if r.kind == v4RowFav && r.favID != "snip-1" {
			t.Fatalf("snippet filter shows %q", r.favID)
		}
	}
}

func TestV40HistoryGroupsStatusAndCurrentDBFilters(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	e := &s.explorer
	e.tab = v4TabHistory
	now := time.Now()
	e.hist = []explorerHistoryEntry{
		{label: "今天成功", sql: "select 1", at: now, status: sqlstore.HistorySuccess, database: "orders", durationMs: 8, rows: 3},
		{label: "今天失败", sql: "select bad", at: now.Add(-time.Minute), status: sqlstore.HistoryError, database: "orders", errorMsg: "syntax error"},
		{label: "昨天", sql: "select 2", at: now.AddDate(0, 0, -1), status: sqlstore.HistorySuccess, database: "other"},
		{label: "近7天", sql: "select 4", at: now.AddDate(0, 0, -3), status: sqlstore.HistorySuccess, database: "orders"},
		{label: "更早", sql: "select 3", at: now.AddDate(0, 0, -20), status: sqlstore.HistoryBlockedRO, database: "orders"},
	}
	content := d.v4VisibleContent(wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(900)}, s)
	rows := d.v4BuildRows(s, content)
	groups := map[string]bool{}
	for _, r := range rows {
		if r.kind == v4RowSection {
			groups[r.label] = true
		}
		if r.kind == v4RowHist && r.h != d.px(v4HistRowH) {
			t.Fatalf("history row height=%d", r.h)
		}
	}
	for _, want := range []string{"今天", "昨天", "近7天", "更早"} {
		if !groups[want] {
			t.Fatalf("missing group %q in %+v", want, groups)
		}
	}
	e.histFilter = 1
	rows = d.v4BuildRows(s, content)
	for _, r := range rows {
		if r.kind == v4RowHist && r.status != sqlstore.HistorySuccess {
			t.Fatalf("success filter kept %+v", r)
		}
	}
	e.histFilter = 0
	e.histSameDB = true
	s.queryDatabase = "orders"
	rows = d.v4BuildRows(s, content)
	for _, r := range rows {
		if r.kind == v4RowHist && !strings.EqualFold(r.db, "orders") {
			t.Fatalf("current-db filter kept db=%q", r.db)
		}
	}
}

func TestV40SnippetDialogLayoutIs520AtAllDPI(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		d, _ := v4TestSession()
		defer p17ReleaseWindowGDI(d, d.painter)
		d.dpi = dpi
		d.painter = newNativePainter(dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		l := d.snippetLayout()
		if l.width != d.px(520) {
			t.Fatalf("dpi=%d width=%d want %d", dpi, l.width, d.px(520))
		}
		if l.saveR.Right > l.width || l.cancelR.Left < 0 || l.sqlEdit.Bottom > l.hint.Top {
			t.Fatalf("dpi=%d layout overflow: %+v", dpi, l)
		}
		for i, chip := range l.chips {
			if chip.Right > l.width || chip.Left < 0 {
				t.Fatalf("dpi=%d chip %d out of panel: %+v", dpi, i, chip)
			}
		}
		small := d.snippetLayoutSized(d.px(520), d.px(450))
		if small.saveR.Bottom > small.height || small.sqlEdit.Bottom > small.hint.Top {
			t.Fatalf("dpi=%d compressed layout overflow: %+v", dpi, small)
		}
	}
}

func TestV40TooltipTextUsesFullSQL(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.explorer.hist = []explorerHistoryEntry{{sql: "SELECT 1;\nSELECT 2;"}}
	if got := d.historyTooltip(s, "0"); !strings.Contains(got, "SELECT 1") || !strings.Contains(got, "SELECT 2") {
		t.Fatalf("history tooltip=%q", got)
	}
}

func TestV40FavoriteLegacyIDMatchesNodeAndRemoves(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.favoritesStore = sqlstore.OpenFavorites(filepath.Join(t.TempDir(), "favorites.json"))
	leafID := s.explorer.nodes[explorerRootID("pg1")].children[0] + "/schema:public/group:table/t1"
	leaf := s.explorer.nodes[leafID]
	item := sqlstore.FavoriteItem{
		ID: "legacy-object-id", Kind: sqlstore.FavoriteKindObject, Title: "订单别名",
		ConnID: leaf.asset, Database: leaf.entry.Database, Schema: leaf.entry.Schema,
		ObjectName: leaf.entry.Name, ObjectType: "table",
	}
	if err := d.favoritesStore.Upsert(item); err != nil {
		t.Fatal(err)
	}
	s.explorer.tab = v4TabFavorites
	rows := d.v4BuildRows(s, d.v4VisibleContent(wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}, s))
	found := false
	for _, r := range rows {
		if r.kind == v4RowFav {
			found = true
			if r.label != "订单别名" || r.nodeID != leafID {
				t.Fatalf("legacy favorite row=%+v", r)
			}
		}
	}
	if !found {
		t.Fatal("legacy persisted object not shown")
	}
	if !d.isObjectFavorited(&s.explorer, leaf) {
		t.Fatal("natural-key favorite not recognized on node")
	}
	d.v4ToggleFavorite(s, leafID)
	if d.favoritesStore.IsObjectFavorited(leaf.asset, leaf.entry.Database, leaf.entry.Schema, leaf.entry.Name, "table") {
		t.Fatal("toggle did not remove legacy object by natural key")
	}
}

func TestV40FilterBarHits(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.favoritesStore = sqlstore.OpenFavorites("")
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, ID: "s1", Title: "q", SQL: "select 1"})
	edge := d.px(268)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(760)}
	d.layout = d.computeLayout(rect)
	check := func(tab int, want map[string]int) {
		s.explorer.tab = tab
		d.hits.reset()
		d.paintExplorerV4(surface.dc, rect, s)
		got := map[string]int{}
		for _, r := range d.hits.regions {
			got[r.action.kind]++
		}
		for kind, n := range want {
			if got[kind] != n {
				t.Fatalf("tab=%d kind=%s got=%d want=%d all=%v", tab, kind, got[kind], n, got)
			}
		}
	}
	check(v4TabFavorites, map[string]int{"explorer-fav-filter": 3, "explorer-fav": 1})
	s.explorer.hist = []explorerHistoryEntry{{label: "q", sql: "select 1", at: time.Now(), status: sqlstore.HistorySuccess}}
	check(v4TabHistory, map[string]int{"explorer-hist-filter": 3, "explorer-hist-scope": 1, "explorer-hist-clear": 1, "explorer-hist": 1})
}

func TestV40InsertButtonOwnsTheHit(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.favoritesStore = sqlstore.OpenFavorites("")
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{ID: "s1", Kind: sqlstore.FavoriteKindSnippet,
		Title: "q", SQL: "select 1"})
	s.explorer.tab = v4TabFavorites
	edge := d.px(268)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(760)}
	d.layout = d.computeLayout(rect)
	content := d.v4VisibleContent(rect, s)
	x := content.Right - d.px(18)
	y := content.Top + d.px(v4SectionH) + d.px(v4FavRowH)/2
	d.windowHover.move(0, x, y)
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	hit, ok := d.hits.at(x, y)
	if !ok || hit.action.kind != "explorer-fav-insert" || hit.action.a != "s1" {
		t.Fatalf("insert button hit=%+v ok=%v", hit.action, ok)
	}
}

func TestV40ClearHistoryAllSessions(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.historyStore = sqlstore.OpenHistory(filepath.Join(t.TempDir(), "sql_history.jsonl"))
	if err := d.historyStore.Append(sqlstore.SQLHistoryEntry{ID: "h1", SQL: "SELECT 1"}); err != nil {
		t.Fatal(err)
	}
	for _, sess := range d.app.sessions {
		sess.explorer.hist = []explorerHistoryEntry{{id: "h1", sql: "SELECT 1"}}
	}
	d.clearExplorerHistoryNow(s)
	if d.historyStore.Count() != 0 {
		t.Fatalf("store count=%d", d.historyStore.Count())
	}
	for _, sess := range d.app.sessions {
		if len(sess.explorer.hist) != 0 {
			t.Fatalf("session %d history not cleared: %d", sess.id, len(sess.explorer.hist))
		}
	}
}

func TestV40HistoryMenuActionsDeleteAndDetail(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.historyStore = sqlstore.OpenHistory(filepath.Join(t.TempDir(), "sql_history.jsonl"))
	if err := d.historyStore.Append(sqlstore.SQLHistoryEntry{
		ID: "h1", SQL: "SELECT 1", Status: sqlstore.HistorySuccess, Database: "orders",
	}); err != nil {
		t.Fatal(err)
	}
	s.explorer.hist = []explorerHistoryEntry{{
		id: "h1", label: "q", sql: "SELECT 1", at: time.Now(), status: sqlstore.HistorySuccess, database: "orders",
	}}
	d.showExplorerHistoryDetail(s, 0)
	if !d.modal.open || d.modal.kind != modalHistoryDetail || d.modal.historyDetail == nil {
		t.Fatalf("history detail modal did not open: %+v", d.modal.kind)
	}
	if !strings.Contains(d.modal.historyDetail.h.sql, "SELECT 1") || d.modal.title != "执行历史详情" {
		t.Fatalf("detail missing SQL/title: %+v title=%q", d.modal.historyDetail.h, d.modal.title)
	}
	d.closeModal()
	d.deleteExplorerHistory(s, 0)
	if len(s.explorer.hist) != 0 || d.historyStore.Count() != 0 {
		t.Fatalf("delete failed hist=%d store=%d", len(s.explorer.hist), d.historyStore.Count())
	}
}
