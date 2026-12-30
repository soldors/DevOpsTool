package main

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/homemon"
)

func TestUIPolishAResultToggleWidthNoTruncation(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, newTheme(false))
		surface := testOffscreenSurface(t, d.px(900))
		for _, expanded := range []bool{true, false} {
			label := resultPaneToggleLabel(expanded)
			width := d.resultPaneToggleWidth(surface.dc, expanded, d.px(900))
			textW := textWidth(surface.dc, d.painter.body, label)
			if width < d.px(110) || width-d.px(35) < textW || width <= textW+d.px(35) {
				t.Fatalf("dpi=%d label=%q width=%d text=%d", dpi, label, width, textW)
			}
		}
		if got := d.resultPaneToggleWidth(surface.dc, true, d.px(629)); got != d.px(28) {
			t.Fatalf("dpi=%d narrow toggle width=%d want icon-only %d", dpi, got, d.px(28))
		}
		d.painter.release()
	}
}

func TestUIPolishAHomeAPIRecentTitle(t *testing.T) {
	if got := homeAPIRecentTitle("GET", "https://api.example.com/v1/users?page=2", ""); got != "GET /v1/users · api.example.com" {
		t.Fatalf("url recent title = %q", got)
	}
	if got := homeAPIRecentTitle("POST", "httpbin.org/post", ""); got != "POST /post · httpbin.org" {
		t.Fatalf("schemeless recent title = %q", got)
	}
	if got := homeAPIRecentTitle("GET", "", ""); got != "GET 请求" {
		t.Fatalf("empty url fallback = %q", got)
	}
	if got := homeAPIRecentTitle("GET", "https://api.example.com/ignored", "用户列表"); got != "用户列表" {
		t.Fatalf("named request title = %q", got)
	}

	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleHome
	d.app.api.history = []apiHistoryEntry{{id: 1, method: "GET", url: "https://api.example.com/v1/users", at: time.Now()}}
	d.enterHome()
	found := false
	for _, item := range d.home.recent[0] {
		if item.kind == moduleAPI {
			found = item.name == "GET /v1/users · api.example.com"
			if found {
				break
			}
		}
	}
	if !found {
		t.Fatalf("home recent API item missing compact title: %+v", d.home.recent[0])
	}
}

func TestUIPolishAHomeProgramsScrollbarVisible(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.theme = newTheme(false)
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &d.windowHover
	surface := testOffscreenSurface(t, d.px(400))
	rows := make([]homemon.Program, 30)
	for i := range rows {
		rows[i] = homemon.Program{Name: "proc", PID: uint32(1000 + i), Threads: 2, Bytes: uint64(1024 * 1024 * (30 - i))}
	}
	d.home.mon.History = []homemon.Snapshot{{At: time.Now(), Values: [5]float64{10, 20, 30, 1, 2}, Programs: rows}}
	d.homePrograms(surface.dc, box(0, 0, d.px(340), d.px(280)))
	if d.home.limit <= 0 || !d.home.progBar.Visible || d.home.progBar.Content <= d.home.progBar.Viewport {
		t.Fatalf("process list scrollbar not visible: limit=%d bar=%+v", d.home.limit, d.home.progBar)
	}
}

func TestUIPolishAStatusBarModuleSummaries(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	if text, _ := d.traceStatusBarSummary(); text == "" || text != "追踪 · 未启动" {
		t.Fatalf("empty tracer summary = %q", text)
	}
	ring := tracer.NewRing(8)
	ring.Append(tracer.TraceEvent{ID: "1", Engine: tracer.EngineOracle, Kind: tracer.KindSQL, SQL: "select 1"})
	d.app.tracer.sessions = []*tracerSession{{id: 1, connName: "orders-prod", status: tracerRecording, ring: ring}}
	d.app.tracer.active = 0
	if text, live := d.traceStatusBarSummary(); text == "" || !polishContainsAll(text, "追踪", "orders-prod", "1 条事件") || !live {
		t.Fatalf("tracer summary = %q live=%v", text, live)
	}

	d.app.history = []historyEntry{{id: "a", module: "SQL", title: "查询"}, {id: "b", module: "SSH", title: "会话"}}
	if text, ok := d.auditStatusBarSummary(); text == "" || !polishContainsAll(text, "审计", "2 条") || !ok {
		t.Fatalf("audit summary = %q ok=%v", text, ok)
	}

	d.app.assets = []asset{{id: "a1", name: "pg", kind: moduleSQL}, {id: "a2", name: "ms", kind: moduleSQL}}
	d.connectionHealth = map[string]explorerHealth{"a1": {ok: true}}
	if text, ok := d.assetStatusBarSummary(); text != "资产 · 共 2 项 · 已连接 1" || !ok {
		t.Fatalf("asset summary = %q ok=%v", text, ok)
	}
}

func polishContainsAll(text string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}

func TestUIPolishASettingsAccentPickerThreeWayHit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.app.theme = newTheme(false)
	d.painter.theme = d.app.theme
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings, page: 0, width: 900, height: 700}
	buf := popupBackBuffer(0, 900, 700)
	if buf == nil {
		t.Skip("no memory DIB")
	}
	defer releasePopupBuffer(0)
	defer func() {
		if d.settingsDlg.previewFont != 0 {
			procDeleteObject.Call(d.settingsDlg.previewFont)
		}
	}()
	d.settingsModalPaint(buf.mem, 900, 700)
	var hits []settingsHit
	for _, h := range d.settingsDlg.hits {
		if len(h.id) > len("seg:accent:") && h.id[:len("seg:accent:")] == "seg:accent:" {
			hits = append(hits, h)
		}
	}
	if len(hits) != 3 {
		t.Fatalf("accent hits=%d want 3: %+v", len(hits), hits)
	}
	for i := 1; i < len(hits); i++ {
		if hits[i-1].rect.Left >= hits[i].rect.Left {
			t.Fatalf("accent hits out of order: %+v", hits)
		}
		if hits[i-1].rect.Right > hits[i].rect.Left {
			t.Fatalf("accent hits overlap: %+v %+v", hits[i-1].rect, hits[i].rect)
		}
	}
	trackRight := d.settingsDlg.content.Right - d.px(settingsGutter)
	if hits[0].rect.Left != d.settingsDlg.content.Left || hits[2].rect.Right != trackRight {
		t.Fatalf("accent track does not span content: first=%+v last=%+v want=[%d,%d]",
			hits[0].rect, hits[2].rect, d.settingsDlg.content.Left, trackRight)
	}
	w0 := hits[0].rect.Right - hits[0].rect.Left
	for i, h := range hits {
		w := h.rect.Right - h.rect.Left
		if w <= 0 || w0-w > 1 || w-w0 > 1 {
			t.Fatalf("accent option %d width=%d varies from %d", i, w, w0)
		}
		cx, cy := (h.rect.Left+h.rect.Right)/2, (h.rect.Top+h.rect.Bottom)/2
		if got := d.settingsModalHitAt(cx, cy); got.id != h.id {
			t.Fatalf("accent hit center resolved to %q want %q", got.id, h.id)
		}
	}
}
