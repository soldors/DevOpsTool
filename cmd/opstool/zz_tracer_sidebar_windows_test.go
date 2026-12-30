package main

import (
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/assets"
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

func TestTracerContextMenuEditAndGotoExplorer(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	d.app.tracer = newTracerState()
	d.app.tracer.enabled = true
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{
		ID: "1", Name: "primary", Environment: core.EnvTesting, Driver: core.DriverMSSQL,
		Host: "127.0.0.1", Port: 1433, Database: "appdb", CredentialRef: "fixture",
	}); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	d.dispatch(act("tracer-edit-asset", "1", 0))
	if d.modal.kind == modalSSHHost {
		t.Fatal("tracer-edit-asset opened the SSH host form")
	}
	if d.conn == nil || string(d.conn.id) != "1" {
		t.Fatalf("tracer-edit-asset did not enter database connection edit state: %+v", d.conn)
	}

	rootID := explorerRootID("1")
	s.explorerState().nodes[rootID] = &explorerNode{id: rootID, asset: "1", label: "primary"}
	s.explorer.tab = v4TabFavorites
	d.dispatch(act("tracer-goto-explorer", "1", 0))
	if d.app.module != moduleSQL {
		t.Fatalf("tracer-goto-explorer did not switch to SQL: %v", d.app.module)
	}
	if d.modal.kind == modalSSHHost {
		t.Fatal("tracer-goto-explorer opened the SSH host form")
	}
	if s.explorer.tab != v4TabObjects || s.explorer.selected != rootID {
		t.Fatalf("tracer-goto-explorer did not select root in objects view: tab=%d selected=%q", s.explorer.tab, s.explorer.selected)
	}
}

func TestResultTruncHintShowsToast(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.result = &resultSnapshot{status: statusDone}
	d.app.toast = ""
	d.dispatch(act("result-trunc-hint", "", 0))
	if d.app.toast == "" || !strings.Contains(d.app.toast, "缩小查询范围") {
		t.Fatalf("fallback truncation hint toast=%q", d.app.toast)
	}
	s.result.message = "文本查询已达行数上限（10 行），保留快照预算 999/1048576 字节"
	d.app.toast = ""
	d.dispatch(act("result-trunc-hint", "", 0))
	if !strings.Contains(d.app.toast, "文本查询已达行数上限") || !strings.Contains(d.app.toast, "缩小查询范围") {
		t.Fatalf("specific truncation hint toast=%q", d.app.toast)
	}
}
