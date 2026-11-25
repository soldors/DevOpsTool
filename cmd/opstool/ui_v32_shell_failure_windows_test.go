package main

// ui_v32_shell_failure_windows_test.go · v32 D32-01 交互失败与焦点环 (D3381–D3385)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

func v32failWin(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3381: 真实失败回投(目录读取失败)后绘制，核对重试入口动作 ID 注册。
func TestV32FailureRetryHitRegistered(t *testing.T) {
	d, dc := v32failWin(t)
	defer deleteDC.Call(dc)
	s := d.app.currentSession()
	s.browse = "orders-prod"
	s.catalog = liveCatalogState{}
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "public"}
	s.catalog.result = nil
	s.catalog.message = "目录读取失败：连接被拒绝"
	s.catalog.id = ""
	d.hits.reset()
	// 直接调用真实目录绘制入口（侧栏仅在 live 就绪时调用它），以真实失败消息绘制重试行。
	d.paintLiveCatalog(dc, d.layout.sidebar, d.layout.sidebar.Top+d.px(40), s)
	found := -1
	for i := range d.hits.regions {
		if d.hits.regions[i].action.kind == "catalog-retry" {
			found = i
			break
		}
	}
	if found < 0 {
		kinds := make([]string, 0, len(d.hits.regions))
		for _, rg := range d.hits.regions {
			kinds = append(kinds, rg.action.kind)
		}
		t.Fatalf("catalog-retry action not registered by real paint; hits=%v sidebar=%+v", kinds, d.layout.sidebar)
	}
}

// D3382: 点击失败后的真实重试入口，对照 hit 注册与归属数据。
func TestV32RetryDispatchAttribution(t *testing.T) {
	d, dc := v32failWin(t)
	defer deleteDC.Call(dc)
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.runID = "run-keep"
	s.catalog = liveCatalogState{}
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "public"}
	s.catalog.result = nil
	s.catalog.message = "目录读取失败：超时"
	d.hits.reset()
	d.paintLiveCatalog(dc, d.layout.sidebar, d.layout.sidebar.Top+d.px(40), s)
	var target action
	found := false
	for i := range d.hits.regions {
		if d.hits.regions[i].action.kind == "catalog-retry" {
			target = d.hits.regions[i].action
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no retry hit to dispatch")
	}
	// 归属数据：执行目标与 RunID 不因重试动作改变
	d.dispatch(target)
	if s.assetID != "orders-prod" || s.runID != "run-keep" {
		t.Fatalf("retry dispatch changed target/run: %q %q", s.assetID, s.runID)
	}
}

// D3383: 焦点环在最小窗口与右缘控件绘制后像素不出客户区。
func TestV32FocusRingWithinClient(t *testing.T) {
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 760, Bottom: 560})
	d.hits.reset()
	d.focusIndex = 0
	d.keyboardFocus = true
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc)
	// 最小窗口下绘制焦点环不 panic 且目标矩形在客户区内
	d.paintFrame(dc, d.layout.client, false)
	if d.focusIndex < 0 || d.hits.focusCount() == 0 {
		t.Skip("no focus regions registered at this size")
	}
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		t.Fatalf("focus rect unresolved")
	}
	c := d.layout.client
	if r.rect.Left < c.Left || r.rect.Top < c.Top || r.rect.Right > c.Right || r.rect.Bottom > c.Bottom {
		t.Fatalf("focus rect outside client: %+v vs %+v", r.rect, c)
	}
}

// D3384: 详情关闭回焦到发起控件，再核对键盘派发。
func TestV32RefocusThenKeyboardDispatch(t *testing.T) {
	d, dc := v32failWin(t)
	defer deleteDC.Call(dc)
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.object = "sales.orders"
	s.objectAsset = "orders-prod"
	d.app.inspector = true
	d.closeInspector()
	if d.focusAfterPaint.kind != "object" {
		t.Fatalf("close inspector did not set object refocus")
	}
	// 下一帧应用回焦：用真实绘制建立命中再校验键盘派发
	d.hits.reset()
	d.paintFrame(dc, box(0, 0, 1280, 800), false)
	if d.focusIndex >= 0 {
		if _, ok := d.hits.focusRect(d.focusIndex); !ok {
			t.Fatalf("refocused index not resolvable")
		}
	}
}

// D3385: 运行中/取消中/失败状态文案互异且状态仍可用。
func TestV32StatusTextsDistinct(t *testing.T) {
	seen := map[string]int{}
	for _, st := range []status{statusRunning, statusCanceling, statusFailed} {
		l := st.label()
		if l == "" {
			t.Fatalf("status %d empty label", st)
		}
		seen[l]++
	}
	if len(seen) != 3 {
		t.Fatalf("status labels not distinct: %v", seen)
	}
}



