package main

import "testing"

func TestAPICollectionSidebarStyle(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			func() {
				d := uiGateWindow(dpi, dark)
				defer p17ReleaseWindowGDI(d, d.painter)
				d.app.module = moduleAPI
				a := &d.app.api
				a.collections = []apiCollection{{id: "root", name: "订单", reqs: []apiRequestSpec{{id: "list", method: "GET", name: "列表"}}}, {id: "folder", parentID: "root", name: "目录"}}
				a.activeColl, a.activeReq = 0, -1
				a.expandedCollections = map[string]bool{"root": true}
				px := d.px
				size := px(340)
				buf, bits, ok := newIconBitmap(0, size)
				if !ok {
					t.Fatal("DIB")
				}
				defer buf.release()
				side := box(0, 0, px(208), size)
				d.paintAPISidebar(buf.dc, side)
				var root, folder, more, request bool
				for _, h := range d.hits.regions {
					r := h.rect
					switch h.action.kind {
					case "api-coll":
						if h.action.n == 1 {
							folder = r.Bottom-r.Top == px(v4TreeRowH)
							continue
						}
						root = r.Bottom-r.Top == px(v4ConnRowH)
						ink := func(x, y, w, height int32) bool {
							bg := bits[(r.Top+px(12))*size+r.Left] & 0xffffff
							for j := r.Top + px(y); j < r.Top+px(y+height); j++ {
								for i := r.Left + px(x); i < r.Left+px(x+w); i++ {
									if bits[j*size+i]&0xffffff != bg {
										return true
									}
								}
							}
							return false
						}
						if !ink(6, 13, 16, 18) || !ink(37, 5, 45, 18) || !ink(37, 24, 65, 15) {
							t.Fatalf("missing badge/title/count dpi=%d dark=%v", dpi, dark)
						}
					case "api-coll-more":
						target := d.apiTreeMenuAt((r.Left+r.Right)/2, (r.Top+r.Bottom)/2)
						more = target.collID == "root" && !target.blank && target.reqID == ""
					case "api-req":
						request = d.apiTreeMenuAt(r.Left+1, r.Top+1).reqID == "list"
					}
				}
				if !root || !folder || !more || !request {
					t.Fatalf("dpi=%d dark=%v root=%v folder=%v more=%v request=%v", dpi, dark, root, folder, more, request)
				}
				a.sidebarScroll = px(1000)
				d.hits.reset()
				d.paintAPISidebar(buf.dc, box(0, 0, px(208), px(225)))
				if a.sidebarScroll <= 0 || a.sidebarScroll != a.sidebarScrollLimit {
					t.Fatal("scroll range")
				}
				for _, h := range d.hits.regions {
					if h.action.kind == "api-coll" && h.action.n == 1 && h.rect.Bottom-h.rect.Top == px(v4TreeRowH) {
						return
					}
				}
				t.Fatal("last folder clipped")
			}()
		}
	}
}
