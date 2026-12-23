package tracer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

func oracleField(row []string, i int) string {
	if i < len(row) {
		return cleanField(row[i])
	}
	return ""
}

func setOracleContainer(ev *TraceEvent, row []string, i int) {
	con := oracleField(row, i)
	if con == "" {
		return
	}
	if ev.Raw == nil {
		ev.Raw = map[string]string{}
	}
	ev.Raw["CON_ID"] = con
	if con != oracleField(row, i+1) {
		ev.Raw["REMOTE_CON"] = "1"
	}
}

func oracleScopeQuery(q, alias string, ev TraceEvent) string {
	if con := ev.Raw["CON_ID"]; con != "" {
		return strings.Replace(q, " ORDER BY ", " AND "+alias+".con_id="+itoa(parseI(con))+" ORDER BY ", 1)
	}
	return q
}

func oracleTxJoin(local, legacy bool) (string, string) {
	join := " LEFT JOIN gv$transaction t ON t.inst_id=s.inst_id AND t.addr=s.taddr"
	if local {
		join = " LEFT JOIN v$transaction t ON t.addr=s.taddr"
	}
	if !legacy {
		join += " AND t.con_id=s.con_id"
	}
	return "CASE WHEN t.addr IS NOT NULL THEN t.xidusn||'.'||t.xidslot||'.'||t.xidsqn END", join
}

const historyLimit = 500

type oracleIdentity struct {
	inst, sid, serial int64
	con, logon        string
}
type oracleInventory map[oracleIdentity]oracleSessionRow
type oracleHistory struct {
	mu                  sync.Mutex
	last                time.Time
	scope, warning      string
	prev                oracleInventory
	sessions, locks, tx []string
}

func appendHistory(lines *[]string, line string) {
	if len(*lines) >= historyLimit {
		copy(*lines, (*lines)[1:])
		*lines = (*lines)[:historyLimit-1]
	}
	*lines = append(*lines, line)
}

func (h *oracleHistory) compare(now time.Time, next oracleInventory, scope string) {
	stamp := now.Format("01-02 15:04:05")
	if h.prev == nil || h.scope != scope {
		appendHistory(&h.sessions, fmt.Sprintf("%s · %s · 建立基线 %d 个用户会话", stamp, scope, len(next)))
	} else {
		diff := func(a, b oracleInventory, kind string) {
			for k, r := range a {
				if _, ok := b[k]; ok {
					continue
				}
				appendHistory(&h.sessions, fmt.Sprintf("%s · %s · 实例 %d · CON_ID %s · SID %d,%d · %s · 登录 %s", stamp, kind, k.inst, k.con, k.sid, k.serial, oracleSessionLabel(r), k.logon))
			}
		}
		diff(h.prev, next, "疑似断开")
		diff(next, h.prev, "新见连接")
	}
	h.prev, h.scope = next, scope
}

func (e *OracleEngine) inventory(ctx context.Context, local bool) (oracleInventory, error) {
	table, inst, con := "gv$session", "s.inst_id", "s.con_id"
	if local {
		table, inst = "v$session", "TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE'))"
	}
	if e.legacy {
		con = "'—'"
	}
	tx, join := oracleTxJoin(local, e.legacy)
	if e.noTx {
		tx, join = "NULL", ""
	}
	query := oracleMarkerComment(e.cfg.Marker) + fmt.Sprintf(`SELECT %s,s.sid,s.serial#,%s,TO_CHAR(s.logon_time,'YYYY-MM-DD HH24:MI:SS'),s.username,s.machine,s.program,s.event,
 s.blocking_instance,CASE WHEN s.blocking_session_status='VALID' THEN s.blocking_session END,s.state,s.sql_id,%s,s.status,COUNT(*) OVER()
 FROM %s s%s WHERE s.type='USER' AND (%s<>TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE')) OR s.sid<>TO_NUMBER(SYS_CONTEXT('USERENV','SID')))
 AND ROWNUM<=10001`, inst, con, tx, table, join, inst)
	next := oracleInventory{}
	var total int64
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, query, func(_ []string, v []string) error {
		if len(v) < 16 || parseI(v[0]) <= 0 || parseI(v[1]) <= 0 || v[2] == "" || v[3] == "" || v[4] == "" {
			return fmt.Errorf("会话标识不完整")
		}
		total = parseI(v[15])
		if total > 10000 || total < 1 {
			return fmt.Errorf("会话快照超限或计数无效")
		}
		id := oracleIdentity{parseI(v[0]), parseI(v[1]), parseI(v[2]), v[3], v[4]}
		details := make([]string, 12)
		details[11] = id.con
		next[id] = oracleSessionRow{inst: id.inst, sid: id.sid, serial: id.serial, details: details, username: cleanField(v[5]), machine: cleanField(v[6]), program: cleanField(v[7]), waitEvent: cleanField(v[8]), blockInst: parseI(v[9]), blockSID: parseI(v[10]), state: v[11], sqlID: cleanField(v[12]), status: v[14], xid: cleanField(v[13])}
		return nil
	})
	if err == nil && int64(len(next)) != total {
		err = fmt.Errorf("会话快照不完整")
	}
	if err == nil {
		err = ctx.Err()
	}
	return next, err
}

// Poll is serial. Keep database calls outside the UI snapshot lock.
func (e *OracleEngine) sampleHistory(ctx context.Context, mode Mode, events []TraceEvent) {
	e.mu.Lock()
	h, local := e.history, e.useV
	e.mu.Unlock()
	if h == nil {
		return
	}
	now := time.Now()
	h.mu.Lock()
	for _, ev := range events {
		if ev.Blocker != "" || ev.Raw["STATE"] == "WAITING" && strings.HasPrefix(ev.WaitType, "enq:") {
			appendHistory(&h.locks, fmt.Sprintf("%s · 实例 %d C%s SID %d,%s · %s · %s 秒 · %s · %s", ev.At.Format("01-02 15:04:05.000"), ev.InstanceID, ev.Raw["CON_ID"], ev.SPID, ev.Raw["SERIAL#"], ev.WaitType, ev.Raw["SECONDS_IN_WAIT"], ev.SQLID, ev.Blocker))
		}
		if xid := ev.Raw["XID"]; xid != "" {
			appendHistory(&h.tx, fmt.Sprintf("%s · 实例 %d C%s SID %d,%s · XID %s · SQL_ID %s · %s", ev.At.Format("01-02 15:04:05.000"), ev.InstanceID, ev.Raw["CON_ID"], ev.SPID, ev.Raw["SERIAL#"], xid, ev.SQLID, ev.Summary(80)))
		}
	}
	if now.Sub(h.last) < 5*time.Second {
		h.mu.Unlock()
		return
	}
	h.last = now
	h.mu.Unlock()
	sub, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	next, err := e.inventory(sub, local)
	if isOraclePermissionError(err) && !e.noTx && sub.Err() == nil {
		e.noTx = true
		next, err = e.inventory(sub, local)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.warning = "会话快照失败，保留上次基线 · " + err.Error()
		return
	}
	scope := "GV$SESSION"
	if local {
		scope = "V$SESSION · 仅当前实例"
	}
	if e.legacy {
		scope += " · 无容器列"
	}
	h.warning = ""
	if e.noTx {
		h.warning = "事务视图不可用，未关联 XID"
	}
	h.compare(now, next, scope)

	rows := make([]oracleSessionRow, 0, len(next))
	for _, r := range next {
		rows = append(rows, r)
	}
	chains := oracleChains(rows)
	for k, r := range next {
		locked := r.blockSID > 0 || r.state == "WAITING" && strings.HasPrefix(r.waitEvent, "enq:")
		if !locked && (r.xid == "" || mode == ModeSessionV && r.status == "ACTIVE") {
			continue
		}
		prefix := fmt.Sprintf("%s · 快照 · 实例 %d C%s SID %d,%d · ", now.Format("01-02 15:04:05"), k.inst, k.con, k.sid, k.serial)
		if locked {
			appendHistory(&h.locks, prefix+r.waitEvent+" · "+r.sqlID+" · "+chains[oracleSID{k.inst, k.sid}])
		}
		if r.xid != "" && (mode == ModeSQLV || r.status != "ACTIVE") {
			line := prefix + "XID " + r.xid + " · " + r.status
			if r.status == "ACTIVE" && r.sqlID != "" {
				line += " · SQL_ID " + r.sqlID
			}
			appendHistory(&h.tx, line)
		}
	}
}

func (e *OracleEngine) OracleHistory() map[string][]string {
	e.mu.Lock()
	h := e.history
	e.mu.Unlock()
	if h == nil || !e.cfg.DeepDiagnostics {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string][]string{}
	for kind, lines := range map[string][]string{"sessions": h.sessions, "waits": h.locks, "xids": h.tx} {
		header := h.scope + " · 会话快照间隔 ≥5 秒 · 每类保留最近 500 条 · 短事件可能漏采"
		if h.warning != "" {
			header += " · " + h.warning
		}
		out[kind] = []string{header}
		if len(lines) == 0 {
			out[kind] = append(out[kind], "暂无观测记录")
		}
		for i := len(lines) - 1; i >= 0; i-- {
			out[kind] = append(out[kind], lines[i])
		}
	}
	return out
}

// Compare only actual deltas. Session samples and cursor lifetime counters are observations.
func OraclePlanComparison(events []TraceEvent) []string {
	type stats struct {
		samples           int
		exec, gets, reads int64
		ms                float64
		first, last       time.Time
	}
	groups := map[string]map[string]*stats{}
	for _, ev := range events {
		plan := ev.Raw["PLAN"]
		if ev.SQLID == "" || plan == "" || plan == "0" {
			continue
		}
		key := fmt.Sprintf("SQL_ID %s · 实例 %d · CON_ID %s", ev.SQLID, ev.InstanceID, ev.Raw["CON_ID"])
		g := groups[key]
		if g == nil {
			g = map[string]*stats{}
			groups[key] = g
		}
		if prev := ev.Raw["PREV_PLAN"]; prev != "" && g[prev] == nil {
			g[prev] = &stats{}
		}
		s := g[plan]
		if s == nil {
			s = &stats{}
			g[plan] = s
		}
		if s.samples == 0 {
			s.first = ev.At
		}
		s.last = ev.At
		s.samples++
		if ev.OracleSample == "增量" {
			s.exec += ev.Executions
			s.ms += ev.DurationMS
			s.gets += ev.BufferGets
			s.reads += ev.DiskReads
		}
	}
	keys := []string{}
	for key, g := range groups {
		if len(g) > 1 {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	out := []string{"标签缓存内多计划对比 · 同时存在的子游标也可能使用不同计划 · 均值仅按增量计算"}
	if len(keys) == 0 {
		return append(out, "暂无同实例、同容器、同 SQL_ID 的多个计划哈希")
	}
	for _, key := range keys {
		if len(out) > 1000 {
			out = append(out, "计划过多，已限制显示")
			break
		}
		out = append(out, key)
		plans := []string{}
		for plan := range groups[key] {
			plans = append(plans, plan)
		}
		slices.Sort(plans)
		for _, plan := range plans {
			if len(out) > 1000 {
				out = append(out, "计划过多，已限制显示")
				return out
			}
			s := groups[key][plan]
			line := "  PLAN " + plan
			if s.samples == 0 {
				line += " · 仅基线"
			} else {
				line += fmt.Sprintf(" · %s 至 %s · 观测 %d 条", s.first.Format("01-02 15:04:05"), s.last.Format("01-02 15:04:05"), s.samples)
			}
			if s.exec > 0 {
				n := float64(s.exec)
				line += fmt.Sprintf(" · %d 次 · 均耗 %.2f ms · 每次缓冲读 %.1f · 磁盘读 %.1f", s.exec, s.ms/n, float64(s.gets)/n, float64(s.reads)/n)
			}
			out = append(out, line)
		}
	}
	return out
}
