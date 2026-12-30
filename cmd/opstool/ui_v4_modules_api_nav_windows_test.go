package main

// G83 · API 集合导航：侧栏搜索过滤、折叠指示、方法缩写与选中态。

import (
	"strings"
	"testing"
)

func TestG83SidebarSearchFiltering(t *testing.T) {
	coll := sampleCollectionForNav()
	// 空搜索：全部命中。
	if !apiSidebarMatches("", coll) {
		t.Fatal("空搜索应全部命中")
	}
	if got := apiSidebarVisibleReqs("", coll); len(got) != len(coll.reqs) {
		t.Fatalf("空搜索应返回全部请求: %d", len(got))
	}
	// 集合名命中：整组显示。
	if !apiSidebarMatches("订单", coll) {
		t.Fatal("集合名命中失败")
	}
	if got := apiSidebarVisibleReqs("订单", coll); len(got) != len(coll.reqs) {
		t.Fatalf("集合名命中应显示组内全部请求: %d", len(got))
	}
	// 请求名命中：子集。
	got := apiSidebarVisibleReqs("健康", coll)
	if len(got) != 1 || got[0] != 0 {
		t.Fatalf("请求名过滤: %v", got)
	}
	// 方法名命中。
	if got := apiSidebarVisibleReqs("POST", coll); len(got) != 1 || got[0] != 1 {
		t.Fatalf("方法过滤: %v", got)
	}
	// 大小写不敏感。
	if got := apiSidebarVisibleReqs("post", coll); len(got) != 1 {
		t.Fatal("方法过滤应大小写不敏感")
	}
	// 无命中：空。
	if got := apiSidebarVisibleReqs("不存在", coll); len(got) != 0 {
		t.Fatalf("无命中应空: %v", got)
	}
	if apiSidebarMatches("不存在", coll) {
		t.Fatal("无命中集合应隐藏")
	}
}

func TestG83CollapseStateSemantics(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "a"}, {id: "b"}}
	a.activeColl = 0
	if !a.collectionExpanded(0) || a.collectionExpanded(1) {
		t.Fatal("unexpected default expansion")
	}
	d.dispatch(act("api-coll-toggle", "a", 0))
	d.dispatch(act("api-coll-toggle", "b", 0))
	if a.collectionExpanded(0) || !a.collectionExpanded(1) || a.activeColl != 0 {
		t.Fatal("toggle changed the selected collection or failed to expand")
	}
	a.collections[0], a.collections[1] = a.collections[1], a.collections[0]
	if !a.collectionExpanded(0) || a.collectionExpanded(1) {
		t.Fatal("expansion must follow a stable collection ID")
	}
}

func TestG83ChevronGlyphPaths(t *testing.T) {
	// 两个分支均可达且不 panic（dc=0 走无效 DC，GDI 调用安全返回）。
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	drawChevronIcon(0, d.painter, box(0, 0, 14, 14), true, 0)
	drawChevronIcon(0, d.painter, box(0, 0, 14, 14), false, 0)
}

func TestG83MethodAbbreviationsStable(t *testing.T) {
	// 方法缩写色映射覆盖全部五类（GET/POST/PUT/PATCH/DELETE）。
	w := makeAnchorWindow()
	defer p17ReleaseWindowGDI(w, w.painter)
	c := w.painter.col()
	pairs := map[string]uint32{"GET": c.Success, "POST": c.Accent, "PUT": c.Warning, "PATCH": c.Warning, "DELETE": c.Danger}
	for method, want := range pairs {
		if got := apiMethodColor(c, method); got != want {
			t.Fatalf("%s 颜色不符", method)
		}
		if got := apiMethodColor(c, strings.ToLower(method)); got != want {
			t.Fatalf("%s 小写颜色不符", method)
		}
	}
	// 未知方法 → Muted。
	if got := apiMethodColor(c, "BREW"); got != c.Muted {
		t.Fatal("未知方法应 Muted")
	}
}

func sampleCollectionForNav() apiCollection {
	return apiCollection{
		id:   "c1",
		name: "订单服务",
		reqs: []apiRequestSpec{
			{id: "r1", name: "健康检查", method: "GET", url: "/v1/orders/health"},
			{id: "r2", name: "创建订单", method: "POST", url: "/v1/orders"},
		},
	}
}
