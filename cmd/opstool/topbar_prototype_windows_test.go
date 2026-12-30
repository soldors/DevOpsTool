package main

// topbar_prototype_windows_test.go · v4 主线顶栏原型契约
//
// 对照 tasks/long-run-v4/reference/deepseek_html_20261121_a12ad3.html：
//   .titlebar 52 / .logo 27×27 r8 / .brand gap 9 / .tb-tab 33 高 r8 胶囊
//   .tb-tab.active::after 左右内缩 9、底部 3、高 2 / .tb-icon 32×32
//   .win-btn 46 宽、贴边三连块、底留 1px / 关闭悬停 #E81123 白字
// 同一套几何同时驱动绘制、命中与拖动边界。

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// TestTopBarPrototypeGeometry 逐 DPI 校验原型尺寸（逻辑像素 → 物理像素）。
func TestTopBarPrototypeGeometry(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		t.Run(fmt.Sprintf("dpi%d", dpi), func(t *testing.T) {
			d := &nativeWindow{dpi: dpi, app: newAppState()}
			d.painter = newNativePainter(dpi, newTheme(false))
			defer p17ReleaseWindowGDI(d, d.painter)
			for _, w := range []int32{760, 1000, 1440} {
				bar := d.computeLayout(box(0, 0, d.px(w), d.px(720))).topBar
				if got := d.unpx(bar.Bottom - bar.Top); got != topBarHeight {
					t.Fatalf("w=%d 顶栏高 %d，期望 %d", w, got, topBarHeight)
				}
				brandW := d.unpx(px27(d))
				if brandW != 27 {
					t.Fatalf("品牌标 %d，期望 27", brandW)
				}
				theme, settings, captions := d.topBarControls(bar)
				if d.unpx(theme.Right-theme.Left) != 32 || d.unpx(settings.Right-settings.Left) != 32 {
					t.Fatalf("图标按钮 %d/%d，期望 32", d.unpx(theme.Right-theme.Left), d.unpx(settings.Right-settings.Left))
				}
				if captions[2].Right != bar.Right || captions[2].Top != bar.Top {
					t.Fatalf("关闭按钮未贴死右上角: %+v bar=%+v", captions[2], bar)
				}
				if captions[2].Bottom != bar.Bottom-1 {
					t.Fatalf("关闭按钮底边未留 1px 分割线: bottom=%d want=%d", captions[2].Bottom, bar.Bottom-1)
				}
				for i, c := range captions {
					if got := d.unpx(c.Right - c.Left); got != 46 {
						t.Fatalf("窗控 %d 宽 %d，期望 46", i, got)
					}
					if got := d.unpx(c.Bottom - c.Top); got != topBarHeight-1 {
						t.Fatalf("窗控 %d 高 %d，期望 %d", i, got, topBarHeight-1)
					}
				}
				if captions[0].Right != captions[1].Left || captions[1].Right != captions[2].Left {
					t.Fatalf("三键存在缝隙: %+v", captions)
				}
				sepX := captions[0].Left - d.px(8)
				if settings.Right > sepX-d.px(8) {
					t.Fatalf("左侧工具与分隔线间距不足: settingsRight=%d sep=%d", settings.Right, sepX)
				}
				for i, tab := range d.topBarModules(bar, theme.Left) {
					if got := d.unpx(tab.Bottom - tab.Top); got < 32 || got > 33 {
						t.Fatalf("页签 %d 高 %d，期望 33±1", i, got)
					}
					// 胶囊垂直居中：上下留白差不超过 1 物理像素。
					gapTop := tab.Top - bar.Top
					gapBottom := bar.Bottom - tab.Bottom
					if diff := gapTop - gapBottom; diff > 1 || diff < -1 {
						t.Fatalf("页签 %d 未居中：%d/%d", i, gapTop, gapBottom)
					}
					if tab.Right > theme.Left {
						t.Fatalf("页签 %d 越过右侧控件", i)
					}
				}
			}
		})
	}
}

// TestTopBarCloseHoverInk 关闭按钮悬停为 #E81123 红底白字。
func TestTopBarCloseHoverInk(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.theme = newTheme(false)
	d.painter = newNativePainter(96, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	edge := d.px(760)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("could not allocate a top-bar memory DIB")
	}
	defer surface.release()
	bar := d.computeLayout(box(0, 0, edge, d.px(520))).topBar
	_, _, captions := d.topBarControls(bar)
	d.paintHover = &d.windowHover
	d.windowHover.active = true
	d.windowHover.x, d.windowHover.y = captions[2].Left+2, captions[2].Top+2
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	idx := int(captions[2].Top+2)*int(edge) + int(captions[2].Left+2)
	if got := pixels[idx] & 0xffffff; got != 0xE81123 {
		t.Fatalf("关闭悬停底色 %06X，期望 E81123", got)
	}
}

func TestTopBarModuleLabelsRenderInFull(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	labels := [...]string{"首页", "SQL", "API", "SSH", "追踪", "审计", "资产"}
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, width := range []int32{760, 1000} {
			t.Run(fmt.Sprintf("%d%%-%d", dpi*100/96, width), func(t *testing.T) {
				d := &nativeWindow{dpi: dpi, app: newAppState()}
				d.painter = newNativePainter(dpi, d.app.theme)
				defer p17ReleaseWindowGDI(d, d.painter)
				d.paintHover = &d.windowHover
				edge := d.px(width)
				surface, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Fatal("create a memory DIB for top-bar sampling")
				}
				defer surface.release()
				refEdge := d.px(100)
				ref, reference, ok := newIconBitmap(0, refEdge)
				if !ok {
					t.Fatal("create a memory DIB for the full label")
				}
				defer ref.release()

				bar := d.computeLayout(box(0, 0, edge, d.px(520))).topBar
				theme, _, _ := d.topBarControls(bar)
				tabs := d.topBarModules(bar, theme.Left)
				colors := d.painter.col()
				for i, tab := range tabs {
					d.app.module = moduleOrder[i]
					if got := d.topBarModules(bar, theme.Left); got != tabs {
						t.Fatalf("selecting %s moved the module tabs", labels[i])
					}
					d.hits.reset()
					d.paintTopBar(surface.dc, layout{topBar: bar})
					h := tab.Bottom - tab.Top
					refRect := box(0, 0, refEdge, h)
					d.painter.fillRect(ref.dc, refRect, colors.Panel)
					font := d.painter.font(FontNavActive)
					d.painter.textLeft(ref.dc, refRect, font, colors.Accent, labels[i])
					flushIconGDI.Call()

					left := tab.Left + d.px(11) + d.px(16) + d.px(6)
					textW := textWidth(ref.dc, font, labels[i])
					if textW <= 0 || left+textW >= tab.Right {
						t.Fatalf("%s: full label needs %d pixels, tab has %d after the icon", labels[i], textW, tab.Right-left)
					}
					for y := d.px(5); y < h-d.px(5); y++ {
						actualRow := int((tab.Top+y)*edge + left)
						refRow := int(y * refEdge)
						for x := 0; x < int(textW); x++ {
							if pixels[actualRow+x]&0xffffff != reference[refRow+x]&0xffffff {
								t.Fatalf("%s: selected label differs from its full rendering at (%d, %d)", labels[i], x, y)
							}
						}
					}
				}
			})
		}
	}
}

// TestTopBarHitOwnership 命中归属：空白拖动、胶囊/图标/窗控可点。
func TestTopBarHitOwnership(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	rect := wapi.RECT{Right: d.px(1200), Bottom: d.px(800)}
	l := d.computeLayout(rect)
	theme, settings, captions := d.topBarControls(l.topBar)
	// 品牌与页签之间的空白：拖动区。
	blankX := l.topBar.Left + d.px(16) + d.px(27) + d.px(9) + d.px(64) + d.px(4)
	if got := d.hitTestClient(rect, blankX, (l.topBar.Top+l.topBar.Bottom)/2); got != hitCaption {
		t.Fatalf("空白处命中 %d，期望 hitCaption", got)
	}
	for i, tab := range d.topBarModules(l.topBar, theme.Left) {
		cx := tab.Left + (tab.Right-tab.Left)/2
		cy := tab.Top + (tab.Bottom-tab.Top)/2
		if got := d.hitTestClient(rect, cx, cy); got != hitClient {
			t.Fatalf("页签 %d 命中 %d，期望 hitClient", i, got)
		}
	}
	for name, r := range map[string]wapi.RECT{"theme": theme, "settings": settings,
		"min": captions[0], "max": captions[1], "close": captions[2]} {
		if got := d.hitTestClient(rect, r.Left+(r.Right-r.Left)/2, r.Top+(r.Bottom-r.Top)/2); got != hitClient {
			t.Fatalf("%s 命中 %d，期望 hitClient", name, got)
		}
	}
}

// TestTopBarNarrowKeyboardModules 窄窗下七个模块仍可键盘到达。
func TestTopBarNarrowKeyboardModules(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSQL
	edge := d.px(760)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("could not allocate a top-bar memory DIB")
	}
	defer surface.release()
	l := d.computeLayout(box(0, 0, edge, d.px(560)))
	d.layout = l
	d.paintHover = &d.windowHover
	d.paintTopBar(surface.dc, layout{topBar: l.topBar})
	seen := map[module]bool{}
	for _, r := range d.hits.regions {
		if r.action.kind != "module" || !r.focus {
			continue
		}
		if r.rect.Right-r.rect.Left <= 0 {
			t.Fatalf("模块 %s 命中宽为 0", r.label)
		}
		seen[module(r.action.n)] = true
	}
	for _, m := range moduleOrder {
		if !seen[m] {
			t.Fatalf("窄窗缺少模块 %s 的键盘焦点区域", m.label())
		}
	}
}

// TestTopBarModuleSwitchFocusRestore 模块切换后焦点回到当前模块页签。
func TestTopBarModuleSwitchFocusRestore(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	edge := d.px(1000)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("could not allocate a top-bar memory DIB")
	}
	defer surface.release()
	l := d.computeLayout(box(0, 0, edge, d.px(700)))
	d.layout = l
	d.paintHover = &d.windowHover
	for _, want := range []module{moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets, moduleSQL} {
		d.app.module = want
		d.hits.reset()
		d.paintTopBar(surface.dc, layout{topBar: l.topBar})
		found := false
		for i, r := range d.hits.regions {
			if r.action.kind == "module" && module(r.action.n) == want && r.focus {
				d.focusIndex = i
				if got, ok := d.hits.at(d.hits.regions[d.focusIndex].rect.Left+1, d.hits.regions[d.focusIndex].rect.Top+1); !ok || got.action.kind != "module" || module(got.action.n) != want {
					t.Fatalf("模块 %s 焦点归属错误", want.label())
				}
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("模块 %s 未进入焦点链", want.label())
		}
	}
}

func px27(d *nativeWindow) int32 { return d.px(27) }
