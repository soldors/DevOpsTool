package main

// ui_v6_sql_objactions_windows.go · V601 对象浏览器搜索/连接选择的本地可测处理逻辑。
//
// 本线实现搜索状态与命中绘制；真实文本/退格/清除的输入路由在共享 interaction 由 Codex
// 接线（见 reports/deepseek/v6/V601/INTEGRATION.md 的最小 diff）。此处提供直接可测的
// 处理器，绘制与测试均复用同一状态 d.app.sidebarFilter，保证与现有对象树过滤一致。
//
// 搜索范围（D264）：已加载的本地资产（名称/主机/驱动/库）与当前展开资产的已加载对象
// （catalogFor 目录项）。尚未从服务端按需加载的对象不在此范围——由下方
// sqlObjSearchScopeNote 在派生文案中说明。

import "strings"

// sqlObjSearchAppend 追加搜索文本并回到对象树顶部。
func (d *nativeWindow) sqlObjSearchAppend(text string) {
	if text == "" {
		return
	}
	d.app.sidebarFilter += text
	d.explorerFilterChanged()
	d.app.sidebarScroll = 0
	d.invalidate()
}

// sqlObjSearchBackspace 删除搜索文本末尾一个 rune。
func (d *nativeWindow) sqlObjSearchBackspace() {
	d.app.sidebarFilter = trimLastRune(d.app.sidebarFilter)
	d.explorerFilterChanged()
	d.app.sidebarScroll = 0
	d.invalidate()
}

// sqlObjSearchClear 清空搜索并保留当前浏览上下文（清除后恢复完整树）。
func (d *nativeWindow) sqlObjSearchClear() {
	d.app.sidebarFilter = ""
	d.explorerFilterChanged()
	d.app.sidebarScroll = 0
	d.invalidate()
}

// sqlObjVisibleAssets 返回在给定环境下匹配当前搜索的资产（供绘制与测试共用）。
func (d *nativeWindow) sqlObjVisibleAssets(env environment) []asset {
	filter := d.app.sidebarFilter
	var out []asset
	for _, a := range d.app.assets {
		if a.env != env {
			continue
		}
		if filter == "" || assetMatches(a, filter) || d.loadedObjectMatches(a, filter) {
			out = append(out, a)
		}
	}
	return out
}

func (d *nativeWindow) loadedObjectMatches(a asset, filter string) bool {
	s := d.app.currentSession()
	if s != nil && d.hasSQLExplorer() {
		root := s.explorer.nodes[explorerRootID(a.id)]
		if s.browse == a.id || (root != nil && root.open) || (s.browse == "" && s.assetID == a.id) {
			return true
		}
	}
	if s == nil || s.browse != a.id {
		return false
	}
	if d.live != nil {
		if s.catalog.result == nil {
			return false
		}
		for _, name := range catalogNames(s.catalog.result) {
			if sqlObjObjectMatches(name, filter) {
				return true
			}
		}
		// Keep the active connection visible so other loaded pages remain reachable.
		return true
	}
	for _, name := range catalogFor(a.id) {
		if sqlObjObjectMatches(name, filter) {
			return true
		}
	}
	return false
}

// sqlObjSearchHasResults 报告当前搜索是否至少有可显示资产（用于无匹配空态判断）。
func (d *nativeWindow) sqlObjSearchHasResults() bool {
	if effectiveSidebarFilter(d.app.sidebarFilter) == "" {
		return true
	}
	return len(d.sqlObjVisibleAssets(envProd)) > 0 || len(d.sqlObjVisibleAssets(envTest)) > 0
}

// sqlObjObjectMatches 判断目录项是否命中当前搜索（与绘制一致）。
func sqlObjObjectMatches(obj, filter string) bool {
	filter = effectiveSidebarFilter(filter)
	if filter == "" {
		return true
	}
	return strings.Contains(strings.ToLower(obj), strings.ToLower(filter))
}

// sqlObjSearchScopeNote 返回搜索范围提示文案（区分本地已加载 vs 未加载服务端对象）。
func sqlObjSearchScopeNote(filter string) string {
	if filter == "" {
		return ""
	}
	return "仅搜索已加载的连接与对象；未展开的服务端对象需展开后搜索"
}
