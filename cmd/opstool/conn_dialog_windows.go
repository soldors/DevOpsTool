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
	title    string
	name     string
	driver   string
	envProd  bool
	host     string
	port     string
	db       string
	readOnly bool
	cred     string
	tested   string // 测试结果文案
	focus    int    // 当前字段索引
	dirty    bool
	live     bool
	id       core.AssetID
	ref      core.CredentialRef
	username string
	password string
	tlsMode  string
	testID   core.TestID
	saving   bool
}

func newConnDialog() *connDialogState {
	return &connDialogState{
		title: "新建数据库连接", name: "", driver: "PostgreSQL", envProd: false,
		host: "", port: "5432", db: "", readOnly: true, cred: "cred://local/default",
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
	}
	return ""
}

func (c *connDialogState) setField(key, v string) {
	switch key {
	case "name":
		c.name = v
	case "driver":
		c.driver = v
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
	if cd.live {
		return []connField{
			{"name", "名称", func(c *connDialogState) string { return c.name }, 0},
			{"host", "主机", func(c *connDialogState) string { return c.host }, 0},
			{"port", "端口", func(c *connDialogState) string { return c.port }, 0},
			{"db", "默认库", func(c *connDialogState) string { return c.db }, 0},
			{"username", "用户名", func(c *connDialogState) string { return c.username }, 0},
			{"password", "密码", func(c *connDialogState) string {
				if c.password == "" && c.ref != "" {
					return "沿用已保存凭据"
				}
				return strings.Repeat("•", len([]rune(c.password)))
			}, 0},
			{"driver", "驱动", func(c *connDialogState) string { return c.driver + "  ▾" }, 0},
		}
	}
	return []connField{
		{"name", "名称", func(c *connDialogState) string { return c.name }, 0},
		{"driver", "驱动", func(c *connDialogState) string { return c.driver }, 0},
		{"host", "主机", func(c *connDialogState) string { return c.host }, 0},
		{"port", "端口", func(c *connDialogState) string { return c.port }, 120},
		{"db", "默认库", func(c *connDialogState) string { return c.db }, 0},
		{"cred", "凭据引用", func(c *connDialogState) string { return c.cred }, 0},
	}
}

// openConnDialog 打开连接弹窗。
func (d *nativeWindow) openConnDialog() {
	c := newConnDialog()
	if d.live != nil {
		c.live = true
		c.title = "新建只读数据库连接"
		c.tlsMode = core.TLSPrefer
	}
	d.showConnDialog(c)
}

func (d *nativeWindow) showConnDialog(cd *connDialogState) {
	if d.popup != 0 {
		return
	}
	d.conn = cd
	var owner wapi.RECT
	wapi.GetWindowRect(d.hwnd, &owner)
	width, height := d.px(520), d.px(457)
	if cd.live {
		height += d.px(42)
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
	y := px(66)
	fieldH := px(30)
	gap := px(12)
	fields := connFields(cd)
	for i, f := range fields {
		// 环境/只读特殊行在字段后单独绘制。
		lbl := box(x, y, labelW, fieldH)
		p.textLeft(dc, lbl, p.table, c.Muted, f.label)
		valW := rect.Right - x - labelW - px(20)
		if f.w > 0 {
			valW = f.w
		}
		vr := box(x+labelW, y, valW, fieldH)
		border := c.Border
		if d.popupFocus == i {
			border = c.Accent
		}
		p.roundRect(dc, vr, px(radiusControl), c.Canvas)
		p.roundFrame(dc, vr, px(radiusControl), border, condI32(d.popupFocus == i, 2, 1))
		val := f.value(cd)
		col := c.Text
		if val == "" {
			val, col = "—", c.DisabledText
		}
		p.textLeft(dc, inset(vr, px(10), 0), p.code, col, val)
		kind := "conn-field"
		if cd.live && f.key == "driver" {
			kind = "conn-driver"
		}
		d.popupHits.addFocus(vr, act(kind, f.key, i), f.label)
		y += fieldH + gap
	}
	// 环境 + 只读
	lblEnv := box(x, y, labelW, fieldH)
	p.textLeft(dc, lblEnv, p.table, c.Muted, "环境")
	envVal := "测试环境"
	if cd.envProd {
		envVal = "生产环境"
	}
	envR := box(x+labelW, y, px(140), fieldH)
	p.roundRect(dc, envR, px(radiusControl), c.Raised)
	p.roundFrame(dc, envR, px(radiusControl), c.Border, 1)
	p.textLeft(dc, inset(envR, px(10), 0), p.body, c.Text, envVal)
	d.popupHits.add(envR, act("conn-env", "", 0), "环境")
	roR := box(envR.Right+px(16), y, px(120), fieldH)
	if cd.live {
		tlsR := box(roR.Left, roR.Top, px(154), fieldH)
		drawSecondaryButton(dc, p, c, tlsR, "TLS "+cd.tlsMode, !cd.envProd, d.hoverIn(tlsR))
		if !cd.envProd {
			d.popupHits.add(tlsR, act("conn-tls", "", 0), "切换连接 TLS 模式")
		}
	} else {
		drawCheckbox(dc, p, c, roR, "只读连接", cd.readOnly)
		d.popupHits.add(roR, act("conn-readonly", "", 0), "只读连接")
	}
	y += fieldH + gap

	// 测试结果
	if cd.tested != "" {
		col := c.Success
		if containsFold(cd.tested, "失败") {
			col = c.Danger
		}
		p.textLeft(dc, box(x, y, rect.Right-px(40), px(22)), p.table, col, cd.tested)
	}

	// 按钮区
	btnY := rect.Bottom - px(52)
	p.hLine(dc, 0, btnY-px(12), rect.Right, c.Border)
	saveR := box(rect.Right-px(104), btnY, px(88), px(32))
	p.roundRect(dc, saveR, px(radiusControl), c.Primary)
	p.textCenter(dc, saveR, p.bodyStrong, c.PrimaryText, "保存")
	d.popupHits.addFocus(saveR, act("conn-save", "", 0), "保存")
	cancelR := box(rect.Right-px(200), btnY, px(88), px(32))
	drawSecondaryButton(dc, p, c, cancelR, "取消", true, d.hoverIn(cancelR))
	d.popupHits.addFocus(cancelR, act("popup-cancel", "", 0), "取消")
	testR := box(rect.Left+px(20), btnY, px(96), px(32))
	drawSecondaryButton(dc, p, c, testR, "测试连接", true, d.hoverIn(testR))
	d.popupHits.addFocus(testR, act("conn-test", "", 0), "测试连接")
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
