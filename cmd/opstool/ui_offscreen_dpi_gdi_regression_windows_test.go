//go:build windows

package main

// TestUISpecGate offscreen DPI / theme / hit-region / GDI-USER handle regression.

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"

	"github.com/soldors/winui/uitest"
	"opstool/internal/adapters/tracer"
)

type offscreenDPICase struct {
	dpi  int32
	dark bool
}

var offscreenDPICases = []offscreenDPICase{
	{96, false}, {96, true},
	{144, false}, {144, true},
	{192, false}, {192, true},
}

func offscreenDPIError(dpi int32, dark bool) string {
	return fmt.Sprintf("%dDPI/%s", dpi, map[bool]string{false: "Light", true: "Dark"}[dark])
}

// offscreenCheckFonts asserts every font handle owned by a painter is a legal
// weight/quality and that CJK runs have an explicit UI fallback (not GDI font
// linking to SimSun / 宋体).
func offscreenCheckFonts(t *testing.T, dpi int32, dark bool, p nativePainter) {
	t.Helper()
	getObject := gdi32.NewProc("GetObjectW")
	fonts := p.fontHandles()
	if len(fonts) == 0 {
		t.Fatal("painter has no fonts")
	}
	for _, h := range fonts {
		if h == 0 {
			t.Fatalf("%s zero font handle", offscreenDPIError(dpi, dark))
		}
		var f logFontW
		n, _, _ := getObject.Call(h, unsafe.Sizeof(f), uintptr(unsafe.Pointer(&f)))
		if n != unsafe.Sizeof(f) {
			t.Fatalf("%s font %#x bytes=%d weight=%d quality=%d", offscreenDPIError(dpi, dark), h, n, f.weight, f.quality)
		}
		if err := uitest.CheckFont(actualFaceName(h), f.weight, f.quality); err != nil {
			t.Errorf("%s font %#x: %v", offscreenDPIError(dpi, dark), h, err)
		}
	}
	for _, pair := range []struct {
		name     string
		mono, ui uintptr
	}{
		{"code", p.code, p.body},
		{"tableMono", p.tableMono, p.table},
		{"codeBold", p.codeBold, p.bodyStrong},
		{"keycap", p.keycap, p.menuSection},
		{"countNum", p.countNum, p.badge},
	} {
		if monoCJKFallback(pair.mono) != pair.ui || pair.ui == 0 {
			t.Errorf("%s %s CJK fallback=%#x want UI font %#x", offscreenDPIError(dpi, dark), pair.name, monoCJKFallback(pair.mono), pair.ui)
		}
	}
}

func offscreenCheckHitsInside(t *testing.T, d *nativeWindow, area wapi.RECT, scene string) int {
	t.Helper()
	n := 0
	for i, h := range d.hits.regions {
		r := h.rect
		if r.Right <= r.Left || r.Bottom <= r.Top || r.Left < area.Left || r.Top < area.Top ||
			r.Right > area.Right || r.Bottom > area.Bottom {
			t.Errorf("%s scene %s hit[%d] %s out of bounds: %+v area=%+v", scene, h.action.kind, i, h.label, r, area)
		}
		n++
	}
	if n == 0 {
		t.Fatalf("%s scene registered no hit regions", scene)
	}
	return n
}

func offscreenRequireTopmostHit(t *testing.T, d *nativeWindow, scene, kind string) {
	t.Helper()
	for _, h := range d.hits.regions {
		if h.action.kind != kind {
			continue
		}
		x, y := (h.rect.Left+h.rect.Right)/2, (h.rect.Top+h.rect.Bottom)/2
		top, ok := d.hits.at(x, y)
		if !ok || top.action.kind != kind {
			t.Errorf("%s scene %s hit %s at center (%d,%d) is obscured by %q", scene, kind, h.label, x, y, top.action.kind)
		}
		return
	}
	t.Fatalf("%s scene missing hit %q", scene, kind)
}

func offscreenRequireHits(t *testing.T, d *nativeWindow, scene string, kinds ...string) {
	t.Helper()
	have := map[string]int{}
	for _, h := range d.hits.regions {
		have[h.action.kind]++
	}
	for _, kind := range kinds {
		if have[kind] == 0 {
			t.Errorf("%s scene missing hit %q (have %v)", scene, kind, have)
		}
	}
}

func offscreenRectInside(r, outer wapi.RECT) bool {
	return r.Right > r.Left && r.Bottom > r.Top &&
		r.Left >= outer.Left && r.Top >= outer.Top && r.Right <= outer.Right && r.Bottom <= outer.Bottom
}

func offscreenRectIntersects(a, b wapi.RECT) bool {
	return min(a.Right, b.Right) > max(a.Left, b.Left) && min(a.Bottom, b.Bottom) > max(a.Top, b.Top)
}

func offscreenOpenNetworkModal(t *testing.T, d *nativeWindow) {
	t.Helper()
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.app.api.proxyURL = "http://127.0.0.1:7890"
	d.app.api.noFollowRedirects = true
	d.app.api.clientCertPath = `C:\certs\client.crt`
	d.app.api.clientKeyPath = `C:\certs\client.key`
	d.app.api.clientKeyPassRef = "cred://api/keypass"
	d.openAPINetworkModal()
	if !d.modal.open || d.modal.kind != modalAPINetwork || d.modal.networkUI == nil {
		t.Fatalf("%s open APINetwork modal failed", offscreenDPIError(d.dpi, d.app.theme.dark))
	}
}

func offscreenPaintAPINetworkModal(t *testing.T, d *nativeWindow) {
	t.Helper()
	snapshotOwnedModal(t, d)
	shot := d.modal.winuiWin.Snapshot()
	if shot == nil {
		t.Fatalf("%s API network modal snapshot missing", offscreenDPIError(d.dpi, d.app.theme.dark))
	}
	w, h := int32(shot.Bounds().Dx()), int32(shot.Bounds().Dy())
	if w <= 0 || h <= 0 {
		t.Fatalf("API network modal empty size %dx%d", w, h)
	}
	r := box(0, 0, w, h)
	st := d.modal.networkUI
	if st == nil {
		t.Fatal("API network modal state missing")
	}
	for name, rr := range map[string]wapi.RECT{
		"save": toWapiRect(st.saveRect), "cancel": toWapiRect(st.cancelRect),
		"seg": toWapiRect(st.seg), "hint": toWapiRect(st.hint),
		"proxyShell": toWapiRect(st.proxyShell),
		"directCard": toWapiRect(st.directCard), "sshCard": toWapiRect(st.sshCard),
		"noFollow":  toWapiRect(st.noFollowRect),
		"certShell": toWapiRect(st.certShell), "keyShell": toWapiRect(st.keyShell), "passShell": toWapiRect(st.passShell),
	} {
		if rr != (wapi.RECT{}) && !offscreenRectInside(rr, r) {
			t.Errorf("API network layout %s out of modal: %+v modal=%+v", name, rr, r)
		}
	}
	if !offscreenRectInside(toWapiRect(st.saveRect), r) || !offscreenRectInside(toWapiRect(st.cancelRect), r) ||
		offscreenRectIntersects(toWapiRect(st.saveRect), toWapiRect(st.cancelRect)) {
		t.Fatalf("API network footer buttons overlap/out: save=%+v cancel=%+v modal=%+v", st.saveRect, st.cancelRect, r)
	}
	body := toWapiRect(st.body)
	if !offscreenRectInside(body, r) || body.Bottom <= body.Top {
		t.Fatalf("API network body viewport invalid: %+v", st.body)
	}
	if !offscreenRectInside(toWapiRect(st.seg), body) || !offscreenRectInside(toWapiRect(st.hint), body) {
		t.Fatalf("API network top controls cross viewport: seg=%+v hint=%+v view=%+v", st.seg, st.hint, st.body)
	}
}

func offscreenPaintAPIEnvBulkModal(t *testing.T, d *nativeWindow) {
	t.Helper()
	if !d.openAPIEnvBulkEditor() || d.modal.kind != modalAPIEnvBulk || d.modal.apiEnvBulk == nil {
		t.Fatalf("%s open APIEnvBulk modal failed", offscreenDPIError(d.dpi, d.app.theme.dark))
	}
	snapshotOwnedModal(t, d)
	img := d.modal.winuiWin.Snapshot()
	if img == nil {
		t.Fatalf("%s API env bulk snapshot missing", offscreenDPIError(d.dpi, d.app.theme.dark))
	}
	st := d.modal.apiEnvBulk
	if st == nil || !st.ready || !wapi.IsWindowVisible(ownedModalEdit(t, d)) {
		t.Fatalf("%s API env bulk host view not drawn", offscreenDPIError(d.dpi, d.app.theme.dark))
	}
	r := box(0, 0, int32(img.Bounds().Dx()), int32(img.Bounds().Dy()))
	editR, cancelR, saveR := toWapiRect(st.editR), toWapiRect(st.cancelR), toWapiRect(st.saveR)
	if !offscreenRectInside(editR, r) || !offscreenRectInside(cancelR, r) || !offscreenRectInside(saveR, r) {
		t.Fatalf("API env bulk layout out of modal: edit=%+v cancel=%+v save=%+v modal=%+v", editR, cancelR, saveR, r)
	}
	if offscreenRectIntersects(editR, cancelR) || offscreenRectIntersects(editR, saveR) || offscreenRectIntersects(cancelR, saveR) {
		t.Fatalf("API env bulk controls overlap: edit=%+v cancel=%+v save=%+v", editR, cancelR, saveR)
	}
}

func offscreenPaintSQL(t *testing.T, d *nativeWindow) {
	t.Helper()
	d.app.module = moduleSQL
	d.app.sessions = mockSessions()
	d.app.active = 0
	s := d.app.currentSession()
	s.text = "SELECT 订单编号, 客户名称 FROM 订单表 WHERE 状态 = '待处理'; SELECT id FROM orders;"
	d.find = findState{open: true, query: "订单"}
	d.find.matches = findMatches(s.text, d.find.query)
	if len(d.find.matches) < 2 {
		t.Fatalf("SQL find fixture matches=%d", len(d.find.matches))
	}
	w := d.px(1280)
	area := box(0, 0, w, d.px(800))
	d.layout = d.computeLayout(area)
	buf, _, ok := newIconBitmap(0, w)
	if !ok {
		t.Fatalf("allocate SQL surface %d", w)
	}
	defer buf.release()
	d.hits.reset()
	d.paintSQL(buf.dc, d.layout)
	offscreenCheckHitsInside(t, d, area, "sql")
	offscreenRequireHits(t, d, "sql", "run", "format", "find-open", "sql-find-input", "sql-find-prev", "sql-find-next", "sql-find-case", "sql-find-close")
	for _, kind := range []string{"sql-find-input", "sql-find-prev", "sql-find-next", "sql-find-close"} {
		offscreenRequireTopmostHit(t, d, "sql", kind)
	}
}

func offscreenPaintSFTP(t *testing.T, d *nativeWindow) {
	t.Helper()
	s := d.app.ssh.activeSession()
	if s == nil {
		t.Fatal("sftp fixture: no active session")
	}
	s.sftpEntries = []sftpEntry{{name: "日志", isDir: true}, {name: "很长的中文文件名-订单导出.log", size: 1 << 20}, {name: "readme.txt", size: 128}}
	d.app.ssh.sftpW = 240
	area := v5WorkArea(d.px(1280), d.px(640))
	d.layout.workArea = area
	buf, _, ok := newIconBitmap(0, d.px(1280))
	if !ok {
		t.Fatalf("allocate SFTP surface %d", d.px(1280))
	}
	defer buf.release()
	d.hits.reset()
	d.paintSSH(buf.dc, area)
	offscreenCheckHitsInside(t, d, area, "sftp")
	offscreenRequireHits(t, d, "sftp", "sftp-upload", "sftp-hidden", "sftp-path")
	for _, kind := range []string{"sftp-upload", "sftp-hidden", "sftp-path"} {
		offscreenRequireTopmostHit(t, d, "sftp", kind)
	}
}

func offscreenTracerWindow(t *testing.T, dpi int32, dark bool) *nativeWindow {
	t.Helper()
	d := tracerTestWindow(t)
	d.dpi = dpi
	d.app.theme = newTheme(dark)
	old := d.painter
	d.painter = newNativePainter(dpi, d.app.theme)
	old.release()
	return d
}

func offscreenPaintTracer(t *testing.T, d *nativeWindow) {
	t.Helper()
	d.app.module = moduleTrace
	d.app.tracer = newTracerState()
	d.app.tracer.enabled = true
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	for i := 0; i < 16; i++ {
		ev := msEvent(int64(i+1), float64(100+i*50), fmt.Sprintf("SELECT 订单编号, 客户名称 FROM 订单表 WHERE id = %d AND 状态 = '待处理'", i+1))
		ev.SQLID = fmt.Sprintf("sql-%d", i+1)
		sess.ring.Append(ev)
	}
	d.app.tracer.detailTab = 0
	area := box(0, 0, d.px(1280), d.px(800))
	buf, _, ok := newIconBitmap(0, area.Right)
	if !ok {
		t.Fatalf("allocate tracer surface %d", area.Right)
	}
	defer buf.release()
	d.hits.reset()
	d.paintTracer(buf.dc, area)
	offscreenCheckHitsInside(t, d, area, "tracer")
	offscreenRequireHits(t, d, "tracer", "tracer-sort", "tracer-row")
	for _, kind := range []string{"tracer-sort", "tracer-row"} {
		offscreenRequireTopmostHit(t, d, "tracer", kind)
	}
	evs := d.tracerView().events
	if len(evs) == 0 {
		t.Fatal("tracer view has no events")
	}
	// 单独把详情区也绘制一遍，覆盖四个详情页签的常见分支。
	detail := box(0, 0, d.px(1000), d.px(420))
	for tab := 0; tab < 4; tab++ {
		d.app.tracer.detailTab = tab
		d.hits.reset()
		d.paintTracerDetails(buf.dc, detail, evs)
		if tab == 0 && len(d.hits.regions) == 0 {
			t.Fatal("tracer SQL detail registered no hit regions")
		}
	}
}

func testUIGateOffscreenDPI(t *testing.T) {
	t.Helper()
	for _, tc := range offscreenDPICases {
		t.Run(offscreenDPIError(tc.dpi, tc.dark), func(t *testing.T) {
			// SQL 工具栏 + 查找条
			d := uiGateWindow(tc.dpi, tc.dark)
			defer p17ReleaseWindowGDI(d)
			offscreenCheckFonts(t, tc.dpi, tc.dark, d.painter)
			offscreenPaintSQL(t, d)

			// SFTP 抽屉
			sd := sftpDrawerWindow(tc.dpi, tc.dark)
			defer p17ReleaseWindowGDI(sd)
			offscreenCheckFonts(t, tc.dpi, tc.dark, sd.painter)
			offscreenPaintSFTP(t, sd)

			// API 网络设置弹窗
			md := uiGateWindow(tc.dpi, tc.dark)
			md.hwnd = v22CreateParent(t)
			defer p17ReleaseWindowGDI(md)
			defer md.closeModal()
			md.instance = wapi.GetModuleHandleW("")
			wapi.SetWindowPos(md.hwnd, 0, 0, 0, md.px(1200), md.px(800), 0x0002|0x0004)
			offscreenOpenNetworkModal(t, md)
			offscreenPaintAPINetworkModal(t, md)
			md.closeModal()
			// API 环境变量批量编辑弹窗
			if !md.openAPIEnvBulkEditor() {
				t.Fatal("openAPIEnvBulkEditor returned false")
			}
			if md.modal.kind != modalAPIEnvBulk {
				t.Fatalf("env bulk modal kind=%v", md.modal.kind)
			}
			// open already; this path reuses modal state; paint must not panic.
			offscreenPaintAPIEnvBulkModalFromOpen(t, md)
			md.closeModal()

			// 追踪表格 + 详情（四页签）
			td := offscreenTracerWindow(t, tc.dpi, tc.dark)
			offscreenCheckFonts(t, tc.dpi, tc.dark, td.painter)
			offscreenPaintTracer(t, td)
			td.painter.release()
		})
	}
}

// offscreenPaintAPIEnvBulkModalFromOpen paints a modal already opened by the
// caller (the matrix path opens it directly so it can assert the kind first).
func offscreenPaintAPIEnvBulkModalFromOpen(t *testing.T, d *nativeWindow) {
	t.Helper()
	if d.modal.apiEnvBulk == nil || !d.modal.open {
		t.Fatal("APIEnvBulk modal not open")
	}
	snapshotOwnedModal(t, d)
	img := d.modal.winuiWin.Snapshot()
	if img == nil {
		t.Fatal("APIEnvBulk snapshot missing")
	}
	st := d.modal.apiEnvBulk
	if !st.ready || !wapi.IsWindowVisible(ownedModalEdit(t, d)) {
		t.Fatal("APIEnvBulk host edit not mounted")
	}
	r := box(0, 0, int32(img.Bounds().Dx()), int32(img.Bounds().Dy()))
	editR, cancelR, saveR := toWapiRect(st.editR), toWapiRect(st.cancelR), toWapiRect(st.saveR)
	if !offscreenRectInside(editR, r) || !offscreenRectInside(cancelR, r) || !offscreenRectInside(saveR, r) {
		t.Fatalf("API env bulk layout out of modal: edit=%+v cancel=%+v save=%+v modal=%+v", editR, cancelR, saveR, r)
	}
	if offscreenRectIntersects(editR, cancelR) || offscreenRectIntersects(editR, saveR) || offscreenRectIntersects(cancelR, saveR) {
		t.Fatalf("API env bulk controls overlap: edit=%+v cancel=%+v save=%+v", editR, cancelR, saveR)
	}
}

func toWapiRect(r gfx.Rect) wapi.RECT {
	return wapi.RECT{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom}
}

func testUIGateOffscreenHandleConvergence(t *testing.T) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	// Give the modal enough work area so the DPI-scaled dialog is not clipped
	// into per-edit window-region churn (the 600x400 test parent is too small
	// at 144/192 DPI to represent a real desktop).
	wapi.SetWindowPos(parent, 0, 0, 0, 2400, 1600, 0x0002|0x0004)
	defer p17ReleaseWindowGDI(d)

	cycle := func() {
		for _, tc := range offscreenDPICases {
			d.dpi = tc.dpi
			d.app.theme = newTheme(tc.dark)
			d.painter.release()
			d.painter = newNativePainter(tc.dpi, d.app.theme)
			d.app.sessions = mockSessions()
			d.app.active = 0
			d.app.module = moduleSQL
			d.find = findState{open: true, query: "订单"}
			d.find.matches = findMatches(d.app.currentSession().text, d.find.query)
			area := box(0, 0, d.px(1280), d.px(800))
			d.layout = d.computeLayout(area)
			buf, _, ok := newIconBitmap(0, area.Right)
			if !ok {
				t.Fatalf("handle cycle: no %d DIB", area.Right)
			}
			d.hits.reset()
			d.paintSQL(buf.dc, d.layout)
			buf.release()
			d.find.open = false
			// API 网络弹窗 + 批量编辑弹窗：开→画→关。
			d.app.api = newAPIState()
			d.openAPINetworkModal()
			if d.modal.open {
				d.closeModal()
			}
			d.app.api = newAPIState()
			if d.openAPIEnvBulkEditor() {
				d.closeModal()
			}
		}
		pumpMessages()
	}
	// Warm up several rounds: Windows allocates a small per-window-class pool
	// on the first modal open/close and releases it to a steady state only
	// after a few cycles. Only the post-warm-up growth is a handle leak.
	for i := 0; i < 8; i++ {
		cycle()
	}
	runtime.GC()
	beforeG, beforeU := gdiHandleCount(), userHandleCount()
	t.Logf("offscreen handle baseline after warmup: GDI=%d USER=%d", beforeG, beforeU)
	if beforeG == 0 || beforeU == 0 {
		t.Fatal("GetGuiResources could not read counts")
	}
	for i := 0; i < 3; i++ {
		cycle()
		t.Logf("offscreen handle cycle %d: GDI=%d USER=%d", i, gdiHandleCount(), userHandleCount())
	}
	runtime.GC()
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("offscreen handle convergence: GDI %d->%d delta=%d; USER %d->%d delta=%d", beforeG, afterG, afterG-beforeG, beforeU, afterU, afterU-beforeU)
	if afterG > beforeG {
		t.Fatalf("GDI handles grew after cycles: %d -> %d", beforeG, afterG)
	}
	// GetGuiResources(GR_USEROBJECTS) includes window-manager cache entries and
	// can wobble by a couple of objects around the steady state. GDI is held
	// strict (the repo gate requires <=0 net growth); USER allows a 2-object
	// measurement-noise band, while any linear leak (we measured ~20/round
	// before adding the warmup) fails.
	if afterU > beforeU+2 {
		t.Fatalf("USER handles grew after cycles: %d -> %d", beforeU, afterU)
	}
}
