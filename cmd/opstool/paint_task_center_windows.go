package main

// G-TC-M2 · 下载任务中心（SSH 页只读面板，零拨号）。
//
// 列表与详情读取内核内存登记（TaskViews/TaskView 的脱敏投影）：冷重开
// 后与磁盘一致，查询不触发连接或自动重试。布局沿用审计模块的列表+右
// 侧详情列模式；状态配色沿用项目状态令牌。

import (
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/ssh"
)

// taskViewsSafe 返回任务视图快照（桥缺席或任务库不可用时为空，不拨号）。
func (d *nativeWindow) taskViewsSafe() []ssh.TaskView {
	if d.sshLive == nil || d.sshLive.transfer == nil {
		return nil
	}
	return d.sshLive.transfer.TaskViews()
}

// taskStateColor 沿用项目状态令牌映射任务状态。
func taskStateColor(c colorToken, st ssh.TaskState) uint32 {
	switch st {
	case ssh.TaskSucceeded:
		return c.Success
	case ssh.TaskInFlight:
		return c.Accent
	case ssh.TaskCanceled, ssh.TaskConflict, ssh.TaskCommitUnknown:
		return c.Warning
	case ssh.TaskFailed:
		return c.Danger
	}
	return c.Muted
}

// shortTransferID 截短运行身份展示（详情仍保留完整任务 ID）。
func shortTransferID(id string) string {
	if len(id) <= 16 {
		return id
	}
	return id[:16] + "…"
}

// paintTaskCenter 绘制下载任务中心：左侧列表 + 右侧详情列（选中时）。
func (d *nativeWindow) paintTaskCenter(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	s := &d.app.ssh
	p.fillRect(dc, r, c.Canvas)
	p.frame(dc, r, c.SoftBorder)
	views := d.taskViewsSafe()
	s.downloadsRows = views
	// 本帧命中矩形（滚轮路由用）。
	d.taskCenterHitRect = r
	d.taskCenterDetailHitRect = wapi.RECT{}

	listR := r
	if s.downloadsSel >= 0 && s.downloadsSel < len(views) {
		detail := historySideDetailRect(r, px)
		listR = box(r.Left, r.Top, detail.Left-px(12)-r.Left, r.Bottom-r.Top)
		d.taskCenterDetailHitRect = detail
		d.paintTaskCenterDetail(dc, detail, views[s.downloadsSel])
	}
	if listR.Right-listR.Left < px(360) {
		return // 窄窗：只保留详情
	}
	d.paintTaskCenterList(dc, listR)
}

// paintTaskCenterList 绘制任务列表（文件/来源/状态/更新时间；滚动窗口）。
func (d *nativeWindow) paintTaskCenterList(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	s := &d.app.ssh
	views := s.downloadsRows

	// 表头。
	headerH := px(30)
	header := box(r.Left, r.Top, r.Right-r.Left, headerH)
	p.fillRect(dc, header, c.Raised)
	p.hLine(dc, header.Left, header.Bottom-1, header.Right-header.Left, c.Border)
	cols := []struct {
		label string
		w     int32
	}{{"文件", 0}, {"来源", px(190)}, {"状态", px(120)}, {"更新时间", px(112)}}
	hx := header.Left
	for i, col := range cols {
		var cr wapi.RECT
		if i == len(cols)-1 {
			cr = box(hx, header.Top, header.Right-hx, headerH)
		} else {
			cr = box(hx, header.Top, col.w, headerH)
			hx += col.w
		}
		if i == 0 {
			cr = box(cr.Left+px(10), cr.Top, cr.Right-cr.Left-px(10), headerH)
		}
		p.textLeft(dc, cr, p.tableHead, c.Muted, col.label)
	}

	// 行区（滚动窗口）。
	body := box(r.Left, header.Bottom, r.Right-r.Left, r.Bottom-header.Bottom)
	rowH := d.preferenceRowHeight(tableRowHeight)
	if len(views) == 0 {
		drawEmptyState(dc, p, c, body, "暂无下载任务",
			"在 SFTP 面板发起的下载会登记为任务，重启后仍可在此查看与恢复。")
		return
	}
	visible := int((body.Bottom - body.Top) / rowH)
	if visible < 1 {
		visible = 1
	}
	maxStart := len(views) - visible
	if maxStart < 0 {
		maxStart = 0
	}
	if s.downloadsScroll > maxStart {
		s.downloadsScroll = maxStart
	}
	if s.downloadsScroll < 0 {
		s.downloadsScroll = 0
	}
	for i := s.downloadsScroll; i < len(views) && i-s.downloadsScroll < visible; i++ {
		v := views[i]
		y := body.Top + int32(i-s.downloadsScroll)*rowH
		lineR := box(body.Left, y, body.Right-body.Left, rowH)
		if s.downloadsSel == i {
			p.fillRect(dc, lineR, c.Selected)
		} else if d.hoverIn(lineR) {
			p.fillRect(dc, lineR, c.Hover)
		}
		// 文件（远端源名 + 本地目标名）。
		fileR := box(lineR.Left+px(10), lineR.Top, lineR.Right-lineR.Left-px(10)-cols[1].w-cols[2].w-cols[3].w, rowH)
		p.textLeft(dc, fileR, p.table, c.Text, v.FileName)
		// 来源。
		srcR := box(fileR.Right+px(6), lineR.Top, cols[1].w-px(6), rowH)
		p.textLeft(dc, srcR, p.table, c.Muted, v.HostDisplay)
		// 状态徽标。
		badgeR := box(srcR.Right+px(6), lineR.Top+(rowH-px(20))/2, cols[2].w-px(12), px(20))
		drawMiniBadge(dc, p, c, badgeR, v.StateText, taskStateColor(c, v.State))
		// 更新时间。
		upR := box(badgeR.Right+px(6), lineR.Top, lineR.Right-badgeR.Right-px(10), rowH)
		p.textLeft(dc, upR, p.table, c.Muted, v.UpdatedAt.Local().Format("01-02 15:04:05"))

		d.hits.addFocus(lineR, act("dl-row", "", i), "打开任务详情 "+v.TaskID)
		drawCrispHLine(p, dc, lineR.Left, lineR.Bottom-1, lineR.Right-lineR.Left, c.SoftBorder)
	}
}

// paintTaskCenterDetail 绘制只读详情（任务身份、状态、结束原因、尝试链
// 与审计状态；长内容滚轮滚动，M3 在此追加重试/重新确认/取消操作）。
func (d *nativeWindow) paintTaskCenterDetail(dc uintptr, r wapi.RECT, v ssh.TaskView) {
	p, c, px := d.painter, d.painter.col(), d.px
	s := &d.app.ssh
	p.fillRect(dc, r, c.Panel)
	p.frame(dc, r, c.Border)
	in := box(r.Left+px(14), r.Top+px(12), r.Right-r.Left-px(28), r.Bottom-r.Top-px(24))
	y := in.Top - int32(s.downloadsDetailScroll)
	row := func(label, value string, valueColor uint32, mono bool) {
		lr := box(in.Left, y, in.Right-in.Left, px(18))
		p.textLeft(dc, lr, p.status, c.Muted, label)
		vr := box(in.Left+px(96), y, in.Right-in.Left-px(96), px(20))
		font := p.table
		if mono {
			font = p.tableMono
		}
		p.textLeft(dc, vr, font, valueColor, value)
		y += px(24)
	}
	// 标题 + 关闭。
	title := box(in.Left, y, in.Right-in.Left-px(40), px(22))
	p.textLeft(dc, title, p.panelTitle, c.Text, "任务详情")
	cl := box(in.Right-px(28), y, px(28), px(22))
	drawSecondaryButton(dc, p, c, cl, "×", true, d.hoverIn(cl))
	d.hits.add(cl, act("taskcenter-detail-close", "", 0), "关闭详情")
	y += px(30)

	row("任务 ID", v.TaskID, c.Text, true)
	drawMiniBadge(dc, p, c, box(in.Left+px(96), y-px(4), px(150), px(20)), v.StateText, taskStateColor(c, v.State))
	y += px(30)
	row("结束原因", ellipsisRunes(v.LastErr, 46), c.Muted, false)
	row("来源", v.HostDisplay, c.Text, false)
	row("远端文件", ellipsisRunes(v.RemotePath, 46), c.Text, false)
	row("本地目标", ellipsisRunes(v.LocalPath, 46), c.Text, false)
	overwrite := "不覆盖（目标存在则冲突）"
	if v.Overwrite {
		overwrite = "已授权覆盖"
	}
	row("覆盖授权", overwrite, c.Muted, false)
	row("登记时间", v.CreatedAt.Local().Format("2006-01-02 15:04:05"), c.Muted, false)
	row("最近更新", v.UpdatedAt.Local().Format("2006-01-02 15:04:05"), c.Muted, false)
	if v.TempEvidence {
		row("恢复材料", "保留（提交状态未知时请先核对本地文件）", c.Warning, false)
	} else {
		row("恢复材料", "无", c.Muted, false)
	}
	y += px(8)
	p.hLine(dc, in.Left, y, in.Right-in.Left, c.SoftBorder)
	y += px(10)
	sec := box(in.Left, y, in.Right-in.Left, px(20))
	p.textLeft(dc, sec, p.tableHead, c.Text, "尝试链")
	y += px(26)
	if len(v.Attempts) == 0 {
		er := box(in.Left, y, in.Right-in.Left, px(18))
		p.textLeft(dc, er, p.status, c.Muted, "尚无尝试")
		y += px(22)
	}
	for i := range v.Attempts {
		att := v.Attempts[i]
		lr := box(in.Left, y, in.Right-in.Left, px(18))
		p.textLeft(dc, lr, p.table, c.Text, "#"+itoa(att.Index)+" "+shortTransferID(att.TransferID))
		y += px(20)
		row2 := box(in.Left+px(14), y, in.Right-in.Left-px(14), px(18))
		audit := "审计待对账"
		if att.AuditWritten {
			audit = "审计已写入"
		}
		info := string(att.State) + " · " + formatBytes(att.Bytes) + " · " + audit
		p.textLeft(dc, row2, p.status, taskStateColor(c, att.State), info)
		y += px(22)
		if att.ErrMessage != "" {
			er2 := box(in.Left+px(14), y, in.Right-in.Left-px(14), px(18))
			p.textLeft(dc, er2, p.status, c.Muted, ellipsisRunes(att.ErrMessage, 52))
			y += px(20)
		}
	}
	// 滚动上限（本帧内容高度超出面板时允许滚动；操作行固定占位）。
	limit := y + int32(s.downloadsDetailScroll) - r.Bottom + px(24)
	if limit < 0 {
		limit = 0
	}
	s.downloadsDetailLimit = limit
	if s.downloadsDetailScroll > limit {
		s.downloadsDetailScroll = limit
	}
	d.paintTaskCenterActions(dc, r, v)
}

// paintTaskCenterActions 绘制固定底部的恢复操作行（G-TC-M3）：取消只
// 作用于当前在途尝试；冲突先重新确认覆盖再重试；重复点击由内核幂等与
// 状态守卫拦截。
func (d *nativeWindow) paintTaskCenterActions(dc uintptr, r wapi.RECT, v ssh.TaskView) {
	p, c, px := d.painter, d.painter.col(), d.px
	actR := box(r.Left+px(14), r.Bottom-px(48), r.Right-r.Left-px(28), px(36))
	p.hLine(dc, actR.Left, actR.Top-px(8), actR.Right-actR.Left, c.SoftBorder)
	ax := actR.Left
	if v.InFlight != "" {
		btn := box(ax, actR.Top+px(4), px(120), px(28))
		drawSecondaryButton(dc, p, c, btn, "取消当前尝试", true, d.hoverIn(btn))
		d.hits.addFocus(btn, act("dl-cancel", "", 0), "取消当前在途尝试")
		ax += px(128)
	}
	switch v.State {
	case ssh.TaskFailed, ssh.TaskCanceled, ssh.TaskCommitUnknown:
		btn := box(ax, actR.Top+px(4), px(72), px(28))
		drawSecondaryButton(dc, p, c, btn, "重试", true, d.hoverIn(btn))
		d.hits.addFocus(btn, act("dl-retry", "", 0), "显式重试（新 TransferID，从头下载）")
		ax += px(80)
		if v.State == ssh.TaskCommitUnknown {
			hint := box(ax, actR.Top+px(10), actR.Right-ax, px(24))
			p.textLeft(dc, hint, p.status, c.Warning, "提交状态未知：请先核对本地文件再重试")
		}
	case ssh.TaskConflict:
		btn := box(ax, actR.Top+px(4), px(132), px(28))
		drawSecondaryButton(dc, p, c, btn, "重新确认覆盖", true, d.hoverIn(btn))
		d.hits.addFocus(btn, act("dl-reconfirm", "", 0), "重新绑定覆盖授权到目标当前内容")
		ax += px(140)
		hintText := "重新确认后可重试"
		if v.Overwrite {
			// 已重新确认（或任务本就授权）：允许重试；内核仍复核指纹。
			rb := box(ax, actR.Top+px(4), px(72), px(28))
			drawSecondaryButton(dc, p, c, rb, "重试", true, d.hoverIn(rb))
			d.hits.addFocus(rb, act("dl-retry", "", 0), "重试（内核复核目标指纹）")
			ax += px(80)
			hintText = "已重新确认覆盖，可重试"
		}
		hint := box(ax, actR.Top+px(10), actR.Right-ax, px(24))
		p.textLeft(dc, hint, p.status, c.Muted, hintText)
	}
}

// ellipsisRunes 按 rune 截断并加省略号（审计详情同款策略）。
func ellipsisRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
