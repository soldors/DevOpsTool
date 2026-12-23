package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unicode/utf16"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
)

type oracleDiagnosticView struct {
	open    bool
	title   string
	lines   []string
	request *tracer.TraceEvent
	wrapped []string
	width   int
	font    uintptr
}

type oracleCapture struct {
	owner  *tracerSession
	cancel context.CancelFunc
	done   chan struct{}
	target string
	status string
}

func (d *nativeWindow) paintOracleDiagnosticBar(dc uintptr, r wapi.RECT, s *tracerSession) {
	p, px, pal := d.painter, d.px, d.ws()
	p.fillRect(dc, r, pal.Surface2)
	button := func(label, kind string, ink uint32) {
		w := textWidth(dc, p.status, label) + px(18)
		if r.Left+w > r.Right {
			return
		}
		b := box(r.Left, r.Top, w, r.Bottom-r.Top)
		if d.hoverIn(b) {
			p.roundRect(dc, b, px(RadiusControl), p.col().Hover)
		}
		p.textCenter(dc, b, p.status, ink, label)
		d.hits.addFocus(b, act(kind, "", 0), label)
		r.Left = b.Right + px(4)
	}
	button("Oracle 诊断 ▾", "tracer-oracle-menu", pal.Accent)
	text := "执行计划 · 锁定对象 · 资源排行 · 指定会话 SQL Trace"
	if s.machine != nil {
		text = "本机 " + s.machine.host + " · 按主机名或本机地址匹配 · 含近期上一条 SQL，可能漏采"
		if s.client.pid != 0 {
			text = s.client.label() + " · " + s.machine.host + " · Oracle 会话采样，可能漏采"
		}
	} else if !d.app.settings.LocalOracle.Disabled && s.assetID != "" && s.status != tracerReplay {
		button("本机会话", "tracer-oracle-machine", pal.Accent)
		if s.mode == tracer.ModeSQLV {
			text = "V$SQL 为共享统计，按本机筛选请打开「本机会话」"
		}
	}
	if s.status == tracerReplay {
		text = "离线回放 · 资源排行 · 导入 .trc"
	}
	if s.mode == tracer.ModeLocalOracle && s.status != tracerReplay {
		text = "仅 OpsTool SQL 工作区 · 客户端耗时 · SQL 原文可能含敏感数据"
		if n := s.ring.Total() - int64(s.ring.Len()); n > 0 {
			text = "已淘汰 " + itoa64(n) + " 条旧记录 · " + text
		}
	}
	if s.mode == tracer.ModeLocalOCI && s.status != tracerReplay {
		if s.status == tracerFailed {
			text = "OCI Hook 失败：" + firstNonEmpty(s.lastErr, "注入或连接失败") + " · 可改用免注入的数据库会话视图"
		} else {
			text = "本机 OCI Hook · 客户端进程内拦截 · SQL/绑定变量原文可能含敏感数据"
		}
		if s.status == tracerFailed || s.status == tracerStopped || s.status == tracerIdle {
			button("改用数据库会话视图追踪", "tracer-oci-fallback", pal.Accent)
		}
	}
	if isTracerNetMode(s.mode) && s.status != tracerReplay {
		switch s.mode {
		case tracer.ModeOracleSniff:
			text = "网络嗅探 · 仅捕获非回环明文 TNS 流量 · 需要管理员权限 · 不作自动落盘"
		case tracer.ModeOracleProxy:
			text = "TNS 代理 · 监听 " + d.tracerNetListenAddr(s) + " · 客户端改连此地址即可抓包"
			button("复制监听地址", "tracer-net-copy", pal.Accent)
		}
		if s.notice != "" {
			text = s.notice
		}
		if s.status == tracerFailed {
			text = "网络追踪失败：" + firstNonEmpty(s.lastErr, "启动失败") + " · " + text
		}
	}
	if s.tracePath != "" {
		text = s.tracePath
	}
	if s.diag.open {
		text = s.diag.title + " · 点击详情页签返回"
	}
	if c := d.app.tracer.capture; c != nil {
		button("停止 SQL Trace", "tracer-oracle-stop", p.col().Danger)
		text = c.status + " · " + c.target
	}
	if r.Right > r.Left {
		p.textLeft(dc, r, p.status, pal.Text2, text)
	}
}

func (d *nativeWindow) oracleDiagnosticMenu() {
	st := &d.app.tracer
	s := st.activeSession()
	if s == nil || s.engine != tracer.EngineOracle {
		return
	}
	ev, selected := d.tracerSelectedEvent(d.tracerVisibleEvents())
	_, live := s.impl.(*tracer.OracleEngine)
	session := live && selected && ev.OracleSample == "会话采样" && ev.SPID > 0
	items := []explorerMenuEntry{
		{label: "查看缓存执行计划", kind: "plan", disabled: !tracerActionEnabled("tracer-explain", s, ev, selected)},
		{label: "当前锁定对象", kind: "locks", disabled: !session},
		{label: "活动事务与长事务…", kind: "transactions", disabled: !live},
		{label: "资源排行", children: []explorerMenuEntry{
			{label: "总耗时", kind: "elapsed"}, {label: "CPU 时间", kind: "cpu"}, {label: "缓冲读", kind: "gets"}, {label: "磁盘读", kind: "disk"}, {label: "慢 SQL 聚合", kind: "slow"}}},
		{sep: true},
		{label: "跟踪所选 SID…", kind: "capture", disabled: !session || st.capture != nil},
		{label: "指定会话 SQL Trace…", kind: "pick-session", disabled: !live || st.capture != nil},
		{label: "停止 SQL Trace", kind: "stop", disabled: st.capture == nil},
		{label: "复制服务端跟踪文件路径", kind: "path", disabled: s.tracePath == ""},
		{label: "导入 .trc 文件…", kind: "import", disabled: st.importing},
	}
	if s.mode == tracer.ModeLocalOCI {
		items[0].label, items[0].disabled = "查看缓存执行计划（本机 OCI 不可用）", true
		items[1].label, items[1].disabled = "当前锁定对象（本机 OCI 不可用）", true
	}
	if isTracerNetMode(s.mode) {
		label := "（网络嗅探不可用）"
		if s.mode == tracer.ModeOracleProxy {
			label = "（TNS 代理不可用）"
		}
		items[0].label, items[0].disabled = "查看缓存执行计划"+label, true
		items[1].label, items[1].disabled = "当前锁定对象"+label, true
	}
	if s.mode == tracer.ModeSQLV && (live || len(s.sqlCoverage) > 0) {
		items = append([]explorerMenuEntry{{label: "采集完整性…", kind: "coverage"}}, items...)
	}
	titles := map[string]string{"sessions": "会话连接与断开（采样推断）", "waits": "锁等待历史 · 阻塞源 → 等待者", "xids": "事务关联 · 同一 XID 的会话观测", "plans": "执行计划变化对比"}
	if s.mode == tracer.ModeSessionV || s.mode == tracer.ModeSQLV {
		children := []explorerMenuEntry{}
		for _, id := range []string{"sessions", "waits", "xids", "plans"} {
			children = append(children, explorerMenuEntry{label: titles[id], kind: id, disabled: id != "plans" && !live && len(s.oracleHistory[id]) == 0})
		}
		items = append([]explorerMenuEntry{{label: "深度诊断", children: children}}, items...)
	}
	x, y := d.tracerToolbarAnchor("tracer-oracle-menu")
	d.openTitledContextMenu("Oracle 诊断", items, x, y, func(kind string) {
		if st.activeSession() != s {
			return
		}
		switch kind {
		case "plans":
			if s.ring != nil {
				d.showOracleDiagnostic(s, titles[kind], tracer.OraclePlanComparison(s.ring.Snapshot()))
			}
		case "sessions", "waits", "xids":
			lines := s.oracleHistory[kind]
			if oe, ok := s.impl.(*tracer.OracleEngine); ok {
				lines = oe.OracleHistory()[kind]
			}
			if len(lines) == 0 {
				lines = []string{"当前追踪未启用全库会话诊断"}
			}
			d.showOracleDiagnostic(s, titles[kind]+" · 打开时快照", lines)
		case "coverage":
			lines := s.sqlCoverage
			if oe, ok := s.impl.(*tracer.OracleEngine); ok {
				lines = oe.SQLCoverage()
			}
			if s.ring != nil {
				missing := 0
				for _, ev := range s.ring.Snapshot() {
					if ev.SQL == "" {
						missing++
					}
				}
				lines = append(lines, fmt.Sprintf("标签缓存 %d 条 · 缺正文 %d 条 · 已淘汰 %d 条（清屏后重新计数）", s.ring.Len(), missing, s.ring.Total()-int64(s.ring.Len())))
			}
			d.showOracleDiagnostic(s, "V$SQL 采集完整性 · 打开时快照", lines)
		case "transactions":
			d.oracleDiagnosticQuery(s, ev, kind)
		case "plan", "locks":
			d.oracleDiagnosticFor(s, ev, kind == "locks")
		case "pick-session":
			d.pickOracleSession(s)
		case "capture":
			d.confirmOracleCapture(s, ev)
		case "stop":
			if st.capture != nil {
				st.capture.cancel()
			}
		case "path":
			if setClipboardText(d.hwnd, s.tracePath) {
				d.setToast("已复制服务器上的文件路径")
			}
		case "import":
			d.importOracleTrace()
		default:
			d.oracleRank(s, kind)
		}
	})
}

func (d *nativeWindow) showOracleDiagnostic(s *tracerSession, title string, lines []string) {
	s.diag = oracleDiagnosticView{open: true, title: title, lines: lines}
	d.app.tracer.view.sql.Pos = 0
	d.invalidate()
}

func (d *nativeWindow) oracleReadDiagnostic(s *tracerSession, locks bool) {
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok {
		d.setToast("请先选择一条事件")
		return
	}
	d.oracleDiagnosticFor(s, ev, locks)
}

func (d *nativeWindow) oracleDiagnosticFor(s *tracerSession, ev tracer.TraceEvent, locks bool) {
	kind := "plan"
	if locks {
		kind = "locks"
	}
	d.oracleDiagnosticQuery(s, ev, kind)
}
func (d *nativeWindow) oracleDiagnosticQuery(s *tracerSession, ev tracer.TraceEvent, kind string) {
	engine, ok := s.impl.(*tracer.OracleEngine)
	if !ok || s.runCtx == nil {
		d.setToast("请在录制或暂停时读取 Oracle 诊断信息")
		return
	}
	title := "缓存执行计划"
	if kind == "transactions" {
		title = "活动事务与长事务"
	} else if kind == "locks" {
		title = "当前锁定对象"
	}
	d.showOracleDiagnostic(s, title, []string{"正在查询…"})
	s.diag.request = &ev
	run := s.runCtx
	go func() {
		ctx, cancel := context.WithTimeout(run, 8*time.Second)
		defer cancel()
		var lines []string
		var err error
		if kind == "transactions" {
			lines, err = engine.ReadTransactions(ctx)
		} else {
			lines, err = engine.ReadDiagnostic(ctx, ev, kind == "locks")
		}
		d.postToUI(func() {
			if run.Err() != nil || s.diag.request != &ev {
				return
			}
			if err != nil {
				lines = []string{err.Error()}
			}
			s.diag.lines = lines
			s.diag.wrapped = nil
			s.diag.request = nil
			d.invalidate()
		})
	}()
}

func (d *nativeWindow) oracleRank(s *tracerSession, metric string) {
	names := map[string]string{"elapsed": "总耗时", "cpu": "CPU", "disk": "磁盘读", "gets": "缓冲读", "slow": "慢 SQL 聚合"}
	threshold := d.app.tracer.filter.SlowThreshold()
	rows := tracer.RankOracle(d.tracerVisibleEvents(), metric, threshold)
	lines := []string{fmt.Sprintf("当前筛选快照 · 慢样本按均耗 ≥ %.1f ms 统计 · 不累加活跃会话快照", threshold)}
	if len(rows) == 0 {
		lines = append(lines, "无匹配记录。请使用 V$SQL 增量或 SQL Trace 文件。")
	}
	if len(rows) > 100 {
		lines = append(lines, "仅显示前 100 组")
		rows = rows[:100]
	}
	for i, g := range rows {
		avg := "—"
		if g.Calls > 0 {
			avg = formatFloat1(g.Elapsed / float64(g.Calls))
		}
		lines = append(lines, fmt.Sprintf("%d. %s   %d 次   总计 %.2f ms   均耗 %s ms   CPU %.2f ms   缓冲读 %d   磁盘读 %d   慢样本 %d", i+1, g.SQLID+g.Scope, g.Calls, g.Elapsed, avg, g.CPU, g.Gets, g.Reads, g.Slow), "    "+g.SQL)
	}
	d.showOracleDiagnostic(s, names[metric]+" · "+itoa(len(rows))+" 组", lines)
}

func (d *nativeWindow) paintOracleDiagnostic(dc uintptr, r wapi.RECT, s *tracerSession) {
	w := int(r.Right - r.Left - d.px(30))
	if w < 1 {
		return
	}
	if s.diag.width != w || s.diag.font != d.painter.table || s.diag.wrapped == nil {
		s.diag.width, s.diag.font = w, d.painter.table
		s.diag.wrapped = nil
		for _, line := range s.diag.lines {
			s.diag.wrapped = append(s.diag.wrapped, wrapTracerText(dc, d.painter.table, line, int32(w))...)
		}
	}
	d.paintOracleLines(dc, r, s.diag.wrapped)
}

func (d *nativeWindow) pickOracleSession(s *tracerSession) {
	engine, ok := s.impl.(*tracer.OracleEngine)
	if !ok || s.runCtx == nil {
		return
	}
	run := s.runCtx
	d.setToast("正在读取可跟踪会话…")
	go func() {
		ctx, cancel := context.WithTimeout(run, 6*time.Second)
		defer cancel()
		targets, err := engine.ListTraceTargets(ctx)
		d.postToUI(func() {
			if run.Err() != nil || s.runCtx != run || d.app.module != moduleTrace || d.app.tracer.activeSession() != s || d.modal.open || d.confirm.open || d.explorerMenu.open {
				return
			}
			if err != nil {
				d.setToast(err.Error())
				return
			}
			if len(targets) == 0 {
				d.setToast("未找到可跟踪的独立服务器会话")
				return
			}
			var items []explorerMenuEntry
			for i, t := range targets {
				items = append(items, explorerMenuEntry{kind: strconv.Itoa(i), label: fmt.Sprintf("%d,%s · %s · %s · %s · %s", t.SPID, t.Raw["SERIAL#"], t.Login, t.ClientHost, t.AppName, t.Raw["status"])})
			}
			x, y := d.tracerToolbarAnchor("tracer-oracle-menu")
			d.openTitledContextMenu("选择本实例会话 · SID,序列号", items, x, y, func(k string) {
				i, err := strconv.Atoi(k)
				if err == nil && i >= 0 && i < len(targets) && s.runCtx == run {
					d.confirmOracleCapture(s, targets[i])
				}
			})
		})
	}()
}

func (d *nativeWindow) confirmOracleCapture(s *tracerSession, ev tracer.TraceEvent) {
	engine, ok := s.impl.(*tracer.OracleEngine)
	if !ok || s.runCtx == nil {
		return
	}
	target := fmt.Sprintf("%s · 实例 %d · SID %d,%s · %s", s.connName, ev.InstanceID, ev.SPID, ev.Raw["SERIAL#"], ev.Login+" "+ev.ClientHost)
	d.showConfirmWith("开启指定会话 SQL Trace", target+"\n服务器将记录 SQL 和等待事件，可能包含敏感文本。不开启绑定值转储。60 秒后自动停止，异常断线需 DBA 核查。", "开启跟踪", func() {
		st := &d.app.tracer
		if st.activeSession() != s || st.capture != nil || s.impl != engine || s.runCtx == nil {
			return
		}
		rec, ok := d.connections().Get(s.assetID)
		if !ok || d.ResolveEffectiveReadOnly(nil, rec) != PolicyWritable || rec.ReadOnly {
			d.setToast("只读连接不能开启服务端 SQL Trace")
			return
		}
		ctx, cancel := context.WithCancel(s.runCtx)
		c := &oracleCapture{owner: s, cancel: cancel, done: make(chan struct{}), target: target, status: "正在验证会话"}
		st.capture = c
		s.tracePath = ""
		d.invalidate()
		go func() {
			defer close(c.done)
			defer cancel()
			err := engine.CaptureSession(ctx, ev, func(path string) {
				d.postToUI(func() {
					if st.capture == c {
						s.tracePath = path
						c.status = "SQL Trace 录制中（最长 60 秒）"
						d.invalidate()
					}
				})
			})
			if err != nil {
				log.Printf("Oracle SQL Trace SID %d: %v", ev.SPID, err)
			}
			d.postToUI(func() {
				if st.capture != c {
					return
				}
				st.capture = nil
				if err != nil {
					d.setToast(err.Error())
					d.showOracleDiagnostic(s, "SQL Trace 提示", []string{target, err.Error()})
				} else {
					d.setToast("SQL Trace 已停止，文件位于数据库服务器")
					d.showOracleDiagnostic(s, "SQL Trace 已停止", []string{target, s.tracePath, "从服务器取回文件后，使用「Oracle 诊断 → 导入 .trc 文件」逐次分析。"})
				}
				d.invalidate()
			})
		}()
	})
}

func (d *nativeWindow) importOracleTrace() {
	st := &d.app.tracer
	if st.importing {
		return
	}
	filter := utf16.Encode([]rune("Oracle SQL Trace (*.trc)\x00*.trc\x00所有文件\x00*.*\x00\x00"))
	path, ok := pickSSHOpenFile("", "导入 Oracle SQL Trace", &filter[0])
	if !ok {
		return
	}
	st.importing = true
	d.setToast("正在解析 SQL Trace…")
	go func() {
		var events []tracer.TraceEvent
		f, err := os.Open(path)
		if err == nil {
			events, err = tracer.ParseOracleTrace(f)
			f.Close()
		}
		d.postToUI(func() {
			st.importing = false
			if err != nil {
				d.setToast("导入失败：" + err.Error())
				return
			}
			d.loadOracleTrace(filepath.Base(path), events)
		})
	}()
}

func (d *nativeWindow) loadOracleTrace(name string, events []tracer.TraceEvent) {
	st := &d.app.tracer
	st.enabled = true
	s := &tracerSession{id: st.nextID, engine: tracer.EngineOracle, mode: tracer.ModeTraceFile, status: tracerReplay, connName: "SQL Trace · " + name, replay: events, ring: tracer.NewRing(tracer.DefaultRingCapacity)}
	st.nextID++
	st.sessions = append(st.sessions, s)
	st.active = len(st.sessions) - 1
	st.selected, st.detailTab = 0, 0
	st.follow = false
	st.view.selectedID = ""
	st.view.vbar.Pos = 0
	st.view.sql.Pos = 0
	d.setToast("已载入 " + itoa(len(events)) + " 条 SQL Trace 记录")
	d.invalidate()
}
