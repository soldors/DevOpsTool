package main

// scope_filter_modal_windows.go · 作用域筛选弹窗的纯业务动作：方言化预览 SQL、
// 查看 DDL（含目录项临时节点回退）与对象树定位。视图与布局在
// winui_scope_filter_windows.go 的 WinUI host.View 中。

import (
	"opstool/internal/core/browse"
)

// scopeFilterPreviewSQL 生成"预览前 100 行"的方言化 SQL。
// 统一走 explorerDialectSelect → sqlident.PreviewSQL，禁止此处再硬编码
// LIMIT / TOP / OFFSET-FETCH 等旁路分支（Oracle 11g 只认 ROWNUM）。
func (d *nativeWindow) scopeFilterPreviewSQL(assetID string, it scopeFilterItem, schema, db string) string {
	s := d.app.currentSession()
	var node *explorerNode
	if s != nil && it.nodeID != "" {
		node = s.explorer.nodes[it.nodeID]
	}
	if node == nil {
		node = &explorerNode{asset: assetID, id: it.nodeID, label: it.name,
			entry: browse.ExplorerEntry{Kind: it.kind, Name: it.name, Schema: schema, Database: db}}
	}
	return explorerDialectSelect(d.app.assetFor(assetID), node, 100)
}

// scopeFilterPreview 打开「预览前 100 行」草稿（按方言生成：MSSQL→TOP、Oracle→ROWNUM(11g 兼容)、PG/MySQL→LIMIT）。
func (d *nativeWindow) scopeFilterPreview() {
	it, ok := d.scopeFilterCurrent()
	if !ok {
		return
	}
	if it.kind != browse.ExplorerTable && it.kind != browse.ExplorerView && it.kind != browse.ExplorerPartition {
		d.setToast("仅表/视图支持预览")
		return
	}
	st := d.modal.scopeFilter
	asset, db, schema, name := st.connID, st.database, it.schema, it.name
	sqlText := d.scopeFilterPreviewSQL(asset, it, schema, db)
	d.closeModal()
	d.newExplorerQuery(asset, db, "预览 "+name, sqlText)
	d.runCurrent()
}

// scopeFilterDDL 查看所选对象的 DDL/源码。
func (d *nativeWindow) scopeFilterDDL() {
	it, ok := d.scopeFilterCurrent()
	if !ok {
		return
	}
	s := d.app.currentSession()
	if s == nil {
		return
	}
	node := s.explorer.nodes[it.nodeID]
	if node == nil {
		// 目录刚拉回、树里还没展开的对象：按 (conn, db, schema, name, kind)
		// 构造临时节点直接读源码，而不是报"对象已不在树中"。
		node = d.scopeFallbackNode(it)
		if node == nil {
			d.setToast("对象已不在树中")
			return
		}
		d.closeModal()
		d.loadExplorer(s, node, 0, "source")
		return
	}
	d.closeModal()
	d.loadExplorer(s, node, 0, "source")
}

// scopeFallbackNode 为"树中尚未展开"的目录命中项构造临时节点。
func (d *nativeWindow) scopeFallbackNode(it scopeFilterItem) *explorerNode {
	st := d.modal.scopeFilter
	if st == nil {
		return nil
	}
	db := firstNonEmpty(it.database, st.database)
	id := "scope:" + st.connID + ":" + db + ":" + it.schema + ":" + it.name + ":" + string(it.kind)
	return &explorerNode{
		id: id, asset: st.connID, label: it.name, loaded: true,
		entry: browse.ExplorerEntry{
			Kind: it.kind, Name: it.name, Schema: it.schema, Database: db, Detail: it.detail,
		},
		request: browse.ExplorerRequest{
			Kind:   it.kind,
			Parent: browse.ExplorerEntry{Database: db, Schema: it.schema, Kind: browse.ExplorerSchema, Name: it.schema},
		},
	}
}

// focusExplorerNode 把对象树滚动到目标节点（选中态已在调用方设置）。
func (d *nativeWindow) focusExplorerNode(n *explorerNode) {
	if d == nil || n == nil {
		return
	}
	d.focusAfterPaint = act("explorer-select", n.id, 0)
	d.invalidate()
}
