package main

// ssh_remotemon_windows.go · P2-2 远程主机资源监控 UI 接线。
//
// 生命周期约定：
//   - 每个会话保存用户开关、不可用状态与最近一帧指标（sshRemoteMonitorState）；
//   - 只有当前活动、已连接、位于 SSH 模块且未打开下载任务中心覆盖层时才运行；
//   - 会话切换/断开/关闭、模块切换、覆盖层开合、窗口退出都会同步停止旧运行，
//     取消 context 并调用 RemoteMonitor.Stop，避免 goroutine 泄漏；
//   - 监控器只通过会话底层客户端的独立 exec 会话采样，不接触终端 PTY；
//   - 指标回调经 postToUI 回到 UI 线程，以运行实例指针 + 会话代次隔离迟到事件。

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/twgh/xcgui/wapi"
	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/adapters/ssh"
)

const (
	sshRemoteMonitorCPUWarn    = 85.0
	sshRemoteMonitorMemDanger  = 90.0
	sshRemoteMonitorDiskDanger = 90.0
)

// sshRemoteMonitor 是 UI 侧消费的最小监控接口；*ssh.RemoteMonitor 直接满足。
// 测试可替换 sshRemoteMonitorFactory 注入假实现。
type sshRemoteMonitor interface {
	Start(ctx context.Context, emit func(ssh.RemoteMetrics))
	Stop()
	SetPaused(paused bool)
	SampleOnce(ctx context.Context) (ssh.RemoteMetrics, error)
}

// sshRemoteMonitorRun 是一次已启动的运行实例（按会话代次与运行实例双重隔离）。
type sshRemoteMonitorRun struct {
	monitor  sshRemoteMonitor
	cancel   context.CancelFunc
	gen      int
	interval time.Duration
}

// sshRemoteMonitorState 是每会话的监控 UI 状态。
type sshRemoteMonitorState struct {
	on         bool // 用户开关（失败自动停止后仍保留，用于展示不可用原因）
	failed     bool // 因远端不可用自动停止；需用户重新开关才会重试
	pending    bool // 已启动、等待首帧
	hasMetrics bool
	metrics    ssh.RemoteMetrics
	reason     string
	run        *sshRemoteMonitorRun
	strip      wapi.RECT
}

// sshRemoteMonitorFactory 是创建监控器的测试缝；生产绑定活动会话的底层客户端。
var sshRemoteMonitorFactory = func(d *nativeWindow, sess *sshSession, interval time.Duration) sshRemoteMonitor {
	client := d.sshRemoteMonitorClient(sess)
	if client == nil {
		return nil
	}
	return ssh.NewRemoteMonitor(client, interval)
}

// sshRemoteMonitorClient 取得会话底层客户端，仅用于打开独立只读 exec 会话。
func (d *nativeWindow) sshRemoteMonitorClient(sess *sshSession) *gossh.Client {
	if d == nil || sess == nil || d.sshLive == nil {
		return nil
	}
	return d.sshLive.monitorClient(sess.id)
}

// monitorClient 按 UI 会话 id 取底层 SSH 客户端；不暴露 PTY 输入通道。
func (b *sshLive) monitorClient(uiSessionID int) *gossh.Client {
	if b == nil || b.sessions == nil {
		return nil
	}
	b.mu.Lock()
	id, ok := b.uiToSSH[uiSessionID]
	b.mu.Unlock()
	if !ok {
		return nil
	}
	sess, ok := b.sessions.Get(id)
	if !ok {
		return nil
	}
	return sess.MonitorClient()
}

// sshRemoteMonitorInterval 返回经设置校验后的轮询间隔（3/5/10 秒，默认 3 秒）。
func (d *nativeWindow) sshRemoteMonitorInterval() time.Duration {
	sec := 3
	if d != nil && d.app != nil {
		switch d.app.settings.SSHRemoteMonitorIntervalSec {
		case 3, 5, 10:
			sec = d.app.settings.SSHRemoteMonitorIntervalSec
		}
	}
	return time.Duration(sec) * time.Second
}

// sshRemoteMonitorDesired 报告该会话此刻是否应运行监控。
func (d *nativeWindow) sshRemoteMonitorDesired(sess *sshSession) bool {
	if d == nil || d.app == nil || sess == nil || d.sshLive == nil {
		return false
	}
	s := &d.app.ssh
	return sess.monitor.on && !sess.monitor.failed &&
		sess == s.activeSession() && sess.status == sshConnected &&
		d.app.module == moduleSSH && !s.downloadsOpen
}

// syncSSHRemoteMonitors 把所有会话的运行态对齐到当前 UI 状态。幂等。
func (d *nativeWindow) syncSSHRemoteMonitors() {
	if d == nil || d.app == nil {
		return
	}
	s := &d.app.ssh
	active := s.activeSession()
	interval := d.sshRemoteMonitorInterval()
	for _, sess := range s.sessions {
		if sess == nil {
			continue
		}
		if d.sshRemoteMonitorDesired(sess) {
			if sess.monitor.run != nil &&
				(sess.monitor.run.gen != sess.gen || sess.monitor.run.interval != interval) {
				d.stopSSHRemoteMonitorRun(sess)
			}
			if sess.monitor.run == nil {
				d.startSSHRemoteMonitor(sess, interval)
			}
			continue
		}
		d.stopSSHRemoteMonitorRun(sess)
		if sess == active && sess.monitor.on && !sess.monitor.failed {
			switch {
			case d.sshLive == nil:
				// Demo/服务不可用：标记失败并保留原因，避免显示「正在采样」。
				sess.monitor.failed = true
				sess.monitor.reason = "远程监控仅在真实 SSH 连接可用"
				sess.monitor.hasMetrics = false
				sess.monitor.pending = false
			case sess.status != sshConnected:
				// 断开/未连接时保留监控条并给出原因；重连成功后由 sync 重新启动。
				sess.monitor.hasMetrics = false
				sess.monitor.pending = false
				sess.monitor.reason = "会话未连接"
			}
		}
	}
}

// startSSHRemoteMonitor 为会话创建并启动监控器（调用方须确保应运行）。
func (d *nativeWindow) startSSHRemoteMonitor(sess *sshSession, interval time.Duration) {
	mon := sshRemoteMonitorFactory(d, sess, interval)
	if mon == nil {
		sess.monitor.failed = true
		sess.monitor.reason = "SSH 客户端不可用"
		sess.monitor.hasMetrics = false
		sess.monitor.pending = false
		sess.monitor.run = nil
		return
	}
	parent := context.Background()
	if d.sshLive != nil && d.sshLive.ctx != nil {
		parent = d.sshLive.ctx
	}
	ctx, cancel := context.WithCancel(parent)
	run := &sshRemoteMonitorRun{monitor: mon, cancel: cancel, gen: sess.gen, interval: interval}
	sess.monitor.run = run
	sess.monitor.metrics = ssh.RemoteMetrics{}
	sess.monitor.hasMetrics = false
	sess.monitor.failed = false
	sess.monitor.reason = ""
	sess.monitor.pending = true
	uiID, gen := sess.id, sess.gen
	mon.Start(ctx, func(m ssh.RemoteMetrics) {
		d.postToUI(func() { d.onSSHRemoteMetrics(uiID, gen, run, m) })
	})
}

// onSSHRemoteMetrics 在 UI 线程应用一帧指标（按会话 + 代次 + 运行实例归属）。
func (d *nativeWindow) onSSHRemoteMetrics(uiID, gen int, run *sshRemoteMonitorRun, m ssh.RemoteMetrics) {
	sess := d.sshSessionByID(uiID)
	if sess == nil || sess.gen != gen || sess.monitor.run != run || !sess.monitor.on {
		return
	}
	if m.UnavailableReason != "" {
		// 不可用：自动停止并保留原因；不自动重试，等待用户重新开关。
		d.stopSSHRemoteMonitorRun(sess)
		sess.monitor.failed = true
		sess.monitor.reason = m.UnavailableReason
		sess.monitor.hasMetrics = false
		sess.monitor.metrics = ssh.RemoteMetrics{}
		d.invalidate()
		return
	}
	sess.monitor.metrics = m
	sess.monitor.hasMetrics = true
	sess.monitor.reason = ""
	sess.monitor.pending = false
	d.invalidate()
}

// stopSSHRemoteMonitorRun 停止并清理当前运行实例（幂等，可从 UI 线程安全调用）。
func (d *nativeWindow) stopSSHRemoteMonitorRun(sess *sshSession) {
	if sess == nil || sess.monitor.run == nil {
		return
	}
	run := sess.monitor.run
	sess.monitor.run = nil
	sess.monitor.pending = false
	// 运行已停止：旧帧不再代表当前状态，避免断开/切换后显示过期指标。
	sess.monitor.hasMetrics = false
	sess.monitor.metrics = ssh.RemoteMetrics{}
	run.cancel()
	run.monitor.Stop()
}

// stopAllSSHRemoteMonitors 停止全部会话的监控运行（不改变用户开关状态）。
func (d *nativeWindow) stopAllSSHRemoteMonitors() {
	if d == nil || d.app == nil {
		return
	}
	for _, sess := range d.app.ssh.sessions {
		d.stopSSHRemoteMonitorRun(sess)
	}
}

// toggleSSHRemoteMonitor 是 SSH 工具栏「监控」按钮与测试共用的开关入口。
func (d *nativeWindow) toggleSSHRemoteMonitor() {
	if d == nil || d.app == nil {
		return
	}
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return
	}
	if sess.monitor.on {
		d.stopSSHRemoteMonitorRun(sess)
		sess.monitor = sshRemoteMonitorState{}
		d.syncSSHActivePTY()
		d.syncSSHRemoteMonitors()
		d.invalidate()
		return
	}
	if d.sshLive == nil {
		d.setToast("远程监控仅在真实 SSH 连接可用")
		d.invalidate()
		return
	}
	if sess.status != sshConnected {
		d.setToast("请先连接会话，再开启远程监控")
		d.invalidate()
		return
	}
	sess.monitor = sshRemoteMonitorState{on: true}
	d.syncSSHActivePTY()
	d.syncSSHRemoteMonitors()
	d.invalidate()
}

// sshRemoteMonitorStripRect 返回监控条矩形；未开启时返回空矩形。
func (d *nativeWindow) sshRemoteMonitorStripRect(term wapi.RECT, sess *sshSession) wapi.RECT {
	if sess == nil || !sess.monitor.on {
		return wapi.RECT{}
	}
	height := term.Bottom - term.Top
	if height <= 0 || term.Right <= term.Left {
		return wapi.RECT{}
	}
	stripH := d.px(SSHRemoteMonitorStripHeight)
	if stripH > height {
		stripH = height
	}
	return box(term.Left, term.Top, term.Right-term.Left, stripH)
}

// sshTerminalContentRect 从终端正文区扣除监控条高度（监控关闭时原样返回）。
func (d *nativeWindow) sshTerminalContentRect(term wapi.RECT, sess *sshSession) wapi.RECT {
	if sess == nil || !sess.monitor.on {
		return term
	}
	strip := d.sshRemoteMonitorStripRect(term, sess)
	if strip.Bottom <= strip.Top {
		return term
	}
	top := strip.Bottom
	if top > term.Bottom {
		top = term.Bottom
	}
	return box(term.Left, top, term.Right-term.Left, term.Bottom-top)
}

// sshRemoteMonitorUnavailableText 返回监控条不可用/采样中的提示；ok=true 表示不可用。
func sshRemoteMonitorUnavailableText(sess *sshSession) (string, bool) {
	if sess == nil || !sess.monitor.on {
		return "", false
	}
	if sess.monitor.failed {
		if sess.monitor.reason != "" {
			return "远程监控不可用 · " + sess.monitor.reason, true
		}
		return "远程监控不可用", true
	}
	if sess.monitor.hasMetrics {
		return "", false
	}
	if sess.status != sshConnected {
		return "远程监控不可用 · 会话未连接", true
	}
	if sess.monitor.reason != "" {
		return "远程监控不可用 · " + sess.monitor.reason, true
	}
	return "正在采样远端指标…", false
}

// sshMonitorSegment 是监控条上的一个指标段（顺序即优先级）。
type sshMonitorSegment struct {
	key   string
	text  string
	color uint32
}

// formatSSHRemoteBytes 把字节数格式化为人类可读单位（1024 进制，保留一位小数）。
func formatSSHRemoteBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	v := float64(n)
	i := -1
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// formatSSHRemoteRate 把每秒字节数格式化为人类可读速率。
func formatSSHRemoteRate(perSec float64) string {
	if math.IsNaN(perSec) || math.IsInf(perSec, 0) || perSec <= 0 {
		return "0 B/s"
	}
	return formatSSHRemoteBytes(uint64(math.Round(perSec))) + "/s"
}

// sshRemoteMonitorSegments 生成完整指标段（顺序：CPU、内存、磁盘、负载、网络）。
// 阈值：CPU>=85 警告；内存>=90、磁盘>=90 危险。
func sshRemoteMonitorSegments(c colorToken, m ssh.RemoteMetrics) []sshMonitorSegment {
	cpu := c.Text
	if m.CPUPercent >= sshRemoteMonitorCPUWarn {
		cpu = c.Warning
	}
	memPct := 0.0
	if m.MemTotalBytes > 0 {
		memPct = float64(m.MemUsedBytes) * 100 / float64(m.MemTotalBytes)
		if memPct > 100 {
			memPct = 100
		}
	}
	mem := c.Text
	if memPct >= sshRemoteMonitorMemDanger {
		mem = c.Danger
	}
	disk := c.Text
	if m.DiskUsedPercent >= sshRemoteMonitorDiskDanger {
		disk = c.Danger
	}
	memText := "内存 —"
	if m.MemTotalBytes > 0 {
		memText = fmt.Sprintf("内存 %s / %s (%.0f%%)",
			formatSSHRemoteBytes(m.MemUsedBytes), formatSSHRemoteBytes(m.MemTotalBytes), memPct)
	}
	return []sshMonitorSegment{
		{key: "cpu", text: fmt.Sprintf("CPU %.0f%%", m.CPUPercent), color: cpu},
		{key: "mem", text: memText, color: mem},
		{key: "disk", text: fmt.Sprintf("磁盘 / %.0f%%", m.DiskUsedPercent), color: disk},
		{key: "load", text: fmt.Sprintf("负载 %.2f", m.Load1), color: c.Muted},
		{key: "net", text: fmt.Sprintf("↓ %s ↑ %s", formatSSHRemoteRate(m.NetRxBytesPerSec), formatSSHRemoteRate(m.NetTxBytesPerSec)), color: c.Muted},
	}
}

// foldSSHMonitorSegments 在可用宽度内按优先级折叠：先丢网络，再负载、磁盘、内存；
// 连 CPU 都放不下时返回 nil，绝不绘制被裁切的文本。
func foldSSHMonitorSegments(segs []sshMonitorSegment, avail, gap int32, measure func(string) int32) []sshMonitorSegment {
	if avail <= 0 || len(segs) == 0 || measure == nil {
		return nil
	}
	out := append([]sshMonitorSegment(nil), segs...)
	total := func(list []sshMonitorSegment) int32 {
		w := int32(0)
		for i, seg := range list {
			if i > 0 {
				w += gap
			}
			w += measure(seg.text)
		}
		return w
	}
	for len(out) > 0 && total(out) > avail {
		drop := -1
		for i := len(out) - 1; i >= 0; i-- {
			switch out[i].key {
			case "net", "load", "disk", "mem":
				drop = i
			}
			if drop >= 0 {
				break
			}
		}
		if drop < 0 {
			return nil
		}
		out = append(out[:drop], out[drop+1:]...)
	}
	return out
}

// paintSSHRemoteMonitorStrip 绘制终端正文区顶部的单行监控条。
func (d *nativeWindow) paintSSHRemoteMonitorStrip(dc uintptr, r wapi.RECT, sess *sshSession) {
	if sess == nil || !sess.monitor.on || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Panel)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)
	textR := box(r.Left+px(14), r.Top, r.Right-r.Left-px(28), r.Bottom-r.Top)
	if textR.Right <= textR.Left {
		return
	}
	if msg, warn := sshRemoteMonitorUnavailableText(sess); msg != "" {
		ink := c.Muted
		if warn {
			ink = c.Warning
		}
		p.textLeft(dc, textR, p.status, ink, msg)
		return
	}
	gap := px(14)
	measure := func(s string) int32 { return textWidth(dc, p.status, s) }
	visible := foldSSHMonitorSegments(sshRemoteMonitorSegments(c, sess.monitor.metrics), textR.Right-textR.Left, gap, measure)
	x := textR.Left
	for _, seg := range visible {
		w := measure(seg.text)
		if w <= 0 || x+w > textR.Right {
			break
		}
		p.textLeft(dc, box(x, textR.Top, w, textR.Bottom-textR.Top), p.status, seg.color, seg.text)
		x += w + gap
	}
}
