package main

// 对象浏览器 v5：右键菜单、宽度拖拽、星标移除回归。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

func menuLabels(items []explorerMenuEntry) []string {
	var out []string
	for _, it := range items {
		if !it.sep {
			out = append(out, it.label)
		}
	}
	return out
}

func menuHasKind(items []explorerMenuEntry, kind string) bool {
	for _, it := range items {
		if it.kind == kind {
			return true
		}
	}
	return false
}

// TestV5MenuItemsPerNode 各节点类型命令集合与禁用/危险标记。
func TestV5MenuItemsPerNode(t *testing.T) {
	d, s := v4TestSession()
	root := s.explorer.nodes[explorerRootID("pg1")]
	conn := d.explorerMenuItems(s, root)
	for _, kind := range []string{"new-query", "test-connection", "refresh", "collapse-all", "copy-address"} {
		if !menuHasKind(conn, kind) {
			t.Fatalf("连接菜单缺少 %s: %v", kind, menuLabels(conn))
		}
	}
	var dangerDisabled bool
	for _, it := range conn {
		if it.kind == "delete-connection" {
			dangerDisabled = it.danger && it.disabled
		}
	}
	if !dangerDisabled {
		t.Fatal("删除连接应为危险+禁用（暂未启用确认流）")
	}
	db := s.explorer.nodes[root.children[0]]
	if !menuHasKind(d.explorerMenuItems(s, db), "new-query-db") {
		t.Fatal("库菜单缺少 在此库新建查询")
	}
	table := &explorerNode{id: "t", asset: "pg1", label: "t1",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "public", Name: "t1"}}
	tbl := d.explorerMenuItems(s, table)
	for _, kind := range []string{"preview100", "query-draft", "count", "ddl", "insert-name", "copy-name", "copy-qualified", "toggle-fav", "refresh-parent"} {
		if !menuHasKind(tbl, kind) {
			t.Fatalf("表菜单缺少 %s: %v", kind, menuLabels(tbl))
		}
	}
	col := &explorerNode{id: "c", asset: "pg1", label: "col",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Schema: "public", Parent: "t1", Name: "col"}}
	if !menuHasKind(d.explorerMenuItems(s, col), "where-fragment") {
		t.Fatal("列菜单缺少 WHERE 片段")
	}
	// 方言：SQL Server TOP / PG LIMIT / Oracle FETCH FIRST。
	if sql := explorerDialectSelect(&asset{driver: "mssql"}, table, 100); !strings.Contains(sql, "TOP 100") {
		t.Fatalf("mssql=%q", sql)
	}
	if sql := explorerDialectSelect(&asset{driver: "postgres"}, table, 100); !strings.Contains(sql, "LIMIT 100") {
		t.Fatalf("pg=%q", sql)
	}
	if sql := explorerDialectSelect(&asset{driver: "oracle"}, table, 100); !strings.Contains(sql, "FETCH FIRST 100 ROWS ONLY") {
		t.Fatalf("oracle=%q", sql)
	}
}

// TestV5MenuPaintKeysAndFlip 菜单绘制、键盘导航、Esc 关闭与边缘翻转。
func TestV5MenuPaintKeysAndFlip(t *testing.T) {
	d, s := v4TestSession()
	table := &explorerNode{id: "t1", asset: "pg1", label: "t1",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "public", Name: "t1"}}
	s.explorer.nodes["t1"] = table
	edge := d.px(268)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	d.hits.reset()
	d.openExplorerMenu(s, table, d.px(20), d.px(40))
	d.paintMenuAt(surface.dc, box(d.px(20), d.px(40), d.px(220), d.px(320)))
	if !d.explorerMenu.open || d.explorerMenu.rect == (wapi.RECT{}) {
		t.Fatal("菜单未打开")
	}
	if d.explorerMenu.rect.Right > d.px(1200) || d.explorerMenu.rect.Bottom > d.px(800) {
		t.Fatalf("菜单越界: %+v", d.explorerMenu.rect)
	}
	// 键盘向下：跳过禁用项与分隔线。
	d.explorerMenuKey(vkDown)
	idx := d.explorerMenu.focus
	if idx < 0 || d.explorerMenu.items[idx].sep || d.explorerMenu.items[idx].disabled {
		t.Fatalf("焦点落在分隔线/禁用项: %d", idx)
	}
	// 悬停重绘后背景为 accent-soft。
	r := d.explorerMenu.itemRects[idx]
	d.explorerMenuMouseMove(r.Left+d.px(30), r.Top+d.px(15))
	d.paintMenuAt(surface.dc, box(d.px(20), d.px(40), d.px(220), d.px(320)))
	px := pixels[int((r.Top+r.Bottom)/2)*int(edge)+int(r.Left+d.px(3))] & 0xFFFFFF
	pal := v4PaletteFor(false)
	if px != pal.AccentSoft {
		t.Fatalf("Hover 背景 %06X 期望 %06X", px, pal.AccentSoft)
	}
	// Esc 关闭。
	if !d.explorerMenuKey(vkEscape) || d.explorerMenu.open {
		t.Fatal("Esc 未关闭菜单")
	}
	// 靠近右下角打开：自动翻转，不越界。
	small := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(600), Bottom: d.px(400)})
	d.layout = small
	d.openExplorerMenu(s, table, d.px(560), d.px(360))
	d.paintMenuAt(surface.dc, box(d.px(20), d.px(40), d.px(220), d.px(320)))
	if d.explorerMenu.rect.Right > d.px(600) || d.explorerMenu.rect.Bottom > d.px(400) || d.explorerMenu.rect.Top < d.px(8) {
		t.Fatalf("菜单未翻转: %+v", d.explorerMenu.rect)
	}
}

// TestV5NoHoverStar 行内不再出现收藏星标命中。
func TestV5NoHoverStar(t *testing.T) {
	d, s := v4TestSession()
	edge := d.px(268)
	height := int(d.px(760))
	side := edge
	if int32(height) > side {
		side = int32(height)
	}
	surface, _, ok := newIconBitmap(0, side)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintExplorerV4(surface.dc, wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}, s)
	for _, r := range d.hits.regions {
		if r.action.kind == "explorer-star" {
			t.Fatal("仍存在悬停收藏命中")
		}
	}
}

// TestV5ResizeSashAndClamp 右侧拖拽热区调整宽度并钳位 200..min(520,45%)。
func TestV5ResizeSashAndClamp(t *testing.T) {
	d, s := v4TestSession()
	edge := d.px(268)
	height := int(d.px(760))
	side := edge
	if int32(height) > side {
		side = int32(height)
	}
	surface, _, ok := newIconBitmap(0, side)
	if !ok {
		t.Skip("no memory DIB")
	}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	d.hits.reset()
	d.paintExplorerV4(surface.dc, wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}, s)
	surface.release()
	var sash wapi.RECT
	found := false
	for _, r := range d.hits.regions {
		if r.action.kind == "explorer-resize" {
			sash, found = r.rect, true
		}
	}
	if !found {
		t.Fatal("未注册 explorer-resize 热区")
	}
	if w := sash.Right - sash.Left; w < d.px(6) || w > d.px(10) {
		t.Fatalf("热区宽度 %d 不在 6~8px", w)
	}
	start := d.explorerWidth
	if start == 0 {
		start = d.px(268)
		d.explorerWidth = start
	}
	midY := (sash.Top + sash.Bottom) / 2
	d.onMouseDown(uintptr(sash.Left+1) | uintptr(midY)<<16)
	if !d.explorerDragging {
		t.Fatal("未进入拖拽状态")
	}
	d.onMouseMove(uintptr(sash.Left+1+d.px(80)) | uintptr(midY)<<16)
	if d.explorerWidth <= start {
		t.Fatalf("宽度未增加: %d -> %d", start, d.explorerWidth)
	}
	d.onMouseMove(uintptr(sash.Left+1+d.px(4000)) | uintptr(midY)<<16)
	limit := int32(float64(d.layout.width) * 0.45)
	if limit > d.px(520) {
		limit = d.px(520)
	}
	if d.explorerWidth > limit {
		t.Fatalf("宽度未钳位: %d > %d", d.explorerWidth, limit)
	}
	d.onMouseUp(uintptr(sash.Left+1) | uintptr(midY)<<16)
	if d.explorerDragging {
		t.Fatal("拖拽状态未复位")
	}
}

// TestV5MenuScreenFlipAndExportHelpers 屏幕边缘翻转 + 导出辅助。
func TestV5MenuScreenFlipAndExportHelpers(t *testing.T) {
	d, _ := v4TestSession()
	d.dpi = 96
	work := d.menuScreenRect(100, 100, d.px(200), d.px(300))
	if work.Left < 0 || work.Top < 0 || work.Right-work.Left != d.px(200) {
		t.Fatalf("常规菜单矩形异常: %+v", work)
	}
	// 靠近右下角：应向左上翻转，且不越出工作区。
	flipped := d.menuScreenRect(100000, 100000, d.px(200), d.px(300))
	if flipped.Right > 100000 || flipped.Bottom > 100000 {
		t.Fatalf("未翻转: %+v", flipped)
	}
	if flipped.Left < 0 || flipped.Top < 0 {
		t.Fatalf("翻转后越界: %+v", flipped)
	}
	if csvField(`a,b"c`) != `"a,b""c"` {
		t.Fatalf("csv 转义错误: %q", csvField(`a,b"c`))
	}
	if sanitizeFileName("a/b:c*?") != "a_b_c__" {
		t.Fatalf("文件名清洗错误: %q", sanitizeFileName("a/b:c*?"))
	}
}
