package main

// ui_v6_sql_connpicker_windows.go · V601 SQL 连接选择下拉（本线原型）。
//
// 现状：执行目标由工具栏 `conn` 选择器循环切换（cycleConnection，Codex 接线）。
// 本线新增可浏览的连接下拉，展示每个 SQL 连接的环境、数据库和只读状态，支持长名省略，
// 选中后绑定执行目标并重置当前标签结果（复用现有会话状态语义）。
//
// 输入/动作路由由 Codex 接线（见 V601/INTEGRATION.md）：
//   - 打开：act("conn-open")  → d.connPickerOpen()
//   - 选择：act("conn-pick", idx) → d.connPickerChoose(idx)
//   - 关闭：act("conn-close") → d.connPickerClose()
// 绘制与选择在本线可独立测试（不依赖 dispatch）。

import "github.com/twgh/xcgui/wapi"

type connPickerState struct {
	open bool
	// scroll 预留下拉滚动偏移（连接较多时）。
	scroll int32
}

// sqlConnOptions 返回可选的 SQL 连接（kind==SQL），按现有资产顺序。
func (d *nativeWindow) sqlConnOptions() []*asset {
	var out []*asset
	for i := range d.app.assets {
		if d.app.assets[i].kind == moduleSQL {
			out = append(out, &d.app.assets[i])
		}
	}
	return out
}

// connPickerOpen 打开下拉。
func (d *nativeWindow) connPickerOpen() { d.connPicker.open = true; d.invalidate() }

// connPickerClose 关闭下拉。
func (d *nativeWindow) connPickerClose() { d.connPicker.open = false; d.invalidate() }

// connPickerToggle 切换下拉。
func (d *nativeWindow) connPickerToggle() {
	d.connPicker.open = !d.connPicker.open
	d.invalidate()
}

// connPickerChoose 绑定第 idx 个 SQL 连接为当前标签执行目标，重置结果；运行中冻结时拒绝。
func (d *nativeWindow) connPickerChoose(idx int) bool {
	opts := d.sqlConnOptions()
	if idx < 0 || idx >= len(opts) {
		return false
	}
	s := d.app.currentSession()
	if s == nil {
		return false
	}
	// 运行中冻结：连接切换被拒绝（与 cycleConnection 一致）。
	if s.status == statusRunning || s.status == statusConnecting || s.status == statusCanceling {
		d.setToast("查询运行中，连接已冻结")
		d.connPicker.open = false
		d.invalidate()
		return false
	}
	s.assetID = opts[idx].id
	s.browse = opts[idx].id
	s.result = nil
	s.status = statusIdle
	s.view = defaultView()
	d.connPicker.open = false
	d.invalidate()
	return true
}

// paintConnPicker 绘制连接下拉浮层（覆盖在工具栏下方，优先级最高）。
func (d *nativeWindow) paintConnPicker(dc uintptr) {
	if !d.connPicker.open {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	l := d.layout
	opts := d.sqlConnOptions()
	if len(opts) == 0 {
		return
	}
	// 锚定在工具栏右侧连接选择器下方（与 paintToolbar selR 对齐）。
	selW := min(px(200), (l.toolbar.Right-l.toolbar.Left)/3)
	anchorRight := l.toolbar.Right - px(12)
	selLeft := anchorRight - selW
	rowH := px(40)
	listH := int32(len(opts))*rowH + px(8)
	panel := box(selLeft, l.toolbar.Bottom+px(2), px(280), listH)
	// 阴影底（轻边）
	p.roundRect(dc, panel, px(radiusPanel), c.Panel)
	p.roundFrame(dc, panel, px(radiusPanel), c.Border, 1)
	y := panel.Top + px(4)
	for i, a := range opts {
		row := box(panel.Left+px(4), y, panel.Right-panel.Left-px(8), rowH)
		if d.hoverIn(row) {
			p.roundRect(dc, row, px(radiusControl), c.Hover)
		}
		cur := false
		if s := d.app.currentSession(); s != nil && s.assetID == a.id {
			cur = true
			p.roundRect(dc, row, px(radiusControl), c.Selected)
		}
		// 环境点 + 名称
		dotColor := c.Success
		if a.env == envProd {
			dotColor = c.Warning
		}
		p.dot(dc, row.Left+px(12), row.Top+px(14), px(3), dotColor)
		nameColor := c.Text
		p.textLeft(dc, box(row.Left+px(22), row.Top+px(4), row.Right-row.Left-px(96), px(18)), p.body, nameColor, a.name)
		// 第二行：驱动 / 库，末位只读标记
		sub := a.driver + "  /  " + a.db
		p.textLeft(dc, box(row.Left+px(22), row.Top+px(21), row.Right-row.Left-px(96), px(16)), p.status, c.Muted, sub)
		badgeX := row.Right - px(52)
		if a.readOnly {
			bt := box(badgeX, row.Top+px(11), px(44), px(18))
			p.roundRect(dc, bt, px(9), c.SuccessBg)
			p.textCenter(dc, bt, p.status, c.Success, "只读")
		}
		if cur {
			p.textRight(dc, box(row.Right-px(24), row.Top, px(18), rowH), p.status, c.Accent, "✓")
		}
		d.hits.addFocus(row, act("conn-pick", "", i), a.name)
		y += rowH
	}
	_ = anchorRight
}

// connPickerRect 返回下拉面板矩形（供命中/测试）。
func (d *nativeWindow) connPickerRect() wapi.RECT {
	l := d.layout
	rowH := d.px(40)
	n := int32(len(d.sqlConnOptions()))
	if n == 0 {
		n = 1
	}
	selW := min(d.px(200), (l.toolbar.Right-l.toolbar.Left)/3)
	selLeft := l.toolbar.Right - d.px(12) - selW
	return box(selLeft, l.toolbar.Bottom+d.px(2), d.px(280), n*rowH+d.px(8))
}
