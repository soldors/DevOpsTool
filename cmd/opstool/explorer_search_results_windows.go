package main

import (
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

func (d *nativeWindow) v4BuildSearchRows(s *session, content wapi.RECT, root *explorerNode) []v4Row {
	var rows []v4Row
	y := content.Top
	add := func(row v4Row) {
		row.y, row.h = y, d.px(v4TreeRowH)
		y += row.h
		rows = append(rows, row)
	}
	add(v4Row{kind: v4RowSection, label: "搜索结果 · " + root.request.Search})
	appendGroup := func(group *explorerNode) {
		add(v4Row{kind: v4RowSection, label: group.label, hasCount: group.loaded, count: group.total})
		for _, id := range group.children {
			if node := s.explorer.nodes[id]; node != nil {
				add(v4Row{kind: v4RowLeaf, nodeID: node.id, label: node.label, starred: d.isObjectFavorited(&s.explorer, node)})
			}
		}
		switch {
		case group.load != "":
			add(v4Row{kind: v4RowHint, label: "正在搜索…"})
		case group.message != "":
			add(v4Row{kind: v4RowHint, label: "搜索失败 · " + group.message})
			add(v4Row{kind: v4RowSearchAction, nodeID: group.id, label: "重试此连接", meta: "explorer-retry"})
		case group.more:
			add(v4Row{kind: v4RowSearchAction, nodeID: group.id, label: "加载更多结果", meta: "explorer-more"})
		case group.loaded && len(group.children) == 0:
			add(v4Row{kind: v4RowHint, label: "没有匹配的对象"})
		}
	}
	if root.request.Kind == browse.ExplorerSearch {
		appendGroup(root)
		return rows
	}
	if root.message != "" {
		add(v4Row{kind: v4RowHint, label: root.message})
		return rows
	}
	for _, id := range root.children {
		if group := s.explorer.nodes[id]; group != nil {
			appendGroup(group)
		}
	}
	return rows
}

func (d *nativeWindow) loadExplorerNextSearchPage(s *session, a action) {
	if n := s.explorer.nodes[a.a]; n != nil && n.request.Kind == browse.ExplorerSearch {
		if a.kind == "explorer-retry" {
			d.loadExplorer(s, n, n.retryOffset, "")
		} else if n.more {
			d.loadExplorer(s, n, n.nextOffset, "")
		}
	}
}
