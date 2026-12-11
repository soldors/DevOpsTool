package tracer

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// OracleConfig 是 Oracle 追踪配置。
type OracleConfig struct {
	Interval time.Duration
	Filter   FilterSpec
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
		instSel = "0 AS inst_id"
	}
	limit := "FETCH FIRST " + strconv.Itoa(cfg.RowLimit) + " ROWS ONLY"
	var b strings.Builder
	b.WriteString(oracleMarkerComment(cfg.Marker))
	fmt.Fprintf(&b, `SELECT %s, q.sql_id, q.child_number, q.plan_hash_value,
       q.executions, q.elapsed_time, q.cpu_time, q.application_wait_time,
       q.buffer_gets, q.disk_reads, q.rows_processed, q.fetches,
       q.last_active_time, q.module, q.action, q.service,
       q.parsing_schema_name, q.username, q.machine, q.sql_fulltext
  FROM %s q
 WHERE q.last_active_time >= SYSDATE - (%d / 86400)
   AND q.sql_id IS NOT NULL
   AND q.executions > 0
   AND UPPER(NVL(q.module, '')) NOT LIKE UPPER('%s') || '%%'
   AND q.sql_fulltext NOT LIKE '%%/* %s */%%'
   AND q.sql_fulltext NOT LIKE '%%V$SQL%%'
   AND q.sql_fulltext NOT LIKE '%%V$SESSION%%'
 ORDER BY q.last_active_time DESC
 %s`, instSel, table, cfg.LookbackSec, escapeLiteral(cfg.Marker), escapeLiteral(cfg.Marker), limit)
	return b.String()
}

// BuildOracleSessionQuery 构造 V$SESSION 活跃实时查询。
func BuildOracleSessionQuery(cfg OracleConfig, useV bool, selfSID int64) string {
	cfg = cfg.withDefaults()
	sess, sqlTable := "gv$session", "gv$sql"
	instSel, joinInst := "s.inst_id", "q.inst_id = s.inst_id AND "
	if useV {
		sess, sqlTable = "v$session", "v$sql"
		instSel, joinInst = "0 AS inst_id", ""
	}
	self := ""
	if selfSID > 0 {
		self = fmt.Sprintf("\n   AND s.sid <> %d", selfSID)
	}
	return oracleMarkerComment(cfg.Marker) + fmt.Sprintf(
		`SELECT %s, s.sid, s.serial#, s.status, s.username, s.machine, s.program,
       s.module, s.action, s.service_name, s.event, s.wait_class, s.state,
       s.seconds_in_wait, s.blocking_instance, s.blocking_session,
       s.sql_id, s.sql_child_number, s.last_call_et,
       q.cpu_time, q.elapsed_time, q.buffer_gets, q.disk_reads,
       q.rows_processed, q.sql_fulltext
  FROM %s s
  LEFT JOIN %s q ON %sq.sql_id = s.sql_id
                AND q.child_number = NVL(s.sql_child_number, 0)
 WHERE UPPER(NVL(s.program, '')) NOT LIKE UPPER('%s') || '%%'
   AND UPPER(NVL(s.module, '')) NOT LIKE UPPER('%s') || '%%'
   AND UPPER(NVL(s.action, '')) NOT LIKE UPPER('%s') || '%%'
   AND s.type = 'USER'%s
 ORDER BY 1, 2`, instSel, sess, sqlTable, joinInst,
		escapeLiteral(cfg.Marker), escapeLiteral(cfg.Marker), escapeLiteral(cfg.Marker), self)
}

// BuildOracleSelfSIDQuery 取当前会话 SID（用于防回环）。
const BuildOracleSelfSIDQuery = `SELECT TO_NUMBER(SYS_CONTEXT('USERENV','SID')) AS sid FROM dual`

// BuildOracleBindQuery 构造绑定变量捕获查询。
func BuildOracleBindQuery(sqlID string, child int, useAll bool) string {
	table := "gv$sql_bind_capture"
	if !useAll {
		table = "v$sql_bind_capture"
	}
	return fmt.Sprintf(`SELECT b.sql_id, b.child_number, b.name, b.position, b.datatype,
       b.datatype_string, b.value_string, b.last_captured
  FROM %s b
 WHERE b.sql_id = '%s'
   AND b.child_number = %d
   AND b.position > 0
 ORDER BY b.position`, table, escapeLiteral(sqlID), child)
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
		out = append(out, Param{Name: name, Type: typ, Value: oracleBindValue(code, row[6])})
	}
	return out
}

// oracleBindValue 把 VALUE_STRING 转成展示文本。
func oracleBindValue(code int64, raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "NULL"
	}
	if len(v) > 256 {
		v = v[:256] + "…"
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
		if !seen {
			ev := r.ev
			ev.DurationMS = float64(cur.elapsedUS) / 1000
			ev.CPUMS = float64(cur.cpuUS) / 1000
			ev.BufferGets = cur.gets
			ev.LogicalReads = cur.gets
			ev.DiskReads = cur.reads
			ev.PhysicalReads = cur.reads
			ev.RowCount = cur.rows
			ev.At = now
			ev.Slow = ev.DurationMS >= cfg.SlowMS
			ev.Fingerprint = Fingerprint(ev)
			d.since++
			ev.ID = "or:new:" + itoa(d.since)
			out = append(out, ev) // 真新游标：上报累计值，不做差值
			continue
		}
		delta := cur.sub(old)
		if delta.exec < 0 || delta.elapsedUS < 0 {
			ev := r.ev
			ev.DurationMS = float64(cur.elapsedUS) / 1000
			ev.CPUMS = float64(cur.cpuUS) / 1000
			ev.At = now
			ev.Slow = ev.DurationMS >= cfg.SlowMS
			ev.Fingerprint = Fingerprint(ev)
			d.since++
			ev.ID = "or:reset:" + itoa(d.since)
			out = append(out, ev) // 计数回退（child 重建/统计刷新）：报净值，不报负数
			continue
		}
		if delta.empty() {
			continue // 零增量：同一 SQL 不重复上报的唯一判据
		}
		switch {
		case delta.exec > 0:
			ev := r.ev
			ev.DurationMS = float64(delta.elapsedUS) / 1000
			ev.CPUMS = float64(delta.cpuUS) / 1000
			ev.BufferGets = delta.gets
			ev.LogicalReads = delta.gets
			ev.DiskReads = delta.reads
			ev.PhysicalReads = delta.reads
			ev.RowCount = delta.rows
			ev.At = now
			ev.Slow = ev.DurationMS >= cfg.SlowMS
			ev.Fingerprint = Fingerprint(ev)
			d.since++
			ev.ID = "or:exec:" + itoa(d.since)
			out = append(out, ev)
		case delta.exec == 0 && delta.elapsedUS > 0:
			// 单次长执行：executions 不变、耗时在涨；节流并回滚基线以免丢增量。
			if last, ok := d.lastEmit[k]; ok && now.Sub(last) < interval && delta.elapsedUS < 200000 {
				next[k] = old
				continue
			}
			d.lastEmit[k] = now
			ev := r.ev
			ev.DurationMS = float64(delta.elapsedUS) / 1000
			ev.CPUMS = float64(delta.cpuUS) / 1000
			ev.BufferGets = delta.gets
			ev.BufferGets = delta.gets
			ev.LogicalReads = delta.gets
			ev.DiskReads = delta.reads
			ev.PhysicalReads = delta.reads
			ev.At = now
			ev.Slow = true
			ev.Fingerprint = Fingerprint(ev)
			d.since++
			ev.ID = "or:long:" + itoa(d.since)
			out = append(out, ev)
		default:
			ev := r.ev
			ev.BufferGets = delta.gets
			ev.LogicalReads = delta.gets
			ev.DiskReads = delta.reads
			ev.PhysicalReads = delta.reads
			ev.RowCount = delta.rows
			ev.At = now
			ev.Fingerprint = Fingerprint(ev)
			d.since++
			ev.ID = "or:io:" + itoa(d.since)
			out = append(out, ev)
		}
	}
	d.prev = next
	return out
}

// ---------- 阻塞链 ----------

// oracleSessionRow 是 V$SESSION 一行（用于阻塞链）。
type oracleSessionRow struct {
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
	cpuUS       int64
	elapsedUS   int64
	gets        int64
	reads       int64
	rows        int64
}

// BuildBlockerChains 用 V$SESSION 的 blocking_session 构建 阻塞者→等待者 链。
func BuildBlockerChains(rows []oracleSessionRow) []string {
	bySID := make(map[int64]oracleSessionRow, len(rows))
	for _, r := range rows {
		bySID[r.sid] = r
	}
	var out []string
	for _, r := range rows {
		if r.blockSID == 0 || r.blockSID == r.sid {
			continue
		}
		blocker, ok := bySID[r.blockSID]
		if !ok {
			// 阻塞者不在本帧快照里：仍给出方向，但不编造细节。
			out = append(out, fmt.Sprintf("SID %d → SID %d（%s）", r.blockSID, r.sid, r.waitEvent))
			continue
		}
		out = append(out, fmt.Sprintf("SID %d · %s → SID %d · %s（%s，等待 %ds）",
			blocker.sid, oracleSessionLabel(blocker), r.sid, oracleSessionLabel(r),
			r.waitEvent, r.secondsWait))
	}
	sortStringsStable(out)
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

func sortStringsStable(list []string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// ---------- 引擎 ----------

// OracleEngine 是 Oracle 追踪引擎（V$SQL 增量 / V$SESSION 活跃双模式）。
type OracleEngine struct {
	runner  Runner
	target  core.Target
	secrets core.Secrets
	cfg     OracleConfig

	mu        sync.Mutex
	running   bool
	mode      Mode
	notice    string
	lastErr   error
	useV      bool // GV$ 不可用时降级到 V$
	differ    *oracleSQLDiffer
	selfSID   int64
	seq       int64
	sessionEv bool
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

// Start 启动采集：探测自身 SID，准备差值基线。
func (e *OracleEngine) Start(ctx context.Context) error {
	sid, err := e.probeSelfSID(ctx)
	if err != nil {
		// 探测失败不影响采集：退化为仅靠标记串防回环。
		e.mu.Lock()
		e.notice = "无法读取当前会话 SID（SYS_CONTEXT），已仅按语句标记防回环。"
		e.mu.Unlock()
	}
	e.mu.Lock()
	e.selfSID = sid
	e.running = true
	e.differ = newOracleSQLDiffer(10 * time.Minute)
	e.mu.Unlock()
	// 先跑一次同步采样建立基线（不产生事件），避免首帧把历史累计值当成增量。
	_, _ = e.Poll(ctx)
	return nil
}

func (e *OracleEngine) probeSelfSID(ctx context.Context) (int64, error) {
	var sid int64
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildOracleSelfSIDQuery,
		func(cols []string, row []string) error {
			if len(row) > 0 {
				sid = parseI(row[0])
			}
			return nil
		})
	return sid, err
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
	if mode == ModeSessionV {
		return e.pollSessions(ctx, useV)
	}
	return e.pollSQL(ctx, useV)
}

func (e *OracleEngine) pollSQL(ctx context.Context, useV bool) ([]TraceEvent, error) {
	rows := make([]oracleSQLRow, 0, 128)
	now := time.Now()
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildOracleSQLQuery(e.cfg, useV),
		func(cols []string, row []string) error {
			if len(row) < 20 {
				return nil
			}
			r := oracleSQLRow{
				key: oracleSQLKey{inst: parseI(row[0]), sqlID: strings.TrimSpace(row[1]), child: parseI(row[2])},
				snap: oracleSQLSnap{
					exec: parseI(row[4]), elapsedUS: parseI(row[5]), cpuUS: parseI(row[6]),
					appWaitUS: parseI(row[7]), gets: parseI(row[8]), reads: parseI(row[9]),
					rows: parseI(row[10]), lastAt: now,
				},
				ev: TraceEvent{
					Engine:     EngineOracle,
					Kind:       KindSQL,
					SQLID:      strings.TrimSpace(row[1]),
					Database:   strings.TrimSpace(row[15]),
					Schema:     cleanField(row[16]),
					Login:      cleanField(row[17]),
					ClientHost: cleanField(row[18]),
					Module:     cleanField(row[13]),
					AppName:    cleanField(row[14]),
					SQL:        strings.TrimSpace(row[19]),
				},
			}
			r.ev.SessionID = r.key.sqlID + "/" + strconv.FormatInt(r.key.child, 10)
			rows = append(rows, r)
			return nil
		})
	if err != nil {
		if isOraclePermissionError(err) {
			e.mu.Lock()
			e.notice = "追踪失败：当前账号无权访问 V$SQL / V$SESSION 等动态性能视图。请 DBA 执行：GRANT SELECT ON SYS.V_$SQL, SYS.V_$SESSION, SYS.V_$SQL_BIND_CAPTURE TO <账号>;（RAC 需同时授予 SYS.GV_$ 对应视图，或 GRANT SELECT_CATALOG_ROLE）"
			e.mu.Unlock()
			return nil, err
		}
		if !useV && shouldFallbackToV(err) {
			e.mu.Lock()
			e.useV = true
			e.notice = "GV$ 视图不可用，已降级为 V$ 单实例视图。"
			e.mu.Unlock()
		}
		return nil, err
	}
	e.mu.Lock()
	differ := e.differ
	e.mu.Unlock()
	return differ.Diff(rows, now, e.cfg.Interval, e.cfg), nil
}

func (e *OracleEngine) pollSessions(ctx context.Context, useV bool) ([]TraceEvent, error) {
	e.mu.Lock()
	selfSID := e.selfSID
	e.mu.Unlock()
	rows := make([]oracleSessionRow, 0, 64)
	now := time.Now()
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildOracleSessionQuery(e.cfg, useV, selfSID),
		func(cols []string, row []string) error {
			if len(row) < 24 {
				return nil
			}
			rows = append(rows, oracleSessionRow{
				inst: parseI(row[0]), sid: parseI(row[1]), serial: parseI(row[2]),
				status: cleanField(row[3]), username: cleanField(row[4]), machine: cleanField(row[5]),
				program: cleanField(row[6]), module: cleanField(row[7]), action: cleanField(row[8]),
				service: cleanField(row[9]), waitEvent: cleanField(row[10]), waitClass: cleanField(row[11]),
				state: cleanField(row[12]), secondsWait: parseI(row[13]),
				blockInst: parseI(row[14]), blockSID: parseI(row[15]),
				sqlID: cleanField(row[16]), child: parseI(row[17]), lastCallET: parseI(row[18]),
				cpuUS: parseI(row[19]), elapsedUS: parseI(row[20]),
				gets: parseI(row[21]), reads: parseI(row[22]), rows: parseI(row[23]),
				sqlText: strings.TrimSpace(row[24]),
			})
			return nil
		})
	if err != nil {
		return nil, err
	}
	out := make([]TraceEvent, 0, len(rows))
	for _, r := range rows {
		if r.sid == selfSID && selfSID > 0 {
			continue
		}
		ev := TraceEvent{
			Engine:        EngineOracle,
			Kind:          KindSQL,
			At:            now,
			DurationMS:    float64(r.lastCallET) * 1000, // V$SESSION 是秒
			CPUMS:         float64(r.cpuUS) / 1000,
			BufferGets:    r.gets,
			LogicalReads:  r.gets,
			DiskReads:     r.reads,
			PhysicalReads: r.reads,
			RowCount:      r.rows,
			Schema:        r.username,
			Login:         r.username,
			ClientHost:    r.machine,
			Module:        r.module,
			AppName:       r.program,
			SQLID:         r.sqlID,
			SQL:           r.sqlText,
			SessionID:     strconv.FormatInt(r.sid, 10),
			WaitType:      r.waitEvent,
			SPID:          r.sid,
		}
		if r.blockSID > 0 {
			ev.Kind = KindLock
			ev.Blocker = "SID " + strconv.FormatInt(r.blockSID, 10)
		}
		if strings.Contains(strings.ToUpper(r.waitEvent), "DEADLOCK") {
			ev.Kind = KindDeadlock
		}
		ev.Error = strings.EqualFold(r.status, "ERROR")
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
	return strings.Contains(msg, "ora-00942") || strings.Contains(msg, "ora-00904") ||
		strings.Contains(msg, "ora-01031") || strings.Contains(msg, "invalid identifier")
}
