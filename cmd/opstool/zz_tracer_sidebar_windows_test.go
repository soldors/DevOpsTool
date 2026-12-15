package main

import (
	"strings"
	"testing"
)

func TestTracerSidebarMenuAndSegments(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			d.app.module = moduleTrace
			d.app.tracer = newTracerState()
			d.app.tracer.enabled = true
			d.app.assets = []asset{{id: "1", name: "primary", driver: "SQL Server", kind: moduleSQL}, {id: "2", name: "second", driver: "Oracle", kind: moduleSQL}}
			side := box(0, 0, d.px(208), d.px(520))
			buf := testOffscreenSurface(t, side.Bottom)
			d.paintTracerSidebar(buf.dc, side)
			found := 0
			for _, h := range d.hits.regions {
				if h.action.a != "2" || (h.action.kind != "tracer-target" && h.action.kind != "tracer-target-menu") {
					continue
				}
				found++
				r := h.rect
				for _, x := range []int32{r.Left + 1, (r.Left + r.Right) / 2, r.Right - 1} {
					d.app.tracer.hostSel = 0
					if !d.openTracerContextMenu(x, (r.Top+r.Bottom)/2) || !d.explorerMenu.open || !strings.Contains(d.explorerMenu.header, "second") || d.app.tracer.hostSel != 1 || len(d.app.tracer.sessions) != 0 {
						t.Fatalf("wrong context for %v", h.action)
					}
					d.closeContextMenu()
				}
				if h.action.kind == "tracer-target-menu" {
					d.dispatch(h.action)
					if !d.explorerMenu.open {
						t.Fatal("more button")
					}
					d.closeContextMenu()
				}
			}
			if found != 2 || d.openTracerContextMenu(side.Right/2, side.Bottom-d.px(80)) {
				t.Fatal("row or blank hit area")
			}
			for i, label := range []string{"目标", "模板", "记录"} {
				r := d.v4TabRect(side, i)
				h, ok := d.hits.at((r.Left+r.Right)/2, (r.Top+r.Bottom)/2)
				if !ok || h.rect != r || h.label != label || h.action.kind != "tracer-sidebar-tab" || h.action.n != i {
					t.Fatalf("segment %d mismatch", i)
				}
				d.app.tracer.snapshotDir = t.TempDir()
				d.dispatch(h.action)
				if d.app.tracer.sidebarTab != i {
					t.Fatal("wrong tab")
				}
				d.hits.reset()
				d.paintTracerSidebar(buf.dc, side)
			}
			d.painter.release()
		}
	}
}
