package tracer

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func oracleClientPID(s string) int {
	head, _, _ := strings.Cut(strings.TrimSpace(s), ":")
	n, err := strconv.ParseUint(head, 10, 31)
	if err != nil {
		return 0
	}
	return int(n)
}

func (ev *TraceEvent) putOracle(key, value string) {
	value = cleanField(value)
	if value == "" || value == "0" {
		return
	}
	if ev.Raw == nil {
		ev.Raw = map[string]string{}
	}
	ev.Raw[key] = value
}

type oraclePerf [6]int64

func readOraclePerf(row []string) (p oraclePerf) {
	if len(row) >= 29 {
		for i, col := range []int{11, 24, 25, 26, 27, 28} {
			p[i] = parseI(row[col])
		}
	}
	return
}
func (p oraclePerf) sub(old oraclePerf) oraclePerf {
	for i := range p {
		p[i] -= old[i]
	}
	return p
}
func (p oraclePerf) attach(ev *TraceEvent, app int64) {
	for i, key := range []string{"FETCHES", "PARSES", "IO_US", "CONCURRENCY_US", "CLUSTER_US", "PLSQL_US"} {
		if p[i] > 0 {
			ev.putOracle(key, itoa(p[i]))
		}
	}
	if app > 0 {
		ev.putOracle("APP_US", itoa(app))
	}
}

func (ev *TraceEvent) oracleProgram(v []string) {
	ev.putOracle("COMMAND", v[0])
	if parseI(v[1]) > 0 {
		ev.putOracle("PROGRAM", v[1])
		ev.putOracle("LINE", v[2])
	}
}

// OracleCommand keeps the original event kind for locks, errors and snapshots.
func OracleCommand(ev TraceEvent) string {
	if ev.Engine != EngineOracle || ev.Kind != KindSQL {
		return string(ev.Kind)
	}
	switch ev.Raw["COMMAND"] {
	case "2":
		return "INSERT"
	case "3":
		return "SELECT"
	case "6":
		return "UPDATE"
	case "7":
		return "DELETE"
	case "170":
		return "CALL"
	case "189":
		return "MERGE"
	}
	sql := strings.TrimSpace(ev.SQL)
	for len(sql) > 0 {
		if strings.HasPrefix(sql, "/*") {
			_, sql, _ = strings.Cut(sql, "*/")
		} else if strings.HasPrefix(sql, "--") {
			_, sql, _ = strings.Cut(sql, "\n")
		} else {
			break
		}
		sql = strings.TrimSpace(sql)
	}
	i := 0
	for i < len(sql) && i < 12 && ((sql[i] >= 'A' && sql[i] <= 'Z') || (sql[i] >= 'a' && sql[i] <= 'z')) {
		i++
	}
	switch verb := strings.ToUpper(sql[:i]); verb {
	case "BEGIN", "DECLARE":
		return "PL/SQL"
	case "SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "CALL", "COMMIT", "ROLLBACK", "CREATE", "ALTER", "DROP", "TRUNCATE", "GRANT", "REVOKE":
		return verb
	}
	if ev.Raw["COMMAND"] == "47" {
		return "PL/SQL"
	}
	return string(ev.Kind)
}

func IsProcedureEvent(ev TraceEvent) bool {
	if ev.Engine != EngineOracle {
		return ev.Kind == KindRPC || ev.Kind == KindBatch
	}
	cmd := OracleCommand(ev)
	return cmd == "PL/SQL" || cmd == "CALL" || ev.Raw["ENTRY"] != "" || ev.Raw["PROGRAM"] != "" || ev.Raw["CURRENT"] != ""
}

type oracleObjects struct {
	names          map[string]string
	refresh, retry time.Time
}

var programKeys = []string{"ENTRY", "CURRENT", "PROGRAM"}

// Batch optional dictionary lookups. Unavailable names never discard SQL or IDs.
func (e *OracleEngine) enrichOracle(ctx context.Context, events []TraceEvent) {
	c := &e.objects
	now := time.Now()
	if now.After(c.refresh) || len(c.names) > 8192 {
		c.names = map[string]string{}
		c.refresh = now.Add(5 * time.Minute)
	}
	batch := map[string]bool{}
	ids := []string{}
	for _, ev := range events {
		if ev.Raw["REMOTE_CON"] != "" {
			continue
		}
		for _, key := range programKeys {
			id := ev.Raw[key]
			if id == "" || batch[id] || parseI(id) <= 0 {
				continue
			}
			if _, ok := c.names[id]; !ok {
				ids = append(ids, itoa(parseI(id)))
				batch[id] = true
			}
		}
		if len(ids) >= 32 {
			break
		}
	}
	if len(ids) > 0 && now.After(c.retry) {
		q := oracleMarkerComment(e.cfg.Marker) + "SELECT object_id,subprogram_id,owner,object_name,procedure_name,object_type FROM all_procedures WHERE object_id IN (" + strings.Join(ids, ",") + ")"
		sub, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		names := map[string]string{}
		_, err := e.runner.StreamQuery(sub, e.target, e.secrets, q, func(_ []string, v []string) error {
			if len(v) < 6 {
				return fmt.Errorf("程序元数据列不足")
			}
			if len(names) > 4096 {
				return fmt.Errorf("程序元数据过多")
			}
			name := v[2] + "." + v[3]
			names[v[0]] = v[5] + " " + name
			if v[4] != "" {
				name += "." + v[4]
			}
			names[v[0]+"/"+v[1]] = v[5] + " " + name
			return nil
		})
		if err == nil {
			for id := range batch {
				c.names[id] = ""
			}
			for k, v := range names {
				c.names[k] = v
			}
		} else {
			c.retry = now.Add(time.Minute)
		}
	}
	for i := range events {
		ev := &events[i]
		if ev.Raw["REMOTE_CON"] != "" {
			continue
		}
		for _, key := range programKeys {
			id := ev.Raw[key]
			if id == "" {
				continue
			}
			name := c.names[id+"/"+ev.Raw[key+"_SUB"]]
			if name == "" {
				name = c.names[id]
			}
			ev.putOracle(key+"_NAME", name)
		}
	}
}

// ReadTransactions is an explicit snapshot, independent of the per-second poll.
// Include idle sessions with open transactions, which active SQL sampling misses.
func (e *OracleEngine) ReadTransactions(ctx context.Context) ([]string, error) {
	e.mu.Lock()
	local, legacy := e.useV, e.legacy
	e.mu.Unlock()
	view, inst, tJoin, pJoin := "gv$", "s.inst_id", "t.inst_id=s.inst_id AND ", "p.inst_id=s.inst_id AND "
	if local {
		view, inst, tJoin, pJoin = "v$", "SYS_CONTEXT('USERENV','INSTANCE')", "", ""
	}
	q := oracleMarkerComment(e.cfg.Marker) + fmt.Sprintf(`SELECT %s,s.sid,s.serial#,s.username,s.machine,s.program,s.status,p.spid,
 TO_CHAR(t.start_date,'YYYY-MM-DD HH24:MI:SS'),ROUND((SYSDATE-t.start_date)*86400),t.used_ublk,t.used_urec,
 t.xidusn||'.'||t.xidslot||'.'||t.xidsqn
 FROM %ssession s JOIN %stransaction t ON %st.addr=s.taddr
 LEFT JOIN %sprocess p ON %sp.addr=s.paddr
 WHERE s.type='USER' ORDER BY t.start_date`, inst, view, view, tJoin, view, pJoin)
	if !legacy {
		q = strings.Replace(q, "t.xidsqn", "t.xidsqn,s.con_id", 1)
		q = strings.Replace(q, "t.addr=s.taddr", "t.addr=s.taddr AND t.con_id=s.con_id", 1)
	}
	lines := []string{view + "transaction · 活动事务（含空闲会话） · ≥60 秒标记为长事务 · 按开始时间排序"}
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, q, func(_ []string, row []string) error {
		if len(row) < 13 {
			return fmt.Errorf("事务列不足")
		}
		tag := "活动事务"
		if parseI(row[9]) >= 60 {
			tag = "长事务"
		}
		if len(row) > 13 {
			tag += " · CON_ID " + row[13] + " ·"
		}
		lines = append(lines, fmt.Sprintf("%s %s 秒 · %s · XID %s · 实例 %s SID %s,%s · 服务端 PID %s", tag, row[9], row[8], row[12], row[0], row[1], row[2], row[7]), fmt.Sprintf("%s · %s · %s · %s · Undo 块 %s 条目 %s", row[3], row[4], row[5], row[6], row[10], row[11]))
		return nil
	})
	if err == nil && len(lines) == 1 {
		lines = append(lines, "当前未发现用户活动事务")
	}
	return lines, err
}

// Only recognize a direct invocation. Do not guess which of multiple calls ran.
var oracleInvocation = regexp.MustCompile("(?i)^\\s*(?:call|begin)\\s+(?::[a-z0-9_]+\\s*:=\\s*)?([a-z][a-z0-9_$#]*(?:\\.[a-z][a-z0-9_$#]*){0,2})\\s*\\(")

func OracleInvocation(ev TraceEvent) string {
	if ev.Engine != EngineOracle {
		return ""
	}
	if m := oracleInvocation.FindStringSubmatch(ev.SQL); len(m) == 2 {
		return m[1]
	}
	return ""
}

// Resolve the server process only for an explicitly selected, still-live session.
func (e *OracleEngine) ReadServerPID(ctx context.Context, ev TraceEvent) string {
	serial := parseI(ev.Raw["SERIAL#"])
	if ev.InstanceID <= 0 || ev.SPID <= 0 || serial <= 0 {
		return ""
	}
	e.mu.Lock()
	local := e.useV || e.clientLocal
	e.mu.Unlock()
	view, join, inst := "gv$", "p.inst_id=s.inst_id AND ", "s.inst_id"
	if local {
		view, join, inst = "v$", "", "TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE'))"
	}
	q := oracleMarkerComment(e.cfg.Marker) + fmt.Sprintf("SELECT p.spid FROM %ssession s JOIN %sprocess p ON %sp.addr=s.paddr WHERE %s=%d AND s.sid=%d AND s.serial#=%d", view, view, join, inst, ev.InstanceID, ev.SPID, serial)
	sub, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	pid := ""
	_, err := e.runner.StreamQuery(sub, e.target, e.secrets, q, func(_ []string, v []string) error {
		if len(v) > 0 {
			pid = cleanField(v[0])
		}
		return nil
	})
	if err != nil {
		return ""
	}
	return pid
}
