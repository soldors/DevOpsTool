package main

// v4 连接弹窗：光标/驱动下拉/可选默认库/抗锯齿的纯逻辑与绘制冒烟测试。

import (
	"strings"
	"syscall"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

func v4DialogWindow(t *testing.T) (*nativeWindow, *connDialogState) {
	t.Helper()
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &d.windowHover
	cd := newConnDialog()
	cd.live = true
	cd.title = "新建只读数据库连接"
	cd.tlsMode = core.TLSPrefer
	d.conn = cd
	return d, cd
}

// TestV4CaretRuneEditing 光标按 rune 编辑，中英文混排索引正确。
func TestV4CaretRuneEditing(t *testing.T) {
	text := "订单abc"
	caret := len([]rune(text))
	text, caret = connInsertRune(text, caret, 'X')
	if text != "订单abcX" || caret != 6 {
		t.Fatalf("insert=%q caret=%d", text, caret)
	}
	text, caret = connBackspace(text, 4) // 删除 'b'
	if text != "订单acX" || caret != 3 {
		t.Fatalf("backspace=%q caret=%d", text, caret)
	}
	text, caret = connDeleteAt(text, 1) // 删除 '单'
	if text != "订acX" || caret != 1 {
		t.Fatalf("delete=%q caret=%d", text, caret)
	}
	if got := connCaretPrefix("订单abc", 3); got != "订单a" {
		t.Fatalf("prefix=%q", got)
	}
	if connCaretClamp("abc", 9) != 3 || connCaretClamp("abc", -1) != 0 {
		t.Fatal("clamp failed")
	}
}

// TestV4DriverPortLinkage 切驱动联动端口：默认值跟随，用户改过则保留。
func TestV4DriverPortLinkage(t *testing.T) {
	c := newConnDialog()
	c.driver, c.port = "PostgreSQL", "5432"
	connSelectDriver(c, "SQL Server")
	if c.driver != "SQL Server" || c.port != "1433" {
		t.Fatalf("default linkage failed: %q/%q", c.driver, c.port)
	}
	if c.host != "" {
		t.Fatal("choosing a driver should leave the connection address to the user")
	}
	connSelectDriver(c, "PostgreSQL")
	if c.port != "5432" {
		t.Fatalf("port should follow default: %q", c.port)
	}
	c.port = "15432"
	connSelectDriver(c, "SQL Server")
	if c.port != "15432" {
		t.Fatalf("custom port overwritten: %q", c.port)
	}
}

func TestV4ConnDialogProductionTLSPolicy(t *testing.T) {
	d, cd := v4DialogWindow(t)
	cd.envProd, cd.tlsMode = true, core.TLSVerifyFull
	cd.id, cd.ref = "prod", "saved"
	cd.name, cd.host = "production", "database.internal"
	r := box(0, 0, d.px(520), d.px(connDialogHeight(cd)))
	dc, release := v8MemoryDC(t)
	defer release()
	d.paintConnDialog(dc, r)
	for _, h := range d.popupHits.regions {
		if h.action.kind == "conn-tls" || h.action.kind == "conn-env" {
			t.Fatalf("production connection exposes a policy-changing action: %s", h.action.kind)
		}
	}
	d.dispatchPopup(act("conn-tls", "", 0))
	saved, fields, err := cd.connectionInput()
	if err != nil || cd.tlsMode != core.TLSVerifyFull || saved.ID != "prod" || saved.Environment != core.EnvProduction ||
		saved.TLSMode != core.TLSVerifyFull || saved.CredentialRef != "saved" || !saved.ReadOnly || fields != nil {
		t.Fatalf("production connection was changed: %+v, %v", saved, err)
	}
}

func TestV4ConnDialogWindowMessages(t *testing.T) {
	hwnd := v22CreateParent(t)
	d, cd := v4DialogWindow(t)
	d.popup, d.popupKind = hwnd, "conn"
	dll := windows.NewLazySystemDLL("comctl32.dll")
	setSubclass, remove, def := dll.NewProc("SetWindowSubclass"), dll.NewProc("RemoveWindowSubclass"), dll.NewProc("DefSubclassProc")
	callback := syscall.NewCallback(func(hwnd, msg, wp, lp, _, _ uintptr) uintptr {
		switch uint32(msg) {
		case wapi.WM_KEYDOWN, wapi.WM_CHAR, wapi.WM_TIMER, wapi.WM_SETFOCUS, wapi.WM_KILLFOCUS:
			return d.popupProc(hwnd, uint32(msg), wp, lp)
		}
		result, _, _ := def.Call(hwnd, msg, wp, lp)
		return result
	})
	if ok, _, err := setSubclass.Call(hwnd, callback, 42, 0); ok == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		d.stopConnCaretBlink()
		remove.Call(hwnd, callback, 42)
	})
	send := func(message uint32, value uintptr) { wapi.SendMessageW(hwnd, message, value, 0) }
	cd.name = "订单A"
	d.resetConnCaret()
	send(wapi.WM_KEYDOWN, 0x24) // Home, Right, Delete
	send(wapi.WM_KEYDOWN, 0x27)
	send(wapi.WM_KEYDOWN, 0x2e)
	send(wapi.WM_CHAR, 0xd83d)
	send(wapi.WM_CHAR, 0xde00)
	if cd.name != "订😀A" {
		t.Fatalf("Unicode key editing produced %q", cd.name)
	}
	phase := cd.caretVisible
	send(wapi.WM_TIMER, connCaretTimerID+1)
	if cd.caretVisible != phase {
		t.Fatal("an unrelated timer changed the caret")
	}
	send(wapi.WM_TIMER, connCaretTimerID)
	if cd.caretVisible == phase {
		t.Fatal("caret timer did not toggle visibility")
	}
	send(wapi.WM_KILLFOCUS, 0)
	if cd.caretVisible {
		t.Fatal("caret remained visible after losing focus")
	}

	for i, field := range connFields(cd) {
		if field.key == "driver" {
			d.popupFocus = i
			break
		}
	}
	send(wapi.WM_KEYDOWN, 0x20) // Space
	if !cd.driverOpen {
		t.Fatal("keyboard did not open the driver choices")
	}
	send(wapi.WM_KEYDOWN, 0x28) // Down
	send(wapi.WM_KEYDOWN, vkReturn)
	if cd.driverOpen || cd.driver != "SQL Server" || cd.port != "1433" {
		t.Fatalf("keyboard choice was not applied: %q/%q", cd.driver, cd.port)
	}
	send(wapi.WM_KEYDOWN, vkReturn)
	send(wapi.WM_KEYDOWN, vkEscape)
	if cd.driverOpen || d.conn != cd {
		t.Fatal("Escape should close only the dropdown")
	}
}

// TestV4DatabaseOptional 默认库留空时校验通过（live 与 Demo 两条路径）。
func TestV4DatabaseOptional(t *testing.T) {
	c := newConnDialog()
	c.live = true
	c.name, c.host, c.port, c.db = "只读", "127.0.0.1", "5432", ""
	if problem := connDialogValidate(c); problem != "" {
		t.Fatalf("empty db rejected: %q", problem)
	}
	c.driver, c.tlsMode = "SQL Server", core.TLSPrefer
	if problem := connDialogValidate(c); problem != "" {
		t.Fatalf("mssql empty db rejected: %q", problem)
	}
	if rec, _, err := (&connDialogState{name: "n", driver: "SQL Server", host: "127.0.0.1", port: "1433",
		db: "", readOnly: true, username: "sa", password: "p"}).connectionInput(); err != nil || rec.Database != "master" {
		t.Fatalf("mssql default db=%q err=%v", rec.Database, err)
	}
}

// TestV4DriverDropdownGeometry 下拉在字段正下方、等宽，命中项可判定。
func TestV4DriverDropdownGeometry(t *testing.T) {
	d, cd := v4DialogWindow(t)
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(520), Bottom: d.px(connDialogHeight(cd))}
	driverIndex := 0
	for i, f := range connFields(cd) {
		if f.key == "driver" {
			driverIndex = i
		}
	}
	field := connFieldRect(d, rect, driverIndex)
	list := connDriverListRect(d, rect)
	if list.Left != field.Left || list.Right != field.Right {
		t.Fatalf("list not aligned to field: %+v vs %+v", list, field)
	}
	if list.Top < field.Bottom || list.Top-field.Bottom > d.px(4) {
		t.Fatalf("list not directly below field: %d/%d", list.Top, field.Bottom)
	}
	for i := range connDriverOptions {
		item := connDriverItemRect(d, list, i)
		if got := connDriverAt(d, list, item.Left+2, item.Top+2); got != i {
			t.Fatalf("item %d hit %d", i, got)
		}
	}
	if got := connDriverAt(d, list, list.Left-5, list.Top); got != -1 {
		t.Fatalf("outside hit %d", got)
	}
}

// TestV4DialogPaintHasNoEnvRow 绘制冒烟：不再出现「环境」，命中含驱动与 TLS。
func TestV4DialogPaintHasNoEnvRow(t *testing.T) {
	d, cd := v4DialogWindow(t)
	edge := d.px(520)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(connDialogHeight(cd))}
	d.popupHits.reset()
	d.paintConnDialog(surface.dc, rect)
	var kinds []string
	for _, r := range d.popupHits.regions {
		kinds = append(kinds, r.action.kind)
	}
	joined := strings.Join(kinds, ",")
	for _, want := range []string{"conn-driver", "conn-tls", "conn-test", "conn-save"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing hit %q in %s", want, joined)
		}
	}
	if strings.Contains(joined, "conn-env") {
		t.Fatalf("environment row still painted: %s", joined)
	}
	if h := connDialogHeight(cd); h >= 500 || h <= 380 {
		t.Fatalf("dialog height not tightened: %d", h)
	}
}

// TestV4CaretRectFollowsText 光标 X 随文本增长且不越出输入框。
func TestV4CaretRectFollowsText(t *testing.T) {
	d, cd := v4DialogWindow(t)
	edge := d.px(520)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(connDialogHeight(cd))}
	cd.focus, cd.driverOpen = 0, false
	d.popupFocus = 0
	cd.caretVisible = true
	cd.name = "ab"
	cd.caret = 0
	first, ok := d.connCaretRect(surface.dc, rect)
	if !ok {
		t.Fatal("caret hidden unexpectedly")
	}
	cd.caret = 2
	second, _ := d.connCaretRect(surface.dc, rect)
	if second.Left <= first.Left {
		t.Fatalf("caret did not advance: %d -> %d", first.Left, second.Left)
	}
	field := connFieldRect(d, rect, 0)
	if second.Left > field.Right || second.Bottom > field.Bottom {
		t.Fatalf("caret outside field: %+v vs %+v", second, field)
	}
	if got, _ := d.connCaretRect(surface.dc, rect); got.Bottom <= got.Top {
		t.Fatalf("caret height invalid")
	}
}

// TestV4CaretVisiblePixel 光标确实绘制：在预期 X 处出现与背景不同的像素。
func TestV4CaretVisiblePixel(t *testing.T) {
	d, cd := v4DialogWindow(t)
	edge := d.px(520)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(connDialogHeight(cd))}
	d.popupFocus = 0
	cd.name, cd.caret = "ab", 0
	cd.caretVisible = true
	d.popupHits.reset()
	d.paintConnDialog(surface.dc, rect)
	flushIconGDI.Call()
	caret, ok := d.connCaretRect(surface.dc, rect)
	if !ok {
		t.Fatal("caret rect unavailable")
	}
	midRow := int((caret.Top+caret.Bottom)/2) * int(edge)
	bg := pixels[midRow+int(caret.Left-3)] & 0xffffff
	ink := pixels[midRow+int(caret.Left)] & 0xffffff
	if ink == bg {
		t.Fatalf("caret not painted at x=%d (ink=%06X bg=%06X)", caret.Left, ink, bg)
	}
}

// TestV4AntiAliasingRoundRect 抗锯齿路径可用（GDI+ 或 GDI 回退）且不 panic。
func TestV4AntiAliasingRoundRect(t *testing.T) {
	d, _ := v4DialogWindow(t)
	edge := d.px(120)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	r := wapi.RECT{Left: 10, Top: 10, Right: 110, Bottom: 60}
	aaFillRoundRect(surface.dc, d.painter, r, 8, d.painter.col().Primary)
	aaStrokeRoundRect(surface.dc, d.painter, r, 8, d.painter.col().Accent, 2)
	flushIconGDI.Call()
	corner := pixels[(r.Top+1)*edge+(r.Left+1)] & 0xffffff
	middle := pixels[((r.Top+r.Bottom)/2)*edge+(r.Left+20)] & 0xffffff
	if corner == middle {
		t.Fatalf("corner not rounded/AA: corner=%06X middle=%06X", corner, middle)
	}
	if mid := pixels[((r.Top+r.Bottom)/2)*edge+r.Left] & 0xffffff; mid == 0xFFFFFFFF {
		t.Fatalf("stroke missing at edge")
	}
}
