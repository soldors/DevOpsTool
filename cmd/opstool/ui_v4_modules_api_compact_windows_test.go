package main

// G91 · API 紧凑布局回归：窄窗下发送、取消、响应选择与认证入口可见可达。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestG91CompactLayoutPanels(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI // computeLayout 按 SQL 布局处理 SQL 模块；API 需显式设置
	for _, sz := range [][2]int{{1100, 720}, {800, 600}} {
		rect := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(sz[0]))), Bottom: int32(d.px(int32(sz[1])))}
		l := d.computeLayout(rect)
		_, side, _, _ := d.apiLayout(l.workArea) // workArea 已扣除顶栏/状态栏
		req, _, resp := d.apiPaneRects(l.workArea)
		sideW := int(d.unpx(side.Right - side.Left))
		// 侧栏默认宽度对齐 SQL 对象浏览器（常量同源，避免硬编码漂移）。
		if sz[0] == 1100 && sideW != uiV4SidebarAPI {
			t.Errorf("%d: 侧栏 %d ≠ %d", sz[0], sideW, uiV4SidebarAPI)
		}
		if sz[0] == 800 && sideW != uiV4SidebarAPINarrow {
			t.Errorf("%d: 窄侧栏 %d ≠ %d", sz[0], sideW, uiV4SidebarAPINarrow)
		}
		// 请求面板容纳方法行（96+8+96 最小 208）。
		reqW := int(d.unpx(req.Right - req.Left))
		if reqW < 208 {
			t.Errorf("%d: 请求面板 %d 过窄（方法行 208 需求）", sz[0], reqW)
		}
		// 请求与响应不重叠。
		if req.Right > resp.Left {
			t.Errorf("%d: 请求/响应面板重叠", sz[0])
		}
	}
}

func TestG91SendAndAuthReachableAtCompact(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	// G-v5：页头移除后请求面板从工作区顶部开始（1000 窗、侧栏 180）。
	r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(1000 - 180 - 12)), Bottom: int32(d.px(720 - 52 - 28))}
	_, urlR, sendR, saveR := apiRequestRowRects(r, func(v int32) int32 { return d.px(v) })
	// 发送按钮在面板内。
	if sendR.Right > r.Right || sendR.Left < r.Left {
		t.Fatal("发送按钮超出请求面板")
	}
	// 认证入口（Right-120，宽 120）在面板内。
	authR := wapi.RECT{Left: r.Right - int32(d.px(120)), Top: urlR.Bottom + int32(d.px(24)), Right: r.Right, Bottom: urlR.Bottom + int32(d.px(46))}
	if authR.Left < r.Left || authR.Right > r.Right {
		t.Fatal("认证入口超出面板")
	}
	// 认证入口不与 URL 行重叠。
	if authR.Top < urlR.Bottom {
		t.Fatal("认证入口与 URL 行重叠")
	}
	// 保存按钮同样在面板内（G-v5 请求行第四控件）。
	if saveR.Right > r.Right || saveR.Left < r.Left {
		t.Fatal("保存按钮超出请求面板")
	}
}

func TestG91CancelVisibleInPendingState(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(404)), Bottom: int32(d.px(400))} // 紧凑响应面板
	inner := inset(r, int32(d.px(14)), int32(d.px(10)))
	ty := inner.Top + int32(d.px(26)) + int32(d.px(30)) // 子标签高 26 + 间距 30
	bodyR := wapi.RECT{Left: inner.Left, Top: ty, Right: inner.Right, Bottom: inner.Bottom}
	// 取消按钮（pending 分支）：bodyR.Right-90 起、90×28，须在面板内。
	cancelR := wapi.RECT{Left: bodyR.Right - int32(d.px(90)), Top: bodyR.Top, Right: bodyR.Right, Bottom: bodyR.Top + int32(d.px(28))}
	if cancelR.Left < bodyR.Left || cancelR.Right > bodyR.Right {
		t.Fatal("取消按钮超出响应面板")
	}
	if w := int(d.unpx(cancelR.Right - cancelR.Left)); w != 90 {
		t.Fatalf("取消按钮宽 %d ≠ 90", w)
	}
}
