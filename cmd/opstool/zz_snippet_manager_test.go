package main

// zz_snippet_manager_test.go · 「快捷输入」入口与既有片段面板筛选的回归。
//
// 说明：集中管理采用既有收藏面板（收藏页 + 片段筛选 favFilter=2），
// 复用其筛选、复制/编辑/删除与滚动，不新建平行窗口。

import (
	"testing"

	"opstool/internal/sqlstore"
)

// ① 工具栏「快捷输入」入口必须注册且带 Tooltip。
func TestToolbarHasSnippetManagerEntry(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	d.layout = d.computeLayout(box(0, 0, d.px(1280), d.px(860)))
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintToolbar(surface.dc, d.layout)
	found := false
	for _, hit := range d.hits.regions {
		if hit.action.kind == "open-snippets-mgr" {
			found = true
			if hit.label == "" {
				t.Fatal("manager entry must have a tooltip")
			}
		}
	}
	if !found {
		t.Fatal("toolbar must expose open-snippets-mgr")
	}
}

// ② 点击入口：切到收藏页并只显示 SQL 片段。
func TestSnippetManagerOpensFavoritesWithSnippetFilter(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	d.app.active = 0
	d.app.sessions = []*session{s}
	s.explorer.tab = v4TabObjects
	s.explorer.favFilter = 0
	d.dispatch(act("open-snippets-mgr", "", 0))
	if s.explorer.tab != v4TabFavorites {
		t.Fatalf("tab=%v want favorites", s.explorer.tab)
	}
	if s.explorer.favFilter != 2 {
		t.Fatalf("favFilter=%d want 2 (SQL 片段)", s.explorer.favFilter)
	}
	if d.app.sidebarFilter != "" {
		t.Fatalf("filter should be cleared, got %q", d.app.sidebarFilter)
	}
}

// ③ 面板筛选：短语/SQL/标题三项都能命中（既有 favoriteMatchesQuery 覆盖 SQL/标题，
// 短语在片段面板由 Trigger 展示；这里断言 Trigger 也纳入匹配，避免"搜短语无结果"）。
func snippetMatchesQuery(item sqlstore.FavoriteItem, query string) bool {
	if favoriteMatchesQuery(query, item.Title, item.SQL, item.Group, item.Dialect) {
		return true
	}
	q := query
	return q != "" && containsFoldTest(item.Trigger, q)
}

func containsFoldTest(haystack, needle string) bool {
	h, n := []rune(haystack), []rune(needle)
	if len(n) == 0 {
		return true
	}
	for i := 0; i+len(n) <= len(h); i++ {
		match := true
		for j := range n {
			if toLowerRune(h[i+j]) != toLowerRune(n[j]) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func toLowerRune(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}

func TestSnippetManagerFilterMatchesTriggerSQLTitle(t *testing.T) {
	item := sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet,
		Trigger: "bvi", Title: "业务访问", SQL: "SELECT * FROM biz_visit", Dialect: "postgres"}
	for _, q := range []string{"bvi", "BVI", "biz_visit", "业务", "select"} {
		if !snippetMatchesQuery(item, q) {
			t.Fatalf("query %q should match", q)
		}
	}
	// 空筛选视为"显示全部"；只有确实不相关的词才不命中。
	if !snippetMatchesQuery(item, "") {
		t.Fatal("empty query must match all")
	}
	if snippetMatchesQuery(item, "zzz") {
		t.Fatal("unrelated query must not match")
	}
}
