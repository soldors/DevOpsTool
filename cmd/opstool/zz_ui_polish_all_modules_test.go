package main

import (
	"testing"
)

// Reuse the AST, font cache, SDF, layout and 10-cycle native window gates.
func TestUIPolishAllModules(t *testing.T) {
	t.Run("Contract", TestUISpecGate)
	t.Run("FrameAndMenus", testPolishSurfaces)
}

func testPolishSurfaces(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			func() {
				d := uiGateWindow(dpi, dark)
				defer p17ReleaseWindowGDI(d, d.painter)
				edge := d.px(980)
				client := box(0, 0, edge, d.px(720))
				buf, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Fatal("allocate frame")
				}
				defer buf.release()
				pal := d.activeTheme()
				for _, m := range moduleOrder {
					d.app.module = m
					d.paintFrame(buf.dc, client, false)
					flushIconGDI.Call()
					l := d.layout
					for _, y := range []int32{l.topBar.Bottom - 1, l.statusBar.Top} {
						for x := int32(0); x < edge; x++ {
							want := pal.Border
							if x < d.outerInset() || x >= edge-d.outerInset() {
								want = d.outerBorderColor()
							}
							if got := pixels[y*edge+x] & 0xffffff; got != want {
								t.Fatalf("module %v DPI %d dark %v line %d,%d=%06x", m, dpi, dark, x, y, got)
							}
						}
					}
					if m != moduleSQL && m != moduleSSH && m != moduleAPI {
						continue
					}
					side := box(0, l.topBar.Bottom, d.px(SidebarCompactWidth), l.statusBar.Top-l.topBar.Bottom)
					first := d.v4TabRect(side, 0)
					y := (first.Top + first.Bottom) / 2
					if got := pixels[y*edge+first.Left+d.px(5)] & 0xffffff; got != pal.SegmentActive {
						t.Fatalf("module %v dpi %d selected segment %06x want %06x", m, dpi, got, pal.SegmentActive)
					}
					for i := 0; i < 3; i++ {
						r := d.v4TabRect(side, i)
						found := false
						for _, hit := range d.hits.regions {
							if hit.rect == r && hit.label != "" {
								found = true
								if textWidth(buf.dc, d.painter.font(FontBody), hit.label)+d.px(8) > r.Right-r.Left {
									t.Fatalf("clipped segment %q", hit.label)
								}
							}
						}
						if !found {
							t.Fatalf("module %v missing segment %d", m, i)
						}
					}
				}
				if menuIconSize != 16 || MenuItemHeight != 30 {
					t.Fatal("menu metrics")
				}
				items := []toolPopupItem{{title: "复制单元格值", sub: "Ctrl+C"}, {separator: true}, {title: "删除", danger: true}}
				w, h := d.toolMenuSize(items, 0)
				d.toolPopup = toolPopup{open: true, kind: "gridmenu", items: items, rect: box(0, 0, w, h), focus: -1, hover: -1}
				d.paintToolPopup(buf.dc)
				rows := d.toolPopup.itemRects
				if len(rows) != 3 || rows[0].Bottom-rows[0].Top != d.px(30) || rows[2].Bottom != h-d.px(4) {
					t.Fatalf("row layout %v", rows)
				}
				mask := floatingShadow(120, 80, 12, 8, dark)
				if mask[40*120+12] != 0 || mask[40*120+11] <= mask[40*120+6] || mask[40*120+6] == 0 || mask[40*120] != 0 {
					t.Fatal("shadow falloff or card overlap")
				}
				r := box(20, 20, 120, 34)
				d.painter.fillRect(buf.dc, r, pal.WorkspaceSurface)
				d.toolbarAction(buf.dc, r, "", true, false)
				flushIconGDI.Call()
				if pixels[30*edge+20]&0xffffff != pal.WorkspaceSurface {
					t.Fatal("idle toolbar border")
				}
				d.toolbarAction(buf.dc, r, "", true, true)
				flushIconGDI.Call()
				if pixels[30*edge+45]&0xffffff != pal.Hover {
					t.Fatal("missing toolbar hover")
				}
			}()
		}
	}
}
