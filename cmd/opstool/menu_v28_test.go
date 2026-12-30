package main

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

func TestMenuHoverClearsWithoutStickyState(t *testing.T) {
	d := &nativeWindow{}
	d.explorerMenu = explorerMenuState{open: true, hover: 3, focus: 3}
	d.clearMenuHover()
	if d.explorerMenu.hover != -1 || d.explorerMenu.focus != -1 {
		t.Fatalf("主菜单悬停未清除: hover=%d focus=%d", d.explorerMenu.hover, d.explorerMenu.focus)
	}
	d.explorerMenu.subHover, d.explorerMenu.subFocus = 2, 2
	d.clearSubmenuHover()
	if d.explorerMenu.subHover != -1 || d.explorerMenu.subFocus != -1 {
		t.Fatalf("子菜单悬停未清除: hover=%d focus=%d", d.explorerMenu.subHover, d.explorerMenu.subFocus)
	}
}

func TestClosesContextMenuOnNativeInput(t *testing.T) {
	cases := []struct {
		msg    uint32
		wParam uintptr
		want   bool
	}{
		{0x001C, 0, true},       // WM_ACTIVATEAPP 失活
		{0x001C, 1, false},      // WM_ACTIVATEAPP 激活
		{0x0210, 0x0201, true},  // WM_PARENTNOTIFY left down
		{0x0210, 0x0204, true},  // right down
		{0x0210, 0x0207, true},  // middle down
		{0x0210, 0x0001, false}, // WM_CREATE child notify
		{0x00A1, 0, true},       // title bar/left non-client
		{0x00A4, 0, true},       // right non-client
		{0x0003, 0, true},       // WM_MOVE
		{0x0005, 0, true},       // WM_SIZE
		{0x0007, 0, true},       // WM_SETFOCUS
		{0x020A, 0, true},       // WM_MOUSEWHEEL
		{0x0200, 0, false},      // WM_MOUSEMOVE passes through
	}
	for _, tc := range cases {
		if got := closesContextMenuOnMessage(tc.msg, tc.wParam); got != tc.want {
			t.Fatalf("message 0x%04X wparam=%#x: got %v want %v", tc.msg, tc.wParam, got, tc.want)
		}
	}
}

func TestMenuCompactMetricsAndFitsWorkArea(t *testing.T) {
	if menuRowHeight != 30 || menuHeaderHeight != 28 || menuSectionHeight != 22 ||
		menuSeparator != 7 || menuPadding != 4 || menuIconSize != 16 {
		t.Fatalf("菜单紧凑尺寸常量不符: row=%d header=%d section=%d sep=%d pad=%d icon=%d",
			menuRowHeight, menuHeaderHeight, menuSectionHeight, menuSeparator, menuPadding, menuIconSize)
	}
	work := wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 700}
	// 屏幕中下部：贴工作区底边上移，绝不翻到 y=0 盖住标题栏。
	r := fitMenuRect(900, 650, 240, 400, work, 8)
	if r.Bottom != work.Bottom-8 || r.Top != work.Bottom-400-8 || r.Left != 900-240 {
		t.Fatalf("贴底/左翻转错误: %+v", r)
	}
	// 越过顶部时只钳位到顶部 margin。
	r = fitMenuRect(20, 2, 200, 160, work, 8)
	if r.Top != 8 || r.Bottom != 168 {
		t.Fatalf("顶部钳位错误: %+v", r)
	}
	// 菜单比工作区还高：高度钳位，可滚动内容。
	r = fitMenuRect(20, 300, 200, 900, work, 8)
	if r.Bottom-r.Top != 700-16 || r.Top != 8 || r.Bottom != 692 {
		t.Fatalf("超高钳位错误: %+v", r)
	}
	// 150% DPI 下 margin 为 12px。
	r = fitMenuRect(800, 1000, 300, 500, wapi.RECT{Left: 0, Top: 0, Right: 1200, Bottom: 1050}, 12)
	if r.Bottom != 1050-12 || r.Top != 1050-500-12 {
		t.Fatalf("150%% 贴底错误: %+v", r)
	}
}

func TestCategoryMenuHeaderLoadStates(t *testing.T) {
	cases := []struct {
		name string
		n    explorerNode
		want string
	}{
		{"未加载", explorerNode{label: "表", loaded: false}, "表"},
		{"加载中", explorerNode{label: "表", loaded: false, load: "browse-1", total: 960}, "表"},
		{"已加载 960", explorerNode{label: "表", loaded: true, total: 960}, "表 · 960 个"},
		{"已加载空", explorerNode{label: "表", loaded: true, total: 0}, "表 · 空"},
		{"数量未知", explorerNode{label: "表", loaded: true, total: -1}, "表"},
		{"总数未知但已有页", explorerNode{label: "视图", loaded: true, total: 0, children: []string{"a", "b"}}, "视图"},
	}
	for _, tc := range cases {
		if got := categoryMenuHeader(&tc.n); got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestTableStructureMenuItemsComplete(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	table := &explorerNode{id: "t-structure", asset: "pg1", label: "2022年121",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "public", Name: "2022年121"}}
	items := d.explorerMenuItems(s, table)
	for i, it := range items {
		if it.section || it.sep {
			continue
		}
		if strings.TrimSpace(it.label) == "" {
			t.Fatalf("菜单项 %d (%s) 文案为空", i, it.kind)
		}
		if it.icon == menuIconNone {
			t.Fatalf("菜单项 %d (%s) 图标为空", i, it.kind)
		}
	}
	want := []string{"查看表结构 / 详情", "查看建表 DDL", "查看依赖关系", "复制 / 备份表…", "查看外键关系", "重命名…"}
	start := -1
	for i, it := range items {
		if it.section && it.label == "结构与分析" {
			start = i + 1
			break
		}
	}
	if start < 0 || start+len(want) > len(items) {
		t.Fatalf("缺少结构与分析分组: %+v", items)
	}
	for i, label := range want {
		it := items[start+i]
		if it.label != label || it.icon == menuIconNone {
			t.Fatalf("结构与分析第 %d 项不符: %+v", i+1, it)
		}
	}
	if items[start+len(want)-1].shortcut != "F2" {
		t.Fatalf("重命名快捷键=%q", items[start+len(want)-1].shortcut)
	}
	// 像素级确认各行的图标/文字真的落在窗口内（而非仅数据非空）。
	for _, dpi := range []int32{96, 120, 144, 192} {
		d.dpi = dpi
		d.painter = newNativePainter(dpi, newTheme(false))
		defer p17ReleaseWindowGDI(d, d.painter)
		if !d.paintTableMenuInkCheck(t, s, table, want) {
			t.Fatalf("%d%% DPI 下结构与分析菜单行没有渲染出图标/文字像素", dpi*100/96)
		}
	}
}

func (d *nativeWindow) paintTableMenuInkCheck(t *testing.T, s *session, table *explorerNode, want []string) bool {
	t.Helper()
	d.openExplorerMenu(s, table, 0, 0)
	edge := d.px(1000)
	buf, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer buf.release()
	d.paintMenuAt(buf.dc, box(0, 0, d.px(340), edge))
	surface := v4PaletteFor(false).Surface & 0xFFFFFF
	wanted := make(map[string]bool, len(want))
	for _, label := range want {
		wanted[label] = true
	}
	checked := 0
	for i, it := range d.explorerMenu.items {
		if !wanted[it.label] {
			continue
		}
		checked++
		r := d.explorerMenu.itemRects[i]
		ink := 0
		for y := max(r.Top, 0); y < min(r.Bottom, edge); y++ {
			for x := max(r.Left, 0); x < min(r.Right, edge); x++ {
				if pixels[int(y)*int(edge)+int(x)]&0xFFFFFF != surface {
					ink++
				}
			}
		}
		if ink < 40 {
			t.Logf("菜单行 %q 像素不足: ink=%d rect=%+v", it.label, ink, r)
			return false
		}
	}
	return checked == len(want)
}

func TestCollapseSubtreeIsAvailableForTableCategory(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	schema := &explorerNode{id: "schema-dbo", asset: "pg1", label: "dbo",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Schema: "dbo"}}
	if menuHasKind(d.explorerMenuItems(s, schema), "collapse-subtree") {
		t.Fatal("dbo schema 菜单仍含折叠当前分支")
	}
	for _, label := range []string{"表", "视图", "存储过程", "函数", "列"} {
		n := &explorerNode{id: "group-" + label, asset: "pg1", label: label}
		items := d.explorerMenuItems(s, n)
		if menuHasKind(items, "collapse-subtree") != (label == "表") {
			t.Fatalf("%s 分类菜单的折叠入口与分类权限不符", label)
		}
		if len(items) > 0 && items[len(items)-1].sep {
			t.Fatalf("%s 分类菜单末尾残留孤立分割线", label)
		}
	}
	root := s.explorer.nodes[explorerRootID("pg1")]
	if root == nil || !menuHasKind(d.explorerMenuItems(s, root), "collapse-all") {
		t.Fatal("顶层连接菜单应保留收起全部连接")
	}
}
