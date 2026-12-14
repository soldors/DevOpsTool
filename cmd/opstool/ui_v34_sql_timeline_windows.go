package main

// ui_v34_sql_timeline_windows.go · v34 D34-02 SQL 状态时间线与失败恢复
//
// 交付：工作台内的执行状态条（已冻结目标 / 阶段 / 失败原因 / 恢复入口）。
// 约束：只用现有 RunID、运行状态与结果快照；不新增数据库执行；按钮复用既有动作
// （执行 = "run"，历史 = "restab" 2，失败详情 = "inspector"），因此无需共享 dispatch 改动。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

const v34StatusStripHeight = 26

// v34TimelineVisible 报告是否需要在结果区顶部显示执行状态条。
func v34TimelineVisible(s *session) bool {
	if s == nil {
		return false
	}
	if s.status == statusConnecting || s.status == statusRunning || s.status == statusCanceling {
		return true
	}
	if s.result != nil && (s.result.status == statusFailed || s.result.status == statusCanceled || s.result.status == statusTimeout) {
		return true
	}
	return false
}

// v34Stage 是时间线上的一段。
type v34Stage struct {
	Label  string
	Done   bool
	Active bool
}

// v34Stages 按当前会话状态推导五个阶段（排队/连接/执行/返回/终态）。
func v34Stages(s *session) []v34Stage {
	stages := []v34Stage{
		{Label: "排队"}, {Label: "连接"}, {Label: "执行"}, {Label: "返回"}, {Label: "终态"},
	}
	if s == nil {
		return stages
	}
	status := s.status
	hasResult := s.result != nil
	if hasResult {
		status = s.result.status
	}
	mark := func(n int) {
		for i := 0; i < n && i < len(stages); i++ {
			stages[i].Done = true
		}
		if n < len(stages) {
			stages[n].Active = true
		}
	}
	switch s.status {
	case statusConnecting:
		mark(1)
	case statusRunning:
		mark(2)
	case statusCanceling:
		mark(2)
		if len(stages) > 3 {
			stages[3].Active = true
		}
	}
	switch status {
	case statusDone:
		mark(5)
	case statusFailed, statusCanceled, statusTimeout:
		mark(4)
		stages[4].Done = true
		stages[4].Active = false
	}
	if s.status == statusIdle && !hasResult {
		stages[0].Active = true
	}
	return stages
}

// v34FrozenTarget 返回已冻结的执行目标展示文本（名称 + 只读/生产标记）。
func v34FrozenTarget(d *nativeWindow, s *session) string {
	if s == nil {
		return ""
	}
	a := d.app.assetFor(s.assetID)
	if a == nil {
		return "未绑定连接"
	}
	text := a.name
	if s.runID != "" {
		text += " · RunID " + shortRunID(s.runID)
	}
	if d.executionTargetReadOnly(s, a.readOnly) {
		text += " · 只读"
	}
	if a.env == envProd {
		text += " · 生产"
	}
	return text
}

func shortRunID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

// v34ErrorSummary 把失败消息压缩成一句可操作摘要（脱敏：去掉主机/口令片段）。
func v34ErrorSummary(s *session) (string, string) {
	if s == nil {
		return "", ""
	}
	msg := ""
	if s.result != nil {
		msg = s.result.message
	}
	if msg == "" {
		return "", ""
	}
	lower := strings.ToLower(msg)
	// 脱敏：去掉 password=... 与长连接串。
	if i := strings.Index(lower, "password"); i >= 0 {
		msg = msg[:i] + "password=***"
	}
	msg = redactHostPort(msg)
	kind, hint := "执行失败", "按 F5 或点“再次执行”重试"
	switch {
	case strings.Contains(lower, "connect"), strings.Contains(lower, "connection"):
		kind, hint = "连接失败", "检查网络与目标主机后重试"
	case strings.Contains(lower, "authenticat"), strings.Contains(lower, "password"):
		kind, hint = "认证失败", "核对凭据后重试"
	case strings.Contains(msg, "应用只读保护已拦截"):
		kind, hint = "只读保护拦截", "检查当前连接的只读策略"
	case strings.Contains(lower, "permission"), strings.Contains(lower, "denied"), strings.Contains(msg, "账号权限"):
		kind, hint = "权限不足", "核对账号在目标库的权限"
	case strings.Contains(lower, "syntax"), strings.Contains(lower, "syntax error"):
		kind, hint = "SQL 语法错误", "定位高亮处修改后重试"
	case strings.Contains(lower, "timeout"), strings.Contains(lower, "timed out"):
		kind, hint = "执行超时", "缩小范围或提高超时后重试"
	case strings.Contains(lower, "canceled"), strings.Contains(lower, "cancelled"):
		kind, hint = "已取消", "可继续编辑后再次执行"
	}
	short := msg
	if i := strings.IndexAny(short, "\r\n"); i >= 0 {
		short = short[:i]
	}
	if len([]rune(short)) > 60 {
		short = string([]rune(short)[:60]) + "…"
	}
	return kind + "：" + short, hint
}

func redactHostPort(msg string) string {
	// 只处理形如 host:port 的片段（避免把 SQL 里的 :: 误伤）。
	out := msg
	for {
		i := strings.Index(out, ":")
		if i <= 0 {
			break
		}
		j := i + 1
		for j < len(out) && out[j] >= '0' && out[j] <= '9' {
			j++
		}
		if j > i+1 && j-i <= 6 {
			out = out[:i] + ":***" + out[j:]
			continue
		}
		break
	}
	return out
}

// v34TimelineStrip 在结果区顶部绘制「执行状态条」：冻结目标、阶段时间线、失败摘要与恢复入口。
// 采用结果区内部偏移，不改全局布局，避免影响既有输入路由与弹层几何。
func (d *nativeWindow) v34TimelineStrip(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)
	s := d.app.currentSession()
	if s == nil {
		return
	}
	x := r.Left + px(12)
	midY := r.Top + (r.Bottom-r.Top)/2

	// 已冻结目标
	p.dot(dc, x+px(3), midY, px(3), cond(s.status == statusRunning || s.status == statusConnecting, c.Accent, c.Success))
	target := v34FrozenTarget(d, s)
	targetW := min(px(230), textWidth(dc, p.status, target)+px(8))
	p.textLeft(dc, box(x+px(12), r.Top, targetW, r.Bottom-r.Top), p.status, c.Muted, target)
	x += px(12) + targetW + px(14)

	// 阶段时间线
	stages := v34Stages(s)
	for i, st := range stages {
		if i > 0 {
			p.textLeft(dc, box(x, r.Top, px(10), r.Bottom-r.Top), p.status, c.DisabledText, "›")
			x += px(10)
		}
		w := textWidth(dc, p.status, st.Label) + px(6)
		color := c.DisabledText
		switch {
		case st.Done:
			color = c.Muted
		case st.Active:
			color = c.Accent
		}
		p.textLeft(dc, box(x, r.Top, w, r.Bottom-r.Top), p.status, color, st.Label)
		x += w + px(2)
	}

	// 失败摘要 + 恢复入口
	summary, hint := v34ErrorSummary(s)
	if summary != "" {
		x += px(12)
		avail := r.Right - px(240) - x
		if avail > px(80) {
			p.textLeft(dc, box(x, r.Top, avail, r.Bottom-r.Top), p.status, c.Danger, summary)
		}
		_ = hint
	}
	btnH := px(20)
	btnY := r.Top + (r.Bottom-r.Top-btnH)/2
	runR := box(r.Right-px(196), btnY, px(88), btnH)
	histR := box(r.Right-px(104), btnY, px(88), btnH)
	runLabel := "再次执行"
	if s.status == statusRunning || s.status == statusConnecting {
		runLabel = "运行中…"
	}
	drawSecondaryButton(dc, p, c, runR, runLabel, s.status != statusRunning && s.status != statusConnecting, d.hoverIn(runR))
	if s.status != statusRunning && s.status != statusConnecting {
		d.hits.add(runR, act("run", "", 0), "再次执行")
	}
	drawSecondaryButton(dc, p, c, histR, "执行历史", true, d.hoverIn(histR))
	d.hits.add(histR, act("restab", "", 2), "执行历史")

	// 失败详情入口（有失败原因时）
	if summary != "" {
		detail := box(r.Right-px(300), btnY, px(96), btnH)
		drawSecondaryButton(dc, p, c, detail, "失败详情", true, d.hoverIn(detail))
		d.hits.add(detail, act("inspector", "", 0), "失败详情")
	}
}

var _ = fmt.Sprintf
var _ = wapi.RECT{}
