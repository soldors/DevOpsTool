package main

import "github.com/twgh/xcgui/wapi"

type connPickerState struct {
	open   bool
	offset int
}

func (d *nativeWindow) sqlConnCount() int {
	n := 0
	for _, a := range d.app.assets {
		if a.kind == moduleSQL {
			n++
		}
	}
	return n
}

func (d *nativeWindow) sqlConnOptions() []*asset {
	var out []*asset
	for i := range d.app.assets {
		if d.app.assets[i].kind == moduleSQL {
			out = append(out, &d.app.assets[i])
		}
	}
	return out
}

func (d *nativeWindow) connPickerOpen() {
	s := d.app.currentSession()
	if s == nil || sqlConnectionFrozen(s.status) || d.sqlConnCount() == 0 {
		return
	}
	d.dismissSQLCompletion()
	if d.find.open {
		d.sqlFindClose()
		if d.hwnd != 0 {
			wapi.SetFocus(d.hwnd)
		}
	}
	d.connPicker = connPickerState{open: true}
	d.relayout()
}

func (d *nativeWindow) connPickerClose() {
	d.connPicker = connPickerState{}
	d.relayout()
}

func (d *nativeWindow) connPickerToggle() {
	if d.connPicker.open {
		d.connPickerClose()
	} else {
		d.connPickerOpen()
	}
}

func sqlConnectionFrozen(s status) bool {
	return s == statusRunning || s == statusConnecting || s == statusCanceling
}

func (d *nativeWindow) connPickerChoose(idx int) bool {
	opts := d.sqlConnOptions()
	s := d.app.currentSession()
	if idx < 0 || idx >= len(opts) || s == nil {
		return false
	}
	if sqlConnectionFrozen(s.status) {
		d.setToast("查询运行中，连接已冻结")
		d.connPickerClose()
		return false
	}
	if s.assetID != opts[idx].id || s.queryDatabase != "" {
		s.assetID, s.result, s.status, s.view = opts[idx].id, nil, statusIdle, defaultView()
		s.queryDatabase = ""
		// 显式切换执行目标：状态栏立即跟随新连接。
		d.refreshConnectionStatusBar()
		d.setToast("执行目标已切换到 " + opts[idx].name)
	}
	d.connPickerClose()
	return true
}

func (d *nativeWindow) connPickerPageSize(count int) int {
	r := d.layout.connPicker
	h := r.Bottom - r.Top
	if h >= int32(count)*d.px(40)+d.px(8) {
		return max(1, count)
	}
	return max(1, int((h-d.px(34))/d.px(40)))
}

func (d *nativeWindow) connPickerShift(dir int) {
	n := d.sqlConnCount()
	size := d.connPickerPageSize(n)
	d.connPicker.offset = max(0, min(n-size, d.connPicker.offset+dir*size))
	d.invalidate()
}

func (d *nativeWindow) paintConnPicker(dc uintptr) {
	panel := d.layout.connPicker
	if !d.connPicker.open || panel.Bottom <= panel.Top {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	opts := d.sqlConnOptions()
	size := d.connPickerPageSize(len(opts))
	start := max(0, min(len(opts)-size, d.connPicker.offset))
	d.connPicker.offset = start
	p.roundRect(dc, panel, px(radiusPanel), c.Panel)
	p.roundFrame(dc, panel, px(radiusPanel), c.Border, 1)
	rowH, y := px(40), panel.Top+px(4)
	for i := start; i < min(len(opts), start+size); i++ {
		a := opts[i]
		row := box(panel.Left+px(4), y, panel.Right-panel.Left-px(8), rowH)
		cur := d.app.currentSession() != nil && d.app.currentSession().assetID == a.id
		if cur {
			p.roundRect(dc, row, px(radiusControl), c.Selected)
		} else if d.hoverIn(row) {
			p.roundRect(dc, row, px(radiusControl), c.Hover)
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
		d.hits.addFocus(row, act("conn-pick", a.id, i), a.name)
		y += rowH
	}
	if size < len(opts) {
		for _, button := range []struct {
			label   string
			dir     int
			enabled bool
		}{{"上一组", -1, start > 0}, {"下一组", 1, start+size < len(opts)}} {
			x := panel.Left + px(4)
			if button.dir == 1 {
				x += px(76)
			}
			r := box(x, y+px(2), px(72), px(24))
			drawSecondaryButton(dc, p, c, r, button.label, button.enabled, d.hoverIn(r))
			if button.enabled {
				d.hits.addFocus(r, act("conn-page", "", button.dir), button.label)
			}
		}
	}
}

func (d *nativeWindow) connPickerRect() wapi.RECT { return d.layout.connPicker }
