package main

import (
	"strings"

	"opstool/internal/core/sqltext"
	"opstool/internal/sqlstore"
)

// expandSnippetSQL 移除 $CURSOR/$0 占位符，并返回展开后光标所在字节偏移。
func expandSnippetSQL(template string) (string, int) {
	cursor := -1
	for _, marker := range []string{"$CURSOR", "$0"} {
		if idx := strings.Index(template, marker); idx >= 0 && (cursor < 0 || idx < cursor) {
			cursor = idx
		}
	}
	clean := strings.ReplaceAll(template, "$CURSOR", "")
	clean = strings.ReplaceAll(clean, "$0", "")
	if cursor < 0 {
		cursor = len(clean)
	}
	if cursor > len(clean) {
		cursor = len(clean)
	}
	return clean, cursor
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
			Name: trigger, Trigger: trigger, Detail: title, Kind: sqltext.CompletionSnippet, Snippet: item.SQL,
		})
	}
	return out
}
