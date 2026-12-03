package main

// D12 · 连接资产编辑弹窗（自绘子窗，能盖住 Scintilla，支持键盘导航与焦点返回）。
//
// 弹窗独立 HWND（nativeClass，popup 标志），绘制表单：名称 / 驱动 / 环境 / 主机 /
// 端口 / 默认库 / 只读 / 凭据引用。按钮：测试连接 / 保存 / 取消。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

	"opstool/internal/core"
)

type connDialogState struct {
	title          string
	name           string
	driver         string
	envProd        bool
	host           string
	port           string
	db             string
	readOnly       bool
	readOnlyLocked bool
	cred           string
	tested         string // 测试结果文案
	focus          int    // 当前字段索引
	dirty          bool
	live           bool
	id             core.AssetID
	ref            core.CredentialRef
	username       string
	password       string
	tlsMode        string
	oracleMode     string
	oracleRole     string
	testID         core.TestID
	saving         bool

	// v4：插入光标与驱动下拉状态。
	caret        int  // 当前字段内的 rune 光标索引
	caretStart   int  // 当前字段中首个可见字符
	caretVisible bool // 闪烁定时器当前相位
	caretHigh    uint16
	driverOpen   bool
	driverHover  int
}

func newConnDialog() *connDialogState {
	return &connDialogState{
		title: "新建数据库连接", name: "", driver: "PostgreSQL", envProd: false,
		host: "", port: "5432", db: "", readOnly: true, cred: "cred://local/default", oracleMode: "service_name", oracleRole: "normal",
		driverHover: -1,
	}
}

func (c *connDialogState) getField(key string) string {
	switch key {
	case "name":
		return c.name
	case "driver":
		return c.driver
	case "host":
		return c.host
	case "port":
		return c.port
	case "db":
		return c.db
	case "cred":
		return c.cred
	case "username":
		return c.username
	case "password":
		return c.password
	case "oracleMode":
		return c.oracleMode
	case "oracleRole":
		return c.oracleRole
	}
	return ""
}

func (c *connDialogState) setField(key, v string) {
	switch key {
	case "name":
		c.name = v
	case "driver":
		connSelectDriver(c, v)
	case "host":
		c.host = v
	case "port":
		c.port = v
	case "db":
		c.db = v
	case "cred":
		c.cred = v
	case "username":
		c.username = v
	case "password":
		c.password = v
	case "oracleMode":
		c.oracleMode = v
	case "oracleRole":
		c.oracleRole = v
	}
}

// connField 描述表单一行。
type connField struct {
	key   string
	label string
	value func(*connDialogState) string
	w     int32
}

func connFields(cd *connDialogState) []connField {
	base := []connField{
		{"name", "名称", func(c *connDialogState) string { return c.name }, 0},
		{"host", "主机", func(c *connDialogState) string { return c.host }, 0},
		{"port", "端口", func(c *connDialogState) string { return c.port }, 120},
		{"db", "默认库", func(c *connDialogState) string { return c.db }, 0},
		{"username", "用户名", func(c *connDialogState) string { return c.username }, 0},
		{"password", "密码", func(c *connDialogState) string {
			if c.password == "" && c.ref != "" {
				return "沿用已保存凭据"
			}
			return strings.Repeat("•", len([]rune(c.password)))
		}, 0},
		{"driver", "驱动", func(c *connDialogState) string { return c.driver }, 0},
	}
	if connDriverOptionFor(cd.driver).Driver == core.DriverOracle {
		base = append(base,
			connField{"oracleMode", "连接方式", func(c *connDialogState) string { return connOracleModeLabel(c) }, 0},
			connField{"oracleRole", "连接角色", func(c *connDialogState) string { return connOracleRoleLabel(c) }, 0},
		)
	}
	if cd.live {
		return base
	}
	fields := []connField{
		{"name", "名称", func(c *connDialogState) string { return c.name }, 0},
		{"driver", "驱动", func(c *connDialogState) string { return c.driver }, 0},
		{"host", "主机", func(c *connDialogState) string { return c.host }, 0},
		{"port", "端口", func(c *connDialogState) string { return c.port }, 120},
		{"db", "默认库", func(c *connDialogState) string { return c.db }, 0},
	}
	if connDriverOptionFor(cd.driver).Driver == core.DriverOracle {
		fields = append(fields,
			connField{"oracleMode", "连接方式", func(c *connDialogState) string { return connOracleModeLabel(c) }, 0},
			connField{"oracleRole", "连接角色", func(c *connDialogState) string { return connOracleRoleLabel(c) }, 0},
		)
	}
	fields = append(fields, connField{"cred", "凭据引用", func(c *connDialogState) string { return c.cred }, 0})
	return fields
}

// openConnDialog 打开连接弹窗。
func (d *nativeWindow) openConnDialog() {
	c := newConnDialog()
	d.applyNewConnectionPolicy(c)
	if d.live != nil {
		c.live = true
		if c.readOnly {
			c.title = "新建只读数据库连接"
		}
		c.tlsMode = core.TLSPrefer
	}
	d.showConnDialog(c)
}

// applyNewConnectionPolicy 把设置中的默认只读策略应用到新建连接表单。
func (d *nativeWindow) applyNewConnectionPolicy(c *connDialogState) {
	if d == nil || d.app == nil || c == nil {
		return
	}
	switch d.app.settings.ReadOnlyPolicy {
	case ReadOnlyDefaultWritable:
		c.readOnly, c.readOnlyLocked = false, false
	case ReadOnlyForceLocked:
		c.readOnly, c.readOnlyLocked = true, true
	default:
		c.readOnly, c.readOnlyLocked = true, false
	}
}

func (d *nativeWindow) showConnDialog(cd *connDialogState) {
	if d.popup != 0 {
		return
	}
	d.conn = cd
	var owner wapi.RECT
	wapi.GetWindowRect(d.hwnd, &owner)
	width, height := d.px(520), d.px(connDialogHeight(cd))
	if maxHeight := (owner.Bottom - owner.Top) * 85 / 100; height > maxHeight && maxHeight > 0 {
		height = maxHeight
	}
	var px, py int32 = owner.Left + (owner.Right-owner.Left-width)/2, owner.Top + (owner.Bottom-owner.Top-height)/2
	popup := wapi.CreateWindowEx(0, nativeClass, d.conn.title, xcc.WS_POPUP|xcc.WS_CLIPCHILDREN,
		px, py, width, height, d.hwnd, 0, d.instance, 0)
	if popup == 0 {
		return
	}
	d.popup = popup
	d.popupKind = "conn"
	applyDWMDecoration(popup)
	enableWindow.Call(d.hwnd, 0)
	wapi.ShowWindow(popup, xcc.SW_SHOW)
	wapi.SetFocus(popup)
}

func (d *nativeWindow) resizeConnDialog() {
	if d == nil || d.popup == 0 || d.conn == nil {
		return
	}
	var owner, cur wapi.RECT
	wapi.GetWindowRect(d.hwnd, &owner)
	wapi.GetWindowRect(d.popup, &cur)
	height := d.px(connDialogHeight(d.conn))
	if maxHeight := (owner.Bottom - owner.Top) * 85 / 100; height > maxHeight && maxHeight > 0 {
		height = maxHeight
	}
	width := cur.Right - cur.Left
	x := owner.Left + (owner.Right-owner.Left-width)/2
	y := owner.Top + (owner.Bottom-owner.Top-height)/2
	wapi.MoveWindow(d.popup, x, y, width, height, true)
	invalidate(d.popup)
}

func (d *nativeWindow) paintConnDialog(dc uintptr, rect wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	cd := d.conn
	if cd == nil {
		return
	}
	p.fillRect(dc, rect, c.Panel)
	p.roundFrame(dc, wapi.RECT{Left: 0, Top: 0, Right: rect.Right - 1, Bottom: rect.Bottom - 1}, px(radiusPanel), c.Border, 1)
	// 标题
	p.textLeft(dc, box(px(20), px(14), rect.Right-px(80), px(30)), p.pageTitle, c.Text, cd.title)
	closeR := box(rect.Right-px(36), px(14), px(22), px(22))
	if d.hoverIn(closeR) {
		p.roundRect(dc, closeR, 4, c.Hover)
	}
	p.stroke(dc, closeR.Left+px(6), closeR.Top+px(6), closeR.Right-px(6), closeR.Bottom-px(6), c.Muted)
	p.stroke(dc, closeR.Left+px(6), closeR.Bottom-px(6), closeR.Right-px(6), closeR.Top+px(6), c.Muted)
	d.popupHits.add(closeR, act("popup-cancel", "", 0), "关闭")
	p.hLine(dc, 0, px(52), rect.Right, c.Border)

	labelW := px(84)
	x := px(20)
	fieldH := px(28)
	fields := connFields(cd)
	for i, f := range fields {
		fieldLabel := f.label
		switch f.key {
		case "db":
			fieldLabel = connDatabaseLabel(cd)
		case "oracleMode":
			fieldLabel = "连接方式"
		}
		lbl := box(x, fieldTop(d, i), labelW, fieldH)
		p.textLeft(dc, lbl, p.table, c.Muted, fieldLabel)
		vr := connFieldRect(d, rect, i)
		focused := d.popupFocus == i
		// v4：圆角输入框改用 GDI+ 抗锯齿路径（失败回退 GDI）。
		aaFillRoundRect(dc, p, vr, px(radiusControl), c.Canvas)
		if focused {
			aaStrokeRoundRect(dc, p, vr, px(radiusControl), c.Accent, 2)
		} else {
			aaStrokeRoundRect(dc, p, vr, px(radiusControl), c.Border, 1)
		}
		val := f.value(cd)
		col := c.Text
		if focused && !(cd.live && f.key == "driver") && cd.getField(f.key) != "" {
			val = string(d.connVisibleText(dc, vr, f.key))
		}
		if val == "" {
			if f.key == "db" {
				switch connDriverOptionFor(cd.driver).Driver {
				case core.DriverMySQL:
					val, col = "可选 · 留空连接后选择", c.Muted
				case core.DriverOracle:
					val, col = "必填 · 服务名或 SID", c.Muted
				default:
					val, col = "可选 · 留空使用 "+connDefaultDatabase(cd.driver), c.Muted
				}
			} else if f.key == "oracleMode" || f.key == "oracleRole" {
				val, col = f.value(cd), c.Text
			} else {
				val, col = "—", c.DisabledText
			}
		}
		p.textLeft(dc, inset(vr, px(10), 0), p.code, col, val)
		kind := "conn-field"
		if cd.live && f.key == "driver" {
			kind = "conn-driver"
			drawChevron(dc, p, vr.Right-px(17), vr.Top+fieldH/2, px(4), true, c.Muted)
		}
		switch f.key {
		case "oracleMode":
			kind = "conn-oracle-mode"
			drawChevron(dc, p, vr.Right-px(17), vr.Top+fieldH/2, px(4), true, c.Muted)
		case "oracleRole":
			kind = "conn-oracle-role"
			drawChevron(dc, p, vr.Right-px(17), vr.Top+fieldH/2, px(4), true, c.Muted)
		}
		d.popupHits.addFocus(vr, act(kind, f.key, i), fieldLabel)
	}

	// v4：移除「环境」表单项；TLS 独立成行并补齐左侧标签，只读勾选保留在 Demo 表单。
	rowY := connRowY(d)
	lbl := box(x, rowY, labelW, fieldH)
	if cd.live {
		p.textLeft(dc, lbl, p.table, c.Muted, "TLS")
		tlsR := box(x+labelW, rowY, px(154), fieldH)
		mode := cd.tlsMode
		if cd.envProd {
			mode = core.TLSVerifyFull
		}
		drawSecondaryButton(dc, p, c, tlsR, mode, !cd.envProd, d.hoverIn(tlsR))
		if !cd.envProd {
			d.popupHits.addFocus(tlsR, act("conn-tls", "", 0), "切换连接 TLS 模式")
		}
	} else {
		p.textLeft(dc, lbl, p.table, c.Muted, "只读")
		roR := box(x+labelW, rowY, px(160), fieldH)
		drawCheckbox(dc, p, c, roR, "只读连接", cd.readOnly)
		d.popupHits.add(roR, act("conn-readonly", "", 0), "只读连接")
	}
	y := rowY + fieldH + px(10)

	// 输入光标（闪烁）在字段之后、下拉之前绘制。
	d.paintConnCaret(dc, rect)

	// 测试结果
	if cd.tested != "" {
		col := c.Success
		if containsFold(cd.tested, "失败") {
			col = c.Danger
		}
		p.textLeft(dc, box(x, y, rect.Right-px(40), px(22)), p.table, col, cd.tested)
	}

	// 按钮区
	btnY := rect.Bottom - px(46)
	p.hLine(dc, 0, btnY-px(10), rect.Right, c.Border)
	saveR := box(rect.Right-px(104), btnY, px(88), px(30))
	aaFillRoundRect(dc, p, saveR, px(radiusControl), c.Primary)
	p.textCenter(dc, saveR, p.bodyStrong, c.PrimaryText, "保存")
	d.popupHits.addFocus(saveR, act("conn-save", "", 0), "保存")
	cancelR := box(rect.Right-px(200), btnY, px(88), px(30))
	drawSecondaryButton(dc, p, c, cancelR, "取消", true, d.hoverIn(cancelR))
	d.popupHits.addFocus(cancelR, act("popup-cancel", "", 0), "取消")
	testR := box(rect.Left+px(20), btnY, px(96), px(30))
	drawSecondaryButton(dc, p, c, testR, "测试连接", true, d.hoverIn(testR))
	d.popupHits.addFocus(testR, act("conn-test", "", 0), "测试连接")

	// 驱动下拉：最后绘制以覆盖表单，并注册更高优先级的命中区。
	d.paintConnDriverList(dc, rect)
}

// fieldTop 返回第 i 个字段的 y（与 connFieldRect 一致）。
func fieldTop(d *nativeWindow, index int) int32 {
	return d.px(66 + int32(index)*38)
}
func condI32(b bool, x, y int32) int32 {
	if b {
		return x
	}
	return y
}

func drawCheckbox(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, label string, checked bool) {
	boxR := box(r.Left, r.Top+(r.Bottom-r.Top-16)/2, 16, 16)
	p.roundRect(dc, boxR, 3, c.Canvas)
	p.roundFrame(dc, boxR, 3, c.Border, 1)
	if checked {
		p.roundRect(dc, boxR, 3, c.Accent)
		p.stroke(dc, boxR.Left+3, boxR.Top+8, boxR.Left+6, boxR.Bottom-4, c.PrimaryText)
		p.stroke(dc, boxR.Left+6, boxR.Bottom-4, boxR.Right-3, boxR.Top+4, c.PrimaryText)
	}
	p.textLeft(dc, box(r.Left+22, r.Top, r.Right-r.Left-22, r.Bottom-r.Top), p.body, c.Text, label)
}
