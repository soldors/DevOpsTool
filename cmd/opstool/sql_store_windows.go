package main

// sql_store_windows.go · 收藏与 SQL 历史的加载/落盘桥接。

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"opstool/internal/core/browse"
	"opstool/internal/sqlstore"
)

func sqlStorePath(name string) string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "OpsTool", name)
}

func (d *nativeWindow) loadSQLStores() {
	if d == nil {
		return
	}
	d.favoritesStore = sqlstore.OpenFavorites(sqlStorePath("favorites.json"))
	d.historyStore = sqlstore.OpenHistory(sqlStorePath("sql_history.jsonl"))
	// 把持久化历史回填到每个会话的旧视图模型，保证底部“历史”立即可见。
	entries := d.historyStore.Entries()
	for _, s := range d.app.sessions {
		s.explorer.hist = nil
		for _, h := range entries {
			s.explorer.hist = append(s.explorer.hist, explorerHistoryEntry{
				label: firstNonEmpty(h.TabTitle, summarizeSQL(h.SQL)),
				sql:   h.SQL, at: h.ExecutedAt,
			})
		}
	}
	// 收藏对象按节点 ID 持久化；节点加载后即可在“收藏”视图还原。
	for _, s := range d.app.sessions {
		if s.explorer.fav == nil {
			s.explorer.fav = map[string]bool{}
		}
		for _, it := range d.favoritesStore.Items() {
			if it.Kind == sqlstore.FavoriteKindObject && it.ID != "" {
				s.explorer.fav[it.ID] = true
			}
		}
	}
}

func (d *nativeWindow) persistObjectFavorite(s *session, n *explorerNode, on bool) {
	if d == nil || d.favoritesStore == nil || s == nil || n == nil {
		return
	}
	item := sqlstore.FavoriteItem{
		ID: n.id, Kind: sqlstore.FavoriteKindObject, Title: n.label,
		ConnID: n.asset, ConnName: d.nodeAssetName(n.asset), Database: n.entry.Database,
		Schema: n.entry.Schema, ObjectName: firstNonEmpty(n.entry.Name, n.label),
		ObjectType: explorerFavoriteType(n.entry.Kind), Dialect: d.nodeDialectString(n),
	}
	if on {
		_ = d.favoritesStore.Upsert(item)
	} else {
		_ = d.favoritesStore.Remove(n.id)
	}
}

func (d *nativeWindow) nodeAssetName(id string) string {
	if a := d.app.assetFor(id); a != nil {
		return a.name
	}
	return id
}

func (d *nativeWindow) nodeDialectString(n *explorerNode) string {
	if n == nil {
		return "any"
	}
	if a := d.app.assetFor(n.asset); a != nil && a.driver != "" {
		return strings.ToLower(a.driver)
	}
	return "any"
}

func explorerFavoriteType(k browse.ExplorerKind) string {
	switch k {
	case browse.ExplorerTable:
		return "table"
	case browse.ExplorerView:
		return "view"
	case browse.ExplorerProcedure:
		return "proc"
	case browse.ExplorerFunction:
		return "func"
	}
	return ""
}

func (d *nativeWindow) appendSQLHistory(s *session, sql string, status sqlstore.HistoryStatus, durationMs, rows, affected int64, errMsg string) {
	if d == nil || d.historyStore == nil || strings.TrimSpace(sql) == "" {
		return
	}
	connID, connName, db, dialect, tab := "", "", "", "any", ""
	if s != nil {
		connID, db, tab = s.assetID, s.queryDatabase, s.name
		connName = d.nodeAssetName(connID)
		if a := d.app.assetFor(connID); a != nil {
			dialect = strings.ToLower(a.driver)
		}
	}
	_ = d.historyStore.Append(sqlstore.SQLHistoryEntry{
		ExecutedAt: time.Now(), ConnID: connID, ConnName: connName, Dialect: dialect,
		Database: db, SQL: sql, Status: status, DurationMs: durationMs,
		RowCount: rows, AffectedRows: affected, ErrorMsg: errMsg, TabTitle: tab,
	})
}
