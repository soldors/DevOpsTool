package main

// G83 · API 集合导航的呈现辅助：侧栏搜索值与折叠状态。
//
// 状态暂存于本文件（单窗口单 API 页，与 apiState 等价）；
// 建议（裁决项）：将 sidebarSearch / collCollapsed 移入 apiState
// （app_windows.go 归 Codex），迁移时仅需把两处读写改为字段访问。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// apiSidebarSearch 保存侧栏搜索框的当前文本（呈现层过滤，不改数据）。
var apiSidebarSearch string

// apiCollCollapsed 记录被用户手动折叠的集合索引。
var apiCollCollapsed = map[int]bool{}

// apiSidebarMatches 报告集合（或其任一请求）是否命中搜索文本。
// q 为空时全部命中。
func apiSidebarMatches(q string, coll apiCollection) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(coll.name), q) {
		return true
	}
	for _, req := range coll.reqs {
		if strings.Contains(strings.ToLower(req.name), q) ||
			strings.Contains(strings.ToLower(req.url), q) ||
			strings.Contains(strings.ToLower(req.method), q) {
			return true
		}
	}
	return false
}

// apiSidebarVisibleReqs 返回集合内命中搜索的请求子集（索引对齐原切片）。
func apiSidebarVisibleReqs(q string, coll apiCollection) []int {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		idx := make([]int, len(coll.reqs))
		for i := range idx {
			idx[i] = i
		}
		return idx
	}
	var out []int
	for i, req := range coll.reqs {
		if strings.Contains(strings.ToLower(req.name), q) ||
			strings.Contains(strings.ToLower(req.url), q) ||
			strings.Contains(strings.ToLower(req.method), q) ||
			strings.Contains(strings.ToLower(coll.name), q) {
			out = append(out, i)
		}
	}
	return out
}

// toggleAPICollectionCollapse 折叠/展开集合并保持选中状态不变。
func toggleAPICollectionCollapse(ci int) {
	if apiCollCollapsed[ci] {
		delete(apiCollCollapsed, ci)
		return
	}
	apiCollCollapsed[ci] = true
}

// drawChevronGlyph 绘制折叠指示：expanded 时向下箭头，否则向右。
func drawChevronGlyph(d *nativeWindow, dc uintptr, p nativePainter, r wapi.RECT, expanded bool, color uint32) {
	cx := r.Left + (r.Right-r.Left)/2
	cy := r.Top + (r.Bottom-r.Top)/2
	arm := d.px(6) // 臂长 6 逻辑像素
	if expanded {
		p.stroke(dc, cx-arm, cy-arm/2, cx, cy+arm/2, color)
		p.stroke(dc, cx, cy+arm/2, cx+arm, cy-arm/2, color)
		return
	}
	p.stroke(dc, cx-arm/2, cy-arm, cx+arm/2, cy, color)
	p.stroke(dc, cx+arm/2, cy, cx-arm/2, cy+arm, color)
}
