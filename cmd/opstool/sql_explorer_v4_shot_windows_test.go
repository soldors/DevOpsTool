package main

// v4 对象浏览器离屏截图：浅/深主题、100%/150% DPI、深展开 + 选中。

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

func TestV4ExplorerShot(t *testing.T) {
	out := os.Getenv("GLM_EXPLORER_V4_SHOT")
	if out == "" {
		t.Skip("GLM_EXPLORER_V4_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cases := []struct {
		name    string
		dark    bool
		dpi     int32
		tab     int
		scroll  bool
		columns bool
	}{
		{"light-objects", false, 96, v4TabObjects, false, false},
		{"dark-objects", true, 96, v4TabObjects, false, false},
		{"light-favorites", false, 96, v4TabFavorites, false, false},
		{"light-history", false, 96, v4TabHistory, false, false},
		{"light-objects-150dpi", false, 144, v4TabObjects, false, false},
		{"light-scrollbars", false, 96, v4TabObjects, true, false},
		{"light-columns", false, 96, v4TabObjects, false, true},
		{"light-columns-150dpi", false, 144, v4TabObjects, false, true},
	}
	for _, tc := range cases {
		d, s := v4TestSession()
		defer p17ReleaseWindowGDI(d, d.painter)
		d.dpi = tc.dpi
		d.app.theme = newTheme(tc.dark)
		d.painter = newNativePainter(tc.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		s.explorer.tab = tc.tab
		s.explorer.selected = s.explorer.nodes[explorerRootID("pg1")].children[0]
		for _, id := range []string{"pg1"} {
			_ = id
		}
		// 字段视图：构造一列「列」分组与中文列名，验证字段图标与通栏选中。
		if tc.columns {
			root := s.explorer.nodes[explorerRootID("pg1")]
			db := s.explorer.nodes[root.children[0]]
			schema := s.explorer.nodes[db.children[0]]
			tables := s.explorer.nodes[schema.children[0]]
			tableID := tables.id + "/tbl2023"
			groupID := tableID + "/group:column"
			s.explorer.nodes[tableID] = &explorerNode{id: tableID, parent: tables.id, asset: "pg1", label: "2023年118", open: true,
				entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: "2023年118"}}
			s.explorer.nodes[groupID] = &explorerNode{id: groupID, parent: tableID, asset: "pg1", label: "列", open: true, loaded: true,
				request: browse.ExplorerRequest{Kind: browse.ExplorerColumn}, total: 6}
			var cols []string
			for _, name := range []string{"单位数量", "含税单价", "零价金额", "客户编号", "创建时间", "备注"} {
				id := groupID + "/col:" + name
				s.explorer.nodes[id] = &explorerNode{id: id, parent: groupID, asset: "pg1", label: name,
					entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Name: name, Parent: "2023年118"}}
				cols = append(cols, id)
			}
			s.explorer.nodes[groupID].children = cols
			s.explorer.nodes[tableID].children = []string{groupID}
			tables.children = append(tables.children, tableID)
			s.explorer.selected = cols[2]
		}
		// 滚动条场景：追加大量长名表并选中其中的字段行。
		if tc.scroll {
			root := s.explorer.nodes[explorerRootID("pg1")]
			db := s.explorer.nodes[root.children[0]]
			schema := s.explorer.nodes[db.children[0]]
			tables := s.explorer.nodes[schema.children[0]]
			long := "production_order_line_items_history_2023_2024_final"
			for i := 0; i < 40; i++ {
				id := tables.id + "/bulk" + itoaDPI(int32(i))
				s.explorer.nodes[id] = &explorerNode{id: id, parent: tables.id, asset: "pg1", label: long,
					entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: long}}
				tables.children = append(tables.children, id)
			}
			s.explorer.selected = tables.children[2]
		}
		// 收藏/历史内容
		leafID := s.explorer.nodes[explorerRootID("pg1")].children[0] + "/schema:public/group:table/t1"
		s.explorer.fav[leafID] = true
		d.pushExplorerHistory(s, "orders", "SELECT id, name FROM public.orders WHERE created_at > now() - interval '7 days'")
		d.pushExplorerHistory(s, "customers", "SELECT * FROM public.customers")
		edge := d.px(268)
		height := int(d.px(760))
		side := edge
		if int32(height) > side {
			side = int32(height)
		}
		surface, pixels, ok := newIconBitmap(0, side)
		if !ok {
			t.Skip("no memory DIB")
		}
		rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
		d.layout = d.computeLayout(rect)
		d.hits.reset()
		d.paintExplorerV4(surface.dc, rect, s)
		flushIconGDI.Call()
		img := image.NewRGBA(image.Rect(0, 0, int(edge), height))
		for y := 0; y < height; y++ {
			for x := 0; x < int(edge); x++ {
				v := pixels[y*int(side)+x]
				img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
			}
		}
		name := filepath.Join(out, tc.name+".png")
		f, err := os.Create(name)
		if err != nil {
			surface.release()
			t.Fatalf("create: %v", err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			surface.release()
			t.Fatalf("encode: %v", err)
		}
		f.Close()
		surface.release()
		t.Logf("saved %s (%dx%d)", name, img.Bounds().Dx(), img.Bounds().Dy())
	}
}
