package tracer

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// OraclePreviousSample 标记空闲会话的上一条 SQL，不提供执行耗时。
const OraclePreviousSample = "上一条 SQL"

// OracleConfig 是 Oracle 追踪配置。
type OracleConfig struct {
	// IncludeRecentIdle is opt-in for the dedicated local session view only.
	IncludeRecentIdle bool
	Interval          time.Duration
	Filter            FilterSpec
	// Marker 是自身语句标记（写入 SQL 注释，用于防回环）。
	Marker string
	// LookbackSec 是 V$SQL 时间窗（秒），必须显著大于轮询间隔。
	LookbackSec int
	// RowLimit 是单次拉取行数上限。
	RowLimit int
	// SlowMS 是慢查询阈值。
	SlowMS float64
}

func (c OracleConfig) withDefaults() OracleConfig {
	if c.Interval < 300*time.Millisecond {
		c.Interval = 800 * time.Millisecond
	}
	if c.Marker == "" {
		c.Marker = "opstool_tracer"
	}
	if c.LookbackSec <= 0 {
		c.LookbackSec = 15
	}
	if c.RowLimit <= 0 {
		c.RowLimit = 500
	}
	if c.SlowMS <= 0 {
		c.SlowMS = c.Filter.SlowThreshold()
	}
	return c
}

// oracleMarkerComment 是所有追踪语句的前缀注释（防回环第一道）。
func oracleMarkerComment(marker string) string { return "/* " + marker + " */ " }

// escapeLiteral 转义 SQL 字符串字面量（单引号加倍）。
func escapeLiteral(v string) string { return strings.ReplaceAll(v, "'", "''") }

// BuildOracleSQLQuery 构造 V$SQL 增量查询。
//
// 用 GV$SQL（RAC 全实例），失败时由调用方切换 useV=true 走 V$SQL。
// 时间窗只用于裁剪结果集，真正的增量来自 (SQL_ID, CHILD_NUMBER) 计数差值。
func BuildOracleSQLQuery(cfg OracleConfig, useV bool) string {
	cfg = cfg.withDefaults()
	table := "gv$sql"
	instSel := "q.inst_id"
	if useV {
		table = "v$sql"
		instSel = "TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE')) AS inst_id"
	}
	return oracleMarkerComment(cfg.Marker) + fmt.Sprintf(`SELECT * FROM (
 SELECT %s, q.sql_id, q.child_number, q.plan_hash_value,
       q.executions, q.elapsed_time, q.cpu_time, q.application_wait_time,
       q.buffer_gets, q.disk_reads, q.rows_processed, q.fetches,
       q.last_active_time, q.module, q.action, q.service,
       q.parsing_schema_name, q.first_load_time, RAWTOHEX(q.child_address) AS child_addr, q.sql_fulltext
  FROM %s q
 WHERE q.last_active_time >= SYSDATE - (%d / 86400)
   AND q.sql_id IS NOT NULL
   AND q.executions > 0
   AND (q.module IS NULL OR UPPER(q.module) NOT LIKE UPPER('%s') || '%%')
   AND q.sql_text NOT LIKE '%%/* %s */%%'
 ORDER BY q.last_active_time DESC, q.sql_id, q.child_number
 ) WHERE ROWNUM <= %d`, instSel, table, cfg.LookbackSec, escapeLiteral(cfg.Marker), escapeLiteral(cfg.Marker), cfg.RowLimit)
}

// BuildOracleSessionQuery 构造 V$SESSION 活跃实时查询。
func BuildOracleSessionQuery(cfg OracleConfig, useV bool, selfSID int64) string {
	cfg = cfg.withDefaults()
	sess, sqlTable := "gv$session", "gv$sql"
	instSel, joinInst := "s.inst_id", "q.inst_id = s.inst_id AND "
	if useV {
		sess, sqlTable = "v$session", "v$sql"
		instSel, joinInst = "TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE')) AS inst_id", ""
	}
	// Pool connections can change between polls. Exclude the actual sampling connection.
	self := "s.sid <> TO_NUMBER(SYS_CONTEXT('USERENV','SID'))"
	if selfSID > 0 {
		self = fmt.Sprintf("s.sid <> %d", selfSID)
	}
	if !useV {
		self = "(" + self + " OR s.inst_id <> TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE')))"
	}
	sqlID, child, execID, extra, scope := "s.sql_id", "s.sql_child_number", "s.sql_exec_id", "", "s.status = 'ACTIVE'"
	if cfg.IncludeRecentIdle {
		sqlID = "CASE WHEN s.status='ACTIVE' THEN s.sql_id ELSE s.prev_sql_id END"
		child = "CASE WHEN s.status='ACTIVE' THEN s.sql_child_number ELSE s.prev_child_number END"
		execID = "CASE WHEN s.status='ACTIVE' THEN s.sql_exec_id ELSE s.prev_exec_id END"
		extra = ", TO_CHAR(CASE WHEN s.status='ACTIVE' THEN s.sql_exec_start ELSE s.prev_exec_start END,'YYYYMMDDHH24MISS')"
		scope = "(s.status = 'ACTIVE' OR (s.status='INACTIVE' AND s.last_call_et <= 3 AND s.prev_sql_id IS NOT NULL))"
	}
	return oracleMarkerComment(cfg.Marker) + fmt.Sprintf(`SELECT %s, s.sid, s.serial#, s.status, s.username, s.machine, s.program,
       s.module, s.action, s.service_name, s.event, s.wait_class, s.state,
       s.seconds_in_wait, s.blocking_instance, CASE WHEN s.blocking_session_status='VALID' THEN s.blocking_session END,
       %s, %s,
       CASE WHEN s.sql_exec_start IS NOT NULL THEN GREATEST(0, (SYSDATE-s.sql_exec_start)*86400) ELSE s.last_call_et END,
       s.schemaname, %s, s.client_identifier, s.osuser,
       s.process, q.sql_fulltext%s
 FROM %s s LEFT JOIN %s q ON %sq.sql_id = %s AND q.child_number = %s
 WHERE s.type = 'USER' AND %s AND %s
 AND (s.module IS NULL OR UPPER(s.module) NOT LIKE UPPER('%s') || '%%')
 AND (q.sql_text IS NULL OR q.sql_text NOT LIKE '%%/* %s */%%')
 ORDER BY 1, 2`, instSel, sqlID, child, execID, extra, sess, sqlTable, joinInst, sqlID, child, scope, self, escapeLiteral(cfg.Marker), escapeLiteral(cfg.Marker))
}

// BuildOracleSelfSIDQuery 取当前会话 SID（用于防回环）。
const BuildOracleSelfSIDQuery = `SELECT TO_NUMBER(SYS_CONTEXT('USERENV','SID')) AS sid FROM dual`

// BuildOracleBindQuery 构造绑定变量捕获查询。
func BuildOracleBindQuery(sqlID string, child int, useAll bool) string {
	return oracleBindQuery(sqlID, int64(child), useAll, 0)
}
func oracleBindQuery(sqlID string, child int64, useAll bool, instance int64) string {
	scope := ""
	if instance > 0 {
		col := "b.inst_id"
		if !useAll {
			col = "TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE'))"
		}
		scope = " AND " + col + " = " + itoa(instance)
	}
	table := "gv$sql_bind_capture"
	if !useAll {
		table = "v$sql_bind_capture"
	}
	return fmt.Sprintf(`SELECT b.sql_id, b.child_number, b.name, b.position, b.datatype,
       b.datatype_string, b.value_string, TO_CHAR(b.last_captured,'YYYY-MM-DD HH24:MI:SS'), b.was_captured
  FROM %s b
 WHERE b.sql_id = '%s'
   AND b.child_number = %d
   AND b.position > 0%s
 ORDER BY b.position`, table, escapeLiteral(sqlID), child, scope)
}

// BuildOracleLockedObjectQuery 构造被锁对象查询（用于给阻塞链补充对象信息）。
const BuildOracleLockedObjectQuery = `SELECT l.session_id, l.oracle_username, l.os_user_name,
       l.object_id, o.owner, o.object_name, o.object_type, l.locked_mode
  FROM v$locked_object l
  LEFT JOIN dba_objects o ON o.object_id = l.object_id
 WHERE l.session_id IN (
       SELECT s.blocking_session FROM v$session s WHERE s.blocking_session IS NOT NULL
       UNION
       SELECT s.sid FROM v$session s WHERE s.blocking_session IS NOT NULL)
 ORDER BY l.session_id`

// oracleDataTypeName 是 OCI 外部类型码到类型名的映射。
var oracleDataTypeName = map[int64]string{
	1: "VARCHAR2", 2: "NUMBER", 3: "BINARY_INTEGER", 8: "LONG",
	11: "ROWID", 12: "DATE", 23: "RAW", 24: "LONG RAW",
	96: "CHAR", 100: "BINARY_FLOAT", 101: "BINARY_DOUBLE",
	112: "CLOB", 113: "BLOB", 114: "BFILE", 121: "OBJECT",
	122: "NESTED TABLE", 180: "TIMESTAMP", 181: "TIMESTAMP WITH TIME ZONE",
	182: "INTERVAL YEAR TO MONTH", 183: "INTERVAL DAY TO SECOND",
	208: "UROWID", 231: "TIMESTAMP WITH LOCAL TIME ZONE",
}

// OracleDataTypeName 返回类型码对应的类型名。
func OracleDataTypeName(code int64) string {
	if n, ok := oracleDataTypeName[code]; ok {
		return n
	}
	return fmt.Sprintf("TYPE_%d", code)
}

// parseOracleBindRows 解析绑定捕获结果集为参数列表（按 position 去重）。
func parseOracleBindRows(rows [][]string) []Param {
	out := make([]Param, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for _, row := range rows {
		if len(row) < 7 {
			continue
		}
		pos := parseI(row[3])
		if pos <= 0 || seen[pos] {
			continue
		}
		seen[pos] = true
		code := parseI(row[4])
		typ := strings.TrimSpace(row[5])
		if typ == "" {
			typ = OracleDataTypeName(code)
		}
		name := strings.TrimSpace(row[2])
		if name == "" {
			name = ":" + strconv.FormatInt(pos, 10)
		}
		value := oracleBindValue(code, row[6])
		if len(row) > 8 && !strings.EqualFold(row[8], "YES") {
			value = "未捕获"
		} else if len(row) > 8 && row[6] == "" {
			value = "NULL 或不可显示"
		}
		var captured string
		if len(row) > 7 {
			captured = cleanField(row[7])
		}
		out = append(out, Param{Name: name, Type: typ, Value: value, CapturedAt: captured})
	}
	return out
}

// oracleBindValue 把 VALUE_STRING 转成展示文本。
func oracleBindValue(code int64, raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "NULL"
	}
	if chars := []rune(v); len(chars) > 256 {
		v = string(chars[:256]) + "…"
	}
	switch code {
	case 2, 100, 101: // NUMBER / BINARY_FLOAT / BINARY_DOUBLE
		return v
	}
	return strconv.Quote(v)
}

// ---------- V$SQL 增量差值 ----------

type oracleSQLKey struct {
	inst  int64
	sqlID string
	child int64
}

type oracleSQLSnap struct {
	cursor    string
	exec      int64
	elapsedUS int64
	cpuUS     int64
	appWaitUS int64
	gets      int64
	reads     int64
	rows      int64
	lastAt    time.Time
}

func (s oracleSQLSnap) sub(o oracleSQLSnap) oracleSQLSnap {
	return oracleSQLSnap{
		exec:      s.exec - o.exec,
		elapsedUS: s.elapsedUS - o.elapsedUS,
		cpuUS:     s.cpuUS - o.cpuUS,
		appWaitUS: s.appWaitUS - o.appWaitUS,
		gets:      s.gets - o.gets,
		reads:     s.reads - o.reads,
		rows:      s.rows - o.rows,
	}
}

func (s oracleSQLSnap) empty() bool {
	return s.exec == 0 && s.elapsedUS == 0 && s.cpuUS == 0 &&
		s.appWaitUS == 0 && s.gets == 0 && s.reads == 0 && s.rows == 0
}

// oracleSQLDiffer 实现 V$SQL 增量差值（首次只建基线，不误报历史累计值）。
type oracleSQLDiffer struct {
	prev     map[oracleSQLKey]oracleSQLSnap
	lastEmit map[oracleSQLKey]time.Time
	ttl      time.Duration
	since    int64 // 单调事件序号
}

func newOracleSQLDiffer(ttl time.Duration) *oracleSQLDiffer {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &oracleSQLDiffer{lastEmit: make(map[oracleSQLKey]time.Time), ttl: ttl}
}

// oracleSQLRow 是 V$SQL 一行。
type oracleSQLRow struct {
	key  oracleSQLKey
	snap oracleSQLSnap
	ev   TraceEvent
}

// Diff 计算增量事件（算法见规格：首帧建基线、继承旧键、零增量丢弃、长执行节流回滚）。
func (d *oracleSQLDiffer) Diff(rows []oracleSQLRow, now time.Time, interval time.Duration, cfg OracleConfig) []TraceEvent {
	if d.prev == nil {
		d.prev = make(map[oracleSQLKey]oracleSQLSnap, len(rows))
		for _, r := range rows {
			d.prev[r.key] = r.snap
		}
		return nil
	}
	next := make(map[oracleSQLKey]oracleSQLSnap, len(d.prev)+len(rows))
	for k, v := range d.prev {
		if now.Sub(v.lastAt) < d.ttl {
			next[k] = v // 继承未过期旧基线，防止「出窗→重新入窗」整段重报
		}
	}
	out := make([]TraceEvent, 0, len(rows))
	for _, r := range rows {
		cur, k := r.snap, r.key
		old, seen := d.prev[k]
		next[k] = cur
		delta := cur.sub(old)
		prefix := "exec"
		ev := r.ev
		ev.OracleSample = "增量"
		if !seen || delta.exec < 0 || delta.elapsedUS < 0 || delta.cpuUS < 0 || delta.gets < 0 || delta.reads < 0 || delta.rows < 0 || old.cursor != cur.cursor {
			// A newly observed cursor can predate the trace. Do not describe lifetime totals as per-poll deltas.
			delta = cur
			prefix = "new"
			ev.OracleSample = "游标累计"
		} else if delta.empty() {
			continue
		} else if delta.exec == 0 {
			prefix = "io"
			if delta.elapsedUS > 0 {
				prefix = "long"
				if last, ok := d.lastEmit[k]; ok && now.Sub(last) < interval && delta.elapsedUS < 200000 {
					next[k] = old
					continue
				}
				d.lastEmit[k] = now
			}
		}
		ev.Executions = delta.exec
		ev.DurationMS = float64(delta.elapsedUS) / 1000
		if ev.Executions > 0 {
			ev.AvgDurationMS = ev.DurationMS / float64(ev.Executions)
		}
		ev.CPUMS = float64(delta.cpuUS) / 1000
		ev.BufferGets, ev.LogicalReads = delta.gets, delta.gets
		ev.DiskReads, ev.PhysicalReads = delta.reads, delta.reads
		ev.RowCount = delta.rows
		ev.At = now
		ev.Slow = ev.ComparisonMS() >= cfg.SlowMS
		ev.Fingerprint = Fingerprint(ev)
		d.since++
		ev.ID = "or:" + prefix + ":" + itoa(d.since)
		out = append(out, ev)
	}
	for k := range d.lastEmit {
		if _, ok := next[k]; !ok {
			delete(d.lastEmit, k)
		}
	}
	d.prev = next
	return out
}

// ---------- 阻塞链 ----------

// oracleSessionRow 是 V$SESSION 一行（用于阻塞链）。
type oracleSessionRow struct {
	execStart   string
	inst        int64
	sid         int64
	serial      int64
	status      string
	username    string
	machine     string
	program     string
	module      string
	action      string
	service     string
	waitEvent   string
	waitClass   string
	state       string
	secondsWait int64
	blockInst   int64
	blockSID    int64
	sqlID       string
	child       int64
	lastCallET  int64
	sqlText     string
	schema      string
	execID      string
	clientID    string
	osUser      string
	process     string
}

// Retain identifiers only for the last poll, never SQL bodies or elapsed idle time.
type oracleObservedExec struct {
	serial, child    int64
	sqlID, id, start string
}

func (r oracleSessionRow) observedExec() oracleObservedExec {
	return oracleObservedExec{r.serial, r.child, r.sqlID, r.execID, r.execStart}
}

type oracleSID struct{ inst, sid int64 }

func oracleChains(rows []oracleSessionRow) map[oracleSID]string {
	byID := make(map[oracleSID]oracleSessionRow, len(rows))
	for _, r := range rows {
		byID[oracleSID{r.inst, r.sid}] = r
	}
	out := map[oracleSID]string{}
	for id, r := range byID {
		if r.blockSID <= 0 {
			continue
		}
		seen := map[oracleSID]bool{}
		var parts []string
		for cur := id; cur.sid > 0; {
			if seen[cur] {
				parts = append(parts, "环路")
				break
			}
			if len(parts) >= 64 {
				parts = append(parts, "…")
				break
			}
			seen[cur] = true
			label := "SID " + itoa(cur.sid)
			if cur.inst > 0 {
				label += "@" + itoa(cur.inst)
			}
			node, ok := byID[cur]
			if ok {
				label += " · " + oracleSessionLabel(node)
			}
			parts = append(parts, label)
			if !ok {
				break
			}
			inst := node.blockInst
			if inst <= 0 {
				inst = cur.inst
			}
			cur = oracleSID{inst, node.blockSID}
		}
		slices.Reverse(parts)
		out[id] = strings.Join(parts, " → ")
	}
	return out
}

func BuildBlockerChains(rows []oracleSessionRow) []string {
	var out []string
	for _, chain := range oracleChains(rows) {
		out = append(out, chain)
	}
	slices.Sort(out)
	return out
}

func oracleSessionLabel(r oracleSessionRow) string {
	parts := []string{}
	if r.username != "" {
		parts = []string{r.username}
	}
	if r.module != "" {
		parts = append(parts, r.module)
	} else if r.program != "" {
		parts = append(parts, r.program)
	}
	if r.machine != "" {
		parts = append(parts, r.machine)
	}
	if len(parts) == 0 {
		return "未知"
	}
	return strings.Join(parts, " · ")
}

// ---------- 引擎 ----------

// OracleEngine 是 Oracle 追踪引擎（V$SQL 增量 / V$SESSION 活跃双模式）。
type OracleEngine struct {
	recent  map[oracleSID]oracleObservedExec
	runner  Runner
	target  core.Target
	secrets core.Secrets
	cfg     OracleConfig

	mu             sync.Mutex
	running        bool
	mode           Mode
	notice         string
	clientDisabled bool
	clientLocal    bool
	useV           bool // GV$ 不可用时降级到 V$
	differ         *oracleSQLDiffer

	seq int64
}

// NewOracleEngine 创建 Oracle 追踪引擎。
func NewOracleEngine(runner Runner, target core.Target, secrets core.Secrets, cfg OracleConfig) *OracleEngine {
	cfg = cfg.withDefaults()
	return &OracleEngine{
		runner: runner, target: target, secrets: secrets, cfg: cfg,
		mode: ModeSQLV, differ: newOracleSQLDiffer(10 * time.Minute),
	}
}

// Mode 返回当前采集模式。
func (e *OracleEngine) Mode() Mode {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mode
}

// Notice 返回权限/降级说明。
func (e *OracleEngine) Notice() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.notice
}

// SetMode 切换采集模式（仅新建引擎后、启动前生效）。
func (e *OracleEngine) SetMode(m Mode) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.mode = m
}

// Start validates the primary view before advertising a running trace.
func (e *OracleEngine) Start(ctx context.Context) error {
	e.mu.Lock()
	e.recent = nil
	e.running = true
	e.notice = ""
	e.clientDisabled = false
	e.clientLocal = false
	e.differ = newOracleSQLDiffer(10 * time.Minute)
	e.mu.Unlock()
	_, err := e.Poll(ctx)
	if err != nil {
		e.Stop(ctx)
	}
	return err
}

// Stop 停止采集（Oracle 侧无常驻服务端对象，仅复位状态）。
func (e *OracleEngine) Stop(ctx context.Context) error {
	e.mu.Lock()
	e.running = false
	e.mu.Unlock()
	return nil
}

// Poll 拉取一批增量事件。
func (e *OracleEngine) Poll(ctx context.Context) ([]TraceEvent, error) {
	e.mu.Lock()
	running, mode, useV := e.running, e.mode, e.useV
	e.mu.Unlock()
	if !running {
		return nil, nil
	}
	poll := e.pollSQL
	if mode == ModeSessionV {
		poll = e.pollSessions
	}
	events, err := poll(ctx, useV)
	if !useV && shouldFallbackToV(err) && ctx.Err() == nil {
		events, err = poll(ctx, true)
		if err == nil {
			e.mu.Lock()
			e.useV = true
			e.notice = "GV$ 不可用，当前仅采集本实例 V$ 视图"
			e.mu.Unlock()
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if isOraclePermissionError(err) {
		hint := "缺少动态视图权限，请 DBA 核对 GRANT SELECT ON SYS.V_$SQL"
		if mode == ModeSessionV {
			hint += " 及 SYS.V_$SESSION 的读取权限"
		}
		e.mu.Lock()
		e.notice = hint
		e.mu.Unlock()
		return nil, fmt.Errorf("%s (%w)", hint, err)
	}
	if err == nil && mode == ModeSQLV && len(events) > 0 {
		e.addOracleClients(ctx, events)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return events, err
}

func (e *OracleEngine) pollSQL(ctx context.Context, useV bool) ([]TraceEvent, error) {
	rows := make([]oracleSQLRow, 0, 128)
	now := time.Now()
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildOracleSQLQuery(e.cfg, useV),
		func(cols []string, row []string) error {
			if len(row) < 20 {
				return fmt.Errorf("V$SQL 返回列不足: %d", len(row))
			}
			r := oracleSQLRow{
				key: oracleSQLKey{inst: parseI(row[0]), sqlID: strings.TrimSpace(row[1]), child: parseI(row[2])},
				snap: oracleSQLSnap{
					cursor: row[17] + "/" + row[18], exec: parseI(row[4]), elapsedUS: parseI(row[5]), cpuUS: parseI(row[6]),
					appWaitUS: parseI(row[7]), gets: parseI(row[8]), reads: parseI(row[9]),
					rows: parseI(row[10]), lastAt: now,
				},
				ev: TraceEvent{
					Engine:      EngineOracle,
					Kind:        KindSQL,
					SQLID:       strings.TrimSpace(row[1]),
					Database:    strings.TrimSpace(row[15]),
					Schema:      cleanField(row[16]),
					InstanceID:  parseI(row[0]),
					ChildNumber: parseI(row[2]),
					Module:      cleanField(row[13]),
					SQL:         strings.TrimSpace(row[19]),
				},
			}

			if action := cleanField(row[14]); action != "" {
				r.ev.Raw = map[string]string{"ACTION": action}
			}
			rows = append(rows, r)
			return nil
		})
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	differ := e.differ
	e.mu.Unlock()
	return differ.Diff(rows, now, e.cfg.Interval, e.cfg), nil
}

func (e *OracleEngine) pollSessions(ctx context.Context, useV bool) ([]TraceEvent, error) {
	rows := make([]oracleSessionRow, 0, 64)
	now := time.Now()
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildOracleSessionQuery(e.cfg, useV, 0),
		func(cols []string, row []string) error {
			if len(row) < 25 {
				return fmt.Errorf("V$SESSION 返回列不足: %d", len(row))
			}
			var start string
			if len(row) > 25 {
				start = cleanField(row[25])
			}
			rows = append(rows, oracleSessionRow{execStart: start,
				inst: parseI(row[0]), sid: parseI(row[1]), serial: parseI(row[2]),
				status: cleanField(row[3]), username: cleanField(row[4]), machine: cleanField(row[5]),
				program: cleanField(row[6]), module: cleanField(row[7]), action: cleanField(row[8]),
				service: cleanField(row[9]), waitEvent: cleanField(row[10]), waitClass: cleanField(row[11]),
				state: cleanField(row[12]), secondsWait: parseI(row[13]),
				blockInst: parseI(row[14]), blockSID: parseI(row[15]),
				sqlID: cleanField(row[16]), child: parseI(row[17]), lastCallET: parseI(row[18]),
				schema: cleanField(row[19]), execID: cleanField(row[20]), clientID: cleanField(row[21]), osUser: cleanField(row[22]), process: cleanField(row[23]),
				sqlText: strings.TrimSpace(row[24]),
			})
			return nil
		})
	if err != nil {
		return nil, err
	}
	out := make([]TraceEvent, 0, len(rows))
	chains := oracleChains(rows)
	var previous map[oracleSID]oracleObservedExec
	if e.cfg.IncludeRecentIdle {
		current := make(map[oracleSID]oracleObservedExec, len(rows))
		for _, r := range rows {
			current[oracleSID{r.inst, r.sid}] = r.observedExec()
		}
		e.mu.Lock()
		previous, e.recent = e.recent, current
		e.mu.Unlock()
	}
	for _, r := range rows {
		idle := e.cfg.IncludeRecentIdle && r.status == "INACTIVE" && r.sqlID != ""
		if idle && previous[oracleSID{r.inst, r.sid}] == r.observedExec() {
			continue
		}
		if !idle && !strings.EqualFold(r.status, "ACTIVE") {
			continue
		}
		ev := TraceEvent{
			Engine:       EngineOracle,
			Kind:         KindSQL,
			At:           now,
			DurationMS:   float64(r.lastCallET) * 1000, // V$SESSION 是秒
			InstanceID:   r.inst,
			ChildNumber:  r.child,
			Database:     r.service,
			OracleSample: "会话采样",
			Schema:       r.schema,
			Login:        r.username,
			ClientHost:   r.machine,
			Module:       r.module,
			AppName:      r.program,
			SQLID:        r.sqlID,
			SQL:          r.sqlText,
			SessionID:    strconv.FormatInt(r.sid, 10),
			WaitType:     r.waitEvent,
			SPID:         r.sid,
		}
		ev.Raw = map[string]string{"SERIAL#": itoa(r.serial), "SQL_EXEC_ID": r.execID, "ACTION": r.action, "CLIENT_IDENTIFIER": r.clientID, "OSUSER": r.osUser, "PROCESS": r.process, "WAIT_CLASS": r.waitClass, "STATE": r.state, "SECONDS_IN_WAIT": itoa(r.secondsWait)}
		if idle {
			ev.OracleSample = OraclePreviousSample
			ev.DurationMS = 0
			ev.WaitType = ""
			ev.Raw = map[string]string{"SERIAL#": itoa(r.serial), "SQL_EXEC_ID": r.execID, "PROCESS": r.process}
		} else if r.blockSID > 0 {
			ev.Kind = KindLock
			ev.Blocker = chains[oracleSID{r.inst, r.sid}]
		}
		if !strings.EqualFold(r.state, "WAITING") {
			ev.WaitType = ""
		}
		ev.Slow = ev.DurationMS >= e.cfg.SlowMS
		ev.Fingerprint = Fingerprint(ev)
		e.mu.Lock()
		e.seq++
		ev.ID = "or:sess:" + itoa(e.seq)
		e.mu.Unlock()
		out = append(out, ev)
	}
	return out, nil
}

// isOraclePermissionError 识别 ORA-00942 / ORA-01031。
func isOraclePermissionError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "ora-00942") || strings.Contains(msg, "ora-01031") ||
		strings.Contains(msg, "insufficient privileges") || strings.Contains(msg, "权限")
}

// shouldFallbackToV 判断是否该从 GV$ 降到 V$（RAC 视图不可用/权限不足）。
func shouldFallbackToV(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return isOraclePermissionError(err) || strings.Contains(msg, "ora-02030")
}
