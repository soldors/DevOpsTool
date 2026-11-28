package main

import "testing"

func TestV4APISidebarRoutesSearchAndCollapse(t *testing.T) {
	d := makeAnchorWindow()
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
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(box(0, 0, 1000, 720))
	s := d.app.currentSession()
	body := resultBodyRect(d.layout.results, d.px)
	perPage := d.currentResultPageSize()
	if perPage <= 0 || perPage >= resultPageSize {
		t.Fatalf("expected compact page size, got %d", perPage)
	}
	for page := 1; page <= 2; page++ {
		d.hits.reset()
		s.view.page = page
		d.paintGrid(0, body, s)
		var indices []int
		for _, r := range d.hits.regions {
			if r.action.kind == "grid-row" {
				indices = append(indices, r.action.n)
			}
		}
		if len(indices) != perPage || indices[0] != (page-1)*perPage || indices[len(indices)-1] != page*perPage-1 {
			t.Fatalf("page %d displayed rows %v, page size %d", page, indices, perPage)
		}
	}
}
