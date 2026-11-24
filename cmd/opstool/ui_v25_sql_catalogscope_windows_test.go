package main

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

func TestD25PaintedCatalogActionRespectsObjectScope(t *testing.T) {
	relations := func(first, second string) *browse.BrowseResult {
		return &browse.BrowseResult{Kind: browse.KindRelations, Page: core.Paging{Total: 2},
			Relations: []core.RelationInfo{{Name: first}, {Name: second}}}
	}
	tests := []struct {
		name       string
		change     func(*nativeWindow, *session)
		wantObject string
	}{
		{name: "same object after asynchronous reorder", wantObject: "sales.orders",
			change: func(d *nativeWindow, s *session) {
				s.catalog.id = "reload"
				d.onLiveBrowse(core.Event{Kind: core.EventBrowse, ID: "reload",
					SessionID: core.SessionID(strconv.Itoa(s.id)), State: string(core.BrowseReady),
					Payload: relations("sales.customers", "sales.orders")})
			}},
		{name: "object removed", change: func(_ *nativeWindow, s *session) {
			s.catalog.result = relations("sales.customers", "sales.items")
		}},
		{name: "row filtered out", change: func(d *nativeWindow, _ *session) {
			d.app.sidebarFilter = "customers"
		}},
		{name: "same name on another asset", change: func(_ *nativeWindow, s *session) {
			s.browse = "analytics-prod"
		}},
		{name: "same name in another database", change: func(_ *nativeWindow, s *session) {
			s.catalog.req.Database = "another_db"
		}},
		{name: "same name in another schema", change: func(_ *nativeWindow, s *session) {
			s.catalog.req.Schema = "another_schema"
		}},
		{name: "same name at another level", change: func(_ *nativeWindow, s *session) {
			s.catalog.req.Kind = browse.KindSchemas
			s.catalog.result = &browse.BrowseResult{Kind: browse.KindSchemas,
				Schemas: []core.SchemaInfo{{Name: "sales.orders"}}}
		}},
		{name: "same browse context in another session", change: func(d *nativeWindow, s *session) {
			other := d.app.sessions[1]
			other.browse, other.catalog = s.browse, s.catalog
			d.app.active = 1
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := makeAnchorWindow()
			t.Cleanup(d.painter.release)
			d.paintHover = &d.windowHover
			store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
			if err != nil {
				t.Fatal(err)
			}
			d.live = &liveWorkbench{assets: store}
			first := d.app.currentSession()
			first.browse, first.assetID, first.runID = "orders-prod", "inventory-staging", "keep-run"
			first.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "public"}
			first.catalog.result = relations("sales.orders", "sales.customers")
			d.paintFrame(0, wapi.RECT{Right: 1280, Bottom: 800}, false)
			rowIndex := -1
			for i := 0; i < d.hits.focusCount(); i++ {
				row, _ := d.hits.focusRect(i)
				if row.action.kind == "catalog-item" && row.label == "sales.orders" {
					rowIndex = i
					break
				}
			}
			if rowIndex == -1 {
				t.Fatal("missing painted catalog row")
			}
			d.focusIndex = rowIndex
			tt.change(d, first)
			active := d.app.currentSession()
			target, run := active.assetID, active.runID
			if !d.onKeyDown(vkReturn) {
				t.Fatal("Enter did not dispatch the painted row")
			}
			if active.object != tt.wantObject || d.app.inspector != (tt.wantObject != "") {
				t.Fatalf("object=%q inspector=%t, want object=%q", active.object, d.app.inspector, tt.wantObject)
			}
			if active.assetID != target || active.runID != run {
				t.Fatal("catalog action changed execution state")
			}
		})
	}
}
