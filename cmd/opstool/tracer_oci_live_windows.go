package main

import (
	"context"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/tracer"
	"opstool/internal/adapters/tracer/ocihook"
)

// openTracerClientMenu 复用既有自绘菜单呈现本机 OCI Hook 的两种追踪入口。
func (d *nativeWindow) openTracerClientMenu(c ociClient, x, y int32) {
	items := []explorerMenuEntry{
		sshMenuSection("本机进程追踪"),
		{label: "▶ 本机 OCI 实时追踪（无需库权限）", kind: "oci-live", icon: menuIconPlay},
		{label: "▶ 通过 Oracle 会话视图追踪（免注入）", kind: "oci-session", icon: menuIconPlay},
	}
	pt := wapi.POINT{X: x, Y: y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	d.openTitledContextMenu(c.label()+" · 本机 OCI 追踪", items, pt.X, pt.Y, func(choice string) {
		switch choice {
		case "oci-live":
			d.requestLocalOCIClient(c)
		case "oci-session":
			d.openOCIClient(c)
		}
	})
}

// runningLocalOCI 查找同一 (pid, created) 且仍在运行的 ModeLocalOCI 标签。
func (d *nativeWindow) runningLocalOCI(c ociClient) (*tracerSession, int) {
	for i, s := range d.app.tracer.sessions {
		if s.mode != tracer.ModeLocalOCI || s.client.pid != c.pid || s.client.created != c.created {
			continue
		}
		if s.status == tracerRecording || s.status == tracerStarting || s.status == tracerPaused {
			return s, i
		}
	}
	return nil, -1
}

// requestLocalOCIClient 是双击/右键「本机 OCI 实时追踪」的统一入口：先告知
// Hook 与敏感数据影响并确认，确认后创建不依赖 Oracle 数据库连接的会话。
func (d *nativeWindow) requestLocalOCIClient(c ociClient) {
	if c.pid == 0 {
		return
	}
	if !d.app.settings.LocalOracle.allows(c.name) {
		d.setToast("本机 Oracle 追踪已关闭或程序不在监控范围")
		return
	}
	if !c.alive() {
		d.setToast("客户端已退出或不可访问，请刷新本机客户端")
		return
	}
	if _, i := d.runningLocalOCI(c); i >= 0 {
		d.tracerActivateSession(i)
		d.app.tracer.oci.selected = c
		d.app.tracer.enabled = true
		d.setToast("已定位到正在运行的本机 OCI 追踪标签")
		d.invalidate()
		return
	}
	if d.app.tracer.ociConfirmedThisRun {
		d.openLocalOCIClient(c)
		d.setToast("已附加本机 OCI 追踪：" + c.name)
		return
	}
	msg := "将向 " + c.name + "（PID " + itoa64(int64(c.pid)) + "）挂载本机 OCI 追踪模块，直接从客户端进程记录 SQL 原文、绑定变量原文、耗时、行数与事务边界。" +
		"这些内容可能包含敏感数据，请在保存快照、复制或导出前检查。" +
		"停止追踪时仅向模块下发静默停采，不卸载目标进程内的模块；无需管理员权限。"
	d.showConfirmAccent("本机 OCI 实时追踪", msg, "开始追踪", func() {
		d.app.tracer.ociConfirmedThisRun = true
		d.openLocalOCIClient(c)
	})
}

// openLocalOCIClient 打开 ModeLocalOCI 标签并启动引擎（确认之后）。
func (d *nativeWindow) openLocalOCIClient(c ociClient) {
	if !d.app.settings.LocalOracle.allows(c.name) {
		return
	}
	if !c.alive() {
		d.setToast("客户端已退出或不可访问，请刷新本机客户端")
		return
	}
	st := &d.app.tracer
	if _, i := d.runningLocalOCI(c); i >= 0 {
		d.tracerActivateSession(i)
		st.oci.selected = c
		st.enabled = true
		d.invalidate()
		return
	}
	m := currentOracleMachine()
	sess := &tracerSession{
		id: st.nextID, engine: tracer.EngineOracle, mode: tracer.ModeLocalOCI,
		connName: c.label() + " · OCI Hook", client: c, status: tracerIdle,
		host: m.host, filter: tracer.FilterSpec{}, ring: tracer.NewRing(tracer.DefaultRingCapacity),
	}
	st.nextID++
	st.enabled = true
	sess.connName = tracerTabTitle(st.sessions, sess.connName)
	st.sessions = append(st.sessions, sess)
	d.tracerActivateSession(len(st.sessions) - 1)
	st.machine = m
	st.oci.selected = c
	st.oci.self = false
	st.selected, st.detailTab, st.scroll = 0, 0, 0
	st.view.selectedID = ""
	st.follow = true
	st.advancedOpen = false
	// 新标签从不带其它数据库会话的筛选开始，避免旧的主机/关键字条件遮住
	// 新捕获的本机 OCI 事件；用户仍可在本标签中随时重新筛选。
	st.filter = tracer.FilterSpec{}
	d.tracerFilterChanged()
	d.tracerStart(sess)
}

// startLocalOCIClientTrace 为 ModeLocalOCI 标签装配真实 OCI Hook 引擎。
// 不需要 live 数据库资产/凭据；任何失败都以中文错误进入既有 tracerFailure 流程。
func (d *nativeWindow) startLocalOCIClientTrace(sess *tracerSession) {
	if sess == nil || sess.mode != tracer.ModeLocalOCI {
		return
	}
	if !d.app.settings.LocalOracle.permitsSession(sess) {
		d.setToast("本机 Oracle 追踪已关闭或程序不在监控范围")
		return
	}
	if !sess.client.alive() {
		sess.status = tracerFailed
		sess.lastErr = "客户端已退出或不可访问，请刷新本机客户端"
		d.setToast(sess.lastErr)
		d.invalidate()
		return
	}
	if sess.impl != nil {
		d.tracerStop(sess)
	}
	host := sess.host
	if host == "" {
		host = currentOracleMachine().host
	}
	engine := ocihook.NewEngine(ocihook.Config{PID: sess.client.pid, AppName: sess.client.name, Host: host})
	ctx, cancel := context.WithCancel(context.Background())
	sess.impl, sess.cancel, sess.runCtx = engine, cancel, ctx
	sess.paused.Store(false)
	sess.started = time.Now()
	sess.notice, sess.lastErr = "", ""
	sess.status = tracerStarting
	d.invalidate()
	go func() {
		probe, done := context.WithTimeout(ctx, 15*time.Second)
		defer done()
		err := engine.Start(probe)
		d.postToUI(func() { d.tracerStarted(sess, ctx, engine, err) })
	}()
}
