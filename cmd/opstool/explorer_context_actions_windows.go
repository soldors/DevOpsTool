package main

import (
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (d *nativeWindow) isExplorerDefaultDatabase(n *explorerNode) bool {
	if d.live == nil || d.live.assets == nil {
		return false
	}
	record, ok := d.live.assets.Get(core.AssetID(n.asset))
	return ok && record.Database == n.entry.Name
}

func (d *nativeWindow) setExplorerDefaultDatabase(n *explorerNode) {
	if d.live == nil || d.live.assets == nil || n.entry.Kind != browse.ExplorerDatabase || n.entry.Name == "" {
		d.setToast("无法保存连接默认库")
		return
	}
	record, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		d.setToast("连接已移除")
		return
	}
	if record.Database == n.entry.Name {
		return
	}
	oldDB := record.Database
	if oldDB == "" {
		oldDB = "postgres"
		if record.Driver == core.DriverMSSQL {
			oldDB = "master"
		}
	}
	record.Database = n.entry.Name
	if err := d.live.assets.Save(record); err != nil {
		d.setToast("保存默认库失败：" + err.Error())
		return
	}
	for _, s := range d.app.sessions {
		if s.assetID == n.asset && s.queryDatabase == "" {
			s.queryDatabase = oldDB
		}
	}
	d.reloadLiveAssets()
	d.setToast("已设为此连接的新查询默认库：" + record.Database)
}

func (d *nativeWindow) changeTableGroup(s *session, n *explorerNode, filter string, descending bool) {
	if n == nil || n.request.Kind != browse.ExplorerTable || n.entry.Kind != "" {
		return
	}
	d.changeExplorerGroup(s, n, filter, descending)
}

func (d *nativeWindow) changeCategoryGroup(s *session, n *explorerNode, filter string, descending bool) {
	if !explorerIsCategoryNode(n) {
		return
	}
	d.changeExplorerGroup(s, n, filter, descending)
}

// changeExplorerGroup 刷新一个分类目录（表或六个对象分类）的筛选/排序：
// 取消在途加载、清空旧子节点，把 Search/Descending 冻结进 request 后重新
// 从第一页读取。旧请求即使迟到也因 request token 不匹配被丢弃。
func (d *nativeWindow) changeExplorerGroup(s *session, n *explorerNode, filter string, descending bool) {
	if s == nil || n == nil || n.request.Kind == "" || n.entry.Kind != "" {
		return
	}
	if s.explorer.nodes[n.id] != n {
		return
	}
	if n.load != "" {
		if pending, ok := s.explorer.pending[n.load]; ok {
			if d.live != nil && d.live.catalog != nil {
				d.live.catalog.Cancel(n.load)
			}
			pending.cancel()
			delete(s.explorer.pending, n.load)
			delete(s.explorer.started, n.load)
		}
		if s.explorer.refreshLoad == n.load {
			s.explorer.refreshLoad = ""
			s.explorer.refresh = nil
		}
		n.load = ""
	}
	for _, child := range n.children {
		d.removeExplorerBranch(s, child)
	}
	n.children, n.loaded, n.more, n.nextOffset, n.total = nil, false, false, 0, 0
	n.request.Search, n.request.Descending, n.open = strings.TrimSpace(filter), descending, true
	d.loadExplorer(s, n, 0, "")
}

func (d *nativeWindow) promptTableGroupFilter(s *session, n *explorerNode) {
	d.showModal(modalInput, "筛选本分类", d.nodeContextLabel(n), n.request.Search, "", false,
		"输入表名的一部分，留空显示整个分类。", "", "应用", func(value string, _ bool) {
			if d.visibleExplorerSession() == s && s.explorer.nodes[n.id] == n {
				d.changeTableGroup(s, n, value, n.request.Descending)
			}
		})
}

func (d *nativeWindow) locateTriggerParent(s *session, n *explorerNode) {
	e := n.entry
	if e.Parent == "" || e.ParentOID == 0 {
		d.setToast("目录未提供触发器所属关系的身份")
		return
	}
	schema := firstNonEmpty(e.ParentSchema, e.Schema)
	d.locateCatalogRelation(s, n.asset, e.Database, schema, e.Parent, e.ParentOID)
}

func (d *nativeWindow) locateCatalogRelation(s *session, asset, database, schema, name string, oid uint32) {
	if s == nil {
		return
	}
	d.v4SetTab(s, "对象")
	d.app.sidebarFilter, d.app.filterObjects = "", ""
	d.explorerSearchChanged()
	d.searchNav.active = false
	driver := d.searchDriver(asset)
	for _, n := range s.explorer.nodes {
		e := n.entry
		if n.asset == asset && explorerIsRelation(n) && e.OID == oid && oid != 0 &&
			searchScopeEqual(driver, database, e.Database) && searchScopeEqual(driver, schema, e.Schema) &&
			searchTextEqual(driver, name, e.Name) && n.parent != "" && n.parent != explorerSearchID {
			for parent := s.explorer.nodes[n.parent]; parent != nil; parent = s.explorer.nodes[parent.parent] {
				parent.open = true
			}
			d.selectExplorerNode(s, n)
			d.openExplorerNodeDetails(s, n)
			return
		}
	}
	d.startSearchNavigation(s, asset, database, schema, "", "", name, searchHit{Kind: "RELATION", Name: name, ObjectID: oid})
}
