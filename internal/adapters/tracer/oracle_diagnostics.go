package tracer

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"opstool/internal/core"
)

// ReadDiagnostic consults cached plans or current object locks. It never runs the captured SQL.
func (e *OracleEngine) ReadDiagnostic(ctx context.Context, ev TraceEvent, locks bool) ([]string, error) {
	if ev.Engine != EngineOracle || ev.InstanceID <= 0 {
		return nil, fmt.Errorf("缺少 Oracle 实例编号")
	}
	e.mu.Lock()
	local := e.useV
	e.mu.Unlock()
	for {
		prefix, instance := "gv$", "q.inst_id"
		if local {
			prefix, instance = "v$", "TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE'))"
		}
		var q string
		heading := fmt.Sprintf("缓存计划 · 实例 %d · SQL_ID %s · 子游标 %d", ev.InstanceID, ev.SQLID, ev.ChildNumber)
		if locks {
			serial := parseI(ev.Raw["SERIAL#"])
			if ev.SPID <= 0 || serial <= 0 {
				return nil, fmt.Errorf("请在活跃会话模式选择带 SID 和序列号的记录")
			}
			heading = fmt.Sprintf("当前锁定对象 · 实例 %d · SID %d,%d（含直接阻塞者）", ev.InstanceID, ev.SPID, serial)
			join := "l.inst_id=q.inst_id AND "
			inst := "l.inst_id"
			if local {
				join = ""
				inst = instance
			}
			q = fmt.Sprintf(`SELECT %s,l.session_id,l.object_id,o.owner,o.object_name,o.object_type,l.locked_mode
 FROM %ssession q JOIN %slocked_object l ON ((%sl.session_id=q.sid)
 OR (q.blocking_session_status='VALID' AND l.session_id=q.blocking_session AND %s=q.blocking_instance))
 LEFT JOIN all_objects o ON o.object_id=l.object_id
 WHERE %s=%d AND q.sid=%d AND q.serial#=%d ORDER BY 1,2,3`, inst, prefix, prefix, join, inst, instance, ev.InstanceID, ev.SPID, serial)
		} else {
			if ev.SQLID == "" || ev.ChildNumber < 0 {
				return nil, fmt.Errorf("没有 SQL_ID 或子游标")
			}
			q = fmt.Sprintf(`SELECT q.plan_hash_value,q.id,q.depth,q.operation,q.options,q.object_owner,q.object_name,q.cost,q.cardinality,q.access_predicates,q.filter_predicates
 FROM %ssql_plan q WHERE %s=%d AND q.sql_id='%s' AND q.child_number=%d ORDER BY q.id`, prefix, instance, ev.InstanceID, escapeLiteral(ev.SQLID), ev.ChildNumber)
		}
		if con := ev.Raw["CON_ID"]; con != "" {
			heading += " · CON_ID " + con
			q = oracleScopeQuery(q, "q", ev)
			if locks {
				q = strings.Replace(q, "ON o.object_id", "ON l.con_id=TO_NUMBER(SYS_CONTEXT('USERENV','CON_ID')) AND o.object_id", 1)
				q = strings.Replace(q, "WHERE ", "WHERE l.con_id=q.con_id AND ", 1)
			}
		}
		lines := []string{heading}
		_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, oracleMarkerComment(e.cfg.Marker)+q, func(_ []string, row []string) error {
			if len(lines) >= 2000 {
				return fmt.Errorf("诊断结果超过 2000 行，请缩小范围")
			}
			if locks {
				if len(row) < 7 {
					return fmt.Errorf("锁视图列不足")
				}
				modes := []string{"请求中", "空锁", "行共享", "行排他", "共享", "共享行排他", "排他"}
				mode := row[6]
				if n := parseI(mode); n >= 0 && n < int64(len(modes)) {
					mode = modes[n]
				}
				lines = append(lines, fmt.Sprintf("SID %s@%s   %s   对象 #%s   %s %s", row[1], row[0], mode, row[2], strings.Trim(row[3]+"."+row[4], "."), row[5]))
			} else {
				if len(row) < 11 {
					return fmt.Errorf("计划视图列不足")
				}
				if len(lines) == 1 {
					lines[0] += " · Plan hash " + row[0]
				}
				lines = append(lines, fmt.Sprintf("%s   %s%s %s   %s   成本 %s   估算行 %s", row[1], strings.Repeat("  ", min(32, int(max(0, parseI(row[2]))))), row[3], row[4], strings.Trim(row[5]+"."+row[6], "."), row[7], row[8]))
				if row[9] != "" {
					lines = append(lines, "  访问条件  "+row[9])
				}
				if row[10] != "" {
					lines = append(lines, "  过滤条件  "+row[10])
				}
			}
			return nil
		})
		if !local && shouldFallbackToV(err) && ctx.Err() == nil {
			local = true
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(lines) == 1 {
			if locks {
				lines = append(lines, "未查到当前可见的锁，可能已释放、会话已结束或目标位于其他实例。")
			} else {
				lines = append(lines, "未找到可见计划，游标可能已失效或位于其他实例。")
			}
		}
		return lines, nil
	}
}

type OracleRank struct {
	Scope                    string
	SQLID, SQL               string
	Calls, Slow, Reads, Gets int64
	Elapsed, CPU             float64
}

// RankOracle excludes session snapshots, whose elapsed time overlaps between polls.
func RankOracle(events []TraceEvent, metric string, threshold float64) []OracleRank {
	groups := map[string]*OracleRank{}
	for _, ev := range events {
		if ev.Engine != EngineOracle || ev.OracleSample == "会话采样" || ev.OracleSample == OraclePreviousSample {
			continue
		}
		key := Fingerprint(ev)
		if key == "" {
			continue
		}
		g := groups[key]
		if g == nil {
			g = &OracleRank{SQLID: ev.SQLID, SQL: ev.Summary(110)}
			if ev.InstanceID > 0 {
				g.Scope = " · 实例 " + itoa(ev.InstanceID)
			}
			if con := ev.Raw["CON_ID"]; con != "" {
				g.Scope += " · CON_ID " + con
			}
			groups[key] = g
		}
		g.Calls += ev.Executions
		g.Elapsed += ev.DurationMS
		g.CPU += ev.CPUMS
		g.Gets += ev.BufferGets
		g.Reads += ev.DiskReads
		if ev.ComparisonMS() >= threshold {
			g.Slow++
		}
	}
	out := make([]OracleRank, 0, len(groups))
	for _, g := range groups {
		if metric != "slow" || g.Slow > 0 {
			out = append(out, *g)
		}
	}
	value := func(g OracleRank) float64 {
		switch metric {
		case "cpu":
			return g.CPU
		case "disk":
			return float64(g.Reads)
		case "gets":
			return float64(g.Gets)
		case "slow":
			return float64(g.Slow)
		}
		return g.Elapsed
	}
	slices.SortFunc(out, func(a, b OracleRank) int {
		if c := cmp.Compare(value(b), value(a)); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Elapsed, a.Elapsed); c != 0 {
			return c
		}
		return cmp.Compare(a.SQLID, b.SQLID)
	})
	return out
}

type sessionCapture interface {
	CaptureOracleSession(context.Context, core.Target, core.Secrets, int64, int64, int64, func(string)) error
}

func (e *OracleEngine) CaptureSession(ctx context.Context, ev TraceEvent, ready func(string)) error {
	serial := parseI(ev.Raw["SERIAL#"])
	if ev.Engine != EngineOracle || ev.InstanceID <= 0 || ev.SPID <= 0 || serial <= 0 || ev.OracleSample != "会话采样" {
		return fmt.Errorf("请选择活跃会话记录")
	}
	runner, ok := e.runner.(sessionCapture)
	if !ok {
		return fmt.Errorf("当前连接不支持 SQL Trace")
	}
	return runner.CaptureOracleSession(ctx, e.target, e.secrets, ev.InstanceID, ev.SPID, serial, ready)
}

// ListTraceTargets includes idle dedicated clients so SQL Trace can start before a short request.
func (e *OracleEngine) ListTraceTargets(ctx context.Context) ([]TraceEvent, error) {
	const q = `/* opstool_tracer */ SELECT TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE')),s.sid,s.serial#,s.username,s.machine,s.program,s.status
 FROM v$session s WHERE s.type='USER' AND s.server='DEDICATED'
 AND s.username IS NOT NULL AND s.status IN ('ACTIVE','INACTIVE')
 AND s.sql_trace='DISABLED' AND s.sid<>TO_NUMBER(SYS_CONTEXT('USERENV','SID'))
 ORDER BY s.username,s.machine,s.sid`
	var out []TraceEvent
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, q, func(_ []string, r []string) error {
		if len(r) < 7 {
			return fmt.Errorf("会话列表字段不完整")
		}
		out = append(out, TraceEvent{Engine: EngineOracle, InstanceID: parseI(r[0]), SPID: parseI(r[1]), SessionID: r[1], Login: cleanField(r[3]), ClientHost: cleanField(r[4]), AppName: cleanField(r[5]), OracleSample: "会话采样", Raw: map[string]string{"SERIAL#": r[2], "status": r[6]}})
		return nil
	})
	return out, err
}
