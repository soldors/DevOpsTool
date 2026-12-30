package main

// v19 补全排序 / 词边界 / SELECT * 过滤。

import (
	"strings"
	"testing"

	"opstool/internal/core/sqltext"
)

func TestV19ColumnsBeforeFunctions(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	ctx := sqltext.CompletionContext{Prefix: "vis", Sources: []sqltext.CompletionSource{{Schema: "dbo", Table: "biz_visit_info"}}}
	items := []sqltext.CompletionItem{
		{Name: "f_hms_get_visit_total", Kind: sqltext.CompletionFunction},
		{Name: "si_visit_id", Kind: sqltext.CompletionColumn},
		{Name: "AND", Kind: sqltext.CompletionKeyword},
		{Name: "visit_no", Kind: sqltext.CompletionColumn},
		{Name: "return_visit", Kind: sqltext.CompletionColumn},
	}
	d.rankCompletionItemsScored(&ctx, "WHERE", items)
	// 所有列必须排在函数与关键字之前。
	seenFunc := false
	for _, it := range items {
		if it.Kind == sqltext.CompletionFunction {
			seenFunc = true
			continue
		}
		if seenFunc && it.Kind == sqltext.CompletionColumn {
			t.Fatalf("列被函数压后: %+v", items)
		}
	}
	if items[0].Name != "visit_no" {
		t.Fatalf("前缀列应第一: %+v", items)
	}
}

func TestV19BoundaryAndAlphabetical(t *testing.T) {
	cases := []struct {
		name, prefix string
		want         int
	}{
		{"biz_visit_info", "biz", 0},
		{"biz_visit_info", "vi", 1},
		{"biz_visit_info", "info", 1},
		{"biz_visit_info", "sit", 2},
	}
	for _, tc := range cases {
		if got := completionMatchTier(tc.name, tc.prefix); got != tc.want {
			t.Fatalf("%s/%s tier=%d want %d", tc.name, tc.prefix, got, tc.want)
		}
	}
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	ctx := sqltext.CompletionContext{Mode: sqltext.CompleteRelation}
	items := []sqltext.CompletionItem{
		{Name: "biz_qc", Kind: sqltext.CompletionTable},
		{Name: "biz_log", Kind: sqltext.CompletionTable},
		{Name: "biz_accept", Kind: sqltext.CompletionTable},
	}
	d.rankCompletionItemsScored(&ctx, "FROM", items)
	if items[0].Name != "biz_accept" || items[1].Name != "biz_log" {
		t.Fatalf("未按字母序: %+v", items)
	}
}

func TestV19SelectStarFiltersFunctions(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	text := "SELECT * f"
	ctx := sqltext.CompletionContext{Prefix: "f", Start: len(text) - 1, End: len(text), Caret: len(text)}
	view := &sqlCompletionView{text: text, ctx: ctx}
	all := []sqltext.CompletionItem{
		{Name: "FROM", Kind: sqltext.CompletionKeyword},
		{Name: "f_dn_scheduling_color", Kind: sqltext.CompletionFunction},
		{Name: "flag", Kind: sqltext.CompletionColumn},
		{Name: "WHERE", Kind: sqltext.CompletionKeyword},
	}
	got := d.filterCompletionSuggestions(view, &ctx, "SELECT", all, append([]sqltext.CompletionItem(nil), all...))
	for _, it := range got {
		if it.Kind == sqltext.CompletionFunction || it.Kind == sqltext.CompletionColumn {
			t.Fatalf("SELECT * 后不应出现函数/列: %+v", got)
		}
	}
	names := []string{}
	for _, it := range got {
		names = append(names, it.Name)
	}
	if len(got) == 0 || !strings.Contains(strings.Join(names, ","), "FROM") {
		t.Fatalf("缺少子句关键字: %+v", names)
	}
}

func TestV19RelationBoundaryAugmentation(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	text := "SELECT * FROM vi"
	ctx := sqltext.CompletionContext{Mode: sqltext.CompleteRelation, Prefix: "vi", Start: len(text) - 2, End: len(text), Caret: len(text)}
	view := &sqlCompletionView{text: text, ctx: ctx}
	all := []sqltext.CompletionItem{{Name: "biz_visit_info", Kind: sqltext.CompletionTable}}
	got := d.filterCompletionSuggestions(view, &ctx, "FROM", all, nil)
	if len(got) != 1 || got[0].Name != "biz_visit_info" {
		t.Fatalf("词边界未命中: %+v", got)
	}
}
