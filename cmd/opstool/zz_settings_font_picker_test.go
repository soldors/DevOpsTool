package main

// zz_settings_font_picker_test.go · 设置 → 编辑器 → 字体：下拉选择（不再点击即切换）。

import (
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// fontPickerHarness 打开"编辑器"页并绘制一帧，返回可见的命中项。
func fontPickerHarness(t *testing.T) (*nativeWindow, *settingsHit) {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	prevPersist := settingsPersist
	settingsPersist = func(string, AppSettings) error { return nil }
	t.Cleanup(func() { settingsPersist = prevPersist })

	initial := defaultSettings()
	initial.EditorFont = "Cascadia Mono"
	d.app.settings = initial
	d.painter.theme = d.app.theme
	d.settingsDlg = settingsModalState{open: true, page: 1, working: initial, initial: initial}
	d.settingsDlg.width, d.settingsDlg.height = 900, 700

	render := func() { d.settingsModalPaint(settingsTestDC(t), 900, 700) }
	render()
	var font settingsHit
	for _, hit := range d.settingsDlg.hits {
		if hit.kind == "font" {
			font = hit
			break
		}
	}
	if font.id == "" {
		t.Fatal("font picker hit region missing")
	}
	return d, &font
}

func clickHit(t *testing.T, d *nativeWindow, h settingsHit) {
	t.Helper()
	d.settingsModalClick((h.rect.Left+h.rect.Right)/2, (h.rect.Top+h.rect.Bottom)/2)
}

// ① 点击字体框只展开下拉，绝不改变当前字体（旧行为是点一下换一个）。
func TestSettingsFontPickerOpensDropdownWithoutChangingFont(t *testing.T) {
	d, font := fontPickerHarness(t)
	before := d.settingsDlg.working.EditorFont

	clickHit(t, d, *font)

	if !d.settingsDlg.fontMenuOpen {
		t.Fatal("clicking the font box must open the dropdown")
	}
	if got := d.settingsDlg.working.EditorFont; got != before {
		t.Fatalf("clicking the box must not change the font: %q -> %q", before, got)
	}
	items := d.settingsDlg.fontMenuItems
	if len(items) < 2 {
		t.Fatalf("dropdown needs at least two font families, got %v", items)
	}
	if !containsFoldStr(items, before) {
		t.Fatalf("current font %q missing from candidates %v", before, items)
	}
	for _, name := range items {
		if strings.TrimSpace(name) == "" {
			t.Fatalf("empty font family in candidates: %v", items)
		}
	}
}

// ② 下拉项渲染为可点击命中区，选择后写入草稿并收起。
func TestSettingsFontPickerSelectsItem(t *testing.T) {
	d, font := fontPickerHarness(t)
	clickHit(t, d, *font)                             // 展开
	d.settingsModalPaint(settingsTestDC(t), 900, 700) // 重新绘制以登记下拉项命中

	var target settingsHit
	for _, h := range d.settingsDlg.hits {
		if h.kind == "font-item" && !strings.EqualFold(h.value, d.settingsDlg.working.EditorFont) {
			target = h
			break
		}
	}
	if target.id == "" {
		t.Fatalf("no selectable font item registered: %+v", d.settingsDlg.hits)
	}
	clickHit(t, d, target)

	if d.settingsDlg.working.EditorFont != target.value {
		t.Fatalf("selecting %q did not apply: %q", target.value, d.settingsDlg.working.EditorFont)
	}
	if d.settingsDlg.fontMenuOpen {
		t.Fatal("dropdown must close after a selection")
	}
}

// ③ 点击面板外收起下拉，且不误改字体。
func TestSettingsFontPickerDismissesOnOutsideClick(t *testing.T) {
	d, font := fontPickerHarness(t)
	before := d.settingsDlg.working.EditorFont
	clickHit(t, d, *font)
	if !d.settingsDlg.fontMenuOpen {
		t.Fatal("dropdown should be open")
	}
	// 点内容区左上角空白（既不是字体框也不是下拉项）。
	d.settingsModalClick(d.settingsDlg.content.Left+2, d.settingsDlg.content.Top+2)
	if d.settingsDlg.fontMenuOpen {
		t.Fatal("outside click must close the dropdown")
	}
	if got := d.settingsDlg.working.EditorFont; got != before {
		t.Fatalf("outside click changed the font: %q", got)
	}
}

// ④ Esc 先收起下拉（不关闭设置窗口）；再按一次才关闭窗口。
func TestSettingsFontPickerEscClosesOnlyDropdown(t *testing.T) {
	d, font := fontPickerHarness(t)
	clickHit(t, d, *font)
	if !d.settingsDlg.fontMenuOpen {
		t.Fatal("dropdown should be open")
	}
	d.settingsModalEscape()
	if !d.settingsDlg.open {
		t.Fatal("first Esc must keep the settings window open")
	}
	if d.settingsDlg.fontMenuOpen {
		t.Fatal("first Esc must close the dropdown")
	}
	d.settingsModalEscape()
	if d.settingsDlg.open {
		t.Fatal("second Esc must close the settings window")
	}
}

// ⑤ 候选字体列表：包含系统等宽族、去重、数量有上限。
func TestEditorFontCandidates(t *testing.T) {
	got := editorFontCandidates("Cascadia Mono")
	if len(got) == 0 {
		t.Fatal("no font candidates")
	}
	if len(got) > 12 {
		t.Fatalf("candidates should be capped at 12, got %d", len(got))
	}
	seen := map[string]bool{}
	for _, name := range got {
		key := strings.ToLower(name)
		if seen[key] {
			t.Fatalf("duplicate candidate %q", name)
		}
		seen[key] = true
	}
	if !containsFoldStr(got, "Cascadia Mono") {
		t.Fatalf("current font must always be included: %v", got)
	}
	// 未知字体也应保留在列表首位（供用户改回）。
	got = editorFontCandidates("SomeUnknownMonoFont")
	if got[0] != "SomeUnknownMonoFont" {
		t.Fatalf("custom current font must lead the list, got %v", got)
	}
}

func containsFoldStr(list []string, want string) bool {
	for _, v := range list {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}

var _ = wapi.RECT{}

// settingsTestDC 返回一个包级共享的离屏测试表面。
//
// 全量套件跑到这里时进程内 DIB/DC 余额可能已被前面的重负载测试压低，
// 因此只分配一次、并在失败时逐级缩小尺寸重试；全部失败才 skip（环境原因）。
var settingsFontTestSurface struct {
	once sync.Once
	buf  paintBuffer
	ok   bool
}

func settingsTestDC(t *testing.T) uintptr {
	t.Helper()
	settingsFontTestSurface.once.Do(func() {
		for _, edge := range []int32{900, 760, 600, 420, 260, 128} {
			if buf, _, ok := newIconBitmap(0, edge); ok {
				settingsFontTestSurface.buf = buf
				settingsFontTestSurface.ok = true
				return
			}
			runtime.GC()
			time.Sleep(5 * time.Millisecond)
		}
	})
	if !settingsFontTestSurface.ok {
		t.Skip("GDI 资源耗尽：无法分配离屏测试表面")
	}
	return settingsFontTestSurface.buf.dc
}
