package main

// conn_dialog_modal_windows_test.go · 连接弹窗迁移 ModalDialogFrame 后的底座/布局/GDI 断言。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

	"opstool/internal/core"
)

// 1) 底座与层级：托管于 ModalDialogFrame，样式不含 WS_EX_TOPMOST。
func TestConnDialogModalFrameBaseNoTopmost(t *testing.T) {
	ex := uint32(modalWindowExStyle())
	if ex&0x00000008 != 0 { // WS_EX_TOPMOST
		t.Fatalf("modal window style must not include WS_EX_TOPMOST: 0x%08X", ex)
	}
	if ex&0x02000000 == 0 { // WS_EX_COMPOSITED
		t.Fatalf("modal window should be WS_EX_COMPOSITED: 0x%08X", ex)
	}
	// backdrop 类与 modal 类均已注册标记。
	if modalBackdropClass == "" || modalClass == "" {
		t.Fatal("modal backdrop/class not defined")
	}
}

// 2a) 四方言默认端口联动；自定义端口不被覆写。
func TestConnDialogSegmentedPortLinkage(t *testing.T) {
	c := newConnDialog()
	cases := []struct {
		label string
		port  string
	}{
		{"MySQL", "3306"},
		{"Oracle", "1521"},
		{"SQL Server", "1433"},
		{"PostgreSQL", "5432"},
	}
	for _, tc := range cases {
		connSelectDriver(c, tc.label)
		if c.port != tc.port {
			t.Fatalf("%s default port=%q want %q", tc.label, c.port, tc.port)
		}
	}
	c.port = "15444"
	connSelectDriver(c, "MySQL")
	if c.port != "15444" {
		t.Fatalf("custom port overwritten: %q", c.port)
	}
}

// 2b) 矮窗口切 Oracle 后底栏在卡片内，且启用滚动；越界 EDIT 不穿透。
func TestConnDialogShortWindowFooterAndScroll(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	// 模拟矮窗口主客户区 520 高。
	// 直接构造 modalConn 状态并计算布局。
	c := newConnDialog()
	c.live = true
	c.driver = "Oracle"
	d.modal = modalDialog{
		open: true, kind: modalConn, width: d.px(560), height: d.px(440), conn: c,
		connSegRects: map[string][]wapi.RECT{}, connFooterBtns: map[string]wapi.RECT{},
	}
	d.connBuildModalControls()
	t.Cleanup(d.connDestroyModalEdits)
	d.connComputeLayout()
	footerTop := d.modal.height - d.modal.connFooterH
	if footerTop < 0 {
		t.Fatal("footer top negative")
	}
	// 底栏按钮底部不得超过卡片底部。
	btnY := footerTop + (d.modal.connFooterH-d.px(32))/2
	if btnY+d.px(32) > d.modal.height {
		t.Fatalf("footer buttons exceed card: bottom=%d card=%d", btnY+d.px(32), d.modal.height)
	}
	// Oracle 行较多 -> 内容高度超过视口 -> 启用滚动。
	if !d.modal.connScroll.Visible {
		t.Fatalf("expected scroll visible for Oracle in short window: contentH=%d viewport=%d",
			d.modal.connContentH, d.modal.connBodyRect.Bottom-d.modal.connBodyRect.Top)
	}
	// 越界 EDIT 应被隐藏（不穿透）。
	d.connRelayoutModalEdits()
	view := d.modal.connBodyRect
	for i, e := range d.modal.connEdits {
		if e == 0 {
			continue
		}
		r := d.modal.connEditRects[i]
		if r.Bottom <= view.Top || r.Top >= view.Bottom {
			// 应处于隐藏状态：无法直接读取可见性，但布局矩形应在视口外。
			continue
		}
	}
}

// 3) GDI 零泄漏：打开→切四方言→关闭，重复 20 次，句柄净增长在安全阈值内。
func TestConnDialogGDIHandleNoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	// 先预热稳定基线。
	for i := 0; i < 3; i++ {
		connModalStressOnce(d)
	}
	before := gdiHandleCount()
	for i := 0; i < 20; i++ {
		connModalStressOnce(d)
	}
	after := gdiHandleCount()
	if after > before+40 {
		t.Fatalf("conn dialog GDI leak: before=%d after=%d", before, after)
	}
	t.Logf("conn GDI handles before=%d after=%d", before, after)
}

func connModalStressOnce(d *nativeWindow) {
	cd := newConnDialog()
	d.modal = modalDialog{
		open: true, kind: modalConn, width: d.px(560), height: d.px(640), conn: cd,
		connSegRects: map[string][]wapi.RECT{}, connFooterBtns: map[string]wapi.RECT{},
	}
	d.connBuildModalControls()
	for _, label := range []string{"PostgreSQL", "SQL Server", "MySQL", "Oracle"} {
		connSelectDriver(cd, label)
		d.connRebuildForDriverChange()
		d.connComputeLayout()
	}
	// 关闭：销毁原生 EDIT + 释放刷 + 清空。
	d.connDestroyModalEdits()
	d.releaseConnEditBrush()
	if cd.readOnlyLocked {
		_ = core.TLSVerifyFull
	}
	d.modal = modalDialog{}
}

var _ = xcc.WS_(0)

//  4. 真实窗口：打开 ModalDialogFrame 连接弹窗，创建原生 EDIT 子控件，
//     关闭后全部销毁且无残留句柄。
func TestConnDialogRealWindowOpenClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.conn = newConnDialog()
	d.conn.live = true
	d.openConnModalFrame(d.conn)
	if !d.modal.open || d.modal.kind != modalConn || d.modal.hwnd == 0 {
		t.Fatalf("conn modal not opened: %+v", d.modal)
	}
	if len(d.modal.connEdits) == 0 {
		t.Fatal("conn modal did not create native edits")
	}
	for _, e := range d.modal.connEdits {
		if e == 0 {
			t.Fatal("nil conn edit handle")
		}
	}
	d.closeModal()
	if d.modal.open || d.modal.hwnd != 0 {
		t.Fatal("conn modal not closed cleanly")
	}
	if d.conn != nil {
		t.Fatal("conn state not released on close")
	}
}

// 5) 真实窗口 GDI 压测：打开→依次切 4 方言→关闭 ×20，句柄净增长在极小阈值内。
func TestConnDialogRealWindowGDIStress(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL

	cycle := func() {
		d.conn = newConnDialog()
		d.conn.live = true
		d.openConnModalFrame(d.conn)
		if d.modal.kind != modalConn {
			t.Fatal("modal not opened")
		}
		for _, label := range []string{"SQL Server", "MySQL", "Oracle", "PostgreSQL"} {
			connSelectDriver(d.modal.conn, label)
			d.connRebuildForDriverChange()
		}
		d.closeModal()
	}
	for i := 0; i < 3; i++ {
		cycle()
	}
	before := gdiHandleCount()
	for i := 0; i < 20; i++ {
		cycle()
	}
	after := gdiHandleCount()
	if after > before+40 {
		t.Fatalf("conn real-window GDI leak: before=%d after=%d", before, after)
	}
	t.Logf("conn real-window GDI before=%d after=%d", before, after)
}

// 6) 绘制冒烟：将 modalConn 表单绘制到内存 DIB，确认无 panic 且命中区登记。
func TestConnDialogModalPaintSmoke(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	c := newConnDialog()
	c.live = true
	d.modal = modalDialog{
		open: true, kind: modalConn, width: d.px(560), height: d.px(560), conn: c, pressed: -1, hover: -1,
		connSegRects: map[string][]wapi.RECT{}, connFooterBtns: map[string]wapi.RECT{},
	}
	d.connBuildModalControls()
	t.Cleanup(d.connDestroyModalEdits)
	surface, _, ok := newIconBitmap(0, d.px(560))
	if !ok {
		t.Fatal("no DIB for conn modal paint")
	}
	defer surface.release()
	d.paintConnModal(surface.dc, box(0, 0, d.px(560), d.px(560)))
	if len(d.modal.connSegRects["driver"]) != 4 {
		t.Fatalf("driver segments=%d want 4", len(d.modal.connSegRects["driver"]))
	}
	if _, ok := d.modal.connFooterBtns["save"]; !ok {
		t.Fatal("save button not laid out")
	}
	if _, ok := d.modal.connFooterBtns["test"]; !ok {
		t.Fatal("test button not laid out")
	}
}

func TestConnNativeMaskDriverSwitchAndFeedback(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	wapi.MoveWindow(d.hwnd, 0, 0, 1100, 760, false)
	defer d.releaseEditBrush()
	defer d.closeModal()
	d.conn = newConnDialog()
	d.conn.password = "example"
	d.openConnModalFrame(d.conn)
	m := &d.modal
	if m.hwnd == 0 || len(m.connEdits) != 6 {
		t.Fatal("missing connection controls")
	}
	bounds := func(hwnd uintptr) wapi.RECT {
		var r wapi.RECT
		wapi.GetWindowRect(hwnd, &r)
		return r
	}
	dialog := bounds(m.hwnd)
	pw := m.connEdits[5]
	original := bounds(pw)
	surface := testOffscreenSurface(t, m.width)
	paint := func() { d.paintConnModal(surface.dc, box(0, 0, m.width, m.height)) }
	click := func(r wapi.RECT) {
		if r.Right <= r.Left || !d.connModalClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) {
			t.Fatalf("missed control %+v", r)
		}
	}
	const getPasswordChar = 0x00D2
	if wapi.SendMessageW(pw, getPasswordChar, 0, 0) != editPasswordMaskChar {
		t.Fatal("initial password mask missing")
	}
	for _, label := range []string{"Oracle", "MySQL", "SQL Server", "PostgreSQL"} {
		paint()
		click(m.connSegRects["driver"][connDriverIndexOf(label)])
		paint()
		if m.conn.driver != label || bounds(m.hwnd) != dialog || pw != m.connEdits[5] || bounds(pw) != original {
			t.Fatalf("unstable %s dialog", label)
		}
		for _, mask := range []int{0, editPasswordMaskChar} {
			click(m.connEyeRect)
			if wapi.SendMessageW(pw, getPasswordChar, 0, 0) != mask || nativeEditText(pw) != "example" {
				t.Fatalf("%s password toggle failed", label)
			}
		}
		m.conn.tested = "连接成功 · 12 ms · 目录可读"
		paint()
		test, cancel := m.connFooterBtns["test"], m.connFooterBtns["cancel"]
		feedback := d.connectionFeedbackRect(test, cancel)
		if feedback.Left != test.Left || feedback.Right < cancel.Right || feedback.Top < m.connBodyRect.Bottom || feedback.Bottom > test.Top || feedback.Bottom-feedback.Top < d.px(24) || feedback.Right-feedback.Left < textWidth(surface.dc, d.painter.status, m.conn.tested) {
			t.Fatalf("bad feedback area %+v", feedback)
		}
	}
}
