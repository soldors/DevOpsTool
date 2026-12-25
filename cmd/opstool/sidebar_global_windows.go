package main

// 全局左侧栏收放：顶栏图标、Ctrl+B、toggle-sidebar 全部走同一条路径。
// SQL / API / SSH / 追踪 / 审计 / 资产 共享 d.explorerCollapsed；首页无左栏。

func (d *nativeWindow) leftSidebarAvailable() bool {
	if d == nil || d.app == nil {
		return false
	}
	if d.app.module == moduleHome {
		return false
	}
	if d.app.module == moduleSQL && len(d.app.sessions) == 0 {
		return false
	}
	return true
}

func (d *nativeWindow) toggleLeftSidebar() {
	if d == nil || d.app == nil {
		return
	}
	if !d.leftSidebarAvailable() {
		if d.app.module == moduleSQL && len(d.app.sessions) == 0 {
			d.setToast("打开查询标签后可收起对象浏览器")
		}
		return
	}
	d.explorerCollapsed = !d.explorerCollapsed
	d.syncSidebarFilterEdits()
	d.relayout()
	d.saveUIConfig()
	d.invalidate()
}
