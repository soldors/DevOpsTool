package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/homemon"
)

func TestHomeLifecycle(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleHome
	d.home.ready = true
	d.syncHome()
	defer d.home.mon.Close()
	if !d.home.mon.Running() {
		t.Fatal("not running")
	}
	d.home.minimized = true
	d.syncHome()
	if d.home.mon.Running() {
		t.Fatal("minimized")
	}
	d.home.minimized = false
	d.syncHome()
	if !d.home.mon.Running() {
		t.Fatal("restore")
	}
	d.app.module = moduleSQL
	d.syncHome()
	if d.home.mon.Running() {
		t.Fatal("hidden")
	}
}
func TestHomePaint(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{true, false} {
			d := &nativeWindow{dpi: dpi, app: newAppState()}
			d.app.module = moduleHome
			d.paintHover = &d.windowHover
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(dpi, d.app.theme)
			edge := d.px(1120)
			surface, _, ok := newIconBitmap(0, edge)
			if !ok {
				t.Fatal("DIB")
			}
			for i := 0; i < 60; i++ {
				d.home.mon.History = append(d.home.mon.History, homemon.Snapshot{At: time.Now().Add(time.Duration(i-60) * 5 * time.Second), Values: [5]float64{float64(i), 54, 60, 1, 2}})
			}
			for _, w := range []int32{760, 1120} {
				for _, id := range []string{"", "analytics-prod"} {
					d.home.target = id
					d.home.showLocal = id != "" && dark
					d.paintFrame(surface.dc, box(0, 0, d.px(w), d.px(540)), false)
					if d.home.list.Right >= d.home.side.Left || d.home.anchors["target"].Right >= d.home.anchors["interval"].Left || d.home.anchors["refresh"].Right > d.layout.workArea.Right {
						t.Fatal("overlap", w, dpi)
					}
				}
			}
			surface.release()
			d.painter.release()
		}
	}
}

func TestHomePreferencesAndPause(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleHome
	d.app.settings.HomePins = "analytics-prod"
	d.home.mon.Paused = true
	d.home.ready = true
	d.home.mon.History = []homemon.Snapshot{{Sessions: 42}}
	d.syncHome()
	if rows := d.homePins(); len(rows) != 1 || rows[0].id != "analytics-prod" {
		t.Fatal(rows)
	}
	d.switchModule(moduleSQL)
	d.switchModule(moduleHome)
	if d.home.mon.Running() || d.home.latest().Sessions != 42 {
		t.Fatal("manual pause lost")
	}
	d.homeAction(act("home", "pause", 0))
	defer d.home.mon.Close()
	if !d.home.mon.Running() {
		t.Fatal("resume failed")
	}
	d.switchModule(moduleSQL)
	if d.home.mon.Running() {
		t.Fatal("switch failed to stop")
	}
}

func TestHomeChartPausePixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, newTheme(false))
		edge := d.px(360)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Fatal("DIB")
		}
		c := d.painter.col()
		end := time.Now()
		for _, mode := range []string{"continuous", "paused", "missing"} {
			d.painter.fillRect(surface.dc, box(0, 0, edge, edge), c.Panel)
			a, b := homemon.Empty(), homemon.Empty()
			a.At = end.Add(-2 * time.Minute)
			b.At = end
			a.Values[0], b.Values[0] = 50, 50
			b.Break = mode == "paused"
			if mode == "missing" {
				a.Values[0] = -1
			}
			d.home.mon.History = []homemon.Snapshot{a, b}
			d.homePlot(surface.dc, box(0, 0, d.px(336), d.px(120)), 0, c.Accent)
			flushIconGDI.Call()
			marked, total := 0, 0
			for x := d.px(220); x < d.px(330); x++ {
				total++
				for y := d.px(58); y <= d.px(62); y++ {
					if pixels[y*edge+x]&0xffffff != c.Panel {
						marked++
						break
					}
				}
			}
			t.Log(dpi, mode, marked, total)
			if mode == "missing" && marked != 0 || mode == "continuous" && marked != total || mode == "paused" && (marked == 0 || marked == total) {
				t.Fatal("wrong gap style")
			}
		}
		surface.release()
		d.painter.release()
	}
}

func TestHomeRecentDetailsPopulatedForSQLSSHAndTrace(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleHome
	dir := t.TempDir()
	d.app.tracer.snapshotDir = dir
	snapFile := filepath.Join(dir, "orders-20261226-101112.json")
	if err := os.WriteFile(snapFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	histSession := &session{id: 1}
	histSession.explorer.hist = []explorerHistoryEntry{
		{id: "h1", database: "IcsHis6", label: "IcsHis6", sql: "SELECT  a.id,\n  a.name FROM patient a WHERE a.id = 42", at: time.Now()},
		{id: "h2", database: "IcsHis6", label: "", sql: "SELECT count(*) FROM orders WHERE state = 1", at: time.Now().Add(-time.Minute)},
	}
	d.emptyExplorer = histSession
	d.app.ssh.hosts = []sshHost{
		{id: "ssh-a", name: "123", user: "ops", host: "10.1.2.3", port: "2222"},
	}
	d.app.ssh.sidebar.History = []sshRecentHost{
		{HostID: "ssh-a", Name: "123", Address: "ops@10.1.2.3:2222", ConnectedAt: time.Now()},
	}
	d.app.tracer.sessions = []*tracerSession{
		{id: 7, connName: "1", engine: tracer.EngineMSSQL, status: tracerRecording, started: time.Now()},
	}
	d.enterHome()

	foundSQLDetail, foundSSHAddr, foundTraceEngine, foundTraceSnap := false, false, false, false
	for _, item := range d.home.recent[0] {
		switch {
		case item.history && item.id == "h1":
			if item.name != "IcsHis6" || item.detail == "" || item.detail == item.name ||
				strings.Contains(item.detail, "\n") || !strings.Contains(item.detail, "patient") {
				t.Fatalf("bad SQL detail for h1: %+v", item)
			}
			foundSQLDetail = true
		case item.kind == moduleSSH && item.id == "ssh-a":
			if item.name != "123" || !strings.Contains(item.detail, "10.1.2.3:2222") {
				t.Fatalf("SSH detail missing address: %+v", item)
			}
			foundSSHAddr = true
		case item.traceID == 7:
			if !strings.Contains(item.detail, "SQL Server") {
				t.Fatalf("trace detail missing engine label: %+v", item)
			}
			foundTraceEngine = true
		case item.kind == moduleTrace && item.id == snapFile:
			if item.detail != "追踪快照" || item.name != "快照 · orders" {
				t.Fatalf("trace snapshot detail wrong: %+v", item)
			}
			foundTraceSnap = true
		}
	}
	if !foundSQLDetail || !foundSSHAddr || !foundTraceEngine || !foundTraceSnap {
		t.Fatalf("missing expected recent rows: sql=%v ssh=%v engine=%v snap=%v", foundSQLDetail, foundSSHAddr, foundTraceEngine, foundTraceSnap)
	}
}

func TestHomeInvalidRecentItemStaysOnHomeWithToast(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleHome
	d.emptyExplorer = &session{id: 1}
	d.app.ssh.hosts = []sshHost{{id: "alive", name: "alive", host: "10.0.0.1"}}
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()

	cases := []struct {
		name string
		item homeItem
		want string
	}{
		{"deleted SQL history", homeItem{kind: moduleSQL, id: "gone-hist", history: true}, "该历史记录已删除"},
		{"closed trace session", homeItem{kind: moduleTrace, traceID: 999}, "追踪会话已关闭"},
		{"missing trace snapshot", homeItem{kind: moduleTrace, id: filepath.Join(t.TempDir(), "missing.json")}, "追踪快照文件不存在"},
		{"missing API history", homeItem{kind: moduleAPI, apiID: 777}, "该 API 历史记录已删除"},
		{"deleted SSH host", homeItem{kind: moduleSSH, id: "gone-ssh"}, "该 SSH 主机已删除"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d.app.module = moduleHome
			d.app.toast = ""
			d.home.items = []homeItem{tc.item}
			d.homeAction(act("home", "item", 0))
			if d.app.module != moduleHome {
				t.Fatalf("module switched away to %v; want stay on home", d.app.module)
			}
			if d.app.toast != tc.want {
				t.Fatalf("toast=%q want %q", d.app.toast, tc.want)
			}
		})
	}
}

func TestHomeScrollbarsDragAndRenderAcrossThreeCards(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleHome

	// Build enough items in all three lists to overflow their visible viewports.
	progs := make([]homemon.Program, 60)
	for i := range progs {
		progs[i] = homemon.Program{Name: "proc", PID: uint32(1000 + i), Threads: uint32(2 + i%5), Bytes: uint64((60 - i) * 1024 * 1024)}
	}
	now := time.Now()
	d.home.mon.History = []homemon.Snapshot{{At: now, Values: [5]float64{10, 20, 30, 1, 2}, Programs: progs}}
	for i := 0; i < 40; i++ {
		d.home.items = append(d.home.items, homeItem{name: "item", id: fmt.Sprint(i), kind: moduleSQL, at: now.Add(-time.Duration(i) * time.Minute)})
	}
	var pinIDs []string
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("asset-%d", i)
		d.app.assets = append(d.app.assets, asset{id: id, name: fmt.Sprintf("资产 %d", i), kind: moduleSQL, driver: "PostgreSQL"})
		pinIDs = append(pinIDs, id)
	}
	d.app.settings.HomePins = strings.Join(pinIDs, "\n")

	edge := d.px(1200)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("DIB")
	}
	defer surface.release()
	area := box(0, 0, edge, d.px(820))
	d.paintHome(surface.dc, area)
	h := &d.home
	if h.progBar.Visible != true || h.sideBar.Visible != true || h.pinBar.Visible != true {
		t.Fatalf("expected three visible scrollbars: prog=%v side=%v pin=%v", h.progBar.Visible, h.sideBar.Visible, h.pinBar.Visible)
	}
	if h.limit <= 0 || h.sideLimit <= 0 || h.pinLimit <= 0 {
		t.Fatalf("limits not positive: %d %d %d", h.limit, h.sideLimit, h.pinLimit)
	}

	drag := func(bar *SlimScrollBarCore, wantDrag int, getOff func() int, name string) {
		// Re-paint so Thumb geometry reflects fresh metrics and Hover state.
		d.paintHome(surface.dc, area)
		tx := (bar.Thumb.Left + bar.Thumb.Right) / 2
		ty := (bar.Thumb.Top + bar.Thumb.Bottom) / 2
		before := getOff()
		d.onMouseDown(packPoint(tx, ty))
		if h.scrollDrag != wantDrag {
			t.Fatalf("%s: scrollDrag=%d want %d", name, h.scrollDrag, wantDrag)
		}
		travel := bar.Track.Bottom - bar.Thumb.Bottom
		if travel < d.px(24) {
			travel = d.px(24)
		}
		d.onMouseMove(packPoint(tx, ty+travel/2))
		if getOff() <= before {
			t.Fatalf("%s: dragging thumb down did not advance offset (%d -> %d)", name, before, getOff())
		}
		d.onMouseUp(packPoint(tx, ty+travel/2))
		if h.scrollDrag != 0 || bar.Dragging {
			t.Fatalf("%s: drag state not cleared after mouse up", name)
		}
	}
	drag(&h.progBar, 1, func() int { return h.offset }, "prog")
	drag(&h.sideBar, 2, func() int { return h.sideOffset }, "side")
	drag(&h.pinBar, 3, func() int { return h.pinOffset }, "pin")

	// Track click on sideBar jumps the offset without starting a persistent thumb drag.
	d.paintHome(surface.dc, area)
	h.sideOffset = 0
	trackX := (h.sideBar.Track.Left + h.sideBar.Track.Right) / 2
	trackY := h.sideBar.Thumb.Bottom + d.px(10)
	d.onMouseDown(packPoint(trackX, trackY))
	if h.sideOffset <= 0 {
		t.Fatalf("track click did not jump offset: %d", h.sideOffset)
	}
	d.onMouseUp(packPoint(trackX, trackY))

	// GDI leak stress across repeated repaints with visible scrollbars.
	d.paintHome(surface.dc, area)
	flushIconGDI.Call()
	gdiBefore := gdiHandleCount()
	for i := 0; i < 30; i++ {
		d.home.sideOffset = i % (h.sideLimit + 1)
		d.paintHome(surface.dc, area)
	}
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	if gdiAfter > gdiBefore {
		t.Fatalf("home scrollbars GDI leak: before=%d after=%d", gdiBefore, gdiAfter)
	}
	t.Logf("home three scrollbars GDI before=%d after=%d", gdiBefore, gdiAfter)
}
