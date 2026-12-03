package main

// explorer_selection_windows.go · 对象浏览器私有选中/详情路径。
//
// 这些函数只写 explorerSelectedNode 与详情栏展示状态，绝不写 activeTab.Context，
// 也不调用 refreshConnectionStatusBar：浏览对象树不会改变左下角连接状态栏。

// noteExplorerNodeSelected 记录左键/右键命中的对象树节点（仅浏览态）。
func (d *nativeWindow) noteExplorerNodeSelected(s *session, n *explorerNode) {
	if d == nil || s == nil || n == nil {
		return
	}
	if n.id == explorerSearchID {
		return
	}
	s.explorer.selected = n.id
	d.rememberNodeContext(s, n)
	d.followInspectorNode(s, n)
}

// openExplorerNodeDetails 打开右侧详情栏查看浏览节点。
// 连接、库、表、视图、列的详情都只是浏览信息，不绑定/修改执行上下文。
func (d *nativeWindow) openExplorerNodeDetails(s *session, n *explorerNode) {
	if d == nil || s == nil || n == nil {
		return
	}
	d.app.inspector = true
	d.noteExplorerNodeSelected(s, n)
	d.relayout()
	d.invalidate()
}
