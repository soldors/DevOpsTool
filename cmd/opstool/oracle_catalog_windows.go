package main

import (
	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (d *nativeWindow) oracleTab(s *session) bool {
	return s != nil && s.assetID != "" && d.explorerDriver(s.assetID) == core.DriverOracle
}

// Oracle 的连接目标始终是服务名或 SID，工具栏只切换当前标签的 CURRENT_SCHEMA。
func (d *nativeWindow) oracleSchemaItems(s *session) []toolPopupItem {
	id := s.assetID
	e := s.explorerState()
	key := explorerRootID(id)
	root := e.nodes[key]
	if root == nil {
		root = &explorerNode{id: key, asset: id, request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
		if a := d.app.assetFor(id); a != nil {
			root.label = a.name
		}
		e.nodes[key] = root
	}
	if !root.loaded && root.load == "" && len(root.children) == 0 && root.message == "" {
		d.loadExplorer(s, root, 0, "")
	}
	items := []toolPopupItem{{title: "默认 Schema", sub: d.tabContextOf(s).Database, checked: s.ctxSchema == ""}}
	for _, child := range root.children {
		n := e.nodes[child]
		if n == nil || n.entry.Kind != browse.ExplorerSchema || n.asset != id {
			continue
		}
		name := firstNonEmpty(n.entry.Schema, n.entry.Name)
		if name != "" {
			items = append(items, toolPopupItem{title: name, value: name, checked: name == s.ctxSchema})
		}
	}
	switch {
	case root.load != "":
		items = append(items, toolPopupItem{title: "正在加载 Schema…", disabled: true})
	case root.message != "":
		items = append(items, toolPopupItem{title: "重新加载 Schema", sub: root.message, loadSchemas: true})
	case root.more:
		items = append(items, toolPopupItem{title: "加载更多 Schema…", loadSchemas: true})
	}
	return items
}

func (d *nativeWindow) refreshOracleSchemas(s *session, n *explorerNode) {
	if d.toolPopup.open && d.toolPopup.kind == "db" && d.activeSQLTab() == s && n.id == explorerRootID(s.assetID) && d.oracleTab(s) {
		d.refreshDatabasePopup()
	}
}

const databaseMenuRows = 12

func (d *nativeWindow) databaseMenuHeight(h int32) int32 {
	return min(h, d.px(8)+databaseMenuRows*d.px(MenuItemHeight))
}

func (p *toolPopup) scrollDB(offset int) {
	p.firstRow = max(0, min(offset, len(p.items)-databaseMenuRows))
	p.hover = -1
	p.itemRects = nil
}
