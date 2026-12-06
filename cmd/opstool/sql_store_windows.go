package main

// sql_store_windows.go · 收藏与 SQL 历史的加载/落盘桥接。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"opstool/internal/core"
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
	favoritesPath := d.workspaceConfigPath("favorites.json")
	d.favoritesStore = sqlstore.OpenFavorites(favoritesPath)
	hasSnippet := false
	for _, item := range d.favoritesStore.Items() {
		if item.Kind == sqlstore.FavoriteKindSnippet {
			hasSnippet = true
			break
		}
	}
	if !hasSnippet {
		seedDefaultSnippets(d.favoritesStore)
	}
	d.historyStore = sqlstore.OpenHistory(d.workspaceConfigPath("sql_history.jsonl"))
	// 把持久化历史回填到每个会话的旧视图模型，保证底部“历史”立即可见。
	entries := d.historyStore.Entries()
	for _, s := range d.app.sessions {
		s.explorer.hist = nil
		for _, h := range entries {
			st := h.Status
			if st == "" {
				st = sqlstore.HistorySuccess
			}
			s.explorer.hist = append(s.explorer.hist, explorerHistoryEntry{
				id: h.ID, label: firstNonEmpty(h.TabTitle, summarizeSQL(h.SQL)), sql: h.SQL, at: h.ExecutedAt,
				status: st, durationMs: h.DurationMs, rows: h.RowCount, affected: h.AffectedRows,
				connID: h.ConnID, connName: h.ConnName, database: h.Database, dialect: h.Dialect, errorMsg: h.ErrorMsg, routineKey: h.RoutineKey,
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

func seedDefaultSnippets(store *sqlstore.FavoritesStore) {
	if store == nil {
		return
	}
	for _, item := range []sqlstore.FavoriteItem{
		{ID: "snippet-seed-top100", Kind: sqlstore.FavoriteKindSnippet, Title: "查询前 100 行", Group: "常用",
			Dialect: "any", Trigger: "top100", SQL: "SELECT TOP 100 * FROM $CURSOR"},
		{ID: "snippet-seed-count", Kind: sqlstore.FavoriteKindSnippet, Title: "统计总行数", Group: "常用",
			Dialect: "any", Trigger: "cnt", SQL: "SELECT COUNT(1) FROM $CURSOR"},
		{ID: "snippet-seed-group", Kind: sqlstore.FavoriteKindSnippet, Title: "分组计数", Group: "常用",
			Dialect: "any", Trigger: "grp", SQL: "SELECT $CURSOR, COUNT(1) AS cnt\nFROM \nGROUP BY \nORDER BY cnt DESC"},
		{ID: "snippet-seed-update", Kind: sqlstore.FavoriteKindSnippet, Title: "更新模板", Group: "常用",
			Dialect: "any", Trigger: "upd", SQL: "UPDATE $CURSOR SET  WHERE 1 = 0;"},
	} {
		_ = store.Upsert(item)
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
		_ = d.favoritesStore.RemoveObject(item.ConnID, item.Database, item.Schema, item.ObjectName, item.ObjectType)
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

// explorerFavoriteTypeLabel 返回窄面板下更易读的短类型标签。
func explorerFavoriteTypeLabel(k browse.ExplorerKind) string {
	switch k {
	case browse.ExplorerTable:
		return "表"
	case browse.ExplorerView:
		return "视图"
	case browse.ExplorerProcedure:
		return "过程"
	case browse.ExplorerFunction:
		return "函数"
	case browse.ExplorerDatabase:
		return "库"
	case browse.ExplorerSchema:
		return "架构"
	}
	return "对象"
}

// isObjectFavorited 同时检查节点 ID 与持久化自然键，兼容重启后 ID 不一致。
func (d *nativeWindow) isObjectFavorited(e *explorerSession, n *explorerNode) bool {
	if e == nil || n == nil {
		return false
	}
	if e.fav[n.id] {
		return true
	}
	if d.favoritesStore == nil {
		return false
	}
	return d.favoritesStore.IsObjectFavorited(n.asset, n.entry.Database, n.entry.Schema,
		firstNonEmpty(n.entry.Name, n.label), explorerFavoriteType(n.entry.Kind))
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

// beginSQLHistory 在提交执行时冻结 SQL 与开始时间；终态事件才落盘。
func (d *nativeWindow) beginSQLHistory(s *session, sql string) {
	if s == nil {
		return
	}
	s.runSQL = sql
	s.runStartedAt = time.Now()
	s.runRoutineKey = ""
	if r := s.routine; r != nil && s.assetID == r.node.asset && s.queryDatabase == r.node.entry.Database &&
		r.key != "" && r.key == d.routineHistoryKey(&r.node) && r.invocation != nil && r.invocation.MatchString(normalizeRoutineStatement(sql)) {
		s.runRoutineKey = r.key
	}
}

// finishSQLHistory 在成功/失败/取消/只读拦截终态写回一条完整历史。
func (d *nativeWindow) finishSQLHistory(s *session, e runEvent) {
	if s == nil {
		return
	}
	sqlText := strings.TrimSpace(s.runSQL)
	if sqlText == "" {
		return
	}
	started, routineKey := s.runStartedAt, s.runRoutineKey
	s.runSQL, s.runStartedAt, s.runRoutineKey = "", time.Time{}, ""
	status := sqlstore.HistorySuccess
	errMsg := strings.TrimSpace(e.message)
	if e.diagnostic != nil && e.diagnostic.Message != "" {
		diagMsg := strings.TrimSpace(e.diagnostic.Message)
		if errMsg != "" && !strings.Contains(errMsg, diagMsg) {
			errMsg = diagMsg + " · " + errMsg
		} else {
			errMsg = diagMsg
		}
	}
	switch e.status {
	case statusDone, statusIdle:
		status = sqlstore.HistorySuccess
		errMsg = ""
	case statusCanceled:
		status = sqlstore.HistoryCanceled
		if errMsg == "" {
			errMsg = "查询已手动取消"
		}
	case statusFailed:
		status = sqlstore.HistoryError
		lower := strings.ToLower(errMsg)
		if (e.diagnostic != nil && e.diagnostic.ErrorKind == core.ErrPermission) ||
			strings.Contains(errMsg, "只读") || strings.Contains(lower, "read-only") || strings.Contains(lower, "readonly") {
			status = sqlstore.HistoryBlockedRO
		}
	case statusTimeout:
		status = sqlstore.HistoryError
		if errMsg == "" {
			errMsg = "查询超时"
		}
	default:
		status = sqlstore.HistoryError
	}
	var durationMs, rows, affected int64
	if e.result != nil {
		rows = int64(e.result.eivedRows)
		durationMs = e.result.elapsed.Milliseconds()
	}
	if durationMs <= 0 && !started.IsZero() {
		durationMs = time.Since(started).Milliseconds()
	}
	if durationMs < 0 {
		durationMs = 0
	}
	if status != sqlstore.HistorySuccess && errMsg == "" {
		switch status {
		case sqlstore.HistoryBlockedRO:
			errMsg = "数据库拒绝本次只读操作"
		case sqlstore.HistoryCanceled:
			errMsg = "查询已手动取消"
		default:
			errMsg = "SQL 执行失败"
		}
	}
	now := time.Now()
	entry := sqlstore.SQLHistoryEntry{
		ID: fmt.Sprintf("h-%d", now.UnixNano()), ExecutedAt: now,
		ConnID: s.assetID, ConnName: d.nodeAssetName(s.assetID), Database: s.queryDatabase,
		SQL: sqlText, Status: status, DurationMs: durationMs, RowCount: rows,
		AffectedRows: affected, ErrorMsg: errMsg, TabTitle: s.name, RoutineKey: routineKey,
	}
	if a := d.app.assetFor(s.assetID); a != nil {
		entry.Dialect = strings.ToLower(a.driver)
	}
	if d.historyStore != nil {
		_ = d.historyStore.Append(entry)
	}
	global := explorerHistoryEntry{
		id: entry.ID, label: firstNonEmpty(s.name, summarizeSQL(sqlText)), sql: sqlText, at: now,
		status: entry.Status, durationMs: entry.DurationMs, rows: entry.RowCount,
		connID: entry.ConnID, connName: entry.ConnName, database: entry.Database,
		dialect: entry.Dialect, errorMsg: entry.ErrorMsg, routineKey: entry.RoutineKey,
	}
	for _, sess := range d.app.sessions {
		if sess == nil {
			continue
		}
		sess.explorer.hist = append(sess.explorer.hist, global)
		if len(sess.explorer.hist) > 200 {
			sess.explorer.hist = sess.explorer.hist[len(sess.explorer.hist)-200:]
		}
	}
	d.invalidate()
}
