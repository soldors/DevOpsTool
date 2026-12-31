package main

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	testTipPaintClassOnce sync.Once
	testTipPaintClassOK   bool
	testTipPaintOwners    sync.Map
	testTipPaintWndProcCB = syscall.NewCallback(testTipPaintWndProc)
	getUpdateRectForTest  = user32.NewProc("GetUpdateRect")
	validateRectForTest   = user32.NewProc("ValidateRect")
	getWindowLongForTest  = user32.NewProc("GetWindowLongW")
)

const testTipPaintClassName = "OpsToolTestTooltipPaintV1"

func testTipPaintWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if v, ok := testTipPaintOwners.Load(hwnd); ok {
		if d, _ := v.(*nativeWindow); d != nil && msg == wapi.WM_PAINT {
			d.paintWindow(hwnd, false)
			return 0
		}
	}
	return wapi.DefWindowProc(hwnd, msg, wParam, lParam)
}

func ensureTestTipPaintClass(instance uintptr) bool {
	testTipPaintClassOnce.Do(func() {
		name, _ := windows.UTF16PtrFromString(testTipPaintClassName)
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			HbrBackground: 0,
			LpfnWndProc:   testTipPaintWndProcCB,
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			testTipPaintClassOK = true
		}
	})
	return testTipPaintClassOK
}

func updateRectOf(hwnd uintptr) (wapi.RECT, bool) {
	var r wapi.RECT
	ok, _, _ := getUpdateRectForTest.Call(hwnd, uintptr(unsafe.Pointer(&r)), 0)
	return r, ok != 0
}

func TestTooltipDamagePropagatesOutsideIconRect(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := sftpDrawerWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	d.layout.workArea = v5WorkArea(d.px(1280), d.px(760))
	d.app.ssh.sftpW = 320
	d.paintHover = &d.windowHover
	d.hwnd = v22CreateParent(t)

	panel := d.sshSFTPRect(d.sshTerminalRectForPanel())
	surf := testOffscreenSurface(t, d.px(1400))

	// 1. 无悬停首绘拿到 SFTP 刷新图标命中矩形（24×24）。
	d.hits.reset()
	d.paintSFTP(surf.dc, panel)
	var iconHit hitRegion
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "sftp-refresh" {
			iconHit, found = h, true
			break
		}
	}
	if !found || iconHit.rect.Right-iconHit.rect.Left != d.px(24) || iconHit.label == "" {
		t.Fatalf("SFTP refresh icon hit invalid: %+v found=%v", iconHit.rect, found)
	}
	iconR := iconHit.rect
	wantTip := d.sftpTooltipRectFor(surf.dc, panel, iconR, iconHit.label)

	// 模拟 windowHover 移到图标：hover damage 只覆盖图标区域。
	_, hoverChanged := d.windowHover.update((iconR.Left+iconR.Right)/2, (iconR.Top+iconR.Bottom)/2, true)
	if !hoverChanged {
		t.Fatal("hover move onto icon did not produce damage")
	}
	d.frameTipRect = wapi.RECT{}
	d.tooltipFrameShown = false
	d.hits.reset()
	d.paintSFTP(surf.dc, panel) // 内部 paintSFTPTooltip 记录脏区

	pad := d.px(12)
	wantExpanded := box(wantTip.Left-pad, wantTip.Top-pad, wantTip.Right-wantTip.Left+2*pad, wantTip.Bottom-wantTip.Top+2*pad)
	if d.frameTipRect != wantExpanded {
		t.Fatalf("frameTipRect=%+v want tip+12px shadow pad=%+v", d.frameTipRect, wantExpanded)
	}
	if d.frameTipRect.Left >= iconR.Left && d.frameTipRect.Right <= iconR.Right && d.frameTipRect.Top >= iconR.Top && d.frameTipRect.Bottom <= iconR.Bottom {
		t.Fatal("tooltip dirty rect was clipped to icon rect")
	}

	// 2. 模拟局部脏区帧 paint.paint = 图标矩形：presentTooltipDamage 必须补刷提示框区域，下一帧收敛。
	showWindowNative.Call(d.hwnd, 5) // GetUpdateRect 对可见窗口读取更新区
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, d.px(1600), d.px(1000), 0x0040|0x0010)
	client := box(0, 0, d.px(1600), d.px(1000))
	validateRectForTest.Call(d.hwnd, 0)
	d.paintedTipRect = wapi.RECT{}
	d.presentTooltipDamage(d.hwnd, client, iconR)
	if upd, ok := updateRectOf(d.hwnd); !ok || rectIntersectionArea(upd, d.frameTipRect) == 0 {
		t.Fatalf("partial paint did not schedule tooltip area repaint: update=%+v ok=%v", upd, ok)
	}
	d.presentTooltipDamage(d.hwnd, client, d.frameTipRect) // 补刷帧完整覆盖提示框
	validateRectForTest.Call(d.hwnd, 0)
	d.presentTooltipDamage(d.hwnd, client, iconR) // 下一帧无变化
	if _, ok := updateRectOf(d.hwnd); ok {
		t.Fatal("tooltip damage did not converge after repainting tip rect")
	}

	// 3. 移出图标：旧提示残影区被补刷清理，随后收敛。
	d.windowHover.leave(d.hwnd)
	d.frameTipRect = wapi.RECT{}
	d.tooltipFrameShown = false
	d.hits.reset()
	d.paintSFTP(surf.dc, panel)
	if d.frameTipRect != (wapi.RECT{}) {
		t.Fatal("leave did not clear frameTipRect")
	}
	d.paintedTipRect = wantExpanded
	d.presentTooltipDamage(d.hwnd, client, iconR)
	if upd, ok := updateRectOf(d.hwnd); !ok || rectIntersectionArea(upd, wantExpanded) == 0 {
		t.Fatal("leave frame did not schedule old tooltip ghost cleanup")
	}
	d.presentTooltipDamage(d.hwnd, client, wantExpanded)
	validateRectForTest.Call(d.hwnd, 0)

	// 4. 真实 WM_PAINT -> paintWindow：验证 invalidateRegion 在 EndPaint 之后执行且仅多绘一帧即收敛。
	inst := wapi.GetModuleHandleW("")
	if !ensureTestTipPaintClass(inst) {
		t.Fatal("test paint window class registration failed")
	}
	hwnd := wapi.CreateWindowEx(0, testTipPaintClassName, "", 0x80000000, 0, 0, client.Right-client.Left, client.Bottom-client.Top, 0, 0, inst, 0)
	if hwnd == 0 {
		t.Fatal("create real WM_PAINT window failed")
	}
	testTipPaintOwners.Store(hwnd, d)
	defer func() {
		procDestroyWindow.Call(hwnd)
		testTipPaintOwners.Delete(hwnd)
		d.windowBuffer.release()
	}()
	showWindowNative.Call(hwnd, 5) // SW_SHOW

	u := uiGateWindow(96, false)
	u.hwnd = hwnd
	u.paintHover = &u.windowHover
	testTipPaintOwners.Store(hwnd, u)
	defer p17ReleaseWindowGDI(u)
	defer u.windowBuffer.release()
	uBuf := testOffscreenSurface(t, d.px(1400))
	u.paintHover.active = false
	u.paintFrame(uBuf.dc, client, false)
	var themeR wapi.RECT
	for _, h := range u.hits.regions {
		if h.action.kind == "theme" {
			themeR = h.rect
			break
		}
	}
	if themeR.Right <= themeR.Left {
		t.Fatal("theme icon hit missing")
	}
	u.windowHover.update((themeR.Left+themeR.Right)/2, (themeR.Top+themeR.Bottom)/2, true)
	validateRectForTest.Call(hwnd, 0)
	procInvalidateRect.Call(hwnd, uintptr(unsafe.Pointer(&themeR)), 0)
	wapi.UpdateWindow(hwnd) // 第一次：paint.paint 仅覆盖图标，EndPaint 后应补标提示区

	uFrameTip := u.frameTipRect
	if uFrameTip == (wapi.RECT{}) || u.paintedTipRect != uFrameTip {
		t.Fatalf("first real paintWindow tooltip rect not recorded: frame=%+v painted=%+v paintCount=%d hits=%d hoverActive=%v hover=(%d,%d) themeR=%+v",
			uFrameTip, u.paintedTipRect, u.paintCount, len(u.hits.regions), u.windowHover.active, u.windowHover.x, u.windowHover.y, themeR)
	}
	if upd, ok := updateRectOf(hwnd); !ok || rectIntersectionArea(upd, uFrameTip) == 0 {
		t.Fatalf("EndPaint wiped out post-paint tooltip invalidation: update=%+v ok=%v", upd, ok)
	}
	wapi.UpdateWindow(hwnd) // 第二次：补绘提示框区域，收敛
	validateRectForTest.Call(hwnd, 0)
	countAfterConverge := u.paintCount
	for i := 0; i < 5; i++ {
		wapi.UpdateWindow(hwnd)
	}
	if u.paintCount != countAfterConverge {
		t.Fatalf("tooltip paint loop did not converge: before=%d after=%d", countAfterConverge, u.paintCount)
	}
}

func TestSQLToolbarTooltipPopupLifecycleAndGDINoLeak(t *testing.T) {
	d, _, _ := sqlBugfixEditorWindow(t)
	defer d.destroyTooltipPopup()
	d.paintHover = &d.windowHover
	client := box(0, 0, d.px(1200), d.px(800))
	d.layout = d.computeLayout(client)
	surf := testOffscreenSurface(t, d.px(1400))

	findToolbarButton := func(kind string) hitRegion {
		d.windowHover.active = false
		d.hits.reset()
		d.paintToolbar(surf.dc, d.layout)
		for _, h := range d.hits.regions {
			if h.action.kind == kind && h.label != "" {
				return h
			}
		}
		t.Fatalf("toolbar hit %q missing", kind)
		return hitRegion{}
	}
	hoverButton := func(h hitRegion) {
		d.windowHover.update((h.rect.Left+h.rect.Right)/2, (h.rect.Top+h.rect.Bottom)/2, true)
		d.hits.reset()
		d.paintToolbar(surf.dc, d.layout)
	}

	formatHit := findToolbarButton("format")
	wapi.SetFocus(d.hwnd)
	focusBefore, _, _ := settingsGetFocus.Call()
	hoverButton(formatHit)

	hwnd := d.tipPopupHwnd
	if hwnd == 0 || !wapi.IsWindow(hwnd) || !wapi.IsWindowVisible(hwnd) {
		t.Fatal("SQL toolbar tooltip popup not visible on real hwnd")
	}
	gwlExStyle := int32(-20)
	if exStyle, _, _ := getWindowLongForTest.Call(hwnd, uintptr(uint32(gwlExStyle))); exStyle&0x08000000 == 0 || exStyle&0x80 == 0 {
		t.Fatalf("tipPopup missing WS_EX_NOACTIVATE/WS_EX_TOOLWINDOW exStyle=%#x", exStyle)
	}
	// 位置对应主窗客户区换算的屏幕坐标（在 Scintilla 上方而不被裁剪）。
	wantTip, wantLabel := d.toolbarTooltipGeometry(surf.dc, d.layout.toolbar, 0, d.px)
	expPT := wapi.POINT{X: wantTip.Left, Y: wantTip.Top}
	wapi.ClientToScreen(d.hwnd, &expPT)
	if d.tipPopupLabel != wantLabel || d.tipPopupRect.Right-d.tipPopupRect.Left != wantTip.Right-wantTip.Left {
		t.Fatalf("tipPopup label/size mismatch: label=%q want %q rect=%+v want size=%d", d.tipPopupLabel, wantLabel, d.tipPopupRect, wantTip.Right-wantTip.Left)
	}
	if d.tipPopupRect.Left != expPT.X || d.tipPopupRect.Top != expPT.Y {
		t.Fatalf("tipPopup screen position mismatch: got (%d,%d) want (%d,%d)", d.tipPopupRect.Left, d.tipPopupRect.Top, expPT.X, expPT.Y)
	}
	if ret := wapi.SendMessageW(hwnd, wmNCHitTest, 0, 0); ret != -1 {
		t.Fatalf("tipPopup WM_NCHITTEST want HTTRANSPARENT(-1), got %#x", ret)
	}
	if focusAfter, _, _ := settingsGetFocus.Call(); focusAfter != focusBefore {
		t.Fatalf("tipPopup stole keyboard focus: before=%x after=%x", focusBefore, focusAfter)
	}

	// 悬停移到另一按钮：文案与矩形同步更新且不重建句柄。
	findHit := findToolbarButton("find-open")
	hoverButton(findHit)
	if d.tipPopupHwnd != hwnd || d.tipPopupLabel == wantLabel {
		t.Fatalf("tooltip popup did not update in place: hwnd=%d label=%q", d.tipPopupHwnd, d.tipPopupLabel)
	}

	// 移出无提示区域立即隐藏。
	d.windowHover.leave(d.hwnd)
	d.hits.reset()
	d.paintToolbar(surf.dc, d.layout)
	if wapi.IsWindowVisible(hwnd) {
		t.Fatal("tooltip popup not hidden after mouse leave")
	}

	// 切模块立即隐藏。
	hoverButton(findHit)
	if !wapi.IsWindowVisible(d.tipPopupHwnd) {
		t.Fatal("tooltip popup did not reappear")
	}
	d.switchModule(moduleAPI)
	if wapi.IsWindowVisible(d.tipPopupHwnd) {
		t.Fatal("tooltip popup not hidden on module switch")
	}

	// 弹窗 / 下拉菜单打开时拒绝显示。
	d.app.module = moduleSQL
	d.syncTooltipPopup(wantTip, "格式化")
	d.modal.open = true
	d.syncTooltipPopup(wantTip, "格式化")
	if wapi.IsWindowVisible(d.tipPopupHwnd) {
		t.Fatal("tooltip popup shown while modal open")
	}
	d.modal.open = false
	d.toolPopup.open = true
	d.syncTooltipPopup(wantTip, "格式化")
	if wapi.IsWindowVisible(d.tipPopupHwnd) {
		t.Fatal("tooltip popup shown while toolPopup open")
	}
	d.toolPopup.open = false

	// 反复打开/移动/隐藏 GDI 净增长 <= 0（同一句柄与离屏缓冲复用）。
	d.syncTooltipPopup(wantTip, "格式化 SQL (Ctrl+Shift+F)")
	d.hideTooltipPopup()
	wapi.UpdateWindow(hwnd)
	flushIconGDI.Call()
	gdiBefore := gdiHandleCount()
	for i := 0; i < 30; i++ {
		d.syncTooltipPopup(wantTip, "格式化 SQL (Ctrl+Shift+F)")
		d.syncTooltipPopup(box(wantTip.Left+d.px(20), wantTip.Top+d.px(2), wantTip.Right+d.px(20), wantTip.Bottom+d.px(2)), "查找 (Ctrl+F)")
		wapi.UpdateWindow(hwnd)
		d.hideTooltipPopup()
	}
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	if gdiAfter > gdiBefore {
		t.Fatalf("tipPopup 30 show/move/hide cycles GDI leak: before=%d after=%d", gdiBefore, gdiAfter)
	}
	t.Logf("SQL toolbar tipPopup 30 cycles GDI before=%d after=%d", gdiBefore, gdiAfter)

	// 销毁路径：句柄与缓冲同步释放；销毁后还能重建。
	d.destroyTooltipPopup()
	if d.tipPopupHwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatal("destroyTooltipPopup did not destroy HWND")
	}
	d.syncTooltipPopup(wantTip, "解释计划")
	if d.tipPopupHwnd == 0 || !wapi.IsWindowVisible(d.tipPopupHwnd) {
		t.Fatal("tipPopup failed to recreate after destroy")
	}
	d.destroyTooltipPopup()
}

func TestAPIHeaderToggleShowsTooltipAndGlobalIconTooltips(t *testing.T) {
	d, _ := v4TestSession()
	d.hwnd = 0 // 离屏模式：提示框直接画在离屏 DC 上便于像素断言
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	client := box(0, 0, d.px(1280), d.px(800))
	buf := testOffscreenSurface(t, d.px(1400))

	// 1. api-htoggle 悬停触发提示框并记录脏区。
	d.app.module = moduleAPI
	d.app.api.headers = []apiHeader{{key: "Accept", value: "application/json"}}
	kvRect := box(d.px(40), d.px(120), d.px(560), d.px(260))
	d.windowHover.active = false
	d.hits.reset()
	d.paintAPIKeyValues(buf.dc, kvRect, true)
	var toggleHit hitRegion
	for _, h := range d.hits.regions {
		if h.action.kind == "api-htoggle" {
			toggleHit = h
			break
		}
	}
	if toggleHit.rect == (wapi.RECT{}) || toggleHit.label == "" {
		t.Fatal("api-htoggle hit not registered")
	}
	d.windowHover.update(toggleHit.rect.Left+d.px(8), (toggleHit.rect.Top+toggleHit.rect.Bottom)/2, true)
	d.frameTipRect = wapi.RECT{}
	d.tooltipFrameShown = false
	d.hits.reset()
	d.paintAPIKeyValues(buf.dc, kvRect, true)
	if d.frameTipRect == (wapi.RECT{}) || !d.tooltipFrameShown {
		t.Fatal("api-htoggle hover did not draw/record tooltip")
	}
	tipArea := intersectRect(d.frameTipRect, box(d.frameTipRect.Left+d.px(12), d.frameTipRect.Top+d.px(12), d.frameTipRect.Right-d.px(12), d.frameTipRect.Bottom-d.px(12)))
	if sftpInkPixels(buf.dc, tipArea, colorRef(d.painter.col().Panel)) == 0 && tipArea.Right <= tipArea.Left {
		t.Fatalf("api-htoggle tooltip card not painted in %+v", tipArea)
	}

	// 2. 顶栏与五模块侧栏纯图标按钮悬停均渲染可见提示（且零双层叠画）。
	// 使用 uiGateWindow（无打开会话），SQL 侧栏走 paintExplorerV4(d.emptyExplorer) 真源绘制。
	u := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(u, u.painter)
	u.paintHover = &u.windowHover
	cases := []struct {
		kind string
		mod  module
	}{
		{"theme", moduleSQL},
		{"settings", moduleSQL},
		{"toggle-sidebar", moduleSQL},
		{"explorer-refresh", moduleSQL},
		{"api-sidebar-refresh", moduleAPI},
		{"ssh-host-refresh", moduleSSH},
		{"tracer-refresh", moduleTrace},
		{"audit-refresh", moduleAudit},
	}
	for _, tc := range cases {
		u.app.module = tc.mod
		u.explorerTip.visible = false
		u.windowHover.update(0, 0, false)
		u.tooltipFrameShown = false
		u.frameTipRect = wapi.RECT{}
		u.hits.reset()
		u.paintFrame(buf.dc, client, false)
		var target hitRegion
		found := false
		for _, h := range u.hits.regions {
			if h.action.kind == tc.kind && h.label != "" && h.rect.Right > h.rect.Left {
				target, found = h, true
				break
			}
		}
		if !found {
			t.Fatalf("%s not rendered in module %v", tc.kind, tc.mod)
		}
		u.windowHover.update((target.rect.Left+target.rect.Right)/2, (target.rect.Top+target.rect.Bottom)/2, true)
		u.paintFrame(buf.dc, client, false)

		pal := u.ws()
		w := textWidth(buf.dc, u.painter.status, target.label) + u.px(16)
		height := u.px(22)
		x := (target.rect.Left+target.rect.Right)/2 - w/2
		x = min(max(x, client.Left+u.px(4)), max(client.Left+u.px(4), client.Right-u.px(4)-w))
		y := target.rect.Bottom + u.px(4)
		if y+height > client.Bottom-u.px(4) {
			y = target.rect.Top - u.px(4) - height
		}
		wantTip := box(x, max(client.Top+u.px(2), y), w, height)
		if u.frameTipRect == (wapi.RECT{}) || !u.tooltipFrameShown {
			t.Fatalf("%s global tooltip not drawn/recorded", tc.kind)
		}
		pad := u.px(12)
		if u.frameTipRect.Left != wantTip.Left-pad || u.frameTipRect.Top != wantTip.Top-pad || u.frameTipRect.Right != wantTip.Right+pad || u.frameTipRect.Bottom != wantTip.Bottom+pad {
			t.Fatalf("%s frameTipRect=%+v want %+v", tc.kind, u.frameTipRect, box(wantTip.Left-pad, wantTip.Top-pad, wantTip.Right-wantTip.Left+2*pad, wantTip.Bottom-wantTip.Top+2*pad))
		}
		want := colorRef(pal.Surface2)
		for _, sx := range []int32{wantTip.Left + u.px(4), wantTip.Right - u.px(4)} {
			if got := sftpPixel(buf.dc, sx, (wantTip.Top+wantTip.Bottom)/2); got != want {
				t.Fatalf("%s tooltip card pixels missing at %d: got %#x want %#x", tc.kind, sx, got, want)
			}
		}
		// 零双层叠画：本帧已绘制提示后，再次调用全局提示入口不改变 frameTipRect。
		savedRect := u.frameTipRect
		u.paintGlobalIconTooltip(buf.dc, client)
		if u.frameTipRect != savedRect {
			t.Fatalf("%s drew double tooltip layer", tc.kind)
		}
	}

	// 3. explorerTip 预览浮层可见时跳过全局提示，避免冲突。
	u.app.module = moduleSQL
	u.windowHover.update(100, 10, true)
	u.explorerTip.visible = true
	u.frameTipRect = wapi.RECT{}
	u.tooltipFrameShown = false
	u.paintGlobalIconTooltip(buf.dc, client)
	if u.frameTipRect != (wapi.RECT{}) {
		t.Fatal("global tooltip drew over explorerTip preview overlay")
	}
	u.explorerTip.visible = false
}

func TestSSHClearIconDPIScalingAndAPITabRightScrollDisabled(t *testing.T) {
	// 1. drawSSHClearIcon 三条横线在 96/144/192 DPI 下等距且不重叠，线间距随 DPI 放大。
	prevStep := float64(0)
	for _, dpi := range []int32{96, 144, 192} {
		p := newNativePainter(dpi, newTheme(false))
		px := func(v int32) int32 { return int32(math.Round(float64(v) * float64(dpi) / 96)) }
		edge := px(64)
		surf := testOffscreenSurface(t, edge)
		c := p.col()
		p.fillRect(surf.dc, box(0, 0, edge, edge), c.Canvas)
		r := box(px(8), px(8), px(16), px(16))
		drawSSHClearIcon(surf.dc, p, r, c.Accent)
		flushIconGDI.Call()

		type band struct{ top, bottom int32 }
		var bands []band
		rowsInk := map[int32]int{}
		for y := r.Top; y < r.Bottom; y++ {
			n := 0
			for x := r.Left + px(5); x < r.Right-px(5); x++ {
				if sftpPixel(surf.dc, x, y) != colorRef(c.Canvas) {
					n++
				}
			}
			if int32(n) >= (r.Right-r.Left)/4 {
				rowsInk[y] = n
			}
		}
		var cur *band
		for y := r.Top; y < r.Bottom; y++ {
			if _, ok := rowsInk[y]; !ok {
				cur = nil
				continue
			}
			if cur == nil {
				bands = append(bands, band{y, y + 1})
				cur = &bands[len(bands)-1]
			} else {
				cur.bottom = y + 1
			}
		}
		if len(bands) != 3 {
			t.Fatalf("dpi=%d expected 3 separate horizontal lines, got %d (%+v)", dpi, len(bands), bands)
		}
		if bands[0].bottom > bands[1].top || bands[1].bottom > bands[2].top {
			t.Fatalf("dpi=%d lines overlap: %+v", dpi, bands)
		}
		center := func(b band) float64 {
			var sumY, sumW float64
			for y := b.top; y < b.bottom; y++ {
				w := float64(rowsInk[y])
				sumY += (float64(y) + 0.5) * w
				sumW += w
			}
			return sumY / sumW
		}
		cy1, cy2, cy3 := center(bands[0]), center(bands[1]), center(bands[2])
		s1, s2 := cy2-cy1, cy3-cy2
		if math.Abs(s1-s2) > 1.0 {
			t.Fatalf("dpi=%d lines not equidistant: spacing %.2f vs %.2f (%+v)", dpi, s1, s2, bands)
		}
		if prevStep > 0 && s1 <= prevStep {
			t.Fatalf("dpi=%d line spacing %.2f did not scale with DPI (prev %.2f)", dpi, s1, prevStep)
		}
		prevStep = s1
		p.release()
	}

	// 2. API 标签右滚按钮 >：滚至最末标签时禁用且不注册命中，连续点击不虚增 apiTabScroll。
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.openTabs = make([]apiRequestTab, 18)
	for i := range a.openTabs {
		a.openTabs[i] = apiRequestTab{reqID: fmt.Sprintf("req-%d", i)}
	}
	a.activeTabIndex = 0
	a.apiTabScroll = 0
	surf := testOffscreenSurface(t, d.px(600))
	row := box(0, 0, d.px(460), d.px(44))

	d.hits.reset()
	d.paintAPIRequestTabs(surf.dc, row)
	hasRightHit := func() bool {
		for _, h := range d.hits.regions {
			if h.action.kind == "api-tabs-scroll-right" {
				return true
			}
		}
		return false
	}
	if !hasRightHit() || a.apiMaxTabScroll <= 0 {
		t.Fatalf("expected right scroll enabled initially: maxStart=%d", a.apiMaxTabScroll)
	}
	maxStart := a.apiMaxTabScroll
	for i := 0; i < 100; i++ {
		d.dispatch(act("api-tabs-scroll-right", "", 0))
	}
	if a.apiTabScroll != maxStart {
		t.Fatalf("apiTabScroll inflated to %d, want clamped max %d", a.apiTabScroll, maxStart)
	}
	// 激活标签切到最末标签（模拟滚到末尾查看最后的标签），重绘后 apiTabScroll 不被回拉。
	a.activeTabIndex = len(a.openTabs) - 1
	d.hits.reset()
	d.paintAPIRequestTabs(surf.dc, row)
	if a.apiTabScroll != maxStart || hasRightHit() {
		t.Fatalf("at right end > still enabled or scroll drifted: scroll=%d max=%d hit=%v", a.apiTabScroll, maxStart, hasRightHit())
	}
	d.dispatch(act("api-tabs-scroll-right", "", 0))
	if a.apiTabScroll != maxStart {
		t.Fatal("dispatching scroll-right at end changed apiTabScroll")
	}
	// 切回首个激活标签后左滚回退，> 重新可用。
	a.activeTabIndex = 0
	d.dispatch(act("api-tabs-scroll-left", "", 0))
	d.hits.reset()
	d.paintAPIRequestTabs(surf.dc, row)
	if !hasRightHit() {
		t.Fatal("right scroll did not re-enable after scrolling left")
	}
}
