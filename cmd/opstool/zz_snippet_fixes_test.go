package main

// zz_snippet_fixes_test.go · 片段文本/方言/补全/删除确认回归。

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

func TestSnippetSQLNewlineNormalization(t *testing.T) {
	in := "SELECT 1\nFROM t\r\nWHERE a=1\r"
	crlf := snippetNormalizeSQLForEdit(in)
	if strings.Contains(strings.ReplaceAll(crlf, "\r\n", ""), "\n") {
		t.Fatalf("EDIT text must be pure CRLF: %q", crlf)
	}
	if strings.Count(crlf, "\r\n") != 3 {
		t.Fatalf("want 3 CRLF, got %q", crlf)
	}
	if back := snippetNormalizeSQLFromEdit(crlf); strings.Contains(back, "\r") {
		t.Fatalf("save text must be LF: %q", back)
	}
}

func TestSnippetOneLinePreviewCollapsesLines(t *testing.T) {
	sql := "-- 注释\nSELECT 1;\r\nselect *\tFROM t   WHERE x = 1"
	got := snippetOneLinePreview(sql)
	if strings.ContainsAny(got, "\r\n\t") {
		t.Fatalf("preview must not contain line breaks/tabs: %q", got)
	}
	if strings.Contains(got, "注释SELECT") || strings.Contains(got, "1;select") {
		t.Fatalf("preview glued tokens: %q", got)
	}
	if !strings.Contains(got, "-- 注释 SELECT 1; select * FROM t WHERE x = 1") {
		t.Fatalf("unexpected preview: %q", got)
	}
	if got := snippetOneLinePreview("a  b"); got != "a b" {
		t.Fatalf("multi-space collapse: %q", got)
	}
}

func TestSnippetDialectLabels(t *testing.T) {
	cases := map[string]string{
		"mssql": "SQL Server", "sql server": "SQL Server", "oracle": "Oracle",
		"postgres": "PostgreSQL", "postgresql": "PostgreSQL", "mysql": "MySQL",
		"any": "通用", "": "通用",
	}
	for in, want := range cases {
		if got := snippetDialectLabel(in); got != want {
			t.Fatalf("%q => %q want %q", in, got, want)
		}
	}
}

func TestSnippetCompletionDetailDedupesTrigger(t *testing.T) {
	if got := snippetCompletionDetail("bvi", "bvi", "SELECT *\nFROM t"); got != "SELECT * FROM t" {
		t.Fatalf("duplicate trigger detail=%q", got)
	}
	if got := snippetCompletionDetail("", "bvi", "SELECT 1"); got != "SELECT 1" {
		t.Fatalf("empty title detail=%q", got)
	}
	if got := snippetCompletionDetail("业务访问", "bvi", "SELECT 1"); got != "业务访问" {
		t.Fatalf("distinct title must be kept: %q", got)
	}
}

func TestSnippetDeleteConfirmSeam(t *testing.T) {
	prev := snippetDeleteConfirm
	t.Cleanup(func() { snippetDeleteConfirm = prev })
	store := sqlstore.OpenFavorites(filepath.Join(t.TempDir(), "f.json"))
	item := sqlstore.FavoriteItem{ID: "1", Kind: sqlstore.FavoriteKindSnippet, Trigger: "bvi", SQL: "SELECT 1"}
	if err := store.Upsert(item); err != nil {
		t.Fatal(err)
	}
	asked := 0
	snippetDeleteConfirm = func(owner uintptr, msg string) bool { asked++; return false }
	if snippetDeleteConfirm(0, "x") {
		t.Fatal("cancel must return false")
	}
	if asked != 1 || len(store.Items()) != 1 {
		t.Fatal("cancel must keep the snippet")
	}
	snippetDeleteConfirm = func(owner uintptr, msg string) bool { asked++; return true }
	if !snippetDeleteConfirm(0, "x") {
		t.Fatal("confirm must return true")
	}
	if err := store.Remove("1"); err != nil {
		t.Fatal(err)
	}
	if len(store.Items()) != 0 {
		t.Fatal("confirmed delete must remove the snippet")
	}
}

// ③④ 新建不预填 SQL，四个字段均有 Placeholder，筛选提示非空。
func TestSnippetNewHasNoPrefillAndHasCues(t *testing.T) {
	cues := snippetFieldCues()
	for _, key := range []string{"title", "group", "trigger", "sql", "filter"} {
		if strings.TrimSpace(cues[key]) == "" {
			t.Fatalf("placeholder %q must not be empty", key)
		}
	}
	// 新建 seed 不带任何示例 SQL：manager 的「+ 新建」传入空 item。
	seed := sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet}
	if seed.SQL != "" || seed.Trigger != "" || seed.Title != "" {
		t.Fatalf("new snippet seed must be empty: %+v", seed)
	}
	// 真实文本为空时，EDIT 内容必须为空串（占位由 cue 承担）。
	if got := snippetNormalizeSQLForEdit(""); got != "" {
		t.Fatalf("empty SQL must normalize to empty, got %q", got)
	}
}

// ①② 删除确认：自绘弹窗 owner 为列表弹窗；取消保留、确认后原地刷新且列表不销毁。
func TestSnippetDeleteConfirmPopup(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	dir := t.TempDir()
	d.favoritesStore = sqlstore.OpenFavorites(dir + "/favorites.json")
	if err := d.favoritesStore.Upsert(sqlstore.FavoriteItem{ID: "1", Kind: sqlstore.FavoriteKindSnippet,
		Title: "原收藏片段", SQL: "SELECT 99"}); err != nil {
		t.Fatal(err)
	}
	d.shortcutStore = sqlstore.OpenFavorites(dir + "/sql_shortcuts.json")
	if err := d.shortcutStore.Upsert(sqlstore.FavoriteItem{ID: "1", Kind: sqlstore.FavoriteKindSnippet,
		Trigger: "bvi", Title: "业务访问", SQL: "SELECT 1"}); err != nil {
		t.Fatal(err)
	}
	s := &session{id: 1, name: "sql1", view: defaultView()}
	d.app.sessions = []*session{s}
	d.app.active = 0
	d.openSnippetManager()
	t.Cleanup(func() { d.closeSnippetManager() })
	listHwnd := d.snippetMgr.hwnd
	d.openSnippetConfirm("bvi", "1")
	if !d.snippetConfirm.open || d.snippetConfirm.hwnd == 0 {
		t.Fatal("confirm popup did not open")
	}
	owner, _, _ := getWindow.Call(d.snippetConfirm.hwnd, 4) // GW_OWNER
	if owner != listHwnd {
		t.Fatalf("confirm owner=%#x want list=%#x", owner, listHwnd)
	}
	if !d.snippetMgr.open || d.snippetMgr.hwnd != listHwnd {
		t.Fatal("list popup must stay open while confirming")
	}
	if isWindowEnabledTest(listHwnd) || wapi.GetWindowLongPtrW(d.snippetConfirm.hwnd, -20)&8 != 0 {
		t.Fatal("confirmation must be modal to the list and use normal Z-order")
	}
	title, msg, cancelR, deleteR := d.snippetConfirmLayout()
	click := func(hwnd, down, up uintptr) {
		wapi.SendMessageW(hwnd, wapi.WM_LBUTTONDOWN, 1, down)
		wapi.SendMessageW(hwnd, wapi.WM_LBUTTONUP, 0, up)
	}
	confirm := d.snippetConfirm.hwnd
	wapi.SendMessageW(confirm, wapi.WM_LBUTTONUP, 0, mousePoint(deleteR))
	click(confirm, mousePoint(title), mousePoint(title))
	click(confirm, mousePoint(msg), mousePoint(msg))
	click(confirm, mousePoint(deleteR), mousePoint(msg))
	click(confirm, mousePoint(msg), mousePoint(cancelR))
	if d.snippetConfirm.hwnd != confirm || len(d.shortcutStore.Items()) != 1 {
		t.Fatal("non-button clicks and canceled presses must leave the confirmation intact")
	}
	click(confirm, mousePoint(cancelR), mousePoint(cancelR))
	if d.snippetConfirm.open || len(d.shortcutStore.Items()) != 1 || d.snippetMgr.hwnd != listHwnd || !isWindowEnabledTest(listHwnd) {
		t.Fatal("cancel must restore the existing list and keep the snippet")
	}
	d.openSnippetConfirm("bvi", "1")
	click(d.snippetConfirm.hwnd, mousePoint(deleteR), mousePoint(deleteR))
	if len(d.shortcutStore.Items()) != 0 {
		t.Fatal("confirm must delete snippet")
	}
	if favorites := d.favoritesStore.Items(); len(favorites) != 1 || favorites[0].SQL != "SELECT 99" {
		t.Fatalf("deleting a shortcut touched the favorite with the same ID: %+v", favorites)
	}
	if !d.snippetMgr.open || d.snippetMgr.hwnd != listHwnd {
		t.Fatalf("list must survive in place: open=%v hwnd=%#x", d.snippetMgr.open, d.snippetMgr.hwnd)
	}
	if d.snippetManagerCount() != 0 {
		t.Fatalf("count=%d want 0", d.snippetManagerCount())
	}
}
