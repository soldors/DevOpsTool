package main

import (
	"encoding/binary"
	"net"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/tracer"
	"opstool/internal/adapters/tracer/tnsnet"
)

func TestTracerNetEntriesSidebarAndSearch(t *testing.T) {
	for _, tc := range []struct {
		dpi  int32
		dark bool
	}{{96, false}, {96, true}, {144, false}} {
		d := uiGateWindow(tc.dpi, tc.dark)
		d.app.module = moduleTrace
		d.app.tracer = newTracerState()
		d.app.tracer.enabled = true
		side := box(0, 0, d.px(208), d.px(760))
		buf := testOffscreenSurface(t, side.Bottom)
		d.paintTracerSidebar(buf.dc, side)
		found := map[string]int{}
		for _, h := range d.hits.regions {
			if h.action.kind == "tracer-net-entry" {
				found[h.action.a]++
			}
		}
		if found["sniff"] != 1 || found["proxy"] != 1 {
			t.Fatalf("%d/%v net entries = %v", tc.dpi, tc.dark, found)
		}
		for _, kw := range []string{"1521", "proxy", "TNS 代理", "网络嗅探"} {
			d.app.tracer.search = kw
			d.hits.reset()
			d.paintTracerSidebar(buf.dc, side)
			got := map[string]int{}
			for _, h := range d.hits.regions {
				if h.action.kind == "tracer-net-entry" {
					got[h.action.a]++
				}
			}
			if got["sniff"] != 1 || got["proxy"] != 1 {
				t.Fatalf("%d/%v keyword %q entries = %v", tc.dpi, tc.dark, kw, got)
			}
		}
		d.app.tracer.search = "definitely-no-such-network-entry"
		d.hits.reset()
		d.paintTracerSidebar(buf.dc, side)
		for _, h := range d.hits.regions {
			if h.action.kind == "tracer-net-entry" {
				t.Fatalf("unrelated search showed %v", h.action)
			}
		}
		d.painter.release()
	}
}

func tracerNetTestPacket(sql string) []byte {
	total := 8 + 2 + len(sql)
	buf := make([]byte, total)
	binary.BigEndian.PutUint16(buf[0:2], uint16(total))
	buf[4] = 0x06
	copy(buf[10:], sql)
	return buf
}

func waitTracerNetStatus(t *testing.T, d *nativeWindow, s *tracerSession, want tracerRunStatus) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if s.status == want {
			return
		}
		if s.status == tracerFailed {
			t.Fatalf("session failed unexpectedly: %s", s.lastErr)
		}
		time.Sleep(15 * time.Millisecond)
	}
	d.drainPending()
	t.Fatalf("session status %v, want %v (err=%s)", s.status, want, s.lastErr)
}

func TestTracerNetProxyConfigAssetCaptureAndClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.dpi = 96
	d.app.module = moduleTrace
	d.app.settings.LocalOracle.Mode = "all"

	if !d.openTracerNetConfig("proxy", "") {
		t.Skip("network config modal unavailable in this environment")
	}
	st := &d.netCfg
	if len(st.editHwnds) != 4 || !v22WindowExists(st.hwnd) {
		t.Fatalf("proxy config controls = %d hwnd=%#x", len(st.editHwnds), st.hwnd)
	}
	if got := nativeEditText(st.editHwnds[3]); got != "11521" {
		t.Fatalf("default listen port = %q", got)
	}
	// One-click fill from the saved Oracle asset.
	if len(st.assets) == 0 || len(st.assetRects) == 0 {
		t.Fatalf("Oracle asset missing: %+v", st.assets)
	}
	r := st.assetRects[0]
	lparam := uintptr(uint16((r.Left+r.Right)/2)) | uintptr(uint16((r.Top+r.Bottom)/2))<<16
	wapi.SendMessageW(st.hwnd, 0x0202, 0, lparam)
	if got := nativeEditText(st.editHwnds[0]); got != "10.0.0.2" {
		t.Fatalf("asset fill host = %q", got)
	}
	if got := nativeEditText(st.editHwnds[1]); got != "1521" {
		t.Fatalf("asset fill port = %q", got)
	}
	if got := nativeEditText(st.editHwnds[2]); got != "ORCL" {
		t.Fatalf("asset fill service = %q", got)
	}

	// Port validation and occupied-listener validation keep the dialog open.
	d.setEditText(st.editHwnds[3], "80")
	d.tracerNetConfigSave()
	if !d.netCfg.open || !strings.Contains(d.netCfg.err, "1024–65535") {
		t.Fatalf("invalid listen port accepted: open=%v err=%q", d.netCfg.open, d.netCfg.err)
	}
	d.setEditText(d.netCfg.editHwnds[1], "0")
	d.setEditText(d.netCfg.editHwnds[3], "11521")
	d.tracerNetConfigSave()
	if !d.netCfg.open || !strings.Contains(d.netCfg.err, "1–65535") {
		t.Fatalf("invalid target port accepted: open=%v err=%q", d.netCfg.open, d.netCfg.err)
	}
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	occupiedPort := occupied.Addr().(*net.TCPAddr).Port
	d.setEditText(d.netCfg.editHwnds[1], "1521")
	d.setEditText(d.netCfg.editHwnds[3], strconv.Itoa(occupiedPort))
	d.tracerNetConfigSave()
	if !d.netCfg.open || !strings.Contains(d.netCfg.err, "已被占用") {
		t.Fatalf("occupied port accepted: open=%v err=%q", d.netCfg.open, d.netCfg.err)
	}
	occupied.Close()

	// Local fake TNS responder for the real proxy engine.
	srv, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	serverGot := make(chan []byte, 4)
	go func() {
		for {
			conn, err := srv.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						serverGot <- append([]byte(nil), buf[:n]...)
						_, _ = c.Write([]byte{0, 10, 6, 0, 0, 0, 0, 0, 0, 0})
					}
					if err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	srvHost, srvPort, _ := net.SplitHostPort(srv.Addr().String())
	d.setEditText(d.netCfg.editHwnds[0], srvHost)
	d.setEditText(d.netCfg.editHwnds[1], srvPort)
	d.setEditText(d.netCfg.editHwnds[2], "ORCL")
	// Find a free local listen port (avoid races with other tests).
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listenPort := probe.Addr().(*net.TCPAddr).Port
	probe.Close()
	d.setEditText(d.netCfg.editHwnds[3], strconv.Itoa(listenPort))
	d.tracerNetConfigSave()
	if d.netCfg.open {
		t.Fatalf("valid proxy config stayed open: %s", d.netCfg.err)
	}
	s := d.app.tracer.activeSession()
	if s == nil || s.mode != tracer.ModeOracleProxy || s.netCfg == nil || s.netCfg.ListenPort != listenPort {
		t.Fatalf("proxy session not created: %+v", s)
	}
	waitTracerNetStatus(t, d, s, tracerRecording)
	listenAddr := d.tracerNetListenAddr(s)
	if !strings.HasPrefix(listenAddr, "127.0.0.1:") {
		t.Fatalf("proxy listen address = %q", listenAddr)
	}
	client, err := net.Dial("tcp", listenAddr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	sql := "SELECT * FROM HIS_PATIENT WHERE ID = :p_id"
	if _, err := client.Write(tracerNetTestPacket(sql)); err != nil {
		t.Fatal(err)
	}
	resp := make([]byte, 10)
	if _, err := client.Read(resp); err != nil {
		t.Fatalf("read proxy response: %v", err)
	}
	select {
	case got := <-serverGot:
		if string(got) != string(tracerNetTestPacket(sql)) {
			t.Fatalf("proxy changed forwarded bytes: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("fake TNS server did not receive SQL")
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && s.ring.Len() == 0 {
		d.drainPending()
		time.Sleep(20 * time.Millisecond)
	}
	d.drainPending()
	if s.ring.Len() == 0 {
		t.Fatal("proxy session captured no event")
	}
	evs := d.tracerVisibleEvents()
	if len(evs) == 0 || evs[0].OracleSample != "TNS 代理" || len(evs[0].Params) == 0 ||
		!strings.Contains(evs[0].Raw["route"], srv.Addr().String()) {
		t.Fatalf("captured event = %+v", evs)
	}
	d.app.tracer.selected = 0
	d.app.tracer.detailTab = 1
	surface := testOffscreenSurface(t, d.px(1000))
	// Detail and params tabs must render network events (with structured Params)
	// without offering server-only bind sampling.
	d.paintTracerSQLDetail(surface.dc, box(0, 0, d.px(1000), d.px(320)), evs)
	d.paintTracerParams(surface.dc, box(0, 0, d.px(1000), d.px(420)), evs)
	if tracerHits(d)["tracer-oracle-binds"] != 0 {
		t.Fatal("network mode exposed server-only bind sampling")
	}
	d.hits.reset()
	d.paintOracleDiagnosticBar(surface.dc, box(0, 0, d.px(900), d.px(32)), s)
	if tracerHits(d)["tracer-net-copy"] != 1 {
		t.Fatalf("missing proxy copy-address entry in hint bar: %v", tracerHits(d))
	}
	client.Close()

	// Closing the tab must stop the engine and release the listener port.
	idx := -1
	for i, x := range d.app.tracer.sessions {
		if x == s {
			idx = i
		}
	}
	d.tracerCloseTab(idx)
	if len(d.app.tracer.sessions) != 0 {
		t.Fatal("session retained after closing network tab")
	}
	var again net.Listener
	for until := time.Now().Add(2 * time.Second); ; {
		again, err = net.Listen("tcp", listenAddr)
		if err == nil || time.Now().After(until) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("proxy listen port %s leaked after tab close: %v", listenAddr, err)
	}
	again.Close()
}

func TestTracerSnifferWithoutAdminFriendlyError(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleTrace
	// A non-local bind address cannot succeed even in an elevated test shell;
	// the engine must surface the administrator/TNS proxy/local OCI guidance.
	d.launchTracerNet("sniff", tnsnet.Config{ServerPort: 1521, Addresses: []string{"192.0.2.1"}})
	s := d.app.tracer.activeSession()
	if s == nil {
		t.Fatal("sniffer session not created")
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && s.status != tracerFailed {
		d.drainPending()
		time.Sleep(15 * time.Millisecond)
	}
	d.drainPending()
	if s.status != tracerFailed {
		t.Fatalf("sniffer failure status = %v (err=%s)", s.status, s.lastErr)
	}
	for _, want := range []string{"管理员", "TNS 代理", "本机 OCI"} {
		if !strings.Contains(s.lastErr, want) {
			t.Fatalf("sniffer error missing %q: %q", want, s.lastErr)
		}
	}
	// Failure must be idempotently cleanable with no hung goroutine.
	d.tracerStop(s)
}
