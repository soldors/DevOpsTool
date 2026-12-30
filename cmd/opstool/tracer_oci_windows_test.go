package main

import (
	"context"
	"opstool/internal/adapters/tracer"
	"testing"
)

func TestOCIInventory(t *testing.T) {
	rows, err := scanOCIClients(context.Background(), localOraclePolicy{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("accessible OCI clients: %d", len(rows))
	for _, c := range rows {
		if c.pid == 0 || c.name == "" {
			t.Fatal("invalid process")
		}
	}
}

func TestOCIGroupedSidebar(t *testing.T) {
	surface := testOffscreenSurface(t, 2100)
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			defer p17ReleaseWindowGDI(d, d.painter)
			d.app.module = moduleTrace
			d.app.tracer = newTracerState()
			st := &d.app.tracer
			st.enabled = true
			paint := func() { d.hits.reset(); d.paintTracer(surface.dc, box(0, 0, d.px(1000), d.px(680))) }
			paint()
			if tracerHits(d)["tracer-oci"] != 1 {
				t.Fatal("missing client refresh")
			}
			c := ociClient{name: "demo.exe", pid: 75}
			st.oci.update([]ociClient{c})
			paint()
			// 3 groups: 数据库连接 / 本机客户端 / 网络捕获 (独立分组)
			if h := tracerHits(d); h["tracer-client"] != 1 || h["tracer-engine-filter"] != 4 || h["tracer-group"] != 3 || d.explorerMenu.open {
				t.Fatalf("missing client cards: %v", h)
			}
			d.tracerDispatch(act("tracer-engine-filter", "local", 0))
			paint()
			if h := tracerHits(d); h["tracer-target"] != 0 || h["tracer-group"] != 2 {
				t.Fatal("local filter")
			}
			st.search = "75"
			paint()
			if tracerHits(d)["tracer-client"] != 1 {
				t.Fatal("PID filter")
			}
			st.search = ""
			d.tracerDispatch(act("tracer-client", c.label(), 0))
			paint()
			if st.oci.selected != c || len(st.sessions) != 0 || tracerHits(d)["tracer-start"] != 0 {
				t.Fatal("client selection must not start a database session")
			}
			c.created.LowDateTime++
			st.oci.update([]ociClient{c})
			if st.oci.selected.pid != 0 {
				t.Fatal("stale PID selection")
			}
			d.tracerDispatch(act("tracer-client", c.label(), 0))
			d.tracerDispatch(act("tracer-target", "", 0))
			if st.oci.selected.pid != 0 {
				t.Fatal("database selection must clear local selection")
			}
		}
	}
}

func TestOCIProcessScope(t *testing.T) {
	s := tracerSession{client: ociClient{pid: 75}, machine: &oracleMachine{host: "desktop"}, ring: tracer.NewRing(8)}
	for _, row := range [][2]string{{"remote", "75"}, {"desktop", "750"}, {"desktop", ""}, {"desktop", "75:21"}} {
		s.appendScopedTraceBatch([]tracer.TraceEvent{{ClientHost: row[0], Raw: map[string]string{"PROCESS": row[1]}}}, localOraclePolicy{})
	}
	if s.ring.Len() != 1 {
		t.Fatal("wrong process scope")
	}
}

func TestOCIGroupScrollAndOpen(t *testing.T) {
	d := tracerTestWindow(t)
	d.app.settings.LocalOracle.ShowSelf = true
	st := &d.app.tracer
	for i := 1; i <= 16; i++ {
		st.oci.rows = append(st.oci.rows, ociClient{name: "demo.exe", pid: uint32(i)})
	}
	paint := func() { d.hits.reset(); d.paintTracerTargets(0, box(0, 0, 268, 320)) }
	paint()
	d.scrollTracer(30, 40, -120*30, false)
	paint()
	if st.targetOffset == 0 || st.targetOffset != st.targetMax {
		t.Fatal("scroll")
	}
	// 离屏窗口无法弹原生确认框，用已有本机会话验证双击定位。
	d.openLocalOracle()
	d.tracerOpenTab("ms1", tracer.FilterSpec{}, false)
	clicked := false
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-client" && h.action.a == "self" {
			clicked = d.tracerTargetDoubleClick(h.rect.Left+2, h.rect.Top+2)
		}
	}
	if !clicked || st.active != 0 || len(st.sessions) != 2 {
		t.Fatal("double click self")
	}
	d.tracerCloseTab(1)
	d.tracerCloseTab(0)
	st.resetTargetSelection()
	paint()
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-target" {
			d.tracerTargetDoubleClick(h.rect.Left+2, h.rect.Top+2)
			break
		}
	}
	if len(st.sessions) != 1 {
		t.Fatal("double click database")
	}
}

func TestOCISelfHiddenByDefault(t *testing.T) {
	d := tracerTestWindow(t)
	st := &d.app.tracer
	st.engineFilter = "local"
	st.search = "opstool"
	paint := func() int {
		d.hits.reset()
		d.paintTracerTargets(0, box(0, 0, 268, 320))
		return tracerHits(d)["tracer-client"]
	}
	if paint() != 0 || tracerHits(d)["tracer-oci"] != 1 {
		t.Fatal("default search exposed self or lost refresh")
	}
	d.app.settings.LocalOracle.ShowSelf = true
	if paint() != 1 {
		t.Fatal("explicit self display")
	}
	d.app.settings.LocalOracle.Mode = "exclude"
	d.app.settings.LocalOracle.Programs = oracleSelfName
	if paint() != 0 {
		t.Fatal("excluded self visible")
	}
}
