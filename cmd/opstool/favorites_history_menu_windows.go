package main

// favorites_history_menu_windows.go · 收藏/SQL 历史专用右键菜单与动作。
//
// 菜单复用统一 GDI+ ContextMenu；所有动作都不自动执行 SQL，回填只插入文本。

import (
	"fmt"
	"slices"
	"strings"

	"opstool/internal/core"
	"opstool/internal/sqlstore"
)

// favoriteForID 按收藏 ID 或对象节点 ID 查找持久化条目。
func (d *nativeWindow) favoriteForID(s *session, id string) (sqlstore.FavoriteItem, bool) {
	if d.favoritesStore == nil || id == "" {
		return sqlstore.FavoriteItem{}, false
	}
	items := d.favoritesStore.Items()
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	n := (*explorerNode)(nil)
	if s != nil {
		n = s.explorer.nodes[id]
	}
	if n == nil {
		return sqlstore.FavoriteItem{}, false
	}
	name := firstNonEmpty(n.entry.Name, n.label)
	typ := explorerFavoriteType(n.entry.Kind)
	for _, it := range items {
		if it.Kind != sqlstore.FavoriteKindObject {
			continue
		}
		if it.ConnID == n.asset && it.Database == n.entry.Database && it.Schema == n.entry.Schema &&
			it.ObjectName == name && it.ObjectType == typ {
			return it, true
		}
	}
	return sqlstore.FavoriteItem{}, false
}

// openFavoriteContextMenu 打开收藏对象/片段菜单。
func (d *nativeWindow) openFavoriteContextMenu(s *session, id string, screenX, screenY int32) {
	if d == nil || s == nil || id == "" {
		return
	}
	d.clearExplorerTooltip()
	item, hasItem := d.favoriteForID(s, id)
	node := s.explorer.nodes[id]
	isSnippet := hasItem && item.Kind == sqlstore.FavoriteKindSnippet
	items := []explorerMenuEntry{
		{label: "插入到当前编辑器", kind: "fav-insert", icon: menuIconInsert},
		{label: "在新标签打开", kind: "fav-newtab", icon: menuIconPlus},
		{label: "复制", kind: "fav-copy", icon: menuIconCopy},
	}
	if node != nil && !isSnippet {
		items = append(items, explorerMenuEntry{label: "在对象树中显示", kind: "fav-reveal", icon: menuIconFolder})
	}
	items = append(items, explorerMenuEntry{sep: true})
	if hasItem {
		pinLabel := "置顶"
		if item.Pinned {
			pinLabel = "取消置顶"
		}
		items = append(items, explorerMenuEntry{label: pinLabel, kind: "fav-pin", icon: menuIconStar})
		items = append(items, explorerMenuEntry{label: "设置别名…", kind: "fav-alias", icon: menuIconEdit})
	}
	if isSnippet {
		items = append(items, explorerMenuEntry{label: "编辑片段…", kind: "fav-edit", icon: menuIconEdit})
	}
	items = append(items, explorerMenuEntry{sep: true})
	items = append(items, explorerMenuEntry{label: "移出收藏", kind: "fav-remove", icon: menuIconTrash, danger: true})
	d.openContextMenu(items, screenX, screenY, func(kind string) {
		d.favoriteMenuChoose(s, id, item, hasItem, node, kind)
	})
}

func (d *nativeWindow) favoriteMenuChoose(s *session, id string, item sqlstore.FavoriteItem, hasItem bool, node *explorerNode, kind string) {
	if s == nil {
		return
	}
	switch kind {
	case "fav-insert":
		d.v4InsertFavorite(s, id)
	case "fav-newtab":
		if hasItem && item.Kind == sqlstore.FavoriteKindSnippet {
			d.newExplorerQuery(firstNonEmpty(item.ConnID, s.assetID), firstNonEmpty(item.Database, s.queryDatabase),
				firstNonEmpty(item.Title, "SQL 片段"), item.SQL)
			return
		}
		conn, db, name := item.ConnID, item.Database, firstNonEmpty(item.ObjectName, item.Title, "收藏对象")
		text := ""
		if node != nil {
			conn, db, name = node.asset, node.entry.Database, node.label
			if d.explorerDriver(node.asset) == core.DriverMSSQL {
				text = d.explorerSQLTemplateFor(node.asset, node.entry, "open")
			} else {
				text = explorerDialectSelect(d.app.assetFor(node.asset), node, 100)
			}
		} else if target := strings.Join(nonEmptyStrings(item.Database, item.Schema, item.ObjectName), "."); target != "" {
			text = "SELECT * FROM " + target + ";\n"
		}
		d.newExplorerQuerySchema(conn, db, node.entry.Schema, name, text)
	case "fav-copy":
		if hasItem && item.Kind == sqlstore.FavoriteKindSnippet {
			d.copyWithToast(item.SQL, "已复制 SQL 片段")
			return
		}
		if node != nil {
			d.copyWithToast(d.explorerQualifiedFor(node.asset, node.entry), "已复制限定名")
			return
		}
		d.copyWithToast(strings.Join(nonEmptyStrings(item.Database, item.Schema, item.ObjectName), "."), "已复制对象名")
	case "fav-reveal":
		d.v4OpenFavorite(s, id)
	case "fav-pin":
		if !hasItem || d.favoritesStore == nil {
			return
		}
		if err := d.favoritesStore.SetPinned(item.ID, !item.Pinned); err != nil {
			d.setToast("保存置顶状态失败")
			return
		}
		d.setToast(map[bool]string{true: "已置顶", false: "已取消置顶"}[!item.Pinned])
		d.invalidate()
	case "fav-alias":
		d.promptFavoriteAlias(s, id)
	case "fav-edit":
		if hasItem && item.Kind == sqlstore.FavoriteKindSnippet {
			d.openSnippetDialog(item)
		}
	case "fav-remove":
		d.removeFavorite(s, id)
	}
}

func (d *nativeWindow) promptFavoriteAlias(s *session, id string) {
	item, ok := d.favoriteForID(s, id)
	if !ok || d.favoritesStore == nil {
		return
	}
	d.showModal(modalInput, "收藏别名", "仅改变显示名称，不修改对象或 SQL", item.Title, "", false, "", "", "保存", func(value string, _ bool) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		item.Title = value
		if err := d.favoritesStore.Upsert(item); err != nil {
			d.setToast("保存别名失败")
			return
		}
		d.setToast("已更新收藏别名")
		d.invalidate()
	})
}

func (d *nativeWindow) removeFavorite(s *session, id string) {
	if s == nil {
		return
	}
	item, hasItem := d.favoriteForID(s, id)
	target := id
	if hasItem {
		target = item.ID
		if d.favoritesStore != nil {
			_ = d.favoritesStore.Remove(target)
		}
	}
	delete(s.explorer.fav, id)
	delete(s.explorer.fav, target)
	if d.uiFav != nil {
		delete(d.uiFav, id)
		delete(d.uiFav, target)
	}
	d.setToast("已移出收藏")
	d.invalidate()
}

// openHistoryContextMenu 打开历史记录菜单。
func (d *nativeWindow) openHistoryContextMenu(s *session, idx int, screenX, screenY int32) {
	if s == nil || idx < 0 || idx >= len(s.explorer.hist) {
		return
	}
	d.clearExplorerTooltip()
	h := s.explorer.hist[idx]
	items := []explorerMenuEntry{
		{label: "在新标签打开", kind: "hist-newtab", icon: menuIconPlus},
		{label: "保存为片段…", kind: "hist-snippet", icon: menuIconStar},
		{label: "查看详情", kind: "hist-detail", icon: menuIconInfo},
		{sep: true},
		{label: "删除这条记录", kind: "hist-delete", icon: menuIconTrash, danger: true},
		{label: "清空全部历史", kind: "hist-clear", icon: menuIconTrash, danger: true},
	}
	if d.app.currentSession() != nil {
		items = append([]explorerMenuEntry{{label: "回填到当前编辑器", kind: "hist-insert", icon: menuIconInsert}}, items...)
	}
	d.openContextMenu(items, screenX, screenY, func(kind string) {
		switch kind {
		case "hist-insert":
			d.insertExplorerHistory(h.sql)
		case "hist-newtab":
			d.newExplorerQuery(firstNonEmpty(h.connID, s.assetID), firstNonEmpty(h.database, s.queryDatabase), "历史 SQL", h.sql)
		case "hist-snippet":
			d.openSnippetDialog(sqlstore.FavoriteItem{
				Kind: sqlstore.FavoriteKindSnippet, Title: firstNonEmpty(h.label, summarizeSQL(h.sql)),
				Group: "历史", Dialect: h.dialect, SQL: h.sql, ConnID: h.connID,
				ConnName: h.connName, Database: h.database,
			})
		case "hist-detail":
			d.showExplorerHistoryDetail(s, idx)
		case "hist-delete":
			d.deleteExplorerHistory(s, idx)
		case "hist-clear":
			d.clearExplorerHistory(s)
		}
	})
}

// showExplorerHistoryDetail 在右侧详情栏展示执行元数据与 SQL 正文（只读）。
func (d *nativeWindow) showExplorerHistoryDetail(s *session, idx int) {
	if s == nil || idx < 0 || idx >= len(s.explorer.hist) {
		return
	}
	h := s.explorer.hist[idx]
	lines := []string{
		"时间：" + h.at.Format("2006-01-02 15:04:05"),
		"状态：" + historyStatusLabel(h.status),
		fmt.Sprintf("耗时：%d ms · 返回 %d 行", h.durationMs, h.rows),
		"连接：" + firstNonEmpty(h.connName, h.connID, "—"),
		"数据库：" + firstNonEmpty(h.database, "—"),
	}
	if h.errorMsg != "" {
		lines = append(lines, "错误："+h.errorMsg)
	}
	lines = append(lines, "SQL：")
	sqlLines := strings.Split(strings.ReplaceAll(h.sql, "\r\n", "\n"), "\n")
	for i, line := range sqlLines {
		if i >= 60 {
			lines = append(lines, "  …")
			break
		}
		lines = append(lines, "  "+line)
	}
	d.clearInspectorSelection()
	d.inspectorExtra = lines
	d.app.inspector = true
	d.relayout()
	d.setToast("已打开执行历史详情")
}

func (d *nativeWindow) deleteExplorerHistory(s *session, idx int) {
	if s == nil || idx < 0 || idx >= len(s.explorer.hist) {
		return
	}
	h := s.explorer.hist[idx]
	if d.historyStore != nil && h.id != "" {
		_ = d.historyStore.Delete(h.id)
	}
	if h.id != "" {
		for _, sess := range d.explorerHistoryViews() {
			if sess == nil {
				continue
			}
			sess.explorer.hist = slices.DeleteFunc(slices.Clone(sess.explorer.hist),
				func(item explorerHistoryEntry) bool { return item.id == h.id })
		}
	} else {
		s.explorer.hist = slices.Delete(slices.Clone(s.explorer.hist), idx, idx+1)
	}
	d.clearExplorerTooltip()
	d.setToast("已删除历史记录")
	d.invalidate()
}

// historyMenuHeader 返回菜单标题（供测试与可访问性复用）。
func historyMenuHeader(h explorerHistoryEntry) string {
	return fmt.Sprintf("历史 · %s · %s", firstNonEmpty(h.database, "未指定库"), h.at.Format("01-02 15:04"))
}
