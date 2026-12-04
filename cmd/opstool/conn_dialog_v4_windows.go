package main

// conn_dialog_v4_windows.go · 连接弹窗 v4 交互增强
//
//  1. 自绘单行输入框的插入光标：光标索引 + 闪烁定时器 + 精确 X 坐标；
//  2. 驱动下拉：状态、选项表、默认端口联动、键盘/鼠标选择；
//  3. 默认库可选：占位文案与空值解析；
//  4. 圆角抗锯齿：GDI+ 路径优先，失败回退现有 GDI RoundRect。

import (
	"math"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

// connDriverOption 描述一个可选择的驱动。
type connDriverOption struct {
	Label       string
	Driver      core.Driver
	DefaultPort string
}

// connDriverOptions 是当前已接入的驱动（与 assets.supportedDrivers 一致）。
var connDriverOptions = []connDriverOption{
	{"PostgreSQL", core.DriverPostgres, "5432"},
	{"SQL Server", core.DriverMSSQL, "1433"},
	{"MySQL", core.DriverMySQL, "3306"},
	{"Oracle", core.DriverOracle, "1521"},
}

// connDriverOptionFor 返回显示名对应选项；未知返回 PostgreSQL。
func connDriverOptionFor(label string) connDriverOption {
	for _, opt := range connDriverOptions {
		label = strings.TrimSpace(label)
		if strings.EqualFold(label, opt.Label) || strings.EqualFold(label, string(opt.Driver)) {
			return opt
		}
	}
	return connDriverOptions[0]
}

// connDefaultPort 返回驱动默认端口。
func connDefaultPort(label string) string { return connDriverOptionFor(label).DefaultPort }

func connDefaultDatabase(label string) string {
	switch connDriverOptionFor(label).Driver {
	case core.DriverMSSQL:
		return "master"
	case core.DriverOracle:
		return "ORCL"
	case core.DriverMySQL:
		return ""
	}
	return "postgres"
}

// connDatabaseLabel 返回数据库字段的动态标签。
func connDatabaseLabel(c *connDialogState) string {
	if c == nil {
		return "默认库"
	}
	switch connDriverOptionFor(c.driver).Driver {
	case core.DriverMySQL:
		return "默认数据库（可选）"
	case core.DriverOracle:
		// 标签保持简短，完整说法放到输入框 placeholder，避免被省略号截断。
		if strings.EqualFold(c.oracleMode, "sid") {
			return "实例名"
		}
		return "服务名"
	}
	return "默认库"
}

func connOracleModeLabel(c *connDialogState) string {
	if strings.EqualFold(c.oracleMode, "sid") {
		return "连接方式：SID"
	}
	return "连接方式：Service Name"
}

func connOracleRoleLabel(c *connDialogState) string {
	switch strings.ToLower(c.oracleRole) {
	case "sysdba":
		return "连接角色：SYSDBA"
	case "sysoper":
		return "连接角色：SYSOPER"
	}
	return "连接角色：普通"
}

// connSelectDriver 切换驱动并按需联动端口：仅当端口为空或等于任一方言默认值时更新。
func connSelectDriver(c *connDialogState, label string) {
	if c == nil {
		return
	}
	port := strings.TrimSpace(c.port)
	c.driver = connDriverOptionFor(label).Label
	if port == "" || connPortIsDialectDefault(port) {
		c.port = connDefaultPort(c.driver)
	}
	c.tested = ""
}

func connPortIsDialectDefault(port string) bool {
	for _, opt := range connDriverOptions {
		if strings.TrimSpace(port) == opt.DefaultPort {
			return true
		}
	}
	return false
}

// connCaretPrefix 返回当前光标索引之前的前缀（rune 语义）。
func connCaretPrefix(text string, caret int) string {
	runes := []rune(text)
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	return string(runes[:caret])
}

// connCaretClamp 把光标限制在 [0,len(runes)]。
func connCaretClamp(text string, caret int) int {
	n := len([]rune(text))
	if caret < 0 {
		return 0
	}
	if caret > n {
		return n
	}
	return caret
}

// connInsertRune 在光标处插入一个字符并返回新的光标位置。
func connInsertRune(text string, caret int, ch rune) (string, int) {
	runes := []rune(text)
	caret = connCaretClamp(text, caret)
	runes = append(runes[:caret], append([]rune{ch}, runes[caret:]...)...)
	return string(runes), caret + 1
}

// connBackspace 删除光标前一个字符并返回新光标。
func connBackspace(text string, caret int) (string, int) {
	runes := []rune(text)
	caret = connCaretClamp(text, caret)
	if caret == 0 {
		return text, 0
	}
	runes = append(runes[:caret-1], runes[caret:]...)
	return string(runes), caret - 1
}

// connDeleteAt 删除光标处字符（Delete 键）。
func connDeleteAt(text string, caret int) (string, int) {
	runes := []rune(text)
	caret = connCaretClamp(text, caret)
	if caret >= len(runes) {
		return text, caret
	}
	runes = append(runes[:caret], runes[caret+1:]...)
	return string(runes), caret
}

// ---------- 弹窗布局（移除环境行后按内容收紧） ----------

// connDialogHeight 返回弹窗逻辑高度：行数 × 行距 + 固定区，避免移除环境后留白。
func connDialogHeight(cd *connDialogState) int32 {
	rows := int32(len(connFields(cd))) + 1 // +1：TLS/只读行
	const (
		top       = 66 // 标题与分隔线以下起始
		rowH      = 28 // 输入行高
		rowGap    = 10 // 行间距
		resultH   = 22 // 测试结果区
		buttonH   = 32 // 按钮高
		buttonGap = 16
	)
	body := rows*(rowH+rowGap) - rowGap
	return top + body + 14 + resultH + buttonGap + buttonH + 18
}

// connFieldRect 返回第 i 个字段的输入框矩形（绘制与命中共用）。
func connFieldRect(d *nativeWindow, rect wapi.RECT, index int) wapi.RECT {
	px := d.px
	labelW := px(84)
	x := px(20)
	y := fieldTop(d, index)
	valW := rect.Right - x - labelW - px(20)
	fields := connFields(d.conn)
	if index >= 0 && index < len(fields) && fields[index].w > 0 {
		valW = fields[index].w
	}
	return box(x+labelW, y, valW, px(28))
}

// connRowY 返回 TLS/只读行的 y（字段之后一行）。
func connRowY(d *nativeWindow) int32 {
	return fieldTop(d, len(connFields(d.conn)))
}

// ---------- 驱动下拉 ----------

// connDriverListRect 返回下拉列表矩形（与输入框等宽，显示在字段正下方）。
func connDriverListRect(d *nativeWindow, rect wapi.RECT) wapi.RECT {
	fields := connFields(d.conn)
	index := 0
	for i, f := range fields {
		if f.key == "driver" {
			index = i
			break
		}
	}
	field := connFieldRect(d, rect, index)
	itemH := d.px(28)
	return box(field.Left, field.Bottom+2, field.Right-field.Left, int32(len(connDriverOptions))*itemH+2)
}

// connDriverItemRect 返回下拉第 index 项矩形。
func connDriverItemRect(d *nativeWindow, list wapi.RECT, index int) wapi.RECT {
	itemH := d.px(28)
	return box(list.Left+1, list.Top+1+int32(index)*itemH, list.Right-list.Left-2, itemH)
}

// connDriverAt 返回点击命中的选项索引，未命中返回 -1。
func connDriverAt(d *nativeWindow, list wapi.RECT, x, y int32) int {
	for i := range connDriverOptions {
		if r := connDriverItemRect(d, list, i); x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom {
			return i
		}
	}
	return -1
}

// paintConnDriverList 绘制展开的驱动下拉（最后绘制，覆盖表单）。
func (d *nativeWindow) paintConnDriverList(dc uintptr, rect wapi.RECT) {
	cd := d.conn
	if cd == nil || !cd.driverOpen {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	list := connDriverListRect(d, rect)
	aaFillRoundRect(dc, p, list, px(radiusControl), c.Panel)
	aaStrokeRoundRect(dc, p, list, px(radiusControl), c.Accent, 1)
	for i, opt := range connDriverOptions {
		item := connDriverItemRect(d, list, i)
		if cd.driverHover == i {
			aaFillRoundRect(dc, p, item, px(radiusControl-2), c.Hover)
		}
		col := c.Text
		if strings.EqualFold(opt.Label, cd.driver) {
			col = c.Accent
		}
		p.textLeft(dc, inset(item, px(10), 0), p.body, col, opt.Label)
		d.popupHits.add(item, act("conn-driver-pick", opt.Label, i), opt.Label)
	}
}

// ---------- 输入光标 ----------

func (d *nativeWindow) connVisibleText(dc uintptr, field wapi.RECT, key string) []rune {
	cd := d.conn
	text := []rune(cd.getField(key))
	if key == "password" {
		text = []rune(strings.Repeat("•", len(text)))
	}
	caret := min(max(0, cd.caret), len(text))
	maxWidth := max(0, field.Right-field.Left-d.px(22))
	start := min(max(0, cd.caretStart), caret)
	fits := func(begin, end int) bool {
		return textWidth(dc, d.painter.code, string(text[begin:end])) <= maxWidth
	}
	if !fits(start, caret) {
		start += sort.Search(caret-start, func(n int) bool { return fits(start+n, caret) })
	}
	cd.caretStart = start
	count := sort.Search(len(text)-start+1, func(n int) bool { return !fits(start, start+n) })
	end := min(len(text), start+max(0, count-1))
	return text[start:end]
}

// connCaretRect uses the same text viewport as the field, including password masking.
func (d *nativeWindow) connCaretRect(dc uintptr, rect wapi.RECT) (wapi.RECT, bool) {
	cd := d.conn
	if cd == nil || !cd.caretVisible || cd.saving {
		return wapi.RECT{}, false
	}
	fields := connFields(cd)
	if d.popupFocus < 0 || d.popupFocus >= len(fields) {
		return wapi.RECT{}, false
	}
	key := fields[d.popupFocus].key
	if cd.live && key == "driver" {
		return wapi.RECT{}, false
	}
	vr := connFieldRect(d, rect, d.popupFocus)
	text := d.connVisibleText(dc, vr, key)
	prefix := string(text[:min(len(text), max(0, cd.caret-cd.caretStart))])
	x := vr.Left + d.px(10) + textWidth(dc, d.painter.code, prefix)
	if x > vr.Right-d.px(6) {
		x = vr.Right - d.px(6)
	}
	top := vr.Top + d.px(6)
	// 1.5 逻辑像素宽（96 DPI 下约 2 物理像素），高 DPI 下按比例放大。
	w := max(1, (3*d.dpi+96)/192)
	return wapi.RECT{Left: x, Top: top, Right: x + w, Bottom: vr.Bottom - d.px(6)}, true
}

// paintConnCaret 在输入框内绘制 1 逻辑像素竖线。
func (d *nativeWindow) paintConnCaret(dc uintptr, rect wapi.RECT) {
	cd := d.conn
	if cd == nil {
		return
	}
	fields := connFields(cd)
	if d.popupFocus < 0 || d.popupFocus >= len(fields) {
		return
	}
	caret, ok := d.connCaretRect(dc, rect)
	if !ok {
		return
	}
	d.painter.fillRect(dc, caret, d.painter.col().Text)
}

// startConnCaretBlink 启动/重启闪烁定时器：先显示 50%，周期取系统值。
func (d *nativeWindow) startConnCaretBlink() {
	if d.conn == nil {
		return
	}
	d.conn.caretVisible = true
	if d.popup != 0 {
		if delay := connCaretBlinkMs(); delay != 0 {
			connSetTimer.Call(d.popup, connCaretTimerID, uintptr(delay), 0)
		}
	}
}

// stopConnCaretBlink 失焦/关闭时隐藏光标并清理定时器。
func (d *nativeWindow) stopConnCaretBlink() {
	if d.conn != nil {
		d.conn.caretVisible = false
	}
	if d.popup != 0 {
		connKillTimer.Call(d.popup, connCaretTimerID)
	}
}

// connCaretBlinkMs 优先读取系统闪烁周期。
func connCaretBlinkMs() int {
	v, _, _ := connGetCaretBlinkTime.Call()
	if uint32(v) == ^uint32(0) { // INFINITE: system caret should stay visible.
		return 0
	}
	if int32(v) > 0 {
		ms := int(int32(v))
		if ms < 200 {
			ms = 200
		}
		if ms > 2000 {
			ms = 2000
		}
		return ms
	}
	return 530
}

// connCaretTimerID 是弹窗光标定时器 ID。
const connCaretTimerID = 0xC0

// connDropTimerProcs / 光标闪烁所需的 user32 入口。
var (
	connSetTimer          = user32.NewProc("SetTimer")
	connKillTimer         = user32.NewProc("KillTimer")
	connGetCaretBlinkTime = user32.NewProc("GetCaretBlinkTime")
)

// ---------- GDI+ 抗锯齿圆角 ----------

var (
	gdiplusDLL             = windows.NewLazySystemDLL("gdiplus.dll")
	gdiplusStartup         = gdiplusDLL.NewProc("GdiplusStartup")
	gdipCreatePath         = gdiplusDLL.NewProc("GdipCreatePath")
	gdipDeletePath         = gdiplusDLL.NewProc("GdipDeletePath")
	gdipAddPathArc         = gdiplusDLL.NewProc("GdipAddPathArc")
	gdipClosePathFigure    = gdiplusDLL.NewProc("GdipClosePathFigure")
	gdipSetSmoothingMode   = gdiplusDLL.NewProc("GdipSetSmoothingMode")
	gdipSetPixelOffsetMode = gdiplusDLL.NewProc("GdipSetPixelOffsetMode")
	gdipCreatePen1         = gdiplusDLL.NewProc("GdipCreatePen1")
	gdipDeletePen          = gdiplusDLL.NewProc("GdipDeletePen")
	gdipCreateSolidFill    = gdiplusDLL.NewProc("GdipCreateSolidFill")
	gdipDeleteBrush        = gdiplusDLL.NewProc("GdipDeleteBrush")
	gdipFillPath           = gdiplusDLL.NewProc("GdipFillPath")
	gdipDrawPath           = gdiplusDLL.NewProc("GdipDrawPath")
	gdipCreateFromHDC      = gdiplusDLL.NewProc("GdipCreateFromHDC")
	gdipDeleteGraphics     = gdiplusDLL.NewProc("GdipDeleteGraphics")

	aaReady bool
	aaToken uintptr
	aaOnce  sync.Once
)

// aaInit 一次性初始化 GDI+（失败时回退 GDI 绘制，不影响功能）。
func aaInit() bool {
	aaOnce.Do(func() {
		var startup struct {
			version                            uint32
			debugCallback                      uintptr
			suppressBackground, suppressCodecs int32
		}
		startup.version = 1
		status, _, _ := gdiplusStartup.Call(uintptr(unsafe.Pointer(&aaToken)), uintptr(unsafe.Pointer(&startup)), 0)
		aaReady = status == 0
	})
	return aaReady
}

// aaRoundRectPath 构建圆角矩形路径（4 段弧），调用方负责释放。
func aaRoundRectPath(x, y, w, h, radius float32) uintptr {
	const pathTypeFill = 0
	if w <= 0 || h <= 0 || radius <= 0 {
		return 0
	}
	radius = min(radius, min(w, h)/2)
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(uintptr(pathTypeFill), uintptr(unsafe.Pointer(&path))); ok != 0 || path == 0 {
		return 0
	}
	d := radius * 2
	// 顺时针：左上 → 右上 → 右下 → 左下（GDI+ 角度以 3 点钟方向为 0，顺时针为正）。
	arcs := [][4]float32{
		{x, y, d, d},
		{x + w - d, y, d, d},
		{x + w - d, y + h - d, d, d},
		{x, y + h - d, d, d},
	}
	starts := [][2]float32{{180, 90}, {270, 90}, {0, 90}, {90, 90}}
	for i, a := range arcs {
		if status, _, _ := gdipAddPathArc.Call(path, uintptrOfFloat(a[0]), uintptrOfFloat(a[1]), uintptrOfFloat(a[2]),
			uintptrOfFloat(a[3]), uintptrOfFloat(starts[i][0]), uintptrOfFloat(starts[i][1])); status != 0 {
			gdipDeletePath.Call(path)
			return 0
		}
	}
	if status, _, _ := gdipClosePathFigure.Call(path); status != 0 {
		gdipDeletePath.Call(path)
		return 0
	}
	return path
}

// aaFillRoundRect 抗锯齿填充圆角矩形。
func aaFillRoundRect(dc uintptr, p nativePainter, r wapi.RECT, radius int32, fill uint32) {
	if !aaInit() || dc == 0 {
		p.roundRect(dc, r, radius, fill)
		return
	}
	var g uintptr
	if ok, _, _ := gdipCreateFromHDC.Call(dc, uintptr(unsafe.Pointer(&g))); ok != 0 || g == 0 {
		p.roundRect(dc, r, radius, fill)
		return
	}
	defer gdipDeleteGraphics.Call(g)
	gdipSetSmoothingMode.Call(g, 4)   // SmoothingModeAntiAlias
	gdipSetPixelOffsetMode.Call(g, 2) // PixelOffsetModeHighQuality
	path := aaRoundRectPath(float32(r.Left)+0.5, float32(r.Top)+0.5, float32(r.Right-r.Left)-1, float32(r.Bottom-r.Top)-1, float32(radius))
	if path == 0 {
		p.roundRect(dc, r, radius, fill)
		return
	}
	defer gdipDeletePath.Call(path)
	var brush uintptr
	if ok, _, _ := gdipCreateSolidFill.Call(uintptr(argb(fill)), uintptr(unsafe.Pointer(&brush))); ok == 0 && brush != 0 {
		defer gdipDeleteBrush.Call(brush)
		if status, _, _ := gdipFillPath.Call(g, brush, path); status == 0 {
			return
		}
	}
	p.roundRect(dc, r, radius, fill)
}

// aaStrokeRoundRect 抗锯齿描边圆角矩形（聚焦蓝框等）。
func aaStrokeRoundRect(dc uintptr, p nativePainter, r wapi.RECT, radius int32, stroke uint32, width int32) {
	if !aaInit() || dc == 0 {
		p.roundFrame(dc, r, radius, stroke, width)
		return
	}
	var g uintptr
	if ok, _, _ := gdipCreateFromHDC.Call(dc, uintptr(unsafe.Pointer(&g))); ok != 0 || g == 0 {
		p.roundFrame(dc, r, radius, stroke, width)
		return
	}
	defer gdipDeleteGraphics.Call(g)
	gdipSetSmoothingMode.Call(g, 4)
	gdipSetPixelOffsetMode.Call(g, 2)
	path := aaRoundRectPath(float32(r.Left)+0.5, float32(r.Top)+0.5, float32(r.Right-r.Left)-1, float32(r.Bottom-r.Top)-1, float32(radius))
	if path == 0 {
		p.roundFrame(dc, r, radius, stroke, width)
		return
	}
	defer gdipDeletePath.Call(path)
	var pen uintptr
	if ok, _, _ := gdipCreatePen1.Call(uintptr(argb(stroke)), uintptrOfFloat(float32(width)), 2, /*UnitPixel*/
		uintptr(unsafe.Pointer(&pen))); ok == 0 && pen != 0 {
		defer gdipDeletePen.Call(pen)
		if status, _, _ := gdipDrawPath.Call(g, pen, path); status == 0 {
			return
		}
	}
	p.roundFrame(dc, r, radius, stroke, width)
}

// ---------- 少量指针/颜色辅助 ----------

func uintptrOfFloat(v float32) uintptr { return uintptr(math.Float32bits(v)) }

// argb 把 0xRRGGBB 转为 GDI+ 的 0xAARRGGBB。
func argb(c uint32) uint32 { return 0xFF000000 | (c & 0x00FFFFFF) }

// ---------- 弹窗辅助：矩形/光标定位 ----------

// popupRect 返回弹窗客户区矩形。
func popupRect(hwnd uintptr) wapi.RECT {
	var r wapi.RECT
	wapi.GetClientRect(hwnd, &r)
	return r
}

// resetConnCaret 把光标放到当前字段末尾并重启闪烁。
func (d *nativeWindow) resetConnCaret() {
	cd := d.conn
	if cd == nil {
		return
	}
	fields := connFields(cd)
	if d.popupFocus >= 0 && d.popupFocus < len(fields) {
		cd.caret = len([]rune(cd.getField(fields[d.popupFocus].key)))
	}
	cd.caretStart, cd.caretHigh = 0, 0
	d.startConnCaretBlink()
}

// setConnCaretFromClick 按点击 X 计算最近的字符边界并放置光标。
func (d *nativeWindow) setConnCaretFromClick(hwnd uintptr, field wapi.RECT, x int32) {
	cd := d.conn
	if cd == nil {
		return
	}
	fields := connFields(cd)
	if d.popupFocus < 0 || d.popupFocus >= len(fields) {
		return
	}
	key := fields[d.popupFocus].key
	dc, _, _ := getDC.Call(hwnd)
	if dc == 0 {
		return
	}
	defer releaseDC.Call(hwnd, dc)
	text := d.connVisibleText(dc, field, key)
	best, bestDist := 0, int32(1<<30)
	for i := 0; i <= len(text); i++ {
		px := field.Left + d.px(10) + textWidth(dc, d.painter.code, string(text[:i]))
		dist := px - x
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist {
			best, bestDist = i, dist
		}
	}
	cd.caret = cd.caretStart + best
	cd.caretHigh = 0
	d.startConnCaretBlink()
}

// connDriverIndexOf 返回驱动显示名在下拉中的索引，未知返回 -1。
func connDriverIndexOf(label string) int {
	for i, opt := range connDriverOptions {
		if strings.EqualFold(strings.TrimSpace(label), opt.Label) {
			return i
		}
	}
	return -1
}
