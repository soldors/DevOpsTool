package main

import (
	"fmt"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// 合成父窗口和真实 Scintilla 子窗口，单独采样父窗口会漏掉子窗口遮线。
func TestPaneContrastNativeDivider(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/dark=%t", dpi, dark), func(t *testing.T) {
				d := d24EditorWindow(t)
				d.dpi = dpi
				d.app.theme = newTheme(dark)
				d.app.module = moduleSQL
				d.explorerV4 = true
				d.painter = newNativePainter(dpi, d.app.theme)
				defer p17ReleaseWindowGDI(d, d.painter)
				d.paintHover = &d.windowHover
				s := d.app.currentSession()
				if err := d.ensurePane(s); err != nil {
					t.Fatal(err)
				}
				pane := d.panes[s.id]
				pane.SetTechnology(0) // GDI for WM_PRINTCLIENT capture below.
				edge := d.px(1100)
				client := box(0, 0, edge, d.px(760))
				frame, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Fatal("allocate frame")
				}
				defer frame.release()
				l := d.computeLayout(client)
				x := l.sidebar.Right
				mid := (l.editor.Top + l.editor.Bottom) / 2
				hit := d.ideDividerHitRect(x, l.sidebar.Top, l.sidebar.Bottom, true)
				d.resizeEditorWithBars(pane, d.editorPaneInner(l))
				var wr wapi.RECT
				var origin wapi.POINT
				wapi.GetWindowRect(pane.Hwnd(), &wr)
				wapi.ClientToScreen(d.hwnd, &origin)
				left, top := wr.Left-origin.X, wr.Top-origin.Y
				w, h := wr.Right-wr.Left, wr.Bottom-wr.Top
				if left != hit.Right || hit.Right-hit.Left != d.px(8) || w <= 0 || h <= 0 {
					t.Fatalf("child left=%d size=%dx%d hit=%+v", left, w, h, hit)
				}
				child := testOffscreenSurface(t, max(w, h))
				wapi.SendMessageW(pane.Hwnd(), 0x0318, child.dc, 0)
				pal := d.activeTheme()
				at := func(x, y int32) uint32 { return pixels[y*edge+x] & 0xffffff }
				for _, state := range []string{"idle", "hover", "drag"} {
					d.windowHover.x, d.windowHover.y, d.windowHover.active = hit.Right-1, mid, state == "hover"
					d.explorerDragging = state == "drag"
					d.paintFrame(frame.dc, client, false)
					procBitBlt.Call(frame.dc, uintptr(left), uintptr(top), uintptr(w), uintptr(h), child.dc, 0, 0, 0x00CC0020)
					flushIconGDI.Call()
					for y := l.topBar.Bottom; y < l.statusBar.Top; y++ {
						for dx := int32(-2); dx <= 2; dx++ {
							want, half := pal.PaneDivider, int32(0)
							if state != "idle" {
								want, half = pal.PaneDividerHover, 1
							}
							// 横向结果分割线也使用 PaneDivider，交点右侧的同色像素属于横线。
							if state == "idle" && y == l.splitter.Top && dx > 0 {
								continue
							}
							if (at(x+dx, y) == want) != (dx >= -half && dx <= half) {
								t.Fatalf("%s dx=%d y=%d color=%06x want line %06x", state, dx, y, at(x+dx, y), want)
							}
						}
					}
				}
				for xx := hit.Left; xx < hit.Right; xx++ {
					if r, ok := d.hits.at(xx, mid); !ok || r.action.kind != "explorer-resize" {
						t.Fatalf("resize x=%d got %s", xx, r.action.kind)
					}
				}
				for _, bg := range []uint32{pal.EditorGutter, pal.WorkspaceSurface} {
					delta := paneLuma(bg) - paneLuma(pal.SidebarSurface)
					if delta < 8 && delta > -8 {
						t.Fatalf("low contrast: %06x %06x", bg, pal.SidebarSurface)
					}
				}
				if at(x-d.px(3), mid) != pal.SidebarSurface || at(left+d.px(3), mid) != pal.EditorGutter || at(left+w/2, mid) != pal.WorkspaceSurface {
					t.Fatalf("side/gutter/workspace=%06x/%06x/%06x", at(x-d.px(3), mid), at(left+d.px(3), mid), at(left+w/2, mid))
				}
				found := false
				for _, r := range d.hits.regions {
					if r.action.kind == "cycle-case" {
						found = true
						if r.rect.Right-r.rect.Left < textWidth(frame.dc, d.painter.status, "Aa")+d.px(8) {
							t.Fatal("Aa clipped")
						}
					}
				}
				if !found {
					t.Fatal("missing case button")
				}
			})
		}
	}
}

func paneLuma(c uint32) int {
	return (2126*int(c>>16&255) + 7152*int(c>>8&255) + 722*int(c&255)) / 10000
}

func TestPaneContrastSearch(t *testing.T) {
	d, _ := sshViewportNativeWindow(t)
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			d.dpi = dpi
			d.ApplyThemeAtomic(ThemeMode(dark))
			d.painter.release()
			d.painter = newNativePainter(dpi, d.app.theme)
			d.refreshSidebarFilterFonts()
			area := box(0, 0, d.px(980), d.px(620))
			side := box(0, 0, d.px(208), area.Bottom)
			_, field, rows, _ := d.v4Geometry(side)
			if field.Left != d.px(12) || side.Right-field.Right != d.px(12) || rows.Left != d.px(8) || side.Right-rows.Right != d.px(8) {
				t.Fatal("incorrect sidebar padding")
			}
			func() {
				surface, pixels, ok := newIconBitmap(0, area.Right)
				if !ok {
					t.Fatal("search DIB")
				}
				defer surface.release()
				for _, mod := range []module{moduleAPI, moduleSSH} {
					d.app.module = mod
					kind := sidebarFilterAPI
					if mod == moduleSSH {
						kind = sidebarFilterSSH
						d.paintSSH(surface.dc, area)
					} else {
						d.paintAPI(surface.dc, area)
					}
					flushIconGDI.Call()
					r := d.sidebarFilterFieldRect(kind)
					if r != field || pixels[(r.Top+d.px(4))*area.Right+r.Left+d.px(15)]&0xffffff != d.ideSearchFill() {
						t.Fatalf("%v %d search=%+v want=%+v", mod, dpi, r, field)
					}
					edit := d.sidebarFilterEdit(kind)
					var client wapi.RECT
					if edit == 0 || !wapi.GetClientRect(edit, &client) || textWidth(surface.dc, flatEditBoundFont(edit), d.sidebarFilterCue(kind))+d.px(4) > client.Right {
						t.Fatalf("clipped EDIT %s %d %+v", kind, dpi, client)
					}
					if d.sidebarFilterEditBrush(surface.dc, edit) == 0 {
						t.Fatal("missing EDIT brush")
					}
					bg, _, _ := gdi32.NewProc("GetBkColor").Call(surface.dc)
					if bg != colorRef(d.ideSearchFill()) {
						t.Fatalf("%s brush=%x", kind, bg)
					}
					wapi.SendMessageW(edit, 0x0318, surface.dc, 0xC)
					flushIconGDI.Call()
					if pixels[0]&0xffffff != d.ideSearchFill() {
						t.Fatalf("%s child background mismatch", kind)
					}
				}
			}()
		}
	}
}
