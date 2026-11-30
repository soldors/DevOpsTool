package main

// search_navigate_windows.go · 全局搜索命中后的精确对象打开。

import (
	"strings"

	"opstool/internal/core/browse"
)

// openSearchHit 用搜索结果的限定名直接打开对象，不要求对象树已展开。
func (d *nativeWindow) openSearchHit(hit searchHit) {
	s := d.app.currentSession()
	if s == nil || strings.TrimSpace(hit.Qualified) == "" {
		return
	}
	asset := s.browse
	if asset == "" {
		asset = s.assetID
	}
	database := d.explorerCtx.Database
	if database == "" {
		database = s.queryDatabase
	}
	schema, table, column := parseSearchQualified(hit)
	name := strings.TrimSpace(hit.Name)
	if name == "" {
		name = table
	}
	kind := strings.ToUpper(strings.TrimSpace(hit.Kind))
	// 已加载对象优先复用树节点，保持现有详情/定义行为。
	for _, node := range s.explorer.nodes {
		if node == nil || !strings.EqualFold(node.entry.Name, name) {
			continue
		}
		if schema != "" && !strings.EqualFold(node.entry.Schema, schema) {
			continue
		}
		if database != "" && node.entry.Database != "" && !strings.EqualFold(node.entry.Database, database) {
			continue
		}
		if kind == "COLUMN" {
			column = node.entry.Name
			name = node.entry.Parent
			table = node.entry.Parent
			break
		}
		d.openLoadedSearchNode(s, node, hit)
		return
	}
	if column != "" {
		d.openSyntheticRelation(s, asset, database, schema, table, hit.Keyword)
		d.setToast("已打开 " + schema + "." + table + " 的列详情")
		return
	}
	switch kind {
	case "TABLE", "VIEW":
		d.openSyntheticRelation(s, asset, database, schema, name, hit.Keyword)
	case "CODE":
		d.setToast("对象树尚未加载 " + hit.Qualified + "，请先展开对应 schema 后重试")
	default:
		d.setToast("无法定位对象：" + hit.Qualified)
	}
}

func (d *nativeWindow) openLoadedSearchNode(s *session, n *explorerNode, hit searchHit) {
	s.explorer.selected = n.id
	d.invalidate()
	switch n.entry.Kind {
	case browse.ExplorerTable, browse.ExplorerView:
		d.inspectExplorerRelation(s, n, false)
	case browse.ExplorerColumn:
		parent := s.explorer.nodes[n.parent]
		if parent != nil && parent.request.Kind != "" {
			// 列分组的父节点才是表。
			parent = s.explorer.nodes[parent.parent]
		}
		if parent != nil {
			d.inspectExplorerRelation(s, parent, false)
			d.setToast("已定位列 " + n.entry.Name)
			return
		}
		fallthrough
	default:
		if hit.Keyword != "" {
			d.pendingFind, d.pendingFindNode = hit.Keyword, n.id
		}
		d.explorerCommand(s, n, "source")
	}
}

func (d *nativeWindow) openSyntheticRelation(s *session, asset, database, schema, table, keyword string) {
	if asset == "" || table == "" {
		return
	}
	id := "search:" + schema + "." + table
	e := browse.ExplorerEntry{Kind: browse.ExplorerTable, RelationKind: browse.ObjectTable,
		Database: database, Schema: schema, Name: table}
	n := &explorerNode{id: id, asset: asset, entry: e}
	s.explorerState().nodes[id] = n
	d.inspectExplorerRelation(s, n, false)
	_ = keyword
}

// parseSearchQualified 解析 schema.name / schema.table.column；带点标识符仍以
// hit.Name 为准，避免把名称本身拆坏。
func parseSearchQualified(hit searchHit) (schema, table, column string) {
	qualified := strings.TrimSpace(hit.Qualified)
	name := strings.TrimSpace(hit.Name)
	if strings.EqualFold(strings.TrimSpace(hit.Kind), "COLUMN") {
		parts := strings.Split(qualified, ".")
		if len(parts) >= 3 {
			return parts[len(parts)-3], parts[len(parts)-2], name
		}
		if len(parts) == 2 {
			return "", parts[0], name
		}
		return "", "", name
	}
	parts := strings.Split(qualified, ".")
	if len(parts) >= 2 {
		return parts[len(parts)-2], name, ""
	}
	return "", name, ""
}
