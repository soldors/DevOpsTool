package main

// api_tree_windows.go · API 集合树的层级扁平化（阶段二·2）。
//
// 把「集合/子文件夹 → 请求」的层级按展开状态压平为有序节点列表，供绘制与命中复用：
//   - 顶层节点 = parentID 为空的集合；子文件夹 = parentID 指向某集合/文件夹；
//   - 命中与请求归属统一用集合/文件夹 ID（请求的 CollectionID 指向其所在节点）。

import "strings"

// apiTreeNode 是压平后的一个树行。
type apiTreeNode struct {
	collID    string
	name      string
	depth     int
	isFolder  bool // 有子文件夹
	reqIdx    int  // >=0 表示这是该集合/文件夹下的请求（索引对齐 coll.reqs）；-1 表示集合/文件夹行
	reqID     string
	reqMethod string
	reqName   string
}

// apiChildCollections 返回某父节点（parentID）下的集合/文件夹在 collections 中的下标（保持顺序）。
func (a *apiState) apiChildCollections(parentID string) []int {
	var out []int
	for i := range a.collections {
		if a.collections[i].parentID == parentID {
			out = append(out, i)
		}
	}
	return out
}

// apiFolderHasChildren 报告某节点下是否有子文件夹。
func (a *apiState) apiFolderHasChildren(collID string) bool {
	for i := range a.collections {
		if a.collections[i].parentID == collID {
			return true
		}
	}
	return false
}

// apiCollectionHasVisibleReqs 报告某节点下是否有命中搜索的请求。
func (a *apiState) apiCollectionHasVisibleReqs(coll apiCollection) bool {
	return len(apiSidebarVisibleReqs(a.sidebarSearch, coll)) > 0
}

// apiNodeVisible 报告节点是否应显示（自身或其后代/请求命中搜索）。
func (a *apiState) apiNodeVisible(collID string, depth int) bool {
	if depth > 64 {
		return false
	}
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		return false
	}
	coll := a.collections[ci]
	if apiSidebarMatches(a.sidebarSearch, coll) {
		return true
	}
	if a.apiCollectionHasVisibleReqs(coll) {
		return true
	}
	for _, child := range a.apiChildCollections(collID) {
		if a.apiNodeVisible(a.collections[child].id, depth+1) {
			return true
		}
	}
	return false
}

// apiTreeNodes 依据当前展开状态与搜索词压平整棵树（有序）。
func (a *apiState) apiTreeNodes() []apiTreeNode {
	var out []apiTreeNode
	var walk func(parentID string, depth int)
	walk = func(parentID string, depth int) {
		if depth > 64 {
			return
		}
		for _, ci := range a.apiChildCollections(parentID) {
			coll := a.collections[ci]
			if !a.apiNodeVisible(coll.id, 0) {
				continue
			}
			isFolder := a.apiFolderHasChildren(coll.id)
			out = append(out, apiTreeNode{collID: coll.id, name: coll.name, depth: depth,
				isFolder: isFolder, reqIdx: -1})
			if a.collectionExpanded(ci) {
				for _, ri := range apiSidebarVisibleReqs(a.sidebarSearch, coll) {
					req := coll.reqs[ri]
					out = append(out, apiTreeNode{collID: coll.id, depth: depth + 1, reqIdx: ri,
						reqID: req.id, reqMethod: req.method, reqName: req.name})
				}
				// 递归子文件夹（根节点自身展开后显示子文件夹）。
				walk(coll.id, depth+1)
			}
		}
	}
	walk("", 0)
	return out
}

// findCollectionIndexByID 兼容别名（存在即用，否则创建）。
func (a *apiState) collectionIndexByID(id string) int { return a.findCollectionIndex(id) }

var _ = strings.TrimSpace

// 旧版删除集合后可能留下悬空目录。仅修复内存树，不改写用户配置。
func (a *apiState) restoreAPIRoots() {
	ids := make(map[string]bool, len(a.collections))
	for _, c := range a.collections {
		ids[c.id] = true
	}
	for i := range a.collections {
		c := &a.collections[i]
		if c.parentID != "" && (!ids[c.parentID] || c.parentID == c.id) {
			c.parentID = ""
		}
	}
	if !ids[a.sidebarCollID] {
		a.sidebarCollID = ""
	}
}
