package main

import (
	"context"
	"strings"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type tableGroupFilterReader struct {
	explorerMSReader
	requests chan browse.ExplorerRequest
}

func (r tableGroupFilterReader) Explore(ctx context.Context, target core.Target, s core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	rows, resultPage, err := r.explorerMSReader.Explore(ctx, target, s, req, page)
	if req.Kind != browse.ExplorerTable || err != nil {
		return rows, resultPage, err
	}
	r.requests <- req
	matched := rows[:0]
	for _, row := range rows {
		if strings.Contains(row.Name, req.Search) {
			matched = append(matched, row)
		}
	}
	resultPage.Total = int64(len(matched))
	return matched, resultPage, nil
}

func TestTableGroupFilterAppliesToVisibleExplorer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		empty bool
	}{
		{"query tab", false},
		{"without query tabs", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, s, catalog, wait := mssqlExplorerFixture(t)
			defer p17ReleaseWindowGDI(d, d.painter)
			d.hwnd = v22CreateParent(t)
			d.instance = wapi.GetModuleHandleW("")
			defer d.closeModal()
			if tc.empty {
				s.id = -1
				d.emptyExplorer = s
				d.app.sessions, d.app.active = nil, -1
			}

			requests := make(chan browse.ExplorerRequest, 2)
			catalog.RegisterReader(core.DriverMSSQL, tableGroupFilterReader{requests: requests})
			parent := browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "Sales", Schema: "dbo", Name: "dbo"}
			group := &explorerNode{
				id: "table-group", asset: "ms", label: "tables",
				request: browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: parent, Descending: true},
			}
			s.explorerState().nodes[group.id] = group
			choose := func(kind string) {
				t.Helper()
				d.explorerMenu = explorerMenuState{
					open: true, session: s.id, sessionRef: s, nodeID: group.id, assetID: group.asset,
					items: d.explorerMenuItems(s, group),
				}
				d.explorerMenuChooseKind(kind)
				d.drainPending()
			}
			checkLoad := func(want string, count int) {
				t.Helper()
				if !group.open || group.request.Search != want || group.load == "" {
					t.Fatalf("filter did not reload the category: open=%v search=%q load=%q", group.open, group.request.Search, group.load)
				}
				wait()
				req := <-requests
				if req.Kind != browse.ExplorerTable || req.Parent != parent || req.Search != want || !req.Descending {
					t.Fatalf("bad filtered request: %+v", req)
				}
				if !group.loaded || len(group.children) != count || group.total != int64(count) {
					t.Fatalf("unexpected category results: %v (total=%d)", group.children, group.total)
				}
			}
			choose("filter-table-group")
			if !d.modal.open || d.modal.edit == 0 {
				t.Fatal("category filter dialog did not open")
			}
			value := mustUTF16("  Order  ")
			wapi.SendMessageW(d.modal.edit, 0x000C, 0, uintptr(unsafe.Pointer(value)))
			d.modalAccept()
			checkLoad("Order", 1)
			if node := s.explorer.nodes[group.children[0]]; node.entry.Name != "Order.Detail" {
				t.Fatalf("wrong filtered table: %q", node.entry.Name)
			}
			choose("clear-table-filter")
			checkLoad("", 3)
			if tc.empty && d.app.currentSession() != nil {
				t.Fatal("filtering a category should not create a query tab")
			}
		})
	}
}
