package oracle

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"opstool/internal/core"
)

// SESSION_TRACE_ENABLE is instance local. Keep the same physical connection for
// target validation, enable and cleanup, even when the service load balances.
func (a *Adapter) CaptureOracleSession(ctx context.Context, t core.Target, s core.Secrets, inst, sid, serial int64, ready func(string)) error {
	if inst <= 0 || sid <= 0 || serial <= 0 || ready == nil {
		return fmt.Errorf("无效的跟踪目标")
	}
	if t.ReadOnly {
		return fmt.Errorf("只读资产禁止开启服务端 SQL Trace")
	}
	setup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := a.db(setup, t, s)
	if err != nil {
		return err
	}
	conn, err := db.Conn(setup)
	if err != nil {
		return classify(err, "oracle.trace.connect", s)
	}
	defer conn.Close()
	state := func(c context.Context) (string, string, error) {
		var enabled, path string
		err := conn.QueryRowContext(c, `/* opstool_tracer */ SELECT s.sql_trace,p.tracefile
 FROM v$session s JOIN v$process p ON s.paddr=p.addr
 WHERE s.sid=:1 AND s.serial#=:2 AND TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE'))=:3
 AND s.sid<>TO_NUMBER(SYS_CONTEXT('USERENV','SID')) AND s.type='USER' AND s.server='DEDICATED'`, sid, serial, inst).Scan(&enabled, &path)
		return enabled, path, err
	}
	exec := func(c context.Context, enable bool) error {
		stmt := "/* opstool_tracer */ BEGIN DBMS_MONITOR.SESSION_TRACE_DISABLE(session_id=>:1, serial_num=>:2); END;"
		if enable {
			stmt = "/* opstool_tracer */ BEGIN DBMS_MONITOR.SESSION_TRACE_ENABLE(session_id=>:1, serial_num=>:2, waits=>TRUE, binds=>FALSE, plan_stat=>'NEVER'); END;"
		}
		_, err := conn.ExecContext(c, stmt, sid, serial)
		return err
	}
	if err := runSessionTrace(ctx, setup, state, exec, ready); err != nil {
		return fmt.Errorf("实例 %d SID %d,%d: %w", inst, sid, serial, classify(err, "oracle.trace", s))
	}
	return nil
}

func runSessionTrace(ctx, setup context.Context, state func(context.Context) (string, string, error), exec func(context.Context, bool) error, ready func(string)) (result error) {
	status, path, err := state(setup)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("会话已结束、实例不匹配，或不是独立服务器会话")
	}
	if err != nil {
		return err
	}
	if status != "DISABLED" {
		return fmt.Errorf("目标已有跟踪或状态未知，保留原设置")
	}
	if setup.Err() != nil {
		return setup.Err()
	}
	// Once submitted, allow an enable call to acknowledge before reacting to a UI stop.
	enableCtx, finish := context.WithTimeout(context.WithoutCancel(setup), 6*time.Second)
	err = exec(enableCtx, true)
	timedOut := enableCtx.Err() != nil
	finish()
	if err != nil {
		// A lost acknowledgement is ambiguous. Check this exact target before cleanup.
		var network net.Error
		lost := timedOut || errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.Canceled) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, driver.ErrBadConn)
		for _, code := range []string{"ORA-03113", "ORA-03114", "ORA-03135", "ORA-12170", "ORA-12537", "ORA-12547"} {
			lost = lost || strings.Contains(err.Error(), code)
		}
		if !lost {
			return err
		}
		result = err
	}
	defer func() {
		cleanup, done := context.WithTimeout(context.Background(), 8*time.Second)
		defer done()
		var last error
		for attempt := 0; attempt < 2; attempt++ {
			stateNow, _, e := state(cleanup)
			if errors.Is(e, sql.ErrNoRows) || e == nil && stateNow == "DISABLED" {
				return
			}
			if e != nil {
				last = e
			} else if stateNow != "ENABLED" {
				last = fmt.Errorf("未知跟踪状态 %s", stateNow)
			} else {
				last = exec(cleanup, false)
				if last == nil {
					verify, _, check := state(cleanup)
					if errors.Is(check, sql.ErrNoRows) || check == nil && verify == "DISABLED" {
						return
					}
					last = check
					if last == nil {
						last = fmt.Errorf("跟踪状态仍为 %s", verify)
					}
				}
			}
			if cleanup.Err() != nil {
				break
			}
		}
		result = fmt.Errorf("无法确认 SQL Trace 已停止，请 DBA 立即核对并关闭（在目标实例核对 V$SESSION 的 SID、SERIAL# 和 SQL_TRACE，确认后使用 DBMS_MONITOR.SESSION_TRACE_DISABLE 并复查）: %v", last)
	}()
	if result != nil {
		return result
	}
	if setup.Err() != nil {
		return setup.Err()
	}
	enabled, currentPath, checkErr := state(setup)
	if checkErr != nil {
		return checkErr
	}
	if enabled != "ENABLED" {
		return fmt.Errorf("数据库未确认 SQL Trace 已启用")
	}
	if currentPath != "" {
		path = currentPath
	}
	ready(path)
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	return nil
}
