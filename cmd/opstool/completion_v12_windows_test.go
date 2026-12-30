package main

// v12 补全弹窗：排序、滚动态、元信息清洗、注释底栏。

import (
	"testing"

	"opstool/internal/core/sqltext"
)

func TestV12RankColumnsFirst(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	ctx := sqltext.CompletionContext{Prefix: "vis"}
	ctx.Sources = []sqltext.CompletionSource{{Schema: "dbo", Table: "biz_visit_info"}}
	items := []sqltext.CompletionItem{
		{Name: "VISIT_NO", Kind: sqltext.CompletionColumn},
		{Name: "先访问", Kind: sqltext.CompletionKeyword},
		{Name: "visit_times", Kind: sqltext.CompletionColumn},
		{Name: "xvisit", Kind: sqltext.CompletionColumn},
	}
	d.rankCompletionItems(&ctx, items)
	if items[0].Kind != sqltext.CompletionColumn || items[0].Name != "VISIT_NO" {
		t.Fatalf("前缀命中的列应排最前: %+v", items[:2])
	}
	// 无上下文时不排序。
	empty := sqltext.CompletionContext{}
	raw := []sqltext.CompletionItem{{Name: "b", Kind: sqltext.CompletionKeyword}, {Name: "a", Kind: sqltext.CompletionColumn}}
	d.rankCompletionItems(&empty, raw)
	if raw[0].Name != "b" {
		t.Fatal("无目标表上下文时不应重排")
	}
}

func TestV12CompletionMetaDedup(t *testing.T) {
	item := sqltext.CompletionItem{Name: "biz_accept", Kind: sqltext.CompletionTable, Detail: "表 / 视图 · dbo · 表 / 视图"}
	if got := cleanCompletionMeta(item); got != "dbo" {
		t.Fatalf("表元信息=%q want dbo", got)
	}
	col := sqltext.CompletionItem{Name: "visit_no", Kind: sqltext.CompletionColumn, Detail: "列 · varchar · NOT NULL · 列"}
	if got := cleanCompletionMeta(col); got != "varchar · NOT NULL" {
		t.Fatalf("列元信息=%q", got)
	}
	kw := sqltext.CompletionItem{Name: "FROM", Kind: sqltext.CompletionKeyword, Detail: "关键字"}
	if got := cleanCompletionMeta(kw); got != "" {
		t.Fatalf("关键字应无元信息: %q", got)
	}
}

func TestV12CompletionScrollKeepsSelectionVisible(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.completionPopup = completionPopup{open: true, rows: make([]compRow, 12)}
	for i := range d.completionPopup.rows {
		d.completionPopup.rows[i] = compRow{label: "item"}
	}
	d.completionPopup.sel = 10
	d.ensureCompletionVisible()
	if d.completionPopup.scroll != 3 {
		t.Fatalf("选中项未滚入视口: scroll=%d", d.completionPopup.scroll)
	}
	d.completionPopup.sel = 0
	d.ensureCompletionVisible()
	if d.completionPopup.scroll != 0 {
		t.Fatalf("回到顶部未复位: %d", d.completionPopup.scroll)
	}
}
