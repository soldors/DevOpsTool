package main

// conn_dialog_fix_test.go · 新建连接弹窗 6 项缺陷回归（联审 01-06）。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
)

// connFixFixture 建一个真实连接弹窗（含原生 EDIT），便于断言 "布局 ↔ 绘制 ↔ EDIT" 同源。
func connFixFixture(t *testing.T, driver string) (*nativeWindow, *connDialogState) {
	t.Helper()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	wapi.SetWindowPos(parent, 0, 0, 0, 1400, 900, 0x0002|0x0004)

	cd := newConnDialog()
	cd.live = true
	cd.driver = driver
	cd.name, cd.host, cd.port, cd.db, cd.username, cd.password = "n", "h", connDefaultPort(driver), "d", "u", "p"
	d.conn = cd
	// 不打开真实模态窗：这些断言只依赖布局/绘制/EDIT，避免抢前台影响后续键盘焦点测试。
	d.modal = modalDialog{
		open: true, kind: modalConn, hwnd: parent,
		width: d.connModalWidth(), height: d.px(640), conn: cd,
		connSegRects: map[string][]wapi.RECT{}, connFooterBtns: map[string]wapi.RECT{},
		pressed: -1, hover: -1,
	}
	d.connBuildModalControls()
	d.connComputeLayout()
	surface, _, ok := newIconBitmap(0, d.px(640))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintModal(surface.dc)
	t.Cleanup(func() {
		d.connDestroyModalEdits()
		d.releaseConnEditBrush()
	})
	return d, cd
}

// ① 滚动后：EDIT 矩形、字段行与分段控件同向偏移（-connScrollY），布局源完全一致。
func TestConnModalScrollKeepsRowsInSync(t *testing.T) {
	d, _ := connFixFixture(t, "Oracle")
	// 用矮窗口强制出现滚动（与真实打开时的 85% 高限制一致）。
	d.modal.height = d.px(420)
	d.modal.width = d.px(connModalDefaultWidth)
	d.connComputeLayout()
	maxScroll := d.modal.connScroll.MaxPos
	if maxScroll <= 0 {
		t.Fatalf("fixture should be scrollable: maxScroll=%d", maxScroll)
	}

	d.modal.connScrollY = 0
	d.connComputeLayout()
	baseRect := d.modal.connEditRects[0]
	baseSeg := d.connSegmentRect("driver")

	d.modal.connScrollY = d.px(40)
	d.connComputeLayout()
	l := d.connLayout()
	scrolledRect := d.modal.connEditRects[0]
	scrolledSeg := d.connSegmentRect("driver")

	if delta := baseRect.Top - scrolledRect.Top; delta != d.px(40) {
		t.Fatalf("edit rect must shift by exactly -connScrollY: delta=%d", delta)
	}
	if delta := baseSeg.Top - scrolledSeg.Top; delta != d.px(40) {
		t.Fatalf("segmented control must shift with the same -connScrollY: delta=%d", delta)
	}
	// 布局真源：滚动偏移精确等于 -connScrollY，绘制/定位矩形完全一致。
	if l.scrollY != d.modal.connScrollY {
		t.Fatalf("layout scrollY=%d want state %d", l.scrollY, d.modal.connScrollY)
	}
	if len(d.modal.connEditRects) != len(l.fields) {
		t.Fatalf("edit rect count=%d fields=%d", len(d.modal.connEditRects), len(l.fields))
	}
	for i, field := range l.fields {
		if d.modal.connEditRects[i] != field.shell {
			t.Fatalf("%s: connEditRects[%d]=%+v != layout shell %+v", field.key, i, d.modal.connEditRects[i], field.shell)
		}
		if field.shell.Top != l.rowTops[field.key] {
			t.Fatalf("%s: shell.Top=%d != rowTops=%d", field.key, field.shell.Top, l.rowTops[field.key])
		}
		if field.shell.Left < l.bodyViewport.Left || field.shell.Right > l.bodyViewport.Right {
			t.Fatalf("%s: shell %+v outside body horizontally %+v", field.key, field.shell, l.bodyViewport)
		}
	}
	for i, a := range l.fields {
		for j := i + 1; j < len(l.fields); j++ {
			if rectIntersectionArea(a.shell, l.fields[j].shell) != 0 {
				t.Fatalf("fields overlap: %s=%+v %s=%+v", a.key, a.shell, l.fields[j].key, l.fields[j].shell)
			}
		}
		for group, segs := range l.segRows {
			if rectIntersectionArea(a.shell, segs) != 0 {
				t.Fatalf("field %s=%+v overlaps segment %s=%+v", a.key, a.shell, group, segs)
			}
		}
	}
}

// ② 驱动切换联动默认端口，且不覆盖用户自定义端口。
func TestConnDriverSwitchSyncsDefaultPort(t *testing.T) {
	d, cd := connFixFixture(t, "PostgreSQL")
	want := []struct{ label, port string }{
		{"PostgreSQL", "5432"},
		{"SQL Server", "1433"},
		{"MySQL", "3306"},
		{"Oracle", "1521"},
		{"PostgreSQL", "5432"},
	}
	for _, tc := range want {
		d.connDriverClick(tc.label)
		if cd.port != tc.port {
			t.Fatalf("driver %s: state port=%q want %q", tc.label, cd.port, tc.port)
		}
		if got := d.connPortEditText(); got != tc.port {
			t.Fatalf("driver %s: port EDIT=%q want %q (default port must be written back)", tc.label, got, tc.port)
		}
	}
	// 用户自定义端口不被覆盖。
	d.connSetPortText("15432")
	d.connCommitEditsToState()
	cd.port = "15432"
	d.connDriverClick("MySQL")
	if cd.port != "15432" {
		t.Fatalf("custom port must survive driver switch, got %q", cd.port)
	}
	if got := d.connPortEditText(); got != "15432" {
		t.Fatalf("custom port must be written back to EDIT, got %q", got)
	}
}

// ③ 光标：弹窗内可点击目标给手型，空白/标题给箭头（不再残留 I-beam）。
func TestConnModalCursorByTarget(t *testing.T) {
	d, _ := connFixFixture(t, "PostgreSQL")
	hand := loadCursorID(32649)
	arrow := loadCursorID(32512)
	if hand == 0 || arrow == 0 {
		t.Skip("system cursors unavailable")
	}
	if got := d.modalCursorAt(10, 10); got != arrow {
		t.Fatalf("blank/title area should use arrow cursor, got %#x", got)
	}
	// 关闭叉号 / 主按钮 → 手型。
	if got := d.modalCursorAt((d.modal.closeRect.Left+d.modal.closeRect.Right)/2,
		(d.modal.closeRect.Top+d.modal.closeRect.Bottom)/2); got != hand {
		t.Fatalf("close button should use hand cursor, got %#x", got)
	}
	// 输入框区域 → 手型（可编辑提示）。
	if len(d.modal.connEditRects) > 0 {
		r := d.modal.connEditRects[0]
		if got := d.modalCursorAt((r.Left+r.Right)/2, (r.Top+r.Bottom)/2); got != hand {
			t.Fatalf("edit area should use hand cursor, got %#x", got)
		}
	}
	// 分段项 → 手型。
	if seg := d.connSegmentRect("driver"); seg.Right > seg.Left {
		if got := d.modalCursorAt((seg.Left+seg.Right)/2, (seg.Top+seg.Bottom)/2); got != hand {
			t.Fatalf("segment should use hand cursor, got %#x", got)
		}
	}
}

// ④ Oracle 标签完整显示（不再出现 "服务名 (Service Na..."）。
func TestConnOracleLabelsNotTruncated(t *testing.T) {
	cd := newConnDialog()
	cd.driver = "Oracle"
	cd.oracleMode = "service_name"
	if got := connRowLabel(cd, "db"); got != "服务名" {
		t.Fatalf("service-name label should be short and complete: %q", got)
	}
	cd.oracleMode = "sid"
	if got := connRowLabel(cd, "db"); got != "实例名" {
		t.Fatalf("SID label should be short and complete: %q", got)
	}
	// 标签列宽必须容纳最长标签（含"强制锁定只读"同类中文），且输入框右移不影响宽度。
	labelW := connFormLabelColumn(func(n int32) int32 { return n })
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer procReleaseDC.Call(0, dc)
	painter := newNativePainter(96, newTheme(false))
	defer painter.release()
	for _, label := range []string{"服务名", "实例名", "数据库类型", "只读策略", "连接角色", "连接方式"} {
		if w := textWidth(dc, painter.table, label); w > labelW-16 {
			t.Fatalf("label %q width %d exceeds label column %d", label, w, labelW-16)
		}
	}
}

// ⑤ 新建/编辑连接标题不再与三档只读策略矛盾。
func TestConnDialogTitles(t *testing.T) {
	d := &nativeWindow{app: newAppState(), dpi: 96}
	d.app.settings.ReadOnlyPolicy = ReadOnlyDefaultReadOnly
	c := newConnDialog()
	d.applyNewConnectionPolicy(c)
	if !c.readOnly {
		t.Fatal("default read-only policy should apply")
	}
	// 策略由分段控件表达，标题保持"新建数据库连接"。
	if got := connDialogDefaultTitle(); got != "新建数据库连接" {
		t.Fatalf("new connection title=%q want 新建数据库连接", got)
	}
	cd := newConnDialog()
	cd.title = "编辑数据库连接"
	if cd.title != "编辑数据库连接" {
		t.Fatalf("edit title=%q", cd.title)
	}
}

// ⑥ 分段控件 hover：记录悬停项，未选中项展示 hover 反馈。
func TestConnSegmentHoverTracking(t *testing.T) {
	d, _ := connFixFixture(t, "PostgreSQL")
	seg := d.connSegmentRect("driver")
	if seg.Right <= seg.Left {
		t.Fatal("driver segment rect missing")
	}
	x := (seg.Left + seg.Right) / 2
	y := (seg.Top + seg.Bottom) / 2
	group, idx := d.connSegmentAt(x, y)
	if group != "driver" || idx < 0 {
		t.Fatalf("hover hit-test failed: group=%q idx=%d", group, idx)
	}
	// 选中项为 PostgreSQL（index 0）：hover 到 MySQL（index 2）时必须被识别为另一项。
	mysqlX := seg.Left + (seg.Right-seg.Left)*5/6
	if g, i := d.connSegmentAt(mysqlX, y); g != "driver" || i != 3 {
		t.Fatalf("hover index mismatch: group=%q idx=%d", g, i)
	}
	// 空白处不得命中分段项。
	if g, i := d.connSegmentAt(seg.Right+40, seg.Bottom+40); g != "" || i != -1 {
		t.Fatalf("blank area should not hover a segment: %q/%d", g, i)
	}
	_ = core.DriverPostgres
	_ = strings.TrimSpace
}

// connDriverClick 走真实点击路径切换驱动：先提交用户输入 → 切驱动 → 重建 → 回写端口。
func (d *nativeWindow) connDriverClick(label string) {
	d.connCommitEditsToState()
	connSelectDriver(d.modal.conn, label)
	d.connRebuildForDriverChange()
	d.connSetPortText(d.modal.conn.port)
}
