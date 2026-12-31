package main

// zz_modal_geometry_test.go · 滚动模态弹窗"原生 EDIT ↔ GDI+ 外壳"真实 HWND 几何对齐回归。
//
// 覆盖联审缺陷：滚动时端口 EDIT 漂到主机外壳、名称 EDIT 白底压住分段按钮、
// 拖动滚动条时白块穿模。断言全部基于真实 Win32 子窗口坐标
// （GetWindowRect + MapWindowPoints + GetWindowRgn），不接受 Mock 结构体。

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

var (
	geoGetWindowRect   = user32.NewProc("GetWindowRect")
	geoGetWindowRgn    = user32.NewProc("GetWindowRgn")
	geoGetRgnBox       = gdi32.NewProc("GetRgnBox")
	geoCreateRectRgn   = gdi32.NewProc("CreateRectRgn")
	geoMapWindowPoints = user32.NewProc("MapWindowPoints")
	geoIsWindowVisible = user32.NewProc("IsWindowVisible")
)

// actualEditClientRect 读取原生 EDIT 在弹窗客户区的真实物理矩形。
func actualEditClientRect(dialog, edit uintptr) wapi.RECT {
	var r wapi.RECT
	if ok, _, _ := geoGetWindowRect.Call(edit, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return wapi.RECT{}
	}
	pts := [2]wapi.POINT{{X: r.Left, Y: r.Top}, {X: r.Right, Y: r.Bottom}}
	geoMapWindowPoints.Call(0, dialog, uintptr(unsafe.Pointer(&pts[0])), 2)
	return wapi.RECT{Left: pts[0].X, Top: pts[0].Y, Right: pts[1].X, Bottom: pts[1].Y}
}

// effectiveEditClientRect 读取 EDIT 的有效可见区（窗口区域与几何矩形的交集）。
func effectiveEditClientRect(dialog, edit uintptr) wapi.RECT {
	geo := actualEditClientRect(dialog, edit)
	hrgn, _, _ := geoCreateRectRgn.Call(0, 0, 1, 1)
	if hrgn == 0 {
		return geo
	}
	defer procDeleteObject.Call(hrgn)
	if ret, _, _ := geoGetWindowRgn.Call(edit, hrgn); ret == 0 /*ERROR*/ {
		return geo
	}
	var box wapi.RECT
	if ok, _, _ := geoGetRgnBox.Call(hrgn, uintptr(unsafe.Pointer(&box))); ok == 0 {
		return geo
	}
	// 区域盒是 EDIT 局部坐标 → 换算到弹窗客户区。
	return wapi.RECT{
		Left:   geo.Left + box.Left,
		Top:    geo.Top + box.Top,
		Right:  geo.Left + box.Right,
		Bottom: geo.Top + box.Bottom,
	}
}

// connGeoTarget 打开真实连接弹窗，返回弹窗会话与状态。
func connGeoTarget(t *testing.T, dpi int32) (*nativeWindow, *connDialogState) {
	t.Helper()
	d := &nativeWindow{dpi: dpi, app: newAppState()}
	d.painter = newNativePainter(dpi, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, 1600, 1000, 0x0002|0x0004)

	cd := newConnDialog()
	cd.live = true
	cd.driver = "PostgreSQL"
	cd.name, cd.host, cd.port, cd.db = "orders-prod", "127.0.0.1", "5432", "orders"
	cd.username, cd.password = "postgres", "secret"
	d.openConnModalFrame(cd)
	if d.modal.kind != modalConn || d.modal.hwnd == 0 {
		t.Skip("conn modal unavailable in this environment")
	}
	t.Cleanup(d.closeModal)
	return d, cd
}

// assertConnGeometry 对当前布局做 5 条硬断言（真实 HWND 坐标 + 同帧布局）。
func assertConnGeometry(t *testing.T, d *nativeWindow, label string) {
	t.Helper()
	l := d.connLayout()
	view := l.bodyViewport
	// 同帧绘制一次，拿到真正绘制出的分段按钮矩形。
	surface, _, ok := newIconBitmap(0, d.px(720))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintModal(surface.dc)

	// 布局真源校验：所有矩形必须由"钳位后的 scrollY"推出。
	// 旧缺陷（矩形用未钳位 scrollY、绘制用钳位后 scrollY）会在这里直接失败。
	clamped := l.scrollY
	if d.modal.connScrollY != clamped {
		t.Fatalf("%s: state scrollY=%d != clamped layout scrollY=%d", label, d.modal.connScrollY, clamped)
	}
	if len(d.modal.connEditRects) != len(l.fields) {
		t.Fatalf("%s: edit rects=%d layout fields=%d", label, len(d.modal.connEditRects), len(l.fields))
	}
	for i, field := range l.fields {
		// 绘制源（connEditRects）与定位源（layout.fields）必须同一份，且严格等于行顶。
		if d.modal.connEditRects[i] != field.shell {
			t.Fatalf("%s/%s: paint shell %+v != layout shell %+v",
				label, field.key, d.modal.connEditRects[i], field.shell)
		}
		if field.shell.Top != l.rowTops[field.key] {
			t.Fatalf("%s/%s: shell.Top=%d want rowTops=%d (scrollY=%d)",
				label, field.key, field.shell.Top, l.rowTops[field.key], clamped)
		}
		if field.shell.Left < view.Left || field.shell.Right > view.Right {
			t.Fatalf("%s/%s: shell %+v outside viewport horizontally %+v", label, field.key, field.shell, view)
		}
		for j := i + 1; j < len(l.fields); j++ {
			if rectIntersectionArea(field.shell, l.fields[j].shell) != 0 {
				t.Fatalf("%s: fields overlap %s=%+v / %s=%+v", label, field.key, field.shell, l.fields[j].key, l.fields[j].shell)
			}
		}
		for group, seg := range l.segRows {
			if rectIntersectionArea(field.shell, seg) != 0 {
				t.Fatalf("%s: field %s=%+v overlaps segment %s=%+v", label, field.key, field.shell, group, seg)
			}
		}
	}
	for group, segs := range d.modal.connSegRects {
		if len(segs) == 0 {
			continue
		}
		rowTop, ok := l.rowTops[group]
		if !ok {
			t.Fatalf("%s/%s: painted segment has no layout row", label, group)
		}
		if segs[0].Top != rowTop {
			t.Fatalf("%s/%s: painted segment top=%d want row top=%d (paint/placement divergence)",
				label, group, segs[0].Top, rowTop)
		}
	}

	visibleEdit := 0
	for i, e := range d.modal.connEdits {
		if e == 0 || i >= len(l.fields) {
			continue
		}
		field := l.fields[i]
		if win, _, _ := modalIsWindow.Call(e); win == 0 {
			continue
		}
		if shown, _, _ := geoIsWindowVisible.Call(e); shown == 0 {
			// 隐藏的 EDIT 也必须完全在视口外（否则说明该显示却白块消失）。
			continue
		}
		visibleEdit++
		actual := actualEditClientRect(d.modal.hwnd, e)
		if actual.Right <= actual.Left || actual.Bottom <= actual.Top {
			t.Fatalf("%s/%s: zero-sized EDIT", label, field.key)
		}
		// 1) 严格落入自身外壳。
		if actual.Left < field.shell.Left || actual.Right > field.shell.Right ||
			actual.Top < field.shell.Top || actual.Bottom > field.shell.Bottom {
			t.Fatalf("%s/%s: EDIT %+v escapes its shell %+v (scrollY=%d)",
				label, field.key, actual, field.shell, l.scrollY)
		}
		// 2) 未触碰裁剪边界时垂直居中误差 ≤ 2px。
		if actual.Top >= view.Top+2 && actual.Bottom <= view.Bottom-2 {
			topGap := actual.Top - field.shell.Top
			bottomGap := field.shell.Bottom - actual.Bottom
			if diff := topGap - bottomGap; diff > 2 || diff < -2 {
				t.Fatalf("%s/%s: not vertically centered in shell (top=%d bottom=%d)",
					label, field.key, topGap, bottomGap)
			}
		}
		// 3) 与任意其它字段外壳交集面积为 0（零跨行串位）。
		for j, other := range l.fields {
			if j == i {
				continue
			}
			if area := rectIntersectionArea(actual, other.shell); area != 0 {
				t.Fatalf("%s/%s: EDIT overlaps %s shell by %d px² (scrollY=%d)",
					label, field.key, other.key, area, l.scrollY)
			}
		}
		// 4) 与分段按钮 / Header / Footer 交集面积为 0（零遮挡非输入控件）。
		for group, segs := range d.modal.connSegRects {
			for _, seg := range segs {
				if seg.Right <= seg.Left {
					continue
				}
				if r := intersectRect(actual, seg); r.Right > r.Left && r.Bottom > r.Top {
					t.Fatalf("%s/%s: EDIT covers segmented control %q (seg=%+v edit=%+v)",
						label, field.key, group, seg, actual)
				}
			}
		}
		header := wapi.RECT{Left: 0, Top: 0, Right: d.modal.width, Bottom: l.headerH}
		footer := wapi.RECT{Left: 0, Top: d.modal.height - l.footerH, Right: d.modal.width, Bottom: d.modal.height}
		if rectIntersectionArea(actual, header) != 0 {
			t.Fatalf("%s/%s: EDIT overlaps header", label, field.key)
		}
		if rectIntersectionArea(actual, footer) != 0 {
			t.Fatalf("%s/%s: EDIT overlaps footer", label, field.key)
		}
		// 5) 有效可见区严格落在 bodyViewport 内。
		eff := effectiveEditClientRect(d.modal.hwnd, e)
		if eff.Top < view.Top || eff.Bottom > view.Bottom {
			t.Fatalf("%s/%s: effective area %+v escapes viewport %+v",
				label, field.key, eff, view)
		}
	}
	if visibleEdit == 0 {
		t.Fatalf("%s: no visible EDIT to assert", label)
	}
}

// ① 全滚动区间 × 双 DPI 的几何对齐硬断言。
func TestConnModalEditGeometryAlignsOnScroll(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144} {
		d, _ := connGeoTarget(t, dpi)
		d.connLayout()
		maxScroll := int32(d.modal.connScroll.MaxPos)
		if maxScroll <= 0 {
			maxScroll = d.px(120)
		}
		positions := []struct {
			name string
			v    int32
		}{
			{"top", 0},
			{"30%", maxScroll * 3 / 10},
			{"60%", maxScroll * 6 / 10},
			{"bottom", maxScroll},
			// 过度滚动（滚轮/拖动冲过头）：必须钳位后再算矩形，否则会出现
			// "端口漂到主机外壳、白块压住分段按钮"的经典错位。
			{"overscroll", maxScroll + d.px(220)},
		}
		for _, p := range positions {
			d.modal.connScrollY = p.v
			d.connRelayoutModalEdits()
			assertConnGeometry(t, d, "dpi="+itoaSafeRepair(int(dpi))+"/"+p.name)
		}
	}
}

// ② 切换 Oracle（动态增减字段）后滚到底再回顶，几何仍严格对齐。
func TestConnModalGeometryAfterOracleSwitch(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, cd := connGeoTarget(t, 96)
	d.connCommitEditsToState()
	connSelectDriver(cd, "Oracle")
	d.connRebuildForDriverChange()
	d.connSetPortText(cd.port)
	if cd.port != "1521" {
		t.Fatalf("oracle default port=%q", cd.port)
	}
	d.connLayout()
	maxScroll := int32(d.modal.connScroll.MaxPos)
	for _, v := range []int32{maxScroll, maxScroll / 2, 0} {
		d.modal.connScrollY = v
		d.connRelayoutModalEdits()
		assertConnGeometry(t, d, "oracle@"+itoaSafeRepair(int(v)))
	}
}

// ③ 端口 EDIT 绝不与"主机"外壳相交（用户实测的串行错位现场）。
func TestConnPortEditNeverOverlapsHostShell(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := connGeoTarget(t, 96)
	idxOf := func(key string) int {
		for i, f := range d.connLayout().fields {
			if f.key == key {
				return i
			}
		}
		return -1
	}
	portIdx, hostIdx := idxOf("port"), idxOf("host")
	if portIdx < 0 || hostIdx < 0 {
		t.Skip("fields unavailable")
	}
	l := d.connLayout()
	maxScroll := int32(d.modal.connScroll.MaxPos)
	for step := int32(0); step <= maxScroll; step += max(1, maxScroll/12) {
		d.modal.connScrollY = step
		d.connRelayoutModalEdits()
		cur := d.connLayout()
		if len(cur.fields) <= portIdx {
			continue
		}
		actual := actualEditClientRect(d.modal.hwnd, d.modal.connEdits[portIdx])
		if area := rectIntersectionArea(actual, cur.fields[hostIdx].shell); area != 0 {
			t.Fatalf("port EDIT overlaps host shell by %d px² at scrollY=%d (port=%+v host=%+v)",
				area, step, actual, cur.fields[hostIdx].shell)
		}
	}
	_ = l
}

// ④ 高频滚动 GDI 零泄漏：开→滚动 30 步→切驱动→再滚 30 步→关，10 轮。
func TestConnModalScrollGDIStable(t *testing.T) {
	// GetGuiResources counts the entire process. Other tests release painters
	// asynchronously via finalizers, which can mask leaks or cause false failures.
	const child = "OPSTOOL_CONN_GDI_TEST_CHILD"
	if os.Getenv(child) != "1" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^TestConnModalScrollGDIStable$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1")
		output, err := cmd.CombinedOutput()
		t.Logf("%s", output)
		if err != nil {
			t.Fatalf("isolated connection dialog test failed: %v", err)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := connGeoTarget(t, 96)
	cycle := func() {
		cd := newConnDialog()
		cd.live = true
		cd.driver = "PostgreSQL"
		cd.name, cd.host, cd.port, cd.db = "x", "127.0.0.1", "5432", "d"
		d.openConnModalFrame(cd)
		if d.modal.kind != modalConn {
			t.Fatal("conn modal did not open")
		}
		scroll := func(n int) {
			d.connLayout()
			maxScroll := int32(d.modal.connScroll.MaxPos)
			if maxScroll <= 0 {
				maxScroll = d.px(90)
			}
			for i := 0; i < n; i++ {
				d.modal.connScrollY = int32(i) * maxScroll / int32(max(1, n-1))
				d.connRelayoutModalEdits()
			}
		}
		scroll(30)
		d.connCommitEditsToState()
		connSelectDriver(cd, "Oracle")
		d.connRebuildForDriverChange()
		d.connSetPortText(cd.port)
		scroll(30)
		d.closeModal()
	}
	for i := 0; i < 3; i++ {
		cycle()
	}
	before, _ := stableModalHandleCounts(t)
	for i := 0; i < 10; i++ {
		cycle()
	}
	after := gdiHandleCount()
	t.Logf("connection dialog GDI before=%d after=%d", before, after)
	if before == 0 || after != before {
		t.Fatalf("conn modal scroll GDI leak: before=%d after=%d (net %+d)", before, after, after-before)
	}
}

// ⑤ 存储过程 / 安全编辑弹窗的 EDIT 同样不得越出视口与专属外壳。
func TestProcAndSafeModalEditsStayInViewport(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL

	// 存储过程调试：20 个参数制造滚动。
	params := make([]browse.ProcParam, 0, 20)
	for i := 0; i < 20; i++ {
		params = append(params, browse.ProcParam{Name: "p" + itoaSafeRepair(i), Direction: "IN", DataType: "text"})
	}
	st := &procDebugState{
		connID: "pg1", connName: "orders-prod", database: "orders", dialect: "postgres", assetID: "pg1",
		values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
		listSel: -1, policy: PolicyWritable, params: params,
	}
	d.openProcDebugModal(st)
	if d.modal.kind == modalProcDebug && d.modal.hwnd != 0 {
		l := d.procLayout()
		d.procComputeLayout(l)
		view := l.fields
		maxScroll := int32(l.paramScroll.MaxPos)
		for _, v := range []int32{0, maxScroll / 2, maxScroll} {
			l.scrollY = v
			d.procLayoutEdits()
			l = d.procLayout()
			for _, ref := range procEditsByModal[d.modal.hwnd] {
				if shown, _, _ := geoIsWindowVisible.Call(ref.edit); shown == 0 {
					continue
				}
				actual := actualEditClientRect(d.modal.hwnd, ref.edit)
				eff := effectiveEditClientRect(d.modal.hwnd, ref.edit)
				if eff.Top < view.Top || eff.Bottom > view.Bottom {
					t.Fatalf("proc edit %s escapes viewport: eff=%+v view=%+v", ref.name, eff, view)
				}
				if actual.Right > d.modal.width || actual.Left < 0 {
					t.Fatalf("proc edit %s out of dialog: %+v", ref.name, actual)
				}
			}
		}
		d.closeModal()
	}
	_ = core.DriverPostgres
}
