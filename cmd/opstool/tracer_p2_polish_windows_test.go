package main

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
)

func TestTracerInactiveTabNoHiddenCloseHit(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	s := &d.app.tracer
	s.sessions = []*tracerSession{
		{id: 1, connName: "tab-a", engine: tracer.EngineMSSQL, ring: tracer.NewRing(1)},
		{id: 2, connName: "tab-b", engine: tracer.EngineMSSQL, ring: tracer.NewRing(1)},
	}
	s.active = 0
	surf := testOffscreenSurface(t, d.px(800))
	paint := func() map[int]int {
		d.hits.reset()
		d.paintTracerTabs(surf.dc, box(0, 0, d.px(800), d.px(40)))
		out := map[int]int{}
		for _, h := range d.hits.regions {
			if h.action.kind == "tracer-tab-close" {
				out[h.action.n]++
			}
		}
		return out
	}
	d.windowHover.active = false
	closes := paint()
	if closes[0] != 1 || closes[1] != 0 {
		t.Fatalf("inactive tab got hidden close hit: %v", closes)
	}
	var inactiveRect wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-tab" && h.action.n == 1 {
			inactiveRect = h.rect
		}
	}
	d.windowHover.active = true
	d.windowHover.x = (inactiveRect.Left + inactiveRect.Right) / 2
	d.windowHover.y = (inactiveRect.Top + inactiveRect.Bottom) / 2
	closes = paint()
	if closes[0] != 1 || closes[1] != 1 {
		t.Fatalf("hovered inactive tab close missing: %v", closes)
	}
	d.windowHover.active = false
	s.active = 1
	closes = paint()
	if closes[1] != 1 || closes[0] != 0 {
		t.Fatalf("active tab close mismatch: %v", closes)
	}
}

type p2CmdOracleRunner struct {
	queries []string
	text    string
}

func (r *p2CmdOracleRunner) StreamQuery(_ context.Context, _ core.Target, _ core.Secrets, sql string, fn func(cols []string, row []string) error) (int, error) {
	r.queries = append(r.queries, sql)
	if strings.Contains(sql, "sql_fulltext") && r.text != "" {
		if err := fn([]string{"sql_id", "sql_fulltext"}, []string{"abc", r.text}); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, nil
}

func (r *p2CmdOracleRunner) Exec(context.Context, core.Target, core.Secrets, string) error {
	return nil
}

func TestTracerSQLDetailManualFetchAndCJKWrap(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	surface := testOffscreenSurface(t, d.px(1000))
	// CJK wrapping: every line must fit without dropping a single rune.
	text := "SELECT 订单编号, 客户名称 FROM 订单表 WHERE 备注 LIKE '%中文注释 超长表名 错误消息%' AND 状态 = '待处理'"
	font := d.painter.code
	if monoCJKFallback(font) == 0 {
		t.Fatal("monospaced code font has no CJK fallback")
	}
	maxW := d.px(220)
	lines := wrapTracerText(surface.dc, font, text, maxW)
	if len(lines) < 2 || strings.Join(lines, "") != text {
		t.Fatalf("CJK wrap lost text: lines=%d joined=%q", len(lines), strings.Join(lines, ""))
	}
	for i, ln := range lines {
		if w := textWidth(surface.dc, font, ln); w > maxW {
			t.Fatalf("CJK wrap line %d width=%d > %d: %q", i, w, maxW, ln)
		}
	}

	runner := &p2CmdOracleRunner{text: "SELECT 订单编号, 客户名称 FROM 订单表 WHERE 编号=1"}
	eng := tracer.NewOracleEngine(runner, core.Target{}, core.Secrets{}, tracer.OracleConfig{Marker: "opstool_tracer"})
	sess := d.tracerSessionForTest(tracer.EngineOracle, eng)
	sess.runCtx = context.Background()
	prefix := itoa64(sess.started.UnixNano()) + "/"
	ev := tracer.TraceEvent{ID: prefix + "1", Engine: tracer.EngineOracle, Kind: tracer.KindSQL,
		SQLID: "abc", InstanceID: 1, ChildNumber: 0, OracleSample: "增量", SQL: ""}
	sess.ring.Append(ev)
	d.app.tracer.selected = 0
	d.app.tracer.detailTab = 0
	events := d.tracerVisibleEvents()
	if len(events) != 1 {
		t.Fatalf("visible events=%d", len(events))
	}
	d.hits.reset()
	d.paintTracerSQLDetail(surface.dc, box(0, 0, d.px(1000), d.px(420)), events)
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-oracle-fetch-sql" && h.action.a == "abc" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing 立即补取完整 SQL hit for empty Oracle SQL")
	}
	if !d.tracerDispatch(act("tracer-oracle-fetch-sql", "abc", 0)) {
		t.Fatal("manual fetch dispatch not handled")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && sess.ring.Snapshot()[0].SQL == "" {
		time.Sleep(5 * time.Millisecond)
		d.drainPending()
	}
	if got := sess.ring.Snapshot()[0].SQL; got != runner.text {
		t.Fatalf("manual fetch did not backfill: %q", got)
	}
}

func TestTracerNetSniffIPv4NoticeAndSwitchToProxy(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.dpi = 96
	d.app.module = moduleTrace
	d.app.settings.LocalOracle.Mode = "all"
	if !d.openTracerNetConfig("sniff", "") {
		t.Skip("network config modal unavailable")
	}
	if !strings.Contains(d.netCfg.noteText, "IPv4") || d.netCfg.switchProxyRect.Right <= d.netCfg.switchProxyRect.Left {
		t.Fatalf("sniff config IPv4 note/switch missing: %q rect=%+v", d.netCfg.noteText, d.netCfg.switchProxyRect)
	}
	st := &d.netCfg
	r := st.switchProxyRect
	lparam := uintptr(uint16((r.Left+r.Right)/2)) | uintptr(uint16((r.Top+r.Bottom)/2))<<16
	wapi.SendMessageW(st.hwnd, 0x0202, 0, lparam)
	if !d.netCfg.open || d.netCfg.kind != "proxy" {
		t.Fatalf("switch to TNS proxy failed: open=%v kind=%q", d.netCfg.open, d.netCfg.kind)
	}
	d.closeTracerNetConfig()
	// GDI stability for repeated sniff → proxy switching.
	round := func() {
		d.openTracerNetConfig("sniff", "")
		st := &d.netCfg
		rr := st.switchProxyRect
		lp := uintptr(uint16((rr.Left+rr.Right)/2)) | uintptr(uint16((rr.Top+rr.Bottom)/2))<<16
		wapi.SendMessageW(st.hwnd, 0x0202, 0, lp)
		d.closeTracerNetConfig()
	}
	round()
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 3; i++ {
		round()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("sniff→proxy switch GDI leaked: before=%d after=%d", before, after)
	}
}
