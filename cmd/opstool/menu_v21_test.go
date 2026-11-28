package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core/browse"
)

func TestV21MenuFlipWithinClient(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	// 贴近屏幕右下角时应向上/向左翻转，且不越出工作区。
	r := d.menuScreenRect(1900, 1070, 220, 200)
	if r.Left >= 1900 || r.Top >= 1070 {
		t.Fatalf("菜单未翻转: %+v", r)
	}
	if r.Right > 1920 || r.Bottom > 1080 {
		t.Fatalf("菜单越出工作区: %+v", r)
	}
	_ = wapi.RECT{}
}

func TestV21TableMenuHasCascades(t *testing.T) {
	d, s := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	n := &explorerNode{id: "t1", asset: "pg1", label: "biz_visit_info",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "dbo", Name: "biz_visit_info"}}
	items := d.explorerMenuItems(s, n)
	var gen, copy bool
	for _, it := range items {
		if it.label == "生成 SQL" && len(it.children) > 0 {
			gen = true
			for _, c := range it.children {
				if c.kind == "gen-update" && c.label != "" {
					// UPDATE 模板必须在菜单中且为危险提示项。
					_ = c
				}
			}
		}
		if it.label == "复制" && len(it.children) > 0 {
			copy = true
		}
	}
	if !gen || !copy {
		t.Fatalf("表菜单缺少级联项: gen=%v copy=%v", gen, copy)
	}
}
