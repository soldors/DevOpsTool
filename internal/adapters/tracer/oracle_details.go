package tracer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ReadBindings is explicit and transient. Never attach captured values to the ring or a snapshot.
func (e *OracleEngine) ReadBindings(ctx context.Context, ev TraceEvent) ([]Param, error) {
	if ev.Engine != EngineOracle || ev.SQLID == "" || ev.ChildNumber < 0 || ev.InstanceID <= 0 {
		return nil, fmt.Errorf("无有效的 Oracle 游标")
	}
	e.mu.Lock()
	local := e.useV
	e.mu.Unlock()
	for {
		q := oracleMarkerComment(e.cfg.Marker) + oracleBindQuery(ev.SQLID, ev.ChildNumber, !local, ev.InstanceID)
		q = oracleScopeQuery(q, "b", ev)
		var rows [][]string
		_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, q, func(_ []string, row []string) error {
			if len(row) < 9 {
				return fmt.Errorf("绑定变量列不足")
			}
			rows = append(rows, slices.Clone(row))
			return nil
		})
		if !local && isOraclePermissionError(err) && ctx.Err() == nil {
			local = true
			continue
		}
		if err != nil && !isOraclePermissionError(err) {
			return nil, err
		}
		if err != nil {
			return nil, fmt.Errorf("无法读取绑定采样，请检查 V$SQL_BIND_CAPTURE 权限: %w", err)
		}
		return parseOracleBindRows(rows), nil
	}
}

// Only attribute a client when one session matches the instance and child cursor.
// Short queries can still be found in PREV_SQL_ID. Missing privileges never break SQL sampling.
func (e *OracleEngine) addOracleClients(ctx context.Context, events []TraceEvent) {
	e.mu.Lock()
	local, disabled := e.useV || e.clientLocal, e.clientDisabled
	e.mu.Unlock()
	if disabled {
		return
	}
	table, inst := "gv$session", "s.inst_id"
	if local {
		table, inst = "v$session", "TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE'))"
	}
	q := oracleMarkerComment(e.cfg.Marker) + fmt.Sprintf(`SELECT %s, s.sid,s.username,s.machine,s.program,
 s.sql_id,s.sql_child_number,s.prev_sql_id,s.prev_child_number,s.process,s.client_identifier,s.port,
 TO_CHAR(s.logon_time,'YYYY-MM-DD HH24:MI:SS'), s.serial#
 FROM %s s WHERE s.type='USER'
 AND (s.status='ACTIVE' OR s.last_call_et <= %d)
 AND (s.sql_id IS NOT NULL OR s.prev_sql_id IS NOT NULL)
 AND (%s <> TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE')) OR s.sid <> TO_NUMBER(SYS_CONTEXT('USERENV','SID')))`, inst, table, e.cfg.LookbackSec, inst)
	type client struct {
		sid, user, host, program        string
		pid                             int
		identifier, port, logon, serial string
	}
	if !e.legacy {
		q = strings.Replace(q, "s.serial#", "s.serial#,s.con_id", 1)
	}
	matches := map[oracleSQLKey]client{}
	for _, ev := range events {
		matches[oracleSQLKey{ev.InstanceID, ev.SQLID, ev.ChildNumber, parseI(ev.Raw["CON_ID"])}] = client{}
	}
	sub, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := e.runner.StreamQuery(sub, e.target, e.secrets, q, func(_ []string, row []string) error {
		if len(row) < 9 {
			return fmt.Errorf("会话列不足")
		}
		for _, i := range []int{5, 7} {
			if row[i] == "" || row[i+1] == "" {
				continue
			}
			key := oracleSQLKey{parseI(row[0]), cleanField(row[i]), parseI(row[i+1]), parseI(oracleField(row, 14))}
			c, ok := matches[key]
			if !ok {
				continue
			}
			if c.sid != "" && c.sid != row[1] {
				matches[key] = client{sid: "-"}
				continue
			}
			c = client{sid: row[1], user: cleanField(row[2]), host: cleanField(row[3]), program: cleanField(row[4])}
			if len(row) >= 13 {
				c.pid = oracleClientPID(row[9])
				c.identifier, c.port, c.logon = row[10], row[11], row[12]
			}
			if len(row) > 13 {
				c.serial = row[13]
			}
			matches[key] = c
		}
		return nil
	})
	if err != nil {
		if !local && shouldFallbackToV(err) && ctx.Err() == nil {
			e.mu.Lock()
			e.clientLocal = true
			e.notice = strings.TrimSpace(e.notice + " 客户端信息仅来自本实例")
			e.mu.Unlock()
			e.addOracleClients(ctx, events)
			return
		}
		if isOraclePermissionError(err) {
			e.mu.Lock()
			e.clientDisabled = true
			e.notice = strings.TrimSpace(e.notice + " 无会话视图权限，客户端信息不可用")
			e.mu.Unlock()
		}
		return
	}
	for i := range events {
		ev := &events[i]
		c := matches[oracleSQLKey{ev.InstanceID, ev.SQLID, ev.ChildNumber, parseI(ev.Raw["CON_ID"])}]
		if c.sid == "-" || c.sid == "" {
			continue
		}
		ev.SessionID, ev.Login, ev.ClientHost, ev.AppName = c.sid, c.user, c.host, c.program
		ev.SPID = parseI(c.sid)
		ev.ClientPID = c.pid
		ev.putOracle("SERIAL#", c.serial)
		ev.putOracle("CLIENT_IDENTIFIER", c.identifier)
		ev.putOracle("PORT", c.port)
		ev.putOracle("LOGON", c.logon)
	}
}
