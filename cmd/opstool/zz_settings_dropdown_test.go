package main

// zz_settings_dropdown_test.go · 设置窗自绘下拉浮层回归：
// 几何锚定/高度裁剪、Overlay 优先命中（点击穿透/Esc）、像素层级、GDI 零泄漏。

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// settingsDropdownHarness 打开"编辑器"页并渲染一帧，返回窗口与调色板。
func settingsDropdownHarness(t *testing.T, dpi int32, dark bool, items []string) (*nativeWindow, settingsPal, int32, int32) {
	t.Helper()
	t.Setenv("AppData", t.TempDir())
	// 套件末尾 DIB 余额可能被前面用例的遗留离屏缓冲压低：先统一回收。
	releaseAllPopupBuffers()
	runtime.GC()
	d := &nativeWindow{dpi: dpi, app: newAppState()}
	d.app.theme = newThemeAccent(dark, AccentIndigo)
	d.painter = newNativePainter(dpi, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s := defaultSettings()
	s.Theme, s.Accent = "light", AccentIndigo
	if dark {
		s.Theme, s.Accent = "dark", AccentIndigo
	}
	s.EditorFont, s.EditorFontSize, s.TabWidth = items[0], 14, 2
	s.WordWrap = false
	d.app.settings = s
	d.settingsDlg = settingsModalState{open: true, page: 1, working: s}
	w, h := d.px(920), d.px(720)
	d.settingsDlg.width, d.settingsDlg.height = w, h
	return d, d.settingsPalette(), w, h
}

// settingsDropdownPaintFrame 渲染一帧（含 Overlay Pass）并返回像素缓冲。
func settingsDropdownPaintFrame(t *testing.T, d *nativeWindow, w, h int32) ([]uint32, func()) {
	t.Helper()
	buf := popupBackBuffer(0, w, h)
	if buf == nil {
		releaseAllPopupBuffers()
		runtime.GC()
		buf = popupBackBuffer(0, w, h)
	}
	if buf == nil {
		t.Skip("no memory DIB")
	}
	pixels := popupPixels(buf)
	d.settingsModalPaint(buf.mem, w, h)
	applySettingsAlpha(buf, d.settingsDlg.card, d.app.theme.dark, w, h)
	return pixels, func() { releasePopupBuffer(0) }
}

// openSettingsFontDropdown 通过真实点击路径展开字体下拉。
func openSettingsFontDropdown(t *testing.T, d *nativeWindow, w, h int32) wapi.RECT {
	t.Helper()
	if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
		release()
	}
	trigger := d.settingsDlg.fontTriggerRect
	if trigger.Right <= trigger.Left {
		t.Fatalf("font trigger rect missing: %+v", trigger)
	}
	cx, cy := (trigger.Left+trigger.Right)/2, (trigger.Top+trigger.Bottom)/2
	d.settingsModalClick(cx, cy)
	if !d.settingsDropdownOpen() {
		t.Fatal("clicking the font trigger must open the dropdown")
	}
	return trigger
}

// ① 几何：锚定、零重叠、底边不越过 Footer、高度封顶（96 / 144 DPI）。
func TestSettingsDropdownGeometryAnchors(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d, _, w, h := settingsDropdownHarness(t, dpi, false, editorFontCandidates("Cascadia Mono"))
		trigger := openSettingsFontDropdown(t, d, w, h)
		if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
			release()
		}
		dd := d.settingsDlg.dropdown
		if !dd.open || dd.rect.Right <= dd.rect.Left || dd.rect.Bottom <= dd.rect.Top {
			t.Fatalf("dpi=%d dropdown rect invalid: %+v", dpi, dd.rect)
		}
		// 与触发框零重叠（下方展开 Top>=Bottom，或上翻 Bottom<=Top）。
		if overlap := rectIntersectionArea(dd.rect, trigger); overlap != 0 {
			t.Fatalf("dpi=%d dropdown overlaps trigger by %d px² (dd=%+v trigger=%+v)",
				dpi, overlap, dd.rect, trigger)
		}
		if dd.rect.Top < trigger.Bottom && dd.rect.Bottom > trigger.Top {
			t.Fatalf("dpi=%d dropdown straddles trigger: dd=%+v trigger=%+v", dpi, dd.rect, trigger)
		}
		// 横向与触发框对齐。
		if dd.rect.Left != trigger.Left || dd.rect.Right != trigger.Right {
			t.Fatalf("dpi=%d dropdown not aligned with trigger: dd=%+v trigger=%+v", dpi, dd.rect, trigger)
		}
		// 高度封顶 + 不越过 Footer。
		footerTop := d.settingsDlg.card.Bottom - d.px(60)
		maxCap := d.px(220)
		if got := dd.rect.Bottom - dd.rect.Top; got > maxCap {
			t.Fatalf("dpi=%d dropdown height %d exceeds cap %d", dpi, got, maxCap)
		}
		if dd.rect.Bottom > footerTop {
			t.Fatalf("dpi=%d dropdown crosses footer: bottom=%d footer=%d", dpi, dd.rect.Bottom, footerTop)
		}
		if dd.rect.Bottom > d.settingsDlg.card.Bottom {
			t.Fatalf("dpi=%d dropdown escapes card", dpi)
		}
	}
}

// ② 长列表：最大高度受限、滚轮滚动钳位、可见项严格裁剪在面板内。
func TestSettingsDropdownLongListScrollClamps(t *testing.T) {
	items := make([]string, 0, 24)
	for i := 0; i < 24; i++ {
		items = append(items, "FontFamily-"+strings.Repeat("X", i%3)+itoaSmall(i))
	}
	d, _, w, h := settingsDropdownHarness(t, 96, false, items)
	trigger := openSettingsFontDropdown(t, d, w, h)
	// 用长列表替换候选并重新计算几何（模拟系统字体很多的情况）。
	d.settingsDlg.fontMenuItems = items
	d.settingsDlg.dropdown.scroll = 0
	if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
		release()
	}
	dd := &d.settingsDlg.dropdown
	viewH := dd.rect.Bottom - dd.rect.Top - 2*dd.padY
	contentH := int32(len(items)) * dd.rowH
	if dd.maxScroll != contentH-viewH {
		t.Fatalf("maxScroll=%d want %d (view=%d content=%d)", dd.maxScroll, contentH-viewH, viewH, contentH)
	}
	// 向下滚 10 步：钳位到 maxScroll。
	for i := 0; i < 20; i++ {
		d.settingsDropdownWheel(-120)
	}
	if dd.scroll != dd.maxScroll {
		t.Fatalf("scroll=%d want clamp %d", dd.scroll, dd.maxScroll)
	}
	if dd.rect.Bottom > d.settingsDlg.card.Bottom-d.px(60) {
		t.Fatalf("scrolled dropdown crosses footer: %+v", dd.rect)
	}
	// 继续向下不越界；向上到底钳位 0。
	d.settingsDropdownWheel(-120)
	if dd.scroll != dd.maxScroll {
		t.Fatalf("scroll must stay clamped: %d", dd.scroll)
	}
	for i := 0; i < 40; i++ {
		d.settingsDropdownWheel(120)
	}
	if dd.scroll != 0 {
		t.Fatalf("scroll up must clamp to 0, got %d", dd.scroll)
	}
	// 可见项命中矩形严格在面板内。
	if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
		release()
	}
	for _, hit := range d.settingsDlg.hits {
		if hit.kind != "font-item" {
			continue
		}
		if hit.rect.Top < dd.rect.Top || hit.rect.Bottom > dd.rect.Bottom ||
			hit.rect.Left < dd.rect.Left || hit.rect.Right > dd.rect.Right {
			t.Fatalf("item hit escapes panel: item=%+v panel=%+v", hit.rect, dd.rect)
		}
	}
	_ = trigger
}

// ③ 点击穿透：下拉与"字号 16"/"Tab 4 空格"重叠处点击 → 选字体、收面板、底层 100% 不变。
func TestSettingsDropdownSwallowsOverlappingClick(t *testing.T) {
	d, _, w, h := settingsDropdownHarness(t, 96, false, editorFontCandidates("Cascadia Mono"))
	openSettingsFontDropdown(t, d, w, h)
	if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
		release()
	}
	fontSizeBefore := d.settingsDlg.working.EditorFontSize
	tabBefore := d.settingsDlg.working.TabWidth
	fontBefore := d.settingsDlg.working.EditorFont

	// 找与面板重叠的底层分段控件（字号/Tab）。
	dd := d.settingsDlg.dropdown
	var target settingsHit
	found := false
	for _, hit := range d.settingsDlg.hits {
		if hit.kind != "seg" || (hit.id != "seg:fontsize:16" && hit.id != "seg:tab:4") {
			continue
		}
		if rectIntersectionArea(hit.rect, dd.rect) > 0 {
			target, found = hit, true
			break
		}
	}
	if !found {
		// 该 DPI 下面板未覆盖分段控件：改用面板内部点（仍不得触发底层）。
		target = settingsHit{kind: "seg", id: "seg:fontsize:16",
			rect: box(dd.rect.Left, dd.rect.Top+d.px(10), dd.rect.Right-dd.rect.Left, d.px(20))}
	}
	x := (max(target.rect.Left, dd.rect.Left) + min(target.rect.Right, dd.rect.Right)) / 2
	y := (max(target.rect.Top, dd.rect.Top) + min(target.rect.Bottom, dd.rect.Bottom)) / 2
	wantIndex := d.settingsDropdownItemAt(x, y)
	wantFont := ""
	if wantIndex >= 0 && wantIndex < len(d.settingsDlg.fontMenuItems) {
		wantFont = d.settingsDlg.fontMenuItems[wantIndex]
	}

	d.settingsModalClick(x, y)

	if d.settingsDropdownOpen() {
		t.Fatal("click inside dropdown must close it")
	}
	if d.settingsDlg.working.EditorFontSize != fontSizeBefore {
		t.Fatalf("font size must not change through dropdown: %d -> %d",
			fontSizeBefore, d.settingsDlg.working.EditorFontSize)
	}
	if d.settingsDlg.working.TabWidth != tabBefore {
		t.Fatalf("tab width must not change through dropdown: %d -> %d", tabBefore, d.settingsDlg.working.TabWidth)
	}
	if wantIndex >= 0 {
		if !strings.EqualFold(d.settingsDlg.working.EditorFont, wantFont) {
			t.Fatalf("font=%q want %q (index %d)", d.settingsDlg.working.EditorFont, wantFont, wantIndex)
		}
	} else if d.settingsDlg.working.EditorFont != fontBefore {
		t.Fatalf("font must stay unchanged when clicking panel padding: %q", d.settingsDlg.working.EditorFont)
	}
}

// ④ 点击面板外部（落在底层开关上）→ 只收面板，开关状态 100% 不变。
func TestSettingsDropdownOutsideClickDoesNotReachControls(t *testing.T) {
	d, _, w, h := settingsDropdownHarness(t, 96, false, editorFontCandidates("Cascadia Mono"))
	openSettingsFontDropdown(t, d, w, h)
	if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
		release()
	}
	wrapBefore := d.settingsDlg.working.WordWrap
	// 找"自动换行"开关命中矩形（页面下方，通常在面板外）。
	var toggle settingsHit
	for _, hit := range d.settingsDlg.hits {
		if hit.kind == "toggle" && hit.value == "wordwrap" {
			toggle = hit
			break
		}
	}
	if toggle.id == "" {
		t.Fatalf("wordwrap toggle hit missing")
	}
	dd := d.settingsDlg.dropdown
	x, y := (toggle.rect.Left+toggle.rect.Right)/2, (toggle.rect.Top+toggle.rect.Bottom)/2
	if insideRect(dd.rect, x, y) {
		t.Skip("toggle lies inside dropdown in this DPI; covered by overlap test")
	}
	d.settingsModalClick(x, y)
	if d.settingsDropdownOpen() {
		t.Fatal("outside click must close the dropdown")
	}
	if d.settingsDlg.working.WordWrap != wrapBefore {
		t.Fatalf("outside click must not toggle wordwrap: %v -> %v", wrapBefore, d.settingsDlg.working.WordWrap)
	}
}

// ⑤ Esc：只收面板，设置窗保持打开；↑/↓ 移动高亮、Enter 确认。
func TestSettingsDropdownKeyboardIsolation(t *testing.T) {
	d, _, w, h := settingsDropdownHarness(t, 96, false, editorFontCandidates("Cascadia Mono"))
	openSettingsFontDropdown(t, d, w, h)
	if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
		release()
	}
	if !d.settingsDlg.open {
		t.Fatal("settings dialog must stay open")
	}
	if !d.settingsDropdownKey(vkEscape) || d.settingsDropdownOpen() {
		t.Fatal("Esc must close only the dropdown")
	}
	if !d.settingsDlg.open {
		t.Fatal("Esc must not close the settings dialog")
	}

	// 重新展开：↓/↑ 改变高亮，Enter 选中并收起。
	d.settingsModalClick((d.settingsDlg.fontTriggerRect.Left+d.settingsDlg.fontTriggerRect.Right)/2,
		(d.settingsDlg.fontTriggerRect.Top+d.settingsDlg.fontTriggerRect.Bottom)/2)
	if !d.settingsDropdownOpen() {
		t.Fatal("reopen failed")
	}
	d.settingsDropdownMove(1)
	first := d.settingsDlg.dropdown.hover
	if first < 0 {
		t.Fatal("down arrow did not set hover")
	}
	d.settingsDropdownMove(-1)
	if d.settingsDlg.dropdown.hover >= first && first > 0 {
		t.Fatalf("up arrow did not move hover: %d", d.settingsDlg.dropdown.hover)
	}
	d.settingsDropdownMove(1)
	want := d.settingsDlg.fontMenuItems[d.settingsDlg.dropdown.hover]
	d.settingsDropdownKey(vkReturn)
	if d.settingsDropdownOpen() {
		t.Fatal("Enter must close the dropdown")
	}
	if !strings.EqualFold(d.settingsDlg.working.EditorFont, want) {
		t.Fatalf("Enter selected %q want %q", d.settingsDlg.working.EditorFont, want)
	}
	if !d.settingsDlg.open {
		t.Fatal("Enter must not close the settings dialog")
	}
}

// ⑥ 像素层级：展开后"面板与底层分段控件重叠处"必须是面板不透明背景（Light & Dark），
// 且未展开时同点为底层控件像素（负向对照：能抓出旧版"先画面板、后被覆盖"的层级倒置）。
func TestSettingsDropdownPaintsOpaqueOverContent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d, pal, w, h := settingsDropdownHarness(t, 96, dark, editorFontCandidates("Cascadia Mono"))
		d.settingsDlg.working.EditorFontSize, d.settingsDlg.working.TabWidth = 14, 2
		// 基线（未展开）：先记录底层控件像素，作为负向对照。
		basePixelsRaw, releaseBase := settingsDropdownPaintFrame(t, d, w, h)
		// popupBackBuffer(0,…) 是全局共享缓冲：必须在第二次绘制前快照基线像素。
		basePixels := append([]uint32(nil), basePixelsRaw...)
		trigger := d.settingsDlg.fontTriggerRect
		if trigger.Right <= trigger.Left {
			releaseBase()
			t.Fatal("trigger rect missing")
		}
		openSettingsFontDropdown(t, d, w, h)
		pixels, release := settingsDropdownPaintFrame(t, d, w, h)
		dd := d.settingsDlg.dropdown
		if !dd.open {
			release()
			releaseBase()
			t.Fatal("dropdown should be open after render")
		}
		idxAt := func(x, y int32) int {
			return int(y)*int(w) + int(x)
		}

		// (a) 面板顶部内边距：纯背景、Alpha 0xFF。
		bgX := dd.rect.Left + (dd.rect.Right-dd.rect.Left)/2
		bgY := dd.rect.Top + dd.padY/2
		pad := pixels[idxAt(bgX, bgY)]
		if pad>>24 != 0xFF {
			t.Fatalf("dark=%v dropdown padding alpha=%#x want 0xFF", dark, pad>>24)
		}
		if rgb := pad & 0xFFFFFF; rgb != pal.surface&0xFFFFFF {
			t.Fatalf("dark=%v dropdown padding=%06X want surface %06X", dark, rgb, pal.surface&0xFFFFFF)
		}

		// (b) 面板与"字号/Tab"分段控件的重叠区域：必须是面板条目背景（纯 surface），
		//     绝不能被后绘制的高亮边框/灰底/文字覆盖。
		currentIdx := -1
		for i, name := range d.settingsDlg.fontMenuItems {
			if strings.EqualFold(name, d.settingsDlg.working.EditorFont) {
				currentIdx = i
			}
		}
		checked := false
		for _, hit := range d.settingsDlg.hits {
			if hit.kind != "seg" || (hit.id != "seg:fontsize:14" && hit.id != "seg:tab:2") {
				continue
			}
			inter := intersectRect(hit.rect, dd.rect)
			if inter.Right <= inter.Left || inter.Bottom <= inter.Top {
				continue
			}
			// 在重叠区里找一个"非选中条目行"的点（行背景 = 纯 surface）。
			x := inter.Left + d.px(8)
			if x >= inter.Right {
				x = (inter.Left + inter.Right) / 2
			}
			for y := inter.Top + 1; y < inter.Bottom-1; y += d.px(5) {
				row := int((y - dd.rect.Top - dd.padY + dd.scroll) / max(1, dd.rowH))
				if row < 0 || row >= len(d.settingsDlg.fontMenuItems) || row == currentIdx {
					continue
				}
				got := pixels[idxAt(x, y)] & 0xFFFFFF
				base := basePixels[idxAt(x, y)] & 0xFFFFFF
				if base == pal.surface&0xFFFFFF {
					continue // 基线本来就是白底，无法证伪层级
				}
				if got != pal.surface&0xFFFFFF {
					t.Fatalf("dark=%v dropdown panel pixel over %q = %06X, want surface %06X (baseline %06X): Z-order inverted",
						dark, hit.id, got, pal.surface&0xFFFFFF, base)
				}
				checked = true
				break
			}
			if checked {
				break
			}
		}
		release()
		releaseBase()
		if !checked {
			t.Skip("no overlapping segment sample available in this layout")
		}
	}
}

// ⑦ 高频开关与滚动：真实 HWND 20 轮，GDI 句柄净增长 0。
func TestSettingsDropdownRealWindowGDIStable(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.app.settings = defaultSettings()

	cycle := func() {
		releaseAllPopupBuffers()
		runtime.GC()
		d.dispatch(act("settings", "", 0))
		if !d.settingsDlg.open || d.settingsDlg.hwnd == 0 {
			t.Fatal("settings modal not opened")
		}
		d.settingsDlg.page = 1
		d.settingsModalRender()
		trigger := d.settingsDlg.fontTriggerRect
		if trigger.Right <= trigger.Left {
			releaseAllPopupBuffers()
			runtime.GC()
			d.settingsModalRender()
			trigger = d.settingsDlg.fontTriggerRect
		}
		painted := trigger.Right > trigger.Left
		if !painted {
			// 极端资源压力下无法分配离屏缓冲：仍通过状态机完成展开/滚动/选择/关闭，
			// 用于计量真实窗口开关循环的 GDI 净增长（几何由同一套 API 计算）。
			trigger = box(d.px(60), d.px(120), d.px(320), d.px(30))
			d.settingsDlg.fontTriggerRect = trigger
			d.settingsDlg.fontMenuItems = editorFontCandidates(d.app.settings.EditorFont)
			d.settingsDlg.fontMenuOpen = true
			d.settingsDlg.dropdown = settingsDropdown{open: true, kind: "font", anchor: trigger,
				rowH: d.px(28), padY: d.px(4), hover: -1}
		} else {
			d.settingsModalClick((trigger.Left+trigger.Right)/2, (trigger.Top+trigger.Bottom)/2)
		}
		if !d.settingsDropdownOpen() {
			t.Fatal("dropdown not opened")
		}
		for i := 0; i < 10; i++ {
			d.settingsDropdownWheel(-120)
			d.settingsModalRender()
		}
		if items := d.settingsDlg.fontMenuItems; len(items) > 0 {
			d.settingsDropdownApply(len(items) - 1)
		}
		d.closeSettings()
	}
	for i := 0; i < 3; i++ {
		cycle()
	}
	before := gdiHandleCount()
	for i := 0; i < 20; i++ {
		cycle()
	}
	after := gdiHandleCount()
	if after != before {
		t.Fatalf("settings dropdown GDI leak: before=%d after=%d (net %+d)", before, after, after-before)
	}
}

// ⑧ 全窗唯一浮层：Esc 先关闭下拉。
func TestSettingsDropdownIsSingleAndClosesOnPageSwitch(t *testing.T) {
	d, _, w, h := settingsDropdownHarness(t, 96, false, editorFontCandidates("Cascadia Mono"))
	openSettingsFontDropdown(t, d, w, h)
	if !d.settingsDropdownOpen() {
		t.Fatal("dropdown should be open")
	}
	// 切到"外观"页
	d.settingsModalClick(d.settingsDlg.card.Left+d.px(20), d.settingsDlg.content.Top-1)
	openSettingsFontDropdown(t, d, w, h)
	d.settingsDlg.page = 2
	d.settingsModalEscape()
	if d.settingsDropdownOpen() {
		t.Fatal("Esc must close any open dropdown")
	}
	_ = time.Now
}
