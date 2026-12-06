package main

import (
	"strings"
	"time"

	"opstool/internal/core/sqltext"
	"opstool/internal/sqlstore"
)

// expandSnippetSQL 展开模板（$CURSOR/$0/$DATE），返回 SQL 与光标字节偏移。
func expandSnippetSQL(template string) (string, int) {
	return sqlstore.ExpandSnippetTemplate(template, time.Now())
}

// matchSnippetByTrigger 按当前方言精确匹配触发短语（具体方言优先，回退 any）。
func matchSnippetByTrigger(store *sqlstore.FavoritesStore, driver, word string) (sqlstore.FavoriteItem, bool) {
	return sqlstore.MatchSnippetByTrigger(store, driver, word)
}

// snippetCompletionItems 聚合当前方言下可用的片段触发词候选。
func snippetCompletionItems(store *sqlstore.FavoritesStore, driver, prefix string) []sqltext.CompletionItem {
	if store == nil || strings.TrimSpace(prefix) == "" {
		return nil
	}
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	driver = strings.ToLower(strings.TrimSpace(driver))
	var out []sqltext.CompletionItem
	for _, item := range store.Items() {
		if item.Kind != sqlstore.FavoriteKindSnippet {
			continue
		}
		trigger := strings.TrimSpace(item.Trigger)
		if trigger == "" || item.SQL == "" {
			continue
		}
		if !snippetDialectsCompatible(item.Dialect, driver) {
			continue
		}
		lower := strings.ToLower(trigger)
		if !strings.HasPrefix(lower, prefix) && !strings.Contains(lower, prefix) {
			continue
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = "SQL 片段"
		}
		out = append(out, sqltext.CompletionItem{
			Name: trigger, Trigger: trigger, Detail: snippetCompletionDetail(title, trigger, item.SQL), Kind: sqltext.CompletionSnippet, Snippet: item.SQL,
		})
	}
	return out
}
