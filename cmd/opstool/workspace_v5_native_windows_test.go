package main

// 工作区 v5 原生窗口验收：Scintilla 与卡片边距、分隔条拖动、主题即时切换。

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

func v5PaneWindow(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	d := d24EditorWindow(t)
	d.painter = newNativePainter(96, d.app.theme)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	if err := d.ensurePane(s); err != nil {
		t.Fatalf("ensurePane: %v", err)
	}
	d.relayout()
	return d, s
}

// TestV5PaneInsetClearsCardCorners Scintilla 与卡片圆角/边框之间无 1px 缝隙。
func TestV5PaneInsetClearsCardCorners(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d, s := v5PaneWindow(t)
		d.dpi = dpi
		rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(1280), Bottom: d.px(860)}
		d.layout = d.computeLayout(rect)
		d.relayout()
		card := wapi.RECT{Left: d.layout.sessionBar.Left, Top: d.layout.sessionBar.Top,
			Right: d.layout.sessionBar.Right, Bottom: d.layout.editor.Bottom}
		pane := d.panes[s.id].Bounds()
		inner := d.editorPaneInner(d.layout)
		track := d.px(10)
		want := inner
		want.Right -= track
		want.Bottom -= track
		if pane != want {
			t.Fatalf("dpi=%d pane=%+v want=%+v inner=%+v", dpi, pane, want, inner)
		}
		radius := d.px(10)
		for _, m := range []struct {
			name       string
			gap, minIn int32
		}{
			{"left", pane.Left - card.Left, d.px(1)},
			{"right", card.Right - pane.Right, d.px(1) + track},
			{"top", pane.Top - card.Top, d.px(0)},
			{"bottom", card.Bottom - pane.Bottom, d.px(10) + track},
		} {
			if m.gap < m.minIn {
				t.Fatalf("dpi=%d %s gap=%d < %d", dpi, m.name, m.gap, m.minIn)
			}
		}
		// 左侧贴内壁；右侧额外让出滚动条轨道。
		if pane.Left-card.Left > radius || card.Right-pane.Right > radius+track {
			t.Fatalf("dpi=%d 左右未贴合内壁", dpi)
		}
		if pane.Bottom >= card.Bottom || pane.Right >= card.Right {
			t.Fatalf("dpi=%d 子窗越出卡片", dpi)
		}
	}
}

// TestV5SplitterDragResizesPanesWithoutOverlap 拖动分隔条同步调整两张卡片与子窗。
func TestV5SplitterDragResizesPanesWithoutOverlap(t *testing.T) {
	d, s := v5PaneWindow(t)
	// 用真实窗口尺寸驱动布局，保证 relayout 与断言同源。
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, d.px(1280), d.px(860), 0x0002|0x0004)
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(1280), Bottom: d.px(860)}
	if got, ok := func() (wapi.RECT, bool) { var r wapi.RECT; return r, wapi.GetClientRect(d.hwnd, &r) }(); ok {
		rect = got
	}
	d.layout = d.computeLayout(rect)
	d.relayout()
	surface, _, ok := newIconBitmap(0, d.px(1280))
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.paintFrame(surface.dc, d.layout.client, false) // 建立命中区（分隔条等）
	pane := d.panes[s.id]
	before := pane.Bounds()
	split := d.layout.splitter
	d.onMouseDown(uintptr(split.Left+d.px(40)) | uintptr((split.Top+(split.Bottom-split.Top)/2)<<16))
	if !d.dragSplit {
		t.Fatal("分隔条未进入拖动")
	}
	// 向上拖 80 逻辑像素：结果区变高、编辑器变矮。
	moveY := split.Top + (split.Bottom-split.Top)/2 - d.px(80)
	ratioBefore := d.app.resultsHeightRatio
	d.onMouseMove(uintptr(split.Left+d.px(40)) | uintptr(moveY<<16))
	if d.app.resultsHeightRatio <= ratioBefore {
		t.Fatalf("拖动未改变结果区比例: %v -> %v", ratioBefore, d.app.resultsHeightRatio)
	}
	after := pane.Bounds()
	if after.Bottom >= before.Bottom {
		t.Fatalf("编辑器未变矮: %d -> %d", before.Bottom, after.Bottom)
	}
	if !(d.layout.splitter.Top > d.layout.editor.Top && d.layout.splitter.Bottom < d.layout.results.Bottom) {
		t.Fatalf("分隔条跑出两张卡片之间: %+v", d.layout.splitter)
	}
	if d.layout.editor.Bottom != d.layout.splitter.Top || d.layout.results.Top != d.layout.splitter.Bottom {
		t.Fatalf("卡片与间隙未对齐: editor=%d split=%d results=%d",
			d.layout.editor.Bottom, d.layout.splitter.Top, d.layout.results.Top)
	}
	d.onMouseUp(uintptr(split.Left+d.px(40)) | uintptr(moveY<<16))
	if d.dragSplit || d.splitterCaptured {
		t.Fatal("松开后拖动状态未复位")
	}
}

// TestV5ThemeSwitchAppliesToScintilla 深浅主题切换即时下发到每个编辑器。
func TestV5ThemeSwitchAppliesToScintilla(t *testing.T) {
	d, s := v5PaneWindow(t)
	pane := d.panes[s.id]
	if pane.Dark() {
		t.Fatal("默认应为浅色")
	}
	d.setNativeTheme(true)
	if !pane.Dark() {
		t.Fatal("切到深色后 Scintilla 未更新")
	}
	if !d.app.theme.dark {
		t.Fatal("窗口主题未更新")
	}
	d.setNativeTheme(false)
	if pane.Dark() {
		t.Fatal("切回浅色后 Scintilla 未更新")
	}
}

// TestV5SplitterHitRegistered 绘制阶段必须注册 splitter 命中（否则拖动失效）。
func TestV5SplitterHitRegistered(t *testing.T) {
	d, _ := v5PaneWindow(t)
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, d.px(1280), d.px(860), 0x0002|0x0004)
	var cr wapi.RECT
	wapi.GetClientRect(d.hwnd, &cr)
	d.layout = d.computeLayout(cr)
	surface, _, ok := newIconBitmap(0, d.px(1280))
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.paintFrame(surface.dc, d.layout.client, false)
	found := false
	for _, r := range d.hits.regions {
		if r.action.kind == "splitter" {
			found = true
			if r.rect.Top > d.layout.splitter.Top-d.px(3) || r.rect.Bottom < d.layout.splitter.Top+d.px(3) {
				t.Fatalf("splitter 命中区未覆盖 1px 线两侧: %+v vs %+v", r.rect, d.layout.splitter)
			}
			if r.rect.Bottom-r.rect.Top < d.px(6) {
				t.Fatalf("拖拽热区过窄: %d", r.rect.Bottom-r.rect.Top)
			}
		}
	}
	if !found {
		t.Fatal("未注册 splitter 命中区")
	}
}

func TestSQLSplittersShareHandleFeedback(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog := browse.NewService(core.NewDispatcher(), v7CatalogCredentials{})
	defer catalog.Close()
	for _, dpi := range []int32{96, 144} {
		for _, dark := range []bool{false, true} {
			d, s := v4TestSession()
			d.painter.release()
			d.dpi = dpi
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(dpi, d.app.theme)
			d.live = &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}
			defer d.painter.release()
			s.status = statusDone
			pal := d.ws()
			client := box(0, 0, d.px(1060), d.px(720))
			surface, pixels, ok := newIconBitmap(0, client.Right)
			if !ok {
				t.Fatal("create splitter paint surface")
			}
			defer surface.release()
			paint := func() {
				d.paintFrame(surface.dc, client, false)
				flushIconGDI.Call()
			}
			pixel := func(x, y int32) uint32 {
				return pixels[y*client.Right+x] & 0xffffff
			}
			paint()
			var explorer, results wapi.RECT
			for _, hit := range d.hits.regions {
				switch hit.action.kind {
				case "explorer-resize":
					explorer = hit.rect
				case "splitter":
					results = hit.rect
				}
			}
			if explorer == (wapi.RECT{}) || results == (wapi.RECT{}) {
				t.Fatalf("dpi=%d dark=%t: missing splitter hit regions", dpi, dark)
			}
			side := d.layout.sidebar
			split := d.layout.splitter
			// 1px 发丝线两侧各 3 逻辑像素内必须可命中。
			reach := d.px(3)
			if explorer.Left > side.Right-reach || explorer.Right < side.Right+reach ||
				results.Top > split.Top-reach || results.Bottom < split.Top+reach {
				t.Fatalf("dpi=%d dark=%t: divider hit zones too narrow: explorer=%+v results=%+v", dpi, dark, explorer, results)
			}
			ex, ey := side.Right, (side.Top+side.Bottom)/2
			rx, ry := (split.Left+split.Right)/2, split.Top
			check := func(phase string, explorerColor, resultColor uint32) {
				t.Helper()
				if ec, rc := pixel(ex, ey), pixel(rx, ry); ec != explorerColor || rc != resultColor {
					t.Fatalf("dpi=%d dark=%t %s: explorer=%06x result=%06x, want %06x and %06x",
						dpi, dark, phase, ec, rc, explorerColor, resultColor)
				}
			}
			check("idle", pal.Border, pal.Border)
			for _, point := range []wapi.POINT{{X: ex, Y: ey}, {X: rx, Y: ry}} {
				d.windowHover.move(0, point.X, point.Y)
				paint()
				if point.X == ex {
					check("explorer hover", pal.Accent, pal.Border)
				} else {
					check("result hover", pal.Border, pal.Accent)
				}
			}
			d.windowHover.move(0, 1, 1)
			d.explorerDragging = true
			paint()
			check("explorer drag off handle", pal.Accent, pal.Border)
			d.explorerDragging, d.dragSplit = false, true
			paint()
			check("result drag off handle", pal.Border, pal.Accent)
			d.endSplitDrag()
			paint()
			check("released", pal.Border, pal.Border)

			d.app.sessions = nil
			paint()
			side = d.layout.sidebar
			centerX, centerY := (side.Right+d.layout.emptyCard.Left)/2, (side.Top+side.Bottom)/2
			d.windowHover.move(0, centerX, centerY)
			paint()
			hit, ok := d.hits.at(centerX, centerY)
			if pixel(centerX, centerY) != pal.Accent || !ok || hit.action != act("explorer-resize", "", -1) {
				t.Fatalf("dpi=%d dark=%t: empty workspace did not center the explorer grip in its gap", dpi, dark)
			}
		}
	}
}
