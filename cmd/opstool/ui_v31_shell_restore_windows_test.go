package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

// D3118: deliver WM_SIZE directly to the product procedure on a hidden test window.
func TestV31FindCaretAfterMinimizeRestore(t *testing.T) {
	parent := v22CreateParent(t)
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d.hwnd, d.ready, d.editorLib = parent, true, lib
	d.panes = make(map[int]*editor.Pane)
	t.Cleanup(d.releaseAllPanes)
	if !wapi.MoveWindow(parent, 0, 0, 760, 520, false) {
		t.Fatal("set the initial hidden client size")
	}
	previous := nativeUI
	nativeUI = d
	t.Cleanup(func() { nativeUI = previous })

	const query = "目标"
	const sql = "SELECT '原点';\nSELECT '目标一';\nSELECT '目标二';"
	d.app.currentSession().text = sql
	d.activateSession(d.app.active)
	pane := d.panes[d.sessionID()]
	if pane == nil || pane.GetText() != sql {
		t.Fatal("test session did not create the expected Scintilla document")
	}
	d.relayout()
	caret := strings.Index(sql, "原点")
	pane.SetSelection(caret, caret)
	d.sqlFindOpen()
	d.sqlFindAppend(query)
	if !d.sqlFindNext() || d.find.current != 1 {
		t.Fatal("could not reach the second find match")
	}
	frame := d.layout.client
	if frame.Right <= frame.Left || frame.Bottom <= frame.Top {
		t.Fatalf("invalid test client: %+v", frame)
	}
	d.paintFrame(0, frame, false)
	assertFindFocus := func() {
		t.Helper()
		hit, ok := d.hits.focusRect(d.focusIndex)
		if !d.keyboardFocus || !ok || hit.action.kind != "sql-find-input" {
			t.Fatalf("find input lost keyboard focus: %+v", hit)
		}
	}
	assertFindFocus()

	restored := box(0, 0, frame.Right+160, frame.Bottom+120)
	if !wapi.MoveWindow(parent, 0, 0, restored.Right, restored.Bottom, false) {
		t.Fatal("resize the hidden parent")
	}
	nativeWindowProc(parent, wapi.WM_SIZE, wapi.SIZE_MINIMIZED, 0)
	if d.layout.client != frame {
		t.Fatal("minimize unexpectedly replaced the current layout")
	}
	nativeWindowProc(parent, wapi.WM_SIZE, wapi.SIZE_RESTORED, 0)
	if d.layout.client != restored {
		t.Fatalf("restored layout client=%+v, want %+v", d.layout.client, restored)
	}
	d.paintFrame(0, d.layout.client, false)
	assertFindFocus()
	matchStart := strings.LastIndex(sql, query)
	anchor, gotCaret := pane.SelectionEndpoints()
	if !d.find.open || d.find.query != query || d.find.current != 1 ||
		d.panes[d.sessionID()] != pane || anchor != matchStart || gotCaret != matchStart+len(query) {
		t.Fatalf("restored find state query=%q index=%d selection=%d..%d", d.find.query, d.find.current, anchor, gotCaret)
	}
	if !d.sqlFindNext() || d.find.current != 0 {
		t.Fatal("next match did not wrap from the restored match")
	}
	d.focusAfterPaint = act("conn-open", "", 0)
	d.paintFrame(0, d.layout.client, false)
	if hit, ok := d.hits.focusRect(d.focusIndex); !ok || hit.action.kind != "conn-open" {
		t.Fatalf("restoring find focus overrode the explicit target: %+v", hit)
	}
	// A further paint must preserve the user's move away from the find field.
	d.paintFrame(0, d.layout.client, false)
	if hit, ok := d.hits.focusRect(d.focusIndex); !ok || hit.action.kind != "conn-open" {
		t.Fatalf("subsequent paint stole focus from the connection picker: %+v", hit)
	}
	d.sqlFindClose()
	if anchor, gotCaret = pane.SelectionEndpoints(); anchor != caret || gotCaret != caret {
		t.Fatalf("closing find left selection %d..%d, want original caret %d", anchor, gotCaret, caret)
	}
	t.Logf("injected WM_SIZE: match=%d..%d, find focus retained, original caret=%d", matchStart, matchStart+len(query), caret)
}

// D3119: long SQL tabs keep their full focus label and their visible control budget.
func TestV31LongLabelsAcrossModuleSwitch(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	const maxTabWidth = 220
	const surfaceEdge = 1000
	surface, _, ok := newIconBitmap(0, surfaceEdge)
	if !ok {
		t.Fatal("no memory DIB for text measurement")
	}
	defer surface.release()

	session := d.app.currentSession()
	session.name = strings.Repeat("月末对账 / Regional reconciliation ", 6)
	if textWidth(surface.dc, d.painter.body, session.name) <= d.px(maxTabWidth) {
		t.Fatal("test label does not need truncation")
	}
	for _, width := range []int32{760, 1000} {
		frame := box(0, 0, width, 520)
		var baseline [len(moduleOrder)]wapi.RECT
		for pass, target := range append(append([]module(nil), moduleOrder[:]...), moduleSQL) {
			d.dispatch(act("module", "", int(target)))
			d.paintFrame(surface.dc, frame, false)
			if d.app.module != target || d.app.currentSession() != session {
				t.Fatalf("width %d: switching to %v changed the active SQL session", width, target)
			}
			var nav [len(moduleOrder)]wapi.RECT
			var tab, closeButton, newTab, run hitRegion
			for _, hit := range d.hits.regions {
				switch hit.action.kind {
				case "module":
					nav[hit.action.n] = hit.rect
					x, y := (hit.rect.Left+hit.rect.Right)/2, (hit.rect.Top+hit.rect.Bottom)/2
					if top, ok := d.hits.at(x, y); !ok || top.action != hit.action {
						t.Fatalf("width %d module %v: navigation hit obscured: %+v", width, target, hit)
					}
				case "tab":
					if hit.action.n == d.app.active {
						tab = hit
					}
				case "tab-close":
					if hit.action.n == d.app.active {
						closeButton = hit
					}
				case "tab-new":
					newTab = hit
				case "run":
					run = hit
				}
			}
			if pass == 0 {
				baseline = nav
			}
			for _, r := range nav {
				if r.Right <= r.Left {
					t.Fatalf("width %d module %v: navigation slot missing", width, target)
				}
			}
			if nav != baseline {
				t.Fatalf("width %d module %v: long SQL label changed the shell navigation", width, target)
			}
			if target != moduleSQL {
				if tab.action.kind != "" || closeButton.action.kind != "" || newTab.action.kind != "" {
					t.Fatalf("width %d module %v: stale SQL tab hits", width, target)
				}
				continue
			}
			tabWidth := tab.rect.Right - tab.rect.Left
			// 现行布局：运行/停止在工具栏行，新建查询在会话条右侧；两者不再同排，
			// 但仍须各自可点、互不重叠，长标签不得压住任何按钮。
			if !tab.focus || tab.label != session.name || tabWidth <= 0 || tabWidth > d.px(maxTabWidth) ||
				closeButton.action.kind == "" || closeButton.rect.Left <= tab.rect.Left || closeButton.rect.Right >= tab.rect.Right ||
				!newTab.focus || tab.rect.Right > newTab.rect.Left || !run.focus ||
				overlaps(run.rect, newTab.rect) {
				t.Fatalf("width %d: long tab collided with controls or lost its label: tab=%+v close=%+v new=%+v run=%+v",
					width, tab.rect, closeButton.rect, newTab.rect, run.rect)
			}
			for name, hit := range map[string]hitRegion{"tab": tab, "close": closeButton, "new-query": newTab, "run": run} {
				x, y := (hit.rect.Left+hit.rect.Right)/2, (hit.rect.Top+hit.rect.Bottom)/2
				if top, ok := d.hits.at(x, y); !ok || top.action != hit.action {
					t.Fatalf("width %d: %s hit is obscured: %+v", width, name, top)
				}
			}
			t.Logf("width=%d label=%dpx tab=%dpx nav=%d", width, textWidth(surface.dc, d.painter.body, session.name), tabWidth, len(nav))
		}
	}
}

// D3120: inspect the actual pixels on the production top-bar drawing path.
func TestV31TopBarIconPixelBounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("dpi%d-dark%t", dpi, dark), func(t *testing.T) {
				d := &nativeWindow{dpi: dpi, app: newAppState(), maximized: dark}
				d.app.theme = newTheme(dark)
				d.painter = newNativePainter(dpi, d.app.theme)
				defer p17ReleaseWindowGDI(d, d.painter)
				d.paintHover = &d.windowHover
				edge := d.px(760)
				surface, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Fatal("no memory DIB for top-bar sampling")
				}
				defer surface.release()
				bar := d.computeLayout(box(0, 0, edge, d.px(520))).topBar
				d.paintTopBar(surface.dc, layout{topBar: bar})
				flushIconGDI.Call()

				assertGlyph := func(name string, area, glyph wapi.RECT, bg uint32) {
					t.Helper()
					if !inside(area, glyph.Left, glyph.Top) || !inside(area, glyph.Right-1, glyph.Bottom-1) {
						t.Fatalf("%s: icon bounds %+v outside reserved area %+v", name, glyph, area)
					}
					ink := 0
					for y := area.Top; y < area.Bottom; y++ {
						for x := area.Left; x < area.Right; x++ {
							if pixels[y*edge+x]&0xffffff == bg {
								continue
							}
							if !inside(glyph, x, y) {
								t.Fatalf("%s: pixel (%d,%d) outside icon bounds %+v", name, x, y, glyph)
							}
							ink++
						}
					}
					if ink == 0 {
						t.Fatalf("%s: icon did not draw any pixels", name)
					}
				}

				theme, settings, captions := d.topBarControls(bar)
				colors := d.painter.col()
				brand := box(bar.Left+d.px(16), bar.Top+(bar.Bottom-bar.Top-d.px(27))/2, d.px(27), d.px(27))
				brandArea := box(bar.Left, bar.Top, brand.Right+d.px(4)-bar.Left, bar.Bottom-bar.Top-1)
				assertGlyph("brand", brandArea, brand, colors.Rail)
				for i, nav := range d.topBarModules(bar, theme.Left) {
					// 原型 .tb-tab：33 高胶囊，图标 15 起于 +11；文字从 +32 起，不在图标通道内。
					glyph := box(nav.Left+d.px(11), nav.Top+(nav.Bottom-nav.Top-d.px(15))/2, d.px(15), d.px(15))
					lane := box(glyph.Left-d.px(1), glyph.Top-d.px(1), glyph.Right-glyph.Left+d.px(2), glyph.Bottom-glyph.Top+d.px(2))
					bg := cond(d.app.module == moduleOrder[i], colors.Panel, colors.Rail)
					assertGlyph(moduleOrder[i].label(), lane, glyph, bg)
				}
				assertGlyph("theme", theme, centeredSquare(theme, d.px(16)), colors.Rail)
				assertGlyph("settings", settings, centeredSquare(settings, d.px(16)), colors.Rail)
				for i, caption := range captions {
					name := []string{"minimize", "maximize/restore", "close"}[i]
					area := box(caption.Left, caption.Top, caption.Right-caption.Left, caption.Bottom-caption.Top-d.px(2))
					assertGlyph(name, area, centeredSquare(caption, d.px(14)), colors.Rail)
				}
			})
		}
	}
} // overlaps 报告两个矩形是否有交集（用于确认紧凑布局中按钮不重叠）。
func overlaps(a, b wapi.RECT) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}
