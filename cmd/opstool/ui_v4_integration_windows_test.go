package main

import (
	"fmt"
	"testing"
)

func TestV4APISidebarRoutesSearchAndCollapse(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{
		{id: "orders", name: "订单"},
		{id: "users", name: "用户", reqs: []apiRequestSpec{{id: "new", name: "创建账号"}}},
	}
	d.app.api.activeColl = 0
	sidebar := box(0, 0, 210, 640)
	d.paintAPISidebar(0, sidebar)
	for i := 0; i < d.hits.focusCount(); i++ {
		r, _ := d.hits.focusRect(i)
		if r.action.kind == "api-sidebar-search" {
			d.focusIndex = i
			break
		}
	}
	if !d.applyTextToFocus("账号") || d.app.api.sidebarSearch != "账号" {
		t.Fatalf("search input: %q", d.app.api.sidebarSearch)
	}
	d.hits.reset()
	d.paintAPISidebar(0, sidebar)
	matchingRequest := false
	for _, r := range d.hits.regions {
		if r.action.kind == "api-req" && r.action.a == "users" && r.action.b == "new" {
			matchingRequest = true
		}
		if r.action.kind == "api-coll" && r.action.n == 0 {
			t.Fatal("unmatched collection remained visible")
		}
	}
	if !matchingRequest {
		t.Fatal("matching request in an inactive collection must be visible")
	}
	if !d.applyBackspaceToFocus() || d.app.api.sidebarSearch != "账" {
		t.Fatalf("search backspace: %q", d.app.api.sidebarSearch)
	}
	d.app.api.sidebarSearch = ""
	d.hits.reset()
	d.paintAPISidebar(0, sidebar)
	for _, r := range d.hits.regions {
		if r.action.kind != "api-coll-toggle" || r.action.a != "orders" {
			continue
		}
		li := uintptr(uint16(r.rect.Left+2)) | uintptr(uint16(r.rect.Top+2))<<16
		d.onMouseUp(li)
		if d.app.api.collectionExpanded(0) {
			t.Fatal("chevron click was covered by the collection row")
		}
		return
	}
	t.Fatal("missing collection chevron")
}

func TestV4ResultPaginationUsesVisibleRows(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(box(0, 0, 1000, 720))
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "v4", columns: []column{{key: "c", label: "值"}}}
	for i := 0; i < 24; i++ {
		s.result.rows = append(s.result.rows, cellRow{"c": fmt.Sprintf("值%02d", i)})
	}
	body := resultBodyRect(d.layout.results, d.px)
	perPage := d.currentResultPageSize()
	if perPage <= 0 || perPage >= resultPageSize {
		t.Fatalf("expected compact page size, got %d", perPage)
	}
	paintedRows := func() []int {
		d.hits.reset()
		d.paintGrid(0, body, s)
		var indices []int
		for _, r := range d.hits.regions {
			if r.action.kind == "grid-row" {
				indices = append(indices, r.action.n)
			}
		}
		return indices
	}
	ascending := func(indices []int) bool {
		for i := 1; i < len(indices); i++ {
			if indices[i] != indices[i-1]+1 {
				return false
			}
		}
		return true
	}
	// 虚拟滚动：只绘制可视窗口，从第一行开始连续。
	s.view = defaultView()
	top := paintedRows()
	if len(top) == 0 || len(top) >= len(s.result.rows) || top[0] != 0 || !ascending(top) {
		t.Fatalf("top visible rows %v, want a contiguous window starting at 0", top)
	}
	// 滚动到底：末行必定可见，整段是结果尾部。
	s.view.gridScrollY = 1 << 20
	bottom := paintedRows()
	if len(bottom) == 0 || len(bottom) >= len(s.result.rows) || !ascending(bottom) {
		t.Fatalf("bottom visible rows %v, want a contiguous window", bottom)
	}
	if bottom[0] == 0 || bottom[len(bottom)-1] != len(s.result.rows)-1 {
		t.Fatalf("bottom visible rows %v, want the tail ending at %d", bottom, len(s.result.rows)-1)
	}
	if bottom[0] != len(s.result.rows)-len(bottom) {
		t.Fatalf("bottom rows are not the final window: %v", bottom)
	}
	// 筛选后只绘制匹配行，计数跟随筛选结果而不是旧页容量。
	s.view = defaultView()
	s.view.filter = "值2" // 值20–值23，共 4 行
	filtered := paintedRows()
	if len(filtered) != 4 || filtered[0] != 0 || filtered[3] != 3 || !ascending(filtered) {
		t.Fatalf("filtered visible rows %v, want 4 matching rows", filtered)
	}
}
