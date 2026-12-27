package tracer

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Only the polling goroutine owns cursors, queue and cache. UI snapshots
// never wait for Oracle I/O. A fresh run is allocated on each Start.
type sqlCoverageRun struct {
	mu      sync.Mutex
	report  []string
	patches map[string]string
	seen    map[string]bool
	cache   map[string]string
	bytes   int
	pending map[string]int
	queue   []string

	polls, scanned, emitted               int64
	cumulative, pendingLost, errors, gaps int
	executions                            int64
	last                                  time.Time
}

func newSQLCoverageRun() *sqlCoverageRun {
	return &sqlCoverageRun{seen: map[string]bool{}, cache: map[string]string{}, pending: map[string]int{}}
}

func (e *OracleEngine) SQLCoverage() []string {
	e.mu.Lock()
	r := e.sqlRun
	e.mu.Unlock()
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.report...)
}

// TakeSQLText returns recovered text separately so retries never create executions.
func (e *OracleEngine) TakeSQLText() map[string]string {
	e.mu.Lock()
	r := e.sqlRun
	e.mu.Unlock()
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.patches
	r.patches = nil
	return m
}

func (r *sqlCoverageRun) process(ctx context.Context, e *OracleEngine, local bool, events []TraceEvent, start time.Time, count int, baseline bool, lookback int) {
	// Poll normally calls process from one goroutine, but manual FetchSQLTextNow
	// (UI async) shares queue/pending/cache with this path. Serialize all state.
	r.mu.Lock()
	defer r.mu.Unlock()
	r.polls++
	r.scanned += int64(count)
	if !r.last.IsZero() && start.Sub(r.last) >= time.Duration(lookback)*time.Second {
		r.gaps++
	}
	r.last = start
	r.emitted += int64(len(events))
	for i := range events {
		ev := &events[i]
		id := ev.SQLID
		if len(r.seen) < 100000 {
			r.seen[id] = true
		}
		if ev.OracleSample == "游标累计" {
			r.cumulative++
		} else {
			r.executions += ev.Executions
		}
		if ev.SQL != "" {
			continue
		}
		if ev.SQL = r.cache[id]; ev.SQL != "" {
			continue
		}
		if _, ok := r.pending[id]; !ok {
			if len(r.pending) >= DefaultRingCapacity {
				r.pendingLost++
				continue
			}
			r.pending[id] = 0
			r.queue = append(r.queue, id)
		}
	}
	recovered := r.fetch(ctx, e, local)
	for i := range events {
		if events[i].SQL == "" {
			events[i].SQL = recovered[events[i].SQLID]
		}
	}
	scope := "GV$SQL"
	if local {
		scope = "V$SQL（仅当前实例）"
	}
	label := ""
	if baseline {
		label = " · 已建立基线"
	}
	suffix := ""
	if len(r.seen) >= 100000 {
		suffix = "+"
	}
	report := []string{
		fmt.Sprintf("%s · 成功 %d 轮%s · 回看 %d 秒 · 超窗间隔 %d 次", scope, r.polls, label, lookback, r.gaps),
		fmt.Sprintf("最近一轮 %d 行 · 查询及补取 %d ms · 累计扫描 %d 行", count, time.Since(start).Milliseconds(), r.scanned),
		fmt.Sprintf("已发现 SQL_ID %d%s 个 · 事件 %d 条 · 确认执行增量 %d 次", len(r.seen), suffix, r.emitted, r.executions),
		fmt.Sprintf("首次观察或计数重置 %d 条（游标累计值未计入确认增量）", r.cumulative),
		fmt.Sprintf("正文待补 %d 个 · 补取查询失败 %d 次 · 重试耗尽或队列溢出 %d 次", len(r.pending), r.errors, r.pendingLost),
		"统计仅含本次录制。超窗、游标淘汰或权限降级可能漏采，覆盖率需对照已知执行记录。",
	}
	r.report = report
	r.patches = recovered
}

// At most one set lookup per round, with bounded retries in FIFO order.
// SQL_ID identifies the same SQL text across child cursors and RAC instances.
func (r *sqlCoverageRun) fetch(ctx context.Context, e *OracleEngine, local bool) map[string]string {
	if len(r.queue) == 0 {
		return nil
	}
	n := min(64, len(r.queue))
	ids := r.queue[:n:n]
	r.queue = r.queue[n:]
	quoted := make([]string, n)
	for i, id := range ids {
		quoted[i] = "'" + escapeLiteral(id) + "'"
	}
	view := "gv$sql"
	if local {
		view = "v$sql"
	}
	q := oracleMarkerComment(e.cfg.Marker) + `SELECT sql_id, sql_fulltext FROM (
 SELECT a.sql_id, a.sql_fulltext, ROW_NUMBER() OVER (PARTITION BY a.sql_id ORDER BY a.child_number) AS rn
 FROM ` + view + " a WHERE a.sql_id IN (" + strings.Join(quoted, ",") + ") AND a.sql_fulltext IS NOT NULL) WHERE rn=1"
	sub, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	got := map[string]string{}
	_, err := e.runner.StreamQuery(sub, e.target, e.secrets, q, func(_ []string, row []string) error {
		if len(row) < 2 {
			return fmt.Errorf("SQL 正文返回列不足")
		}
		id, sql := strings.TrimSpace(row[0]), strings.TrimSpace(row[1])
		if _, ok := r.pending[id]; ok && sql != "" && sql != "NULL" && sql != "(null)" {
			got[id] = sql
		}
		return nil
	})
	if err != nil {
		r.errors++
	}
	for _, id := range ids {
		if sql := got[id]; sql != "" {
			delete(r.pending, id)
			if r.bytes+len(sql) > 8<<20 {
				clear(r.cache)
				r.bytes = 0
			}
			if len(sql) <= 8<<20 {
				r.cache[id] = sql
				r.bytes += len(sql)
			}
		} else if r.pending[id] >= 4 {
			delete(r.pending, id)
			r.pendingLost++
		} else {
			r.pending[id]++
			r.queue = append(r.queue, id)
		}
	}
	return got
}

// FillOracleText only patches the current recording. SQL_ID-based fingerprints
// remain valid. No metadata maps shared with snapshots are mutated.
func (r *Ring) FillOracleText(prefix string, texts map[string]string) {
	if r == nil || len(texts) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	filled := false
	for i := 0; i < r.count; i++ {
		ev := &r.items[(r.start+i)%len(r.items)]
		if ev.SQL == "" && strings.HasPrefix(ev.ID, prefix) {
			if sql := texts[ev.SQLID]; sql != "" {
				ev.SQL = sql
				r.sqlBytes += uint64(len(sql))
				filled = true
			}
		}
	}
	if filled {
		r.enforceSQLByteLimitLocked()
	}
}

func (e *OracleEngine) oracleSQLTextQuery(sqlID string, childNumber, instID int64, useV bool, strict bool) string {
	view := "gv$sql"
	if useV {
		view = "v$sql"
	}
	where := "q.sql_id = '" + escapeLiteral(sqlID) + "' AND q.sql_fulltext IS NOT NULL"
	order := "q.child_number"
	if strict {
		if childNumber >= 0 {
			where += fmt.Sprintf(" AND q.child_number = %d", childNumber)
		}
		if !useV && instID > 0 {
			where += fmt.Sprintf(" AND q.inst_id = %d", instID)
		}
	}
	if !useV && instID > 0 {
		order = fmt.Sprintf("CASE WHEN q.inst_id = %d THEN 0 ELSE 1 END, q.child_number", instID)
	}
	return oracleMarkerComment(e.cfg.Marker) + fmt.Sprintf(`SELECT sql_id, sql_fulltext FROM (
 SELECT q.sql_id, q.sql_fulltext, ROW_NUMBER() OVER (ORDER BY %s) AS rn
 FROM %s q WHERE %s) WHERE rn = 1`, order, view, where)
}

func (e *OracleEngine) fetchSQLTextQuery(ctx context.Context, sqlID string, childNumber, instID int64, useV, strict bool) (string, error) {
	q := e.oracleSQLTextQuery(sqlID, childNumber, instID, useV, strict)
	var got string
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, q, func(_ []string, row []string) error {
		if len(row) < 2 {
			return nil
		}
		if s := strings.TrimSpace(row[1]); s != "" && s != "NULL" && s != "(null)" {
			got = s
		}
		return nil
	})
	return got, err
}

// FetchSQLTextNow 按 sql_id 手动立即补取完整 SQL，并写入当前录制的 sqlCoverageRun 缓存。
// gv$sql 权限不足/不可用时自动降级到 v$sql；单次查询限时 3 秒，缓存总预算 8 MiB。
func (e *OracleEngine) FetchSQLTextNow(ctx context.Context, sqlID string, childNumber, instID int64) (string, error) {
	if e == nil || e.runner == nil {
		return "", fmt.Errorf("oracle: 追踪引擎未就绪")
	}
	sqlID = strings.TrimSpace(sqlID)
	if sqlID == "" {
		return "", fmt.Errorf("oracle: 缺少 SQL_ID")
	}
	e.mu.Lock()
	run, useV := e.sqlRun, e.useV
	e.mu.Unlock()
	if run == nil {
		run = newSQLCoverageRun()
		e.mu.Lock()
		e.sqlRun = run
		e.mu.Unlock()
	}
	run.mu.Lock()
	if s := run.cache[sqlID]; s != "" {
		run.mu.Unlock()
		return s, nil
	}
	run.mu.Unlock()
	qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	got, err := e.fetchSQLTextQuery(qctx, sqlID, childNumber, instID, useV, true)
	if err == nil && got == "" && childNumber >= 0 {
		got, err = e.fetchSQLTextQuery(qctx, sqlID, childNumber, instID, useV, false)
	}
	if err != nil && !useV && shouldFallbackToV(err) && qctx.Err() == nil {
		got2, err2 := e.fetchSQLTextQuery(qctx, sqlID, childNumber, instID, true, true)
		if err2 == nil && got2 == "" && childNumber >= 0 {
			got2, err2 = e.fetchSQLTextQuery(qctx, sqlID, childNumber, instID, true, false)
		}
		if err2 == nil {
			got, err = got2, nil
			e.mu.Lock()
			e.useV = true
			e.notice = "GV$ 不可用，当前仅采集本实例 V$ 视图"
			e.mu.Unlock()
		} else {
			err = err2
		}
	}
	if err != nil {
		return "", err
	}
	if got == "" {
		return "", fmt.Errorf("oracle: 未找到 SQL 正文（该游标可能已老化出共享池或权限不足）")
	}
	run.mu.Lock()
	if run.cache == nil {
		run.cache = map[string]string{}
	}
	if run.bytes+len(got) > 8<<20 {
		clear(run.cache)
		run.bytes = 0
	}
	if len(got) <= 8<<20 {
		run.cache[sqlID] = got
		run.bytes += len(got)
	}
	delete(run.pending, sqlID)
	run.mu.Unlock()
	return got, nil
}
