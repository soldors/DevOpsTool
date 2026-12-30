package main

import (
	"reflect"
	"testing"

	"github.com/twgh/xcgui/xcc"
)

func TestApplyThemeAtomicShortCircuitAndDirty(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.theme = newTheme(false)
	d.painter = newNativePainter(96, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	var trace []string
	d.themeTrace = func(step string) { trace = append(trace, step) }
	if d.ApplyThemeAtomic(ThemeLight) {
		t.Fatal("same theme must short-circuit")
	}
	if len(trace) != 0 {
		t.Fatalf("same theme produced trace: %v", trace)
	}
	if !d.ApplyThemeAtomic(ThemeDark) {
		t.Fatal("theme change not applied")
	}
	if !d.app.theme.dark || !d.painter.theme.dark {
		t.Fatal("theme not applied to app/painter")
	}
	if !d.titleBarDirty || !d.explorerTreeDirty || !d.tabBarDirty || !d.emptyStateDirty ||
		!d.resultGridDirty || !d.rightDrawerDirty || !d.statusBarDirty {
		t.Fatal("not all themed surfaces marked dirty")
	}
}

func TestApplyThemeAtomicFreezeAndRedrawOrder(t *testing.T) {
	parent := v22CreateParent(t)
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState()}
	d.app.theme = newTheme(false)
	d.painter = newNativePainter(96, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	var trace []string
	d.themeTrace = func(step string) { trace = append(trace, step) }
	if !d.ApplyThemeAtomic(ThemeDark) {
		t.Fatal("theme change not applied")
	}
	want := []string{"close-popups", "freeze", "tokens", "dirty", "scintilla", "native", "thaw", "redraw"}
	if !reflect.DeepEqual(trace, want) {
		t.Fatalf("theme order=%v want=%v", trace, want)
	}
}

func TestMainWindowClipsChildrenAndSiblings(t *testing.T) {
	style := workbenchWindowStyle()
	if style&xcc.WS_CLIPCHILDREN == 0 || style&xcc.WS_CLIPSIBLINGS == 0 {
		t.Fatalf("main window style lacks clipping: %#x", style)
	}
}
