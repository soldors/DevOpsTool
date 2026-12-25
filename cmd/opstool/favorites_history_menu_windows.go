package main

// favorites_history_menu_windows.go · 收藏/SQL 历史专用右键菜单与动作。
//
// 菜单复用统一 GDI+ ContextMenu；所有动作都不自动执行 SQL，回填只插入文本。

import (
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
	target := h // 捕获打开菜单时的稳定记录快照，避免菜单打开期间列表刷新导致删错/删不动。
	d.openContextMenu(items, screenX, screenY, func(kind string) {
		switch kind {
		case "hist-insert":
			d.insertExplorerHistory(target.sql)
		case "hist-newtab":
			d.newExplorerQuery(firstNonEmpty(target.connID, s.assetID), firstNonEmpty(target.database, s.queryDatabase), d.nextHistoryTabTitle(target), target.sql)
		case "hist-snippet":
			d.openSnippetDialog(sqlstore.FavoriteItem{
				Kind: sqlstore.FavoriteKindSnippet, Title: firstNonEmpty(target.label, summarizeSQL(target.sql)),
				Group: "历史", Dialect: target.dialect, SQL: target.sql, ConnID: target.connID,
				ConnName: target.connName, Database: target.database,
			})
		case "hist-detail":
			d.showExplorerHistoryDetail(s, idx)
		case "hist-delete":
			d.deleteExplorerHistorySnapshot(target)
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
	if !d.openHistoryDetailModal(s, idx) {
		d.setToast("无法打开执行历史详情")
	}
}

func (d *nativeWindow) deleteExplorerHistory(s *session, idx int) {
	if s == nil || idx < 0 || idx >= len(s.explorer.hist) {
		return
	}
	d.deleteExplorerHistoryTarget(s, s.explorer.hist[idx])
}

func (d *nativeWindow) deleteExplorerHistorySnapshot(target explorerHistoryEntry) {
	d.deleteExplorerHistoryTarget(nil, target)
}

func (d *nativeWindow) deleteExplorerHistoryTarget(s *session, h explorerHistoryEntry) {
	if d.historyStore != nil && h.id != "" {
		_ = d.historyStore.Delete(h.id)
	}
	views := append([]*session(nil), d.explorerHistoryViews()...)
	if s != nil {
		found := false
		for _, v := range views {
			if v == s {
				found = true
				break
			}
		}
		if !found {
			views = append(views, s)
		}
	}
	sameItem := func(item explorerHistoryEntry) bool {
		if h.id != "" {
			return item.id == h.id
		}
		return item.sql == h.sql && item.at.Equal(h.at) &&
			item.connID == h.connID && item.database == h.database && item.label == h.label
	}
	seen := map[*session]bool{}
	for _, sess := range views {
		if sess == nil || seen[sess] {
			continue
		}
		seen[sess] = true
		sess.explorer.hist = slices.DeleteFunc(slices.Clone(sess.explorer.hist), sameItem)
	}
	if d.app.sidebarScroll < 0 {
		d.app.sidebarScroll = 0
	}
	if d.app.sidebarScroll > 0 {
		// 剩余行数减少后同步收拢滚动偏移，避免停留在越界空白处。
		rows := 0
		if sess := d.explorerSearchSession(); sess != nil {
			rows = len(sess.explorer.hist)
		}
		maxScroll := int32(max(0, rows-20)) * d.px(v4ItemRowH)
		if d.app.sidebarScroll > maxScroll {
			d.app.sidebarScroll = maxScroll
		}
	}
	d.clearExplorerTooltip()
	d.setToast("已删除历史记录")
	d.invalidate()
}
