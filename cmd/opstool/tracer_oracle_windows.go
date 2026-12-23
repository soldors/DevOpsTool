package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
)

type oracleBindView struct {
	serverPID string
	id        string
	loading   bool
	message   string
	params    []tracer.Param
}

type oracleBindReader interface {
	ReadBindings(context.Context, tracer.TraceEvent) ([]tracer.Param, error)
}

func (d *nativeWindow) autoOracleBindings() {
	st := &d.app.tracer
	s := st.activeSession()
	if st.detailTab != 1 || s == nil || s.engine != tracer.EngineOracle || s.runCtx == nil {
		return
	}
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok || ev.ID == "" || ev.ID == s.binds.id || ev.SQLID == "" {
		return
	}
	if _, ok := s.impl.(*tracer.OracleEngine); !ok {
		return
	}
	s.binds = oracleBindView{}
	run := s.runCtx
	time.AfterFunc(250*time.Millisecond, func() {
		d.postToUI(func() {
			if run.Err() != nil || s.runCtx != run || st.activeSession() != s || st.detailTab != 1 || s.binds.id == ev.ID {
				return
			}
			if cur, ok := d.tracerSelectedEvent(d.tracerVisibleEvents()); ok && cur.ID == ev.ID {
				d.readOracleBindings()
			}
		})
	})
}

func (d *nativeWindow) readOracleBindings() {
	s := d.app.tracer.activeSession()
	if s == nil || s.binds.loading || s.runCtx == nil {
		return
	}
	reader, ok := s.impl.(oracleBindReader)
	if !ok {
		return
	}
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok || ev.SQLID == "" {
		return
	}
	run := s.runCtx
	s.binds = oracleBindView{id: ev.ID, loading: true, message: "正在读取…"}
	d.app.tracer.view.sql.Pos = 0
	d.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(run, 6*time.Second)
		defer cancel()
		params, err := reader.ReadBindings(ctx, ev)
		pid := ""
		if oe, ok := reader.(*tracer.OracleEngine); ok {
			pid = oe.ReadServerPID(ctx, ev)
		}
		d.postToUI(func() {
			if run.Err() != nil || s.runCtx != run || s.binds.id != ev.ID {
				return
			}
			s.binds = oracleBindView{id: ev.ID, params: params, serverPID: pid}
			if err != nil {
				s.binds.message = err.Error()
			} else if len(params) == 0 {
				s.binds.message = "此游标没有可用的绑定采样"
			}
			d.invalidate()
		})
	}()
}

func (d *nativeWindow) paintOracleParams(dc uintptr, r wapi.RECT, ev tracer.TraceEvent) {
	s := d.app.tracer.activeSession()
	if s == nil {
		return
	}
	p, px, pal := d.painter, d.px, d.ws()
	if r.Bottom-r.Top < px(28) {
		return
	}
	if s.mode == tracer.ModeLocalOracle {
		d.paintOracleLines(dc, r, []string{"OpsTool · PID " + itoa(ev.ClientPID) + " · " + ev.Raw["result"], "数据库 " + ev.Database + " · Schema " + ev.Schema, "读取行数 " + itoa64(ev.RowCount) + " · 未采集绑定值", "耗时为客户端请求耗时，包含连接和结果读取时间。"})
		return
	}
	if s.mode == tracer.ModeLocalOCI {
		lines := []string{
			"本机 OCI Hook · PID " + itoa(ev.ClientPID) + " · " + firstNonEmpty(ev.AppName, "—") + " @ " + firstNonEmpty(ev.ClientHost, "—"),
			"用户 " + firstNonEmpty(ev.Login, "—") + " · 服务 " + firstNonEmpty(ev.Database, "—") + " · 行数 " + itoa64(ev.RowCount) + " · 耗时 " + formatFloat1(ev.DurationMS) + " ms",
			"执行前读取的绑定变量原文；可能包含敏感数据，保存快照或导出前请检查。",
		}
		if ev.Raw["message"] != "" {
			lines = append(lines, "错误："+ev.Raw["message"])
		}
		if ev.Raw["bindsTruncated"] == "1" {
			lines = append(lines, "绑定参数超过 128 个或超出单帧上限，已截断。")
		}
		if len(ev.Params) == 0 {
			lines = append(lines, "该语句没有绑定参数（或参数已被截断/无法读取）。")
		}
		for _, prm := range ev.Params {
			lines = append(lines, prm.Name+"   "+prm.Type+"   "+prm.Value)
		}
		d.paintOracleLines(dc, r, lines)
		return
	}
	if isTracerNetMode(s.mode) {
		lines := []string{
			"Oracle " + tracer.ModeLabel(s.engine, s.mode) + " · PID " + itoa(ev.ClientPID) + " · " + firstNonEmpty(ev.AppName, "未识别程序") + " @ " + firstNonEmpty(ev.ClientHost, "—"),
			"服务 " + firstNonEmpty(ev.Database, "—") + " · 耗时 " + formatFloat1(ev.DurationMS) + " ms · 流向 " + firstNonEmpty(ev.Raw["route"], "—"),
			"网络层解析 SQL 与绑定变量；可能包含敏感数据，保存快照或导出前请检查。",
		}
		if s.notice != "" {
			lines = append(lines, s.notice)
		}
		if len(ev.Params) == 0 {
			lines = append(lines, "该语句没有解析到绑定参数（网络层仅解析可识别的 TTC 绑定记录）。")
		}
		for _, prm := range ev.Params {
			lines = append(lines, prm.Name+"   "+prm.Type+"   "+prm.Value)
		}
		d.paintOracleLines(dc, r, lines)
		return
	}
	x := r.Left + px(14)
	msg := "数据库历史采样，仅本页显示，可能与本次执行不同"
	if _, ok := s.impl.(oracleBindReader); ok && ev.SQLID != "" && s.runCtx != nil {
		btn := box(x, r.Top+px(2), px(116), px(24))
		p.textCenter(dc, btn, p.table, pal.Accent, "读取绑定采样")
		if !s.binds.loading {
			d.hits.addFocus(btn, act("tracer-oracle-binds", "", 0), "读取绑定采样")
		}
		x = btn.Right + px(8)
	} else {
		msg = "绑定采样需在录制或暂停时选中带 SQL_ID 的事件"
		if ev.OracleSample == "SQL Trace" {
			msg = "SQL Trace 文件回放 · 未导入绑定值"
		}
	}
	p.textLeft(dc, box(x, r.Top+px(2), max(0, r.Right-x-px(14)), px(24)), p.status, pal.Text3, msg)
	r.Top += px(26)
	w := r.Right - r.Left - px(28)
	if w <= 0 {
		return
	}
	var lines []string
	add := func(v string) { lines = append(lines, wrapTracerText(dc, p.table, v, w)...) }
	if s.binds.id == ev.ID && ev.ID != "" {
		if s.binds.serverPID != "" {
			add("服务端 PID " + s.binds.serverPID + "（读取时）")
		}
		if s.binds.message != "" {
			add(s.binds.message)
		}
		for _, param := range s.binds.params {
			add(param.Name + "   " + param.Type + "   " + param.Value + "   " + param.CapturedAt)
		}
	}
	if ev.OracleSample == "SQL Trace" {
		lines = nil
		add("SQL Trace · EXEC 与后续 FETCH 合计，不含 PARSE。时间按文件时间标记估算。")
		add("SID " + ev.SessionID + "   SERIAL# " + ev.Raw["SERIAL#"] + "   游标 " + ev.Raw["cursor"] + "   SQL_ID " + ev.SQLID)
		add("CPU " + formatFloat1(ev.CPUMS) + " ms   缓冲读 " + itoa64(ev.BufferGets) + "   磁盘读 " + itoa64(ev.DiskReads) + "   行数 " + itoa64(ev.RowCount))
		d.paintOracleLines(dc, r, lines)
		return
	}
	add("实例 " + itoa64(ev.InstanceID) + "   SID " + firstNonEmpty(ev.SessionID, "—") + "   SQL_ID " + ev.SQLID + "   子游标 " + itoa64(ev.ChildNumber))
	add("用户 " + firstNonEmpty(ev.Login, "—") + "   客户端 " + firstNonEmpty(ev.ClientHost, "—") + "   程序 " + firstNonEmpty(ev.AppName, "—"))
	add("服务 " + ev.Database + "   Schema " + ev.Schema + "   Module " + ev.Module)
	for _, line := range oracleContextLines(ev) {
		add(line)
	}
	if ev.Raw["ACTION"] != "" {
		add("Action " + ev.Raw["ACTION"])
	}
	if ev.OracleSample == tracer.OraclePreviousSample {
		add("空闲会话的上一条 SQL，执行耗时未知。")
	} else if ev.OracleSample == "会话采样" {
		add("SERIAL# " + ev.Raw["SERIAL#"] + "   SQL_EXEC_ID " + ev.Raw["SQL_EXEC_ID"] + "   OS 用户 " + ev.Raw["OSUSER"] + "   进程 " + ev.Raw["PROCESS"])
		add("活动时长 " + formatFloat1(ev.DurationMS) + " ms   等待 " + firstNonEmpty(ev.WaitType, "无"))
	} else {
		add(ev.OracleSample + "   CPU " + formatFloat1(ev.CPUMS) + " ms   缓冲读 " + itoa64(ev.BufferGets) + "   磁盘读 " + itoa64(ev.DiskReads) + "   行数 " + itoa64(ev.RowCount))
		add("客户端取自当前或上一条 SQL 匹配的会话，仅供参考。多会话或无匹配时留空。")
	}
	if s.notice != "" {
		add(s.notice)
	}
	d.paintOracleLines(dc, r, lines)
}

func (d *nativeWindow) paintOracleLines(dc uintptr, r wapi.RECT, lines []string) {
	px, p := d.px, d.painter
	y, h := r.Top+px(4), px(20)
	count := int((r.Bottom - y) / h)
	if count <= 0 {
		return
	}
	bar := &d.app.tracer.view.sql
	bar.Vertical = true
	bar.SetDPI(d.dpi)
	bar.SetMetrics(int64(count), int64(len(lines)), bar.Pos)
	if bar.Visible {
		bar.SetTrack(box(r.Right-px(10), y, px(10), r.Bottom-y))
		d.drawTraceBars(dc, bar)
	}
	for i := int(bar.Pos); i < min(int(bar.Pos)+count, len(lines)); i++ {
		p.textLeft(dc, box(r.Left+px(14), y, r.Right-r.Left-px(28), h), p.table, d.ws().Text, lines[i])
		y += h
	}
}

func oracleContextLines(ev tracer.TraceEvent) []string {
	var lines []string
	r := ev.Raw
	if r["CON_ID"] != "" || r["XID"] != "" {
		scope := fmt.Sprintf("实例 %d · CON_ID %s", ev.InstanceID, firstNonEmpty(r["CON_ID"], "—"))
		if r["XID"] != "" {
			scope += " · XID " + r["XID"]
		}
		lines = append(lines, scope)
	}
	if name := tracer.OracleInvocation(ev); name != "" {
		lines = append(lines, "调用文本 "+name)
	}
	for _, field := range []struct{ k, label string }{{"ENTRY", "入口"}, {"CURRENT", "当前子程序"}, {"PROGRAM", "SQL 来源"}} {
		k := field.k
		if r[k] == "" {
			continue
		}
		text := field.label + " " + firstNonEmpty(r[k+"_NAME"], "对象 "+r[k])
		if sub := r[k+"_SUB"]; sub != "" {
			text += " · 子程序 " + sub
		}
		if k == "PROGRAM" && r["LINE"] != "" {
			text += " · 第 " + r["LINE"] + " 行"
		}
		lines = append(lines, text)
	}
	if ev.ClientPID > 0 {
		lines = append(lines, "客户端 PID "+itoa(ev.ClientPID))
	}
	for _, field := range []struct{ k, label string }{{"CLIENT_IDENTIFIER", "客户端标识"}, {"PORT", "客户端端口"}, {"LOGON", "登录时间"}, {"TX", "采样时事务"}, {"LAST_ACTIVE", "数据库最后活跃"}, {"FIRST_LOAD", "首次加载"}} {
		if v := r[field.k]; v != "" {
			lines = append(lines, field.label+" "+v)
		}
	}
	if r["PLAN"] != "" {
		text := "计划哈希 " + r["PLAN"]
		if r["PREV_PLAN"] != "" {
			text += " · 上次 " + r["PREV_PLAN"] + "（已变化）"
		}
		lines = append(lines, text)
	}
	if r["FETCHES"] != "" || r["PARSES"] != "" {
		lines = append(lines, "FETCH "+firstNonEmpty(r["FETCHES"], "0")+" 次 · 解析 "+firstNonEmpty(r["PARSES"], "0")+" 次")
	}
	for _, field := range []struct{ k, label string }{{"APP_US", "应用等待"}, {"IO_US", "用户 I/O 等待"}, {"CLUSTER_US", "集群等待"}, {"CONCURRENCY_US", "并发等待"}, {"PLSQL_US", "PL/SQL 执行"}} {
		if v := r[field.k]; v != "" {
			us, _ := strconv.ParseFloat(v, 64)
			lines = append(lines, field.label+" "+formatFloat1(us/1000)+" ms")
		}
	}
	return lines
}
