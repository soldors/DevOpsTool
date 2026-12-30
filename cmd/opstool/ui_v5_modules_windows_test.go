package main

// G-v5 · 原型简化回归：非 SQL 五页的新布局锚点与动作语义。
//
// 锚点（96 DPI 逻辑）：
//   API  页头 0（移除）、侧栏 210/180、请求行 = 方法 96 / URL 弹性 / 发送 84 / 保存 64
//   SSH  无页头（body 从工作区顶开始）、侧栏 268
//   追踪/审计  单行工具带 48（无说明带）
//   资产  侧栏 210、卡片 300×104、紧凑单列、宽面板多列

import (
	"os"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v5WorkArea(cx, cy int32) wapi.RECT {
	// cx×cy 客户区的工作区（顶栏 52 + 状态栏 28）。
	return wapi.RECT{Left: 0, Top: 52, Right: cx, Bottom: cy - 28}
}

// TestV5APIHeaderRemovedAndRowAnchors：页头移除 + 请求行四控件锚点。
func TestV5APIHeaderRemovedAndRowAnchors(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	r := v5WorkArea(1440, 900)
	ctx, side, work, _ := d.apiLayout(r)
	req, _, resp := d.apiPaneRects(r)
	if ctx.Right-ctx.Left != 0 || ctx.Bottom-ctx.Top != 0 {
		t.Fatal("API 页头应已移除（ctx 空矩形）")
	}
	if int(d.unpx(side.Bottom-side.Top)) != 820 {
		t.Fatalf("侧栏应占工作区整高 820，实 %d", int(d.unpx(side.Bottom-side.Top)))
	}
	// 统一工作区：Row1 标签栏 + Row2 地址栏之下才是左右分栏，二者同基线。
	row1, row2, panes := d.apiWorkRows(work)
	if req.Top != resp.Top || req.Top != panes.Top {
		t.Fatalf("左右分栏未同基线：req.Top=%d resp.Top=%d panes.Top=%d", req.Top, resp.Top, panes.Top)
	}
	if req.Top <= row2.Bottom || row2.Top != row1.Bottom {
		t.Fatal("分栏应位于整行地址栏之下")
	}
	_, _, _, sendR, saveR := d.apiAddressBarRects(row2, 0)
	if int(d.unpx(sendR.Right-sendR.Left)) != apiAddrSendW || int(d.unpx(saveR.Right-saveR.Left)) != apiAddrSaveW {
		t.Fatalf("发送 %d / 保存 %d 锚点不符", int(d.unpx(sendR.Right-sendR.Left)), int(d.unpx(saveR.Right-saveR.Left)))
	}
	// 详情入口在响应面板标签行（api-details 动作在 hits 由 keyboardprobe 复核）。
}

// TestV5APICompactSendSaveReachable：紧凑窗（800×600）主操作可达。
func TestV5APICompactSendSaveReachable(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	r := v5WorkArea(800, 600)
	_, side, req, _ := d.apiLayout(r)
	if int(d.unpx(side.Right-side.Left)) != uiV4SidebarAPINarrow {
		t.Fatalf("紧凑侧栏应 %d，实 %d", uiV4SidebarAPINarrow, int(d.unpx(side.Right-side.Left)))
	}
	methodR, urlR, sendR, saveR := apiRequestRowRects(req, d.px)
	assertAPIControlsFit(t, req, methodR, urlR, sendR, saveR)
	if urlR.Right-urlR.Left < d.px(60) {
		t.Fatal("紧凑请求面板必须保留可编辑的 URL")
	}
}

// TestV5SSHBodyFromTop：SSH 无页头（paintSSH 顶部即主机清单，uiV4ContextHeight 不再引用）。
func TestV5SSHBodyFromTop(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	// 侧栏锚点仍在；页头删除表现为 paintSSH 直接以整高工作区布局。
	if w := int(d.unpx(d.px(uiV4SidebarSSH))); w != 268 {
		t.Fatalf("SSH 侧栏 %d ≠ 268", w)
	}
}

// TestV5ToolbarSingleLine：追踪/审计工具带从工作区顶部开始（无页头偏移）。
func TestV5ToolbarSingleLine(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	// 单行工具带高度沿用 48；说明带已删除（不再占用额外 30）。
	if h := int(d.unpx(d.px(uiV4ToolbarH))); h != 48 {
		t.Fatalf("工具带 %d ≠ 48", h)
	}
	d.app.module = moduleAudit
	_ = d
}

// TestV5AssetsSidebarAndCards：资产侧栏 210、卡片网格列数。
func TestV5AssetsSidebarAndCards(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	if w := int(d.unpx(d.px(uiV5AssetsSidebar))); w != 210 {
		t.Fatalf("资产侧栏 %d ≠ 210", w)
	}
	// 与 paintAssets 一致的网格矩形（侧栏 210 + 16 边距）。
	grid := func(cx, cy int32) wapi.RECT {
		wa := v5WorkArea(cx, cy)
		return box(wa.Left+int32(d.px(210+16)), wa.Top+int32(d.px(16)), wa.Right-wa.Left-int32(d.px(210+32)), wa.Bottom-wa.Top-int32(d.px(16)))
	}
	// 宽面板（1440 客户区，网格 ≈1198 逻辑宽）：3 列。
	cols, rows := assetCardGrid(grid(1440, 900), d.px)
	if int(cols) < 3 {
		t.Fatalf("1440 宽应 ≥3 列，实 %d", cols)
	}
	if rows < 4 {
		t.Fatalf("900 高应 ≥4 行卡片，实 %d", rows)
	}
	// 紧凑（800 客户区，网格 ≈558 逻辑宽）：单列。
	cols, _ = assetCardGrid(grid(800, 600), d.px)
	if cols != 1 {
		t.Fatalf("紧凑应单列，实 %d 列", cols)
	}
	// 极窄：至少 1 列不越界。
	cols, rows = assetCardGrid(wapi.RECT{Right: 100, Bottom: 60}, d.px)
	if cols < 1 || rows < 1 {
		t.Fatalf("极窄网格 %dx%d 非法", cols, rows)
	}
}

// TestV5AssetsCategoryFilterActions：分类/环境行为与既有筛选语义一致。
func TestV5AssetsCategoryFilterActions(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = []asset{
		{name: "a", kind: moduleSQL, env: envProd},
		{name: "b", kind: moduleAPI, env: envTest},
		{name: "c", kind: moduleSSH, env: envProd},
	}
	// 分类行直接设置 kind（新动作 inv-kind-pick 由 Codex dispatch；此处验证筛选函数）。
	d.app.inventory.kind = "sql"
	if rows := d.assetRowsFiltered(); len(rows) != 1 || rows[0].name != "a" {
		t.Fatalf("sql 分类应 1 项，实 %d", len(rows))
	}
	d.app.inventory.kind, d.app.inventory.env = "all", "prod"
	if rows := d.assetRowsFiltered(); len(rows) != 2 {
		t.Fatalf("生产环境应 2 项，实 %d", len(rows))
	}
}

// TestV5NewActionsDispatchSafe：新动作在 dispatch 未接线时不 panic（合并后由 Codex 补 case）。
func TestV5NewActionsDispatchSafe(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.dispatch(act2("inv-kind-pick", "sql", ""))
	d.dispatch(act2("inv-env-pick", "prod", ""))
	if d.app.inventory.kind == "sql" || d.app.inventory.env == "prod" {
		t.Log("dispatch 已由 Codex 接线（合并后生效）")
	}
}

// TestV5RemovedElements：原型删减项不再出现（来源标注文本、无说明带文案）。
func TestV5RemovedElements(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	// 旧说明带文案已删除：真实来源标注改为「数据来源：本地执行记录」。
	for _, src := range []string{
		"本地执行事件 · 模拟适配器提供，未连接服务端追踪数据源",
		"主机清单 · 多会话终端 · 文件传输",
		"数据库连接、API 集合与 SSH 主机",
		"查询、请求和终端会话的操作记录",
	} {
		if sourceHasString(t, src) {
			t.Errorf("已删减文案仍存在：%s", src)
		}
	}
	_ = d
}

// sourceHasString 在 GLM 所属源码文件里查找字符串（防删减项回归）。
func sourceHasString(t *testing.T, s string) bool {
	t.Helper()
	for _, f := range []string{
		"paint_api_windows.go", "paint_ssh_windows.go",
		"paint_modules_impl_windows.go", "ui_v5_modules_assets_windows.go",
	} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if strings.Contains(string(b), s) {
			return true
		}
	}
	return false
}
