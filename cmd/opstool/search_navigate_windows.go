package main

// search_navigate_windows.go · 全局搜索命中后的精确对象定位。

import (
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// searchDriver 返回资产驱动；测试夹具或未同步的旧树可能没有资产记录，
// 此时保持原有大小写不敏感语义。PostgreSQL 目录名区分大小写，必须按
// 实际名称精确匹配。
func (d *nativeWindow) searchDriver(asset string) core.Driver {
	if d != nil && d.live != nil && d.live.assets != nil && asset != "" {
		if rec, ok := d.live.assets.Get(core.AssetID(asset)); ok {
			return rec.Driver
		}
	}
	if d != nil && d.app != nil {
		if a := d.app.assetFor(asset); a != nil {
			switch strings.ToLower(strings.TrimSpace(a.driver)) {
			case "postgres", "postgresql":
				return core.DriverPostgres
			case "mssql", "sql server", "sqlserver":
				return core.DriverMSSQL
			case "mysql", "mariadb":
				return core.DriverMySQL
			case "oracle":
				return core.DriverOracle
			}
		}
	}
	return ""
}

func searchTextEqual(driver core.Driver, want, got string) bool {
	if want == "" {
		return true
	}
	if driver == core.DriverPostgres {
		return got == want
	}
	return strings.EqualFold(got, want)
}

// searchScopeEqual 对库/schema/父对象做范围比较；PostgreSQL 缺字段时不能
// 假定相等，必须继续逐级加载或明确失败。
func searchScopeEqual(driver core.Driver, want, got string) bool {
	if want == "" {
		return true
	}
	if got == "" {
		return driver != core.DriverPostgres
	}
	return searchTextEqual(driver, want, got)
}

func searchObjectIDEqual(driver core.Driver, want, got uint32) bool {
	if want == 0 {
		return true
	}
	if driver == core.DriverPostgres {
		return got == want
	}
	return got == 0 || got == want
}

// searchNavigation 是一次搜索命中的逐级树定位状态；epoch 用于丢弃迟到结果。
type searchNavigation struct {
	active   bool
	epoch    uint64
	asset    string
	database string
	schema   string
	table    string
	column   string
	name     string
	kind     string
	detail   string
	keyword  string
	objectID uint32
	category int
}

// openSearchHit 优先复用已加载节点；否则按库/schema/分类逐级加载并定位。
func (d *nativeWindow) openSearchHit(hit searchHit) {
	s := d.app.currentSession()
	if s == nil || strings.TrimSpace(hit.Qualified) == "" {
		return
	}
	asset := s.browse
	if asset == "" {
		asset = s.assetID
	}
	database := d.explorerSelectedNode.Database
	if database == "" {
		database = s.queryDatabase
	}
	schema, table, column := parseSearchQualified(hit)
	if hit.Database != "" {
		database = hit.Database
	}
	if hit.Schema != "" {
		schema = hit.Schema
	}
	if hit.ObjectName != "" {
		table = hit.ObjectName
	}
	if hit.ParentName != "" && strings.EqualFold(hit.Kind, "COLUMN") {
		table = hit.ParentName
	}
	name := strings.TrimSpace(hit.Name)
	if strings.EqualFold(hit.Kind, "COLUMN") {
		name = column
		if name == "" {
			name = hit.Name
		}
	} else if table != "" {
		name = table
	}
	if strings.EqualFold(hit.Kind, "COLUMN") {
		if node := d.findLoadedColumnNode(s, asset, database, schema, table, name, hit.ObjectID); node != nil {
			d.openLoadedSearchNode(s, node, hit)
			return
		}
	} else if node := d.findLoadedSearchNode(s, asset, database, schema, name, hit.ObjectID); node != nil {
		d.openLoadedSearchNode(s, node, hit)
		return
	}
	d.startSearchNavigation(s, asset, database, schema, table, column, name, hit)
}

// findLoadedColumnNode 要求列名、schema/库、父表名和父对象 OID 同时匹配；
// PostgreSQL 没有父 OID 时按目录实际名称精确比较，绝不能用忽略大小写的
// 同名列替代。只按列名找到同名列时绝不选中别的表。
func (d *nativeWindow) findLoadedColumnNode(s *session, asset, database, schema, parent, column string, parentOID uint32) *explorerNode {
	driver := d.searchDriver(asset)
	for _, node := range s.explorer.nodes {
		if node == nil || node.entry.Kind != browse.ExplorerColumn || !searchTextEqual(driver, column, node.entry.Name) {
			continue
		}
		if asset != "" && node.asset != "" && node.asset != asset {
			continue
		}
		if !searchScopeEqual(driver, schema, node.entry.Schema) {
			continue
		}
		if !searchScopeEqual(driver, database, node.entry.Database) {
			continue
		}
		if !searchScopeEqual(driver, parent, node.entry.Parent) {
			continue
		}
		if !searchObjectIDEqual(driver, parentOID, node.entry.ParentOID) {
			continue
		}
		return node
	}
	return nil
}
func (d *nativeWindow) findLoadedSearchNode(s *session, asset, database, schema, name string, oid uint32) *explorerNode {
	driver := d.searchDriver(asset)
	for _, node := range s.explorer.nodes {
		if node == nil || !searchTextEqual(driver, name, node.entry.Name) {
			continue
		}
		if asset != "" && node.asset != "" && node.asset != asset {
			continue
		}
		if !searchScopeEqual(driver, schema, node.entry.Schema) {
			continue
		}
		if !searchScopeEqual(driver, database, node.entry.Database) {
			continue
		}
		if !searchObjectIDEqual(driver, oid, node.entry.OID) {
			continue
		}
		return node
	}
	return nil
}

func (d *nativeWindow) startSearchNavigation(s *session, asset, database, schema, table, column, name string, hit searchHit) {
	if asset == "" {
		d.setToast("搜索命中缺少连接信息")
		return
	}
	d.searchNav = searchNavigation{
		active: true, epoch: d.searchNav.epoch + 1, asset: asset, database: database,
		schema: schema, table: table, column: column, name: name,
		kind: strings.ToUpper(hit.Kind), detail: strings.ToUpper(hit.Detail), keyword: hit.Keyword, objectID: hit.ObjectID,
	}
	rootID := explorerRootID(asset)
	root := s.explorer.nodes[rootID]
	if root == nil {
		label := asset
		if a := d.app.assetFor(asset); a != nil {
			label = a.name
		}
		root = &explorerNode{id: rootID, asset: asset, label: label,
			request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
		s.explorerState().nodes[rootID] = root
		s.browse = asset
	}
	if !root.open || !root.loaded {
		root.open = true
		d.loadExplorer(s, root, 0, "")
		return
	}
	d.advanceSearchLocate(s)
}

// advanceSearchLocate 在每次浏览回包后推进一层；找不到时明确反馈并停止。
func (d *nativeWindow) advanceSearchLocate(s *session) {
	nav := &d.searchNav
	if !nav.active || s == nil || d.app.currentSession() != s || d.app.module != moduleSQL {
		return
	}
	driver := d.searchDriver(nav.asset)
	if d.live == nil || d.live.assets == nil {
		d.failSearchNavigation("对象树未连接，无法继续定位")
		return
	}
	root := s.explorer.nodes[explorerRootID(nav.asset)]
	if root == nil || root.load != "" {
		return
	}
	if !root.loaded || !root.open {
		root.open = true
		d.loadExplorer(s, root, 0, "")
		return
	}
	dbNode := childMatching(root, s, func(e browse.ExplorerEntry) bool {
		return e.Kind == browse.ExplorerDatabase && (nav.database == "" ||
			searchScopeEqual(driver, nav.database, e.Database) || searchScopeEqual(driver, nav.database, e.Name))
	})
	if dbNode == nil {
		if root.more {
			d.loadExplorer(s, root, root.nextOffset, "")
			return
		}
		d.failSearchNavigation("未找到数据库 " + nav.database)
		return
	}
	if dbNode.load != "" {
		return
	}
	if !dbNode.open || !dbNode.loaded {
		dbNode.open = true
		d.loadExplorer(s, dbNode, 0, "")
		return
	}
	schemaNode := childMatching(dbNode, s, func(e browse.ExplorerEntry) bool {
		return e.Kind == browse.ExplorerSchema && (nav.schema == "" || searchScopeEqual(driver, nav.schema, e.Schema))
	})
	if schemaNode == nil {
		if dbNode.more {
			d.loadExplorer(s, dbNode, dbNode.nextOffset, "")
			return
		}
		d.failSearchNavigation("未找到 schema " + nav.schema)
		return
	}
	schemaNode.open = true
	if !schemaNode.loaded {
		d.loadExplorer(s, schemaNode, 0, "")
		return
	}
	kinds := searchCategoryKinds(nav)
	var group *explorerNode
	for i := nav.category; i < len(kinds); i++ {
		id := schemaNode.id + "/group:" + string(kinds[i])
		if candidate := s.explorer.nodes[id]; candidate != nil {
			group, nav.category = candidate, i
			break
		}
	}
	if group == nil {
		d.failSearchNavigation("未找到对象分类")
		return
	}
	if group.load != "" {
		return
	}
	if !group.open || !group.loaded {
		group.open = true
		d.loadExplorer(s, group, 0, "")
		return
	}
	targetName := nav.name
	if nav.kind == "COLUMN" {
		targetName = nav.table
	}
	target := childMatching(group, s, func(e browse.ExplorerEntry) bool {
		if !searchTextEqual(driver, targetName, e.Name) {
			return false
		}
		if driver == core.DriverPostgres {
			return nav.objectID == 0 || e.OID == nav.objectID
		}
		return nav.objectID == 0 || e.OID == nav.objectID || (nav.kind != "RELATION" && e.OID == 0)
	})
	if target == nil {
		if group.request.Kind == browse.ExplorerTable && group.request.Search != "" {
			d.changeTableGroup(s, group, "", group.request.Descending)
			return
		}
		if group.more {
			d.loadExplorer(s, group, group.nextOffset, "")
			return
		}
		if nav.category+1 < len(kinds) {
			nav.category++
			d.advanceSearchLocate(s)
			return
		}
		d.failSearchNavigation("对象树中未找到 " + targetName)
		return
	}
	resolved := target
	if nav.kind == "COLUMN" && nav.column != "" {
		columnGroupID := target.id + "/group:" + string(browse.ExplorerColumn)
		columnGroup := s.explorer.nodes[columnGroupID]
		if columnGroup != nil {
			if columnGroup.load != "" {
				return
			}
			if !columnGroup.loaded {
				columnGroup.open = true
				d.loadExplorer(s, columnGroup, 0, "")
				return
			}
			if column := childMatching(columnGroup, s, func(e browse.ExplorerEntry) bool {
				return searchTextEqual(driver, nav.column, e.Name)
			}); column != nil {
				resolved = column
			}
		}
	}
	d.searchNav.active = false
	d.selectExplorerNode(s, resolved)
	d.openLoadedSearchNode(s, resolved, searchHit{Kind: nav.kind, Keyword: nav.keyword, Name: nav.name})
}

func searchCategoryKinds(nav *searchNavigation) []browse.ExplorerKind {
	switch nav.kind {
	case "RELATION":
		return []browse.ExplorerKind{browse.ExplorerTable, browse.ExplorerView}
	case "VIEW":
		return []browse.ExplorerKind{browse.ExplorerView}
	case "COLUMN":
		return []browse.ExplorerKind{browse.ExplorerTable, browse.ExplorerView}
	case "CODE":
		switch {
		case strings.Contains(nav.detail, "FUNCTION"):
			return []browse.ExplorerKind{browse.ExplorerFunction}
		case strings.Contains(nav.detail, "TRIGGER"):
			return []browse.ExplorerKind{browse.ExplorerTrigger}
		default:
			return []browse.ExplorerKind{browse.ExplorerProcedure, browse.ExplorerFunction, browse.ExplorerTrigger}
		}
	}
	return []browse.ExplorerKind{browse.ExplorerTable}
}

func childMatching(parent *explorerNode, s *session, match func(browse.ExplorerEntry) bool) *explorerNode {
	for _, id := range parent.children {
		child := s.explorer.nodes[id]
		if child != nil && match(child.entry) {
			return child
		}
	}
	return nil
}

func (d *nativeWindow) failSearchNavigation(message string) {
	d.searchNav.active = false
	d.setToast(message)
}

func (d *nativeWindow) selectExplorerNode(s *session, n *explorerNode) {
	if n == nil {
		return
	}
	s.explorer.selected = n.id
	d.scrollExplorerToNode(s, n.id)
	d.invalidate()
}

// scrollExplorerToNode 粗略计算节点在侧栏中的行高并调整滚动，让定位结果可见。
func (d *nativeWindow) scrollExplorerToNode(s *session, id string) {
	content := d.layout.sidebar
	content.Top += d.px(46 + 28 + 8)
	if strings.TrimSpace(d.app.sidebarFilter) != "" {
		content.Top += d.px(31)
	}
	y := content.Top - d.app.sidebarScroll
	rowH := d.px(25)
	for _, env := range []environment{envProd, envTest} {
		items := d.sqlObjVisibleAssets(env)
		if len(items) == 0 {
			continue
		}
		y += d.px(26)
		for _, asset := range items {
			y += d.px(46)
			if root := s.explorer.nodes[explorerRootID(asset.id)]; root != nil && root.open {
				if found := d.walkExplorerRow(s, root, id, &y, rowH); found {
					if y < content.Top {
						d.app.sidebarScroll = max(0, d.app.sidebarScroll-(content.Top-y))
					} else if y+rowH > content.Bottom {
						d.app.sidebarScroll += y + rowH - content.Bottom
					}
					return
				}
			}
		}
	}
	_ = id
}

func (d *nativeWindow) walkExplorerRow(s *session, n *explorerNode, want string, y *int32, rowH int32) bool {
	if n == nil {
		return false
	}
	if n.id != explorerRootID(n.asset) {
		if n.id == want {
			return true
		}
		*y += rowH
	}
	if !n.open {
		return false
	}
	for _, key := range n.children {
		if d.walkExplorerRow(s, s.explorer.nodes[key], want, y, rowH) {
			return true
		}
	}
	return false
}

// findColumnParentTable 从列节点解析所属表：优先父分组，其次按 Parent/ParentOID
// 在树中查找。PostgreSQL 依赖目录实际名称精确匹配，避免同名列打开错表。
func (d *nativeWindow) findColumnParentTable(s *session, column *explorerNode) *explorerNode {
	if parent := s.explorer.nodes[column.parent]; parent != nil {
		if parent.entry.Kind == browse.ExplorerTable || parent.entry.Kind == browse.ExplorerView {
			return parent
		}
		if parent.request.Kind != "" {
			if table := s.explorer.nodes[parent.parent]; table != nil {
				return table
			}
		}
	}
	driver := d.searchDriver(column.asset)
	for _, node := range s.explorer.nodes {
		if node == nil || (node.entry.Kind != browse.ExplorerTable && node.entry.Kind != browse.ExplorerView) {
			continue
		}
		if driver == core.DriverPostgres && column.entry.Parent == "" && column.entry.ParentOID == 0 {
			continue
		}
		if !searchScopeEqual(driver, column.entry.Parent, node.entry.Name) {
			continue
		}
		if !searchScopeEqual(driver, column.entry.Schema, node.entry.Schema) {
			continue
		}
		if driver == core.DriverPostgres {
			if column.entry.ParentOID != 0 && node.entry.OID != column.entry.ParentOID {
				continue
			}
		} else if column.entry.ParentOID != 0 && node.entry.OID != 0 && node.entry.OID != column.entry.ParentOID {
			continue
		}
		return node
	}
	return nil
}

func (d *nativeWindow) openLoadedSearchNode(s *session, n *explorerNode, hit searchHit) {
	d.selectExplorerNode(s, n)
	d.rememberNodeContext(s, n)
	d.followInspectorNode(s, n)
	switch n.entry.Kind {
	case browse.ExplorerTable, browse.ExplorerView:
		if !d.app.inspector {
			d.inspectExplorerRelation(s, n, false)
		}
	case browse.ExplorerColumn:
		parent := d.findColumnParentTable(s, n)
		if parent != nil {
			d.inspectExplorerRelation(s, parent, false)
			// 详情请求会选中父表；列命中必须保留列节点自身的选中与滚动。
			s.explorer.selected = n.id
			d.scrollExplorerToNode(s, n.id)
			d.invalidate()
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

// openSyntheticRelation 在实时目录无法展开时直接打开对象详情。
func (d *nativeWindow) openSyntheticRelation(s *session, asset, database, schema, table, keyword string) {
	if asset == "" || table == "" {
		return
	}
	id := "search:" + schema + "." + table
	e := browse.ExplorerEntry{Kind: browse.ExplorerTable, RelationKind: browse.ObjectTable,
		Database: database, Schema: schema, Name: table}
	n := &explorerNode{id: id, asset: asset, entry: e}
	s.explorerState().nodes[id] = n
	if d.app.inspector {
		d.followInspectorNode(s, n)
	} else {
		d.inspectExplorerRelation(s, n, false)
	}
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
