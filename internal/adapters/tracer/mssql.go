package tracer

import (
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// Runner 是追踪引擎所需的最小数据库能力，由 mssql / oracle 适配器实现。
type Runner interface {
	// StreamQuery 逐行回调（适配器 UM 已实现，两引擎共用）。
	StreamQuery(ctx context.Context, t core.Target, s core.Secrets, sql string, fn func(cols []string, row []string) error) (int, error)
	// Exec 执行无结果集的语句（CREATE/DROP EVENT SESSION 等）。
	Exec(ctx context.Context, t core.Target, s core.Secrets, sql string) error
}

// MSSQLConfig 是 SQL Server 追踪配置。
type MSSQLConfig struct {
	// SessionName 是 XEvent 会话名（空则自动生成唯一名）。
	SessionName string
	// Interval 是轮询间隔。
	Interval time.Duration
	// Filter 是过滤条件（服务端下推 + 前端快筛）。
	Filter FilterSpec
	// AppName 是自身应用名，用于防回环。
	AppName string
	// RingMaxMemoryKB 是 ring_buffer 内存上限（KB）。
	RingMaxMemoryKB int
	// RingMaxEvents 是 ring_buffer 事件数上限。
	RingMaxEvents int
	// SlowMS 是慢查询阈值（解析期打标）。
	SlowMS float64
}

func (c MSSQLConfig) withDefaults() MSSQLConfig {
	if c.Interval < 300*time.Millisecond {
		c.Interval = 500 * time.Millisecond
	}
	if c.AppName == "" {
		c.AppName = "OpsTool"
	}
	if c.RingMaxMemoryKB <= 0 {
		c.RingMaxMemoryKB = 4096
	}
	if c.RingMaxEvents <= 0 {
		c.RingMaxEvents = 50000
	}
	if c.SlowMS <= 0 {
		c.SlowMS = c.Filter.SlowThreshold()
	}
	return c
}

// 会话名白名单：只允许安全标识符，杜绝注入。
var xeventNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_@$#-]{0,100}$`)

func sanitizeSessionName(name string) string {
	if xeventNamePattern.MatchString(name) {
		return name
	}
	return "OpsTool_Trace"
}

// quoteXEventName 用 [..] 包裹并转义 ]。
func quoteXEventName(name string) string {
	return "[" + strings.ReplaceAll(sanitizeSessionName(name), "]", "]]") + "]"
}

// mssqlSelfAppPredicate 生成防回环谓词（XEvent WHERE 支持比较/AND/OR，不支持函数）。
func mssqlSelfAppPredicate(app string) string {
	return "(sqlserver.client_app_name <> N'" + strings.ReplaceAll(app, "'", "''") + "')"
}

// BuildMSSQLSessionDDL 构造 CREATE EVENT SESSION 的完整批处理。
//
// 幂等：先 STOP（若在跑）再 DROP（若存在），随后 CREATE 并 START。
// 事件：rpc_completed / sql_batch_completed / attention / blocked_process_report /
// xml_deadlock_report，全部带 client_app_name 防回环谓词。
func BuildMSSQLSessionDDL(cfg MSSQLConfig) string {
	cfg = cfg.withDefaults()
	name := quoteXEventName(cfg.SessionName)
	rawName := strings.ReplaceAll(sanitizeSessionName(cfg.SessionName), "'", "''")
	pred := mssqlSelfAppPredicate(cfg.AppName)
	latency := 0
	if cfg.Interval >= time.Second {
		latency = int(cfg.Interval / time.Second)
	}
	actions := "ACTION (sqlserver.client_app_name, sqlserver.client_hostname, sqlserver.database_name, " +
		"sqlserver.session_id, sqlserver.username, sqlserver.sql_text)"
	var b strings.Builder
	fmt.Fprintf(&b, `IF EXISTS (SELECT 1 FROM sys.server_event_sessions WHERE name = N'%s')
BEGIN
    IF EXISTS (SELECT 1 FROM sys.dm_xe_sessions WHERE name = N'%s')
        ALTER EVENT SESSION %s ON SERVER STATE = STOP;
    DROP EVENT SESSION %s ON SERVER;
END;
CREATE EVENT SESSION %s ON SERVER
ADD EVENT sqlserver.sql_batch_completed(SET collect_batch_text = (1) %s WHERE %s),
ADD EVENT sqlserver.rpc_completed(SET collect_statement = (1) %s WHERE %s),
ADD EVENT sqlserver.attention(%s WHERE %s),
ADD EVENT sqlserver.blocked_process_report(%s WHERE %s),
ADD EVENT sqlserver.xml_deadlock_report
ADD TARGET package0.ring_buffer(SET max_memory = %d, max_events_limit = %d)
WITH (MAX_MEMORY = %d KB, EVENT_RETENTION_MODE = ALLOW_SINGLE_EVENT_LOSS,
      MAX_DISPATCH_LATENCY = %d SECONDS, TRACK_CAUSALITY = ON, STARTUP_STATE = OFF);
ALTER EVENT SESSION %s ON SERVER STATE = START;
`,
		rawName, rawName, name, name, name,
		actions, pred, actions, pred, actions, pred, actions, pred,
		cfg.RingMaxMemoryKB, cfg.RingMaxEvents, cfg.RingMaxMemoryKB, latency, name)
	return b.String()
}

// BuildMSSQLDropDDL 构造幂等清理语句（停止/关闭/异常回滚时必须执行）。
func BuildMSSQLDropDDL(session string) string {
	name := quoteXEventName(session)
	rawName := strings.ReplaceAll(sanitizeSessionName(session), "'", "''")
	return fmt.Sprintf(`IF EXISTS (SELECT 1 FROM sys.dm_xe_sessions WHERE name = N'%s')
    ALTER EVENT SESSION %s ON SERVER STATE = STOP;
IF EXISTS (SELECT 1 FROM sys.server_event_sessions WHERE name = N'%s')
    DROP EVENT SESSION %s ON SERVER;`, rawName, name, rawName, name)
}

// BuildMSSQLRingQuery 构造 ring_buffer 读取语句（参数化会话名由调用方绑定）。
// 适配器不支持参数绑定，因此这里用字面量（会话名已过白名单正则）。
func BuildMSSQLRingQuery(session string) string {
	raw := strings.ReplaceAll(sanitizeSessionName(session), "'", "''")
	return "SELECT CAST(t.target_data AS nvarchar(max)) AS target_data " +
		"FROM sys.dm_xe_session_targets AS t " +
		"JOIN sys.dm_xe_sessions AS s ON s.address = t.event_session_address " +
		"WHERE s.name = N'" + raw + "' AND t.target_name = N'ring_buffer'"
}

// BuildMSSQLPermissionProbe 构造权限预检语句（任何登录都能执行）。
const BuildMSSQLPermissionProbe = `SELECT HAS_PERMS_BY_NAME(NULL, NULL, 'ALTER ANY EVENT SESSION') AS can_session,
       HAS_PERMS_BY_NAME(NULL, NULL, 'VIEW SERVER STATE') AS can_view,
       IS_SRVROLEMEMBER('sysadmin') AS is_sa`

// BuildMSSQLDMVQuery 构造降级模式（活跃会话）查询。
func BuildMSSQLDMVQuery(cfg MSSQLConfig) string {
	cfg = cfg.withDefaults()
	app := strings.ReplaceAll(cfg.AppName, "'", "''")
	sql := `SELECT r.session_id, r.start_time, r.status, r.command, r.cpu_time,
       r.total_elapsed_time, r.logical_reads, r.reads, r.writes, r.row_count,
       r.wait_type, r.blocking_session_id,
       DB_NAME(r.database_id) AS database_name,
       s.host_name, s.program_name, s.login_name,
       SUBSTRING(t.text, (r.statement_start_offset / 2) + 1,
                 ((CASE r.statement_end_offset WHEN -1 THEN DATALENGTH(t.text)
                        ELSE r.statement_end_offset END - r.statement_start_offset) / 2) + 1) AS statement_text,
       t.text AS batch_text
FROM sys.dm_exec_requests AS r
JOIN sys.dm_exec_sessions AS s ON s.session_id = r.session_id
CROSS APPLY sys.dm_exec_sql_text(r.sql_handle) AS t
WHERE r.session_id <> @@SPID
  AND r.session_id <> ISNULL(r.blocking_session_id, 0) + 0 * 0
  AND s.is_user_process = 1
  AND ISNULL(s.program_name, N'') <> N'` + app + `'
ORDER BY r.total_elapsed_time DESC`
	return sql
}

// BuildMSSQLDeadlockHealthQuery 从 system_health 会话取死锁报告（无 XEvents 权限时的死锁来源）。
const BuildMSSQLDeadlockHealthQuery = `SELECT CAST(t.target_data AS nvarchar(max)) AS target_data
FROM sys.dm_xe_session_targets AS t
JOIN sys.dm_xe_sessions AS s ON s.address = t.event_session_address
WHERE s.name = N'system_health' AND t.target_name = N'ring_buffer'`

// ---------- XEvent XML 解析 ----------

type xeValue struct {
	Text  string `xml:",chardata"`
	Inner string `xml:",innerxml"`
}

type xeField struct {
	Name  string  `xml:"name,attr"`
	Value xeValue `xml:"value"`
}

type xeEvent struct {
	Name      string    `xml:"name,attr"`
	Timestamp string    `xml:"timestamp,attr"`
	Data      []xeField `xml:"data"`
	Actions   []xeField `xml:"action"`
}

type xeTarget struct {
	Events []xeEvent `xml:"event"`
}

// ParseRingBuffer 解析 ring_buffer XML 为统一事件。
func ParseRingBuffer(raw string, cfg MSSQLConfig) []TraceEvent {
	cfg = cfg.withDefaults()
	idx := strings.Index(raw, "<RingBufferTarget")
	if idx < 0 {
		return nil
	}
	var target xeTarget
	if err := xml.Unmarshal([]byte(raw[idx:]), &target); err != nil {
		return nil
	}
	out := make([]TraceEvent, 0, len(target.Events))
	for _, item := range target.Events {
		if ev, ok := parseXEvent(item, cfg); ok {
			out = append(out, ev)
		}
	}
	return out
}

func parseXEvent(item xeEvent, cfg MSSQLConfig) (TraceEvent, bool) {
	fields := make(map[string]string, len(item.Data)+len(item.Actions))
	for _, f := range item.Data {
		fields[f.Name] = xeFieldText(f)
	}
	for _, f := range item.Actions {
		fields[f.Name] = xeFieldText(f)
	}
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(item.Timestamp))
	if err != nil {
		at = time.Now()
	}
	statement := firstField(fields, "sql_text", "batch_text", "statement")
	switch item.Name {
	case "rpc_completed":
		statement = firstField(fields, "statement", "batch_text", "sql_text")
	case "sql_batch_completed":
		statement = firstField(fields, "batch_text", "statement", "sql_text")
	}
	ev := TraceEvent{
		Engine:        EngineMSSQL,
		At:            at,
		DurationMS:    parseF(fields["duration"]) / 1000, // 微秒 → 毫秒
		CPUMS:         float64(parseI(firstField(fields, "cpu_time", "cpu"))) / 1000,
		LogicalReads:  parseI(firstField(fields, "logical_reads", "reads")),
		PhysicalReads: parseI(fields["physical_reads"]),
		Writes:        parseI(firstField(fields, "writes", "logical_writes")),
		RowCount:      parseI(fields["row_count"]),
		SPID:          parseI(firstField(fields, "session_id", "spid")),
		Database:      cleanField(fields["database_name"]),
		ClientHost:    cleanField(fields["client_hostname"]),
		AppName:       cleanField(fields["client_app_name"]),
		Login:         cleanField(fields["username"]),
		SQL:           strings.TrimSpace(statement),
		Raw:           fields,
	}
	ev.SessionID = strconv.FormatInt(ev.SPID, 10)
	ev.Kind = kindOfXEvent(item.Name)
	ev.Error = ev.Kind == KindError || parseI(firstField(fields, "severity", "error_number")) >= 11
	ev.Slow = ev.DurationMS >= cfg.SlowMS
	ev.WaitType = strings.TrimSpace(fields["wait_type"])
	ev.Fingerprint = Fingerprint(ev)
	ev.Deadlock = parseDeadlockReport(fields["xml_report"])
	if ev.Deadlock == nil {
		ev.Deadlock = parseDeadlockReport(fields["xml_deadlock_report"])
	}
	if ev.Kind == KindLock {
		ev.Blocker, ev.WaitType = parseBlockedProcess(fields["blocked_process"])
	}
	// 无 SQL 文本但语义重要的事件（错误/取消/死锁/阻塞）也必须保留。
	keep := statement != "" || ev.Kind == KindError || ev.Kind == KindDeadlock || ev.Kind == KindLock ||
		item.Name == "attention"
	return ev, keep
}

func xeFieldText(f xeField) string {
	if v := strings.TrimSpace(f.Value.Text); v != "" {
		return v
	}
	return strings.TrimSpace(f.Value.Inner)
}

func kindOfXEvent(name string) EventKind {
	switch name {
	case "rpc_completed":
		return KindRPC
	case "sql_batch_completed":
		return KindBatch
	case "error_reported":
		return KindError
	case "xml_deadlock_report":
		return KindDeadlock
	case "blocked_process_report":
		return KindLock
	}
	return KindSQL
}

// cleanField 去掉 XEvents 文本列尾部的零字节/控制字符填充。
func cleanField(v string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == 0 || r == 0xFEFF || (r < 0x20 && r != '\t' && r != '\n' && r != '\r') {
			return -1
		}
		return r
	}, v))
}

func firstField(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func parseF(v string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return 0
	}
	return f
}

func parseI(v string) int64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return 0
	}
	return int64(f)
}

// ---------- 死锁与阻塞链解析 ----------

type deadlockXML struct {
	VictimList struct {
		Victims []struct {
			ID string `xml:"id,attr"`
		} `xml:"victimProcess"`
	} `xml:"victim-list"`
	ProcessList struct {
		Processes []struct {
			ID        string `xml:"id,attr"`
			SPID      int64  `xml:"spid,attr"`
			WaitRes   string `xml:"waitresource,attr"`
			LockMode  string `xml:"lockmode,attr"`
			Login     string `xml:"loginname,attr"`
			Host      string `xml:"hostname,attr"`
			App       string `xml:"clientapp,attr"`
			CurrentDB string `xml:"currentdbname,attr"`
			InputBuf  string `xml:"inputbuf"`
		} `xml:"process"`
	} `xml:"process-list"`
	ResourceList struct {
		Resources []struct {
			ObjectName string `xml:"objectname,attr"`
			IndexName  string `xml:"indexname,attr"`
			OwnerList  struct {
				Owners []struct {
					ID   string `xml:"id,attr"`
					Mode string `xml:"mode,attr"`
				} `xml:"owner"`
			} `xml:"owner-list"`
			WaiterList struct {
				Waiters []struct {
					ID   string `xml:"id,attr"`
					Mode string `xml:"mode,attr"`
				} `xml:"waiter"`
			} `xml:"waiter-list"`
		} `xml:",any"`
	} `xml:"resource-list"`
}

// parseDeadlockReport 解析 xml_deadlock_report 的 <deadlock> 段。
func parseDeadlockReport(report string) *DeadlockChain {
	report = strings.TrimSpace(report)
	if report == "" {
		return nil
	}
	start := strings.Index(report, "<deadlock>")
	if start < 0 {
		return nil
	}
	var dx deadlockXML
	if err := xml.Unmarshal([]byte(report[start:]), &dx); err != nil {
		return nil
	}
	victims := make(map[string]bool, len(dx.VictimList.Victims))
	for _, v := range dx.VictimList.Victims {
		victims[v.ID] = true
	}
	byID := make(map[string]DeadlockVictim, len(dx.ProcessList.Processes))
	for _, p := range dx.ProcessList.Processes {
		byID[p.ID] = DeadlockVictim{
			SessionID: strconv.FormatInt(p.SPID, 10),
			SPID:      p.SPID,
			Login:     cleanField(p.Login),
			App:       cleanField(p.App),
			Host:      cleanField(p.Host),
			Query:     strings.TrimSpace(p.InputBuf),
			LockMode:  p.LockMode,
			WaitRes:   p.WaitRes,
		}
	}
	chain := &DeadlockChain{}
	for id := range victims {
		if p, ok := byID[id]; ok {
			chain.Victim = p
			break
		}
	}
	for _, res := range dx.ResourceList.Resources {
		if res.ObjectName != "" && chain.Resource == "" {
			chain.Resource = res.ObjectName
			if res.IndexName != "" {
				chain.Resource += " (" + res.IndexName + ")"
			}
		}
		for _, owner := range res.OwnerList.Owners {
			for _, waiter := range res.WaiterList.Waiters {
				if owner.ID == "" || waiter.ID == "" || owner.ID == waiter.ID {
					continue
				}
				from, ok1 := byID[owner.ID]
				to, ok2 := byID[waiter.ID]
				if !ok1 || !ok2 {
					continue
				}
				chain.Cycle = append(chain.Cycle, from.SessionID+" → "+to.SessionID)
				if to.SPID != chain.Victim.SPID && !containsVictim(chain.Partners, to.SPID) {
					chain.Partners = append(chain.Partners, to)
				}
			}
		}
	}
	if len(chain.Cycle) == 0 && len(dx.ProcessList.Processes) > 0 {
		for _, p := range dx.ProcessList.Processes {
			if p.ID == chain.Victim.SessionID {
				continue
			}
			if v, ok := byID[p.ID]; ok && v.SPID != chain.Victim.SPID {
				chain.Partners = append(chain.Partners, v)
			}
		}
	}
	return chain
}

func containsVictim(list []DeadlockVictim, spid int64) bool {
	for _, v := range list {
		if v.SPID == spid {
			return true
		}
	}
	return false
}

type blockedProcessXML struct {
	Report struct {
		Blocked struct {
			Process struct {
				SPID    string `xml:"spid,attr"`
				WaitRes string `xml:"waitresource,attr"`
				Lock    string `xml:"lockMode,attr"`
				App     string `xml:"clientapp,attr"`
				Host    string `xml:"hostname,attr"`
				Login   string `xml:"loginname,attr"`
				DB      string `xml:"currentdbname,attr"`
				Input   string `xml:"inputbuf"`
			} `xml:"process"`
		} `xml:"blocked-process"`
		Blocking struct {
			Process struct {
				SPID  string `xml:"spid,attr"`
				Lock  string `xml:"lockMode,attr"`
				App   string `xml:"clientapp,attr"`
				Host  string `xml:"hostname,attr"`
				Login string `xml:"loginname,attr"`
				Input string `xml:"inputbuf"`
			} `xml:"process"`
		} `xml:"blocking-process"`
	} `xml:"blocked-process-report"`
}

// parseBlockedProcess 返回（阻塞者描述，等待资源/模式描述）。
func parseBlockedProcess(report string) (string, string) {
	report = strings.TrimSpace(report)
	if report == "" {
		return "", ""
	}
	start := strings.Index(report, "<blocked-process-report")
	if start < 0 {
		return "", ""
	}
	var bx blockedProcessXML
	if err := xml.Unmarshal([]byte(report[start:]), &bx); err != nil {
		return "", ""
	}
	b := bx.Report.Blocking.Process
	blocker := "SPID " + b.SPID
	if v := cleanField(b.Login); v != "" {
		blocker += " · " + v
	}
	if v := cleanField(b.App); v != "" {
		blocker += " · " + v
	}
	if v := cleanField(b.Host); v != "" {
		blocker += " · " + v
	}
	w := bx.Report.Blocked.Process
	wait := ""
	if w.WaitRes != "" {
		wait = "等待 " + w.WaitRes
	}
	if w.Lock != "" || b.Lock != "" {
		if wait != "" {
			wait += " "
		}
		wait += "模式 " + b.Lock + " → " + w.Lock
	}
	return blocker, strings.TrimSpace(wait)
}

// ---------- 引擎 ----------

// MSSQLEngine 是 SQL Server 追踪引擎（XEvents 首选，DMV 降级）。
type MSSQLEngine struct {
	runner  Runner
	target  core.Target
	secrets core.Secrets
	cfg     MSSQLConfig

	mu        sync.Mutex
	running   bool
	mode      Mode
	notice    string
	lastErr   error
	seen      map[string]struct{}
	seenSeq   []string
	seq       int64
	firstPoll bool
}

// NewMSSQLEngine 创建 SQL Server 追踪引擎。
func NewMSSQLEngine(runner Runner, target core.Target, secrets core.Secrets, cfg MSSQLConfig) *MSSQLEngine {
	cfg = cfg.withDefaults()
	if cfg.SessionName == "" {
		cfg.SessionName = fmt.Sprintf("OpsTool_Trace_%d", time.Now().UnixNano()%1000000)
	}
	cfg.SessionName = sanitizeSessionName(cfg.SessionName)
	return &MSSQLEngine{
		runner: runner, target: target, secrets: secrets, cfg: cfg,
		mode: ModeXEvents, seen: make(map[string]struct{}, 1024),
	}
}

// Mode 返回当前采集模式。
func (e *MSSQLEngine) Mode() Mode {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mode
}

// Notice 返回降级/权限说明（空表示一切正常）。
func (e *MSSQLEngine) Notice() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.notice
}

// SessionName 返回 XEvent 会话名（清理用）。
func (e *MSSQLEngine) SessionName() string { return e.cfg.SessionName }

// Start 启动采集：先做权限预检，再建 XEvent 会话；权限不足降级 DMV。
func (e *MSSQLEngine) Start(ctx context.Context) error {
	if err := e.precheck(ctx); err != nil {
		return err
	}
	e.mu.Lock()
	mode := e.mode
	e.mu.Unlock()
	if mode == ModeDMV {
		e.mu.Lock()
		e.running = true
		e.firstPoll = true
		e.mu.Unlock()
		return nil
	}
	if err := e.runner.Exec(ctx, e.target, e.secrets, BuildMSSQLSessionDDL(e.cfg)); err != nil {
		if isPermissionError(err) {
			// 建会话缺权限：立即降级，并尽力清理可能残留的半成品会话。
			e.cleanupBestEffort(ctx)
			e.mu.Lock()
			e.mode = ModeDMV
			e.notice = "无权创建 Extended Events 会话（需要 ALTER ANY EVENT SESSION），已降级为活跃会话(DMV)模式。"
			e.running = true
			e.firstPoll = true
			e.mu.Unlock()
			return nil
		}
		e.cleanupBestEffort(ctx)
		return err
	}
	e.mu.Lock()
	e.running = true
	e.firstPoll = true
	e.mu.Unlock()
	return nil
}

// precheck 读取权限并决定模式。
func (e *MSSQLEngine) precheck(ctx context.Context) error {
	var canSession, canView string
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildMSSQLPermissionProbe,
		func(cols []string, row []string) error {
			if len(row) >= 3 {
				canSession, canView = row[0], row[1]
			}
			return nil
		})
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		// 预检失败不阻断：留给实际 DDL 报错再降级。
		e.lastErr = err
		return nil
	}
	if strings.TrimSpace(canSession) == "0" && strings.TrimSpace(canView) == "0" {
		e.mode = ModeXEvents
		e.notice = "缺少 VIEW SERVER STATE 与 ALTER ANY EVENT SESSION 权限，追踪可能无法采集。请 DBA 授予这两个权限。"
		return nil
	}
	if strings.TrimSpace(canSession) == "0" {
		e.mode = ModeDMV
		e.notice = "无权创建 Extended Events 会话（需要 ALTER ANY EVENT SESSION），已降级为活跃会话(DMV)模式。"
	}
	return nil
}

// cleanupBestEffort 尽力清理服务端 XEvent 会话（失败不改变主错误）。
func (e *MSSQLEngine) cleanupBestEffort(ctx context.Context) {
	if e.cfg.SessionName == "" {
		return
	}
	// 用独立超时上下文，避免主 ctx 已取消导致清理被跳过。
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = e.runner.Exec(c, e.target, e.secrets, BuildMSSQLDropDDL(e.cfg.SessionName))
}

// Stop 停止采集并清理服务端会话（幂等）。
func (e *MSSQLEngine) Stop(ctx context.Context) error {
	e.mu.Lock()
	wasRunning, mode := e.running, e.mode
	e.running = false
	e.mu.Unlock()
	if mode == ModeDMV || !wasRunning {
		// DMV 无服务端对象；非运行态也做一次兜底清理，防止上次异常残留。
		e.cleanupBestEffort(ctx)
		return nil
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := e.runner.Exec(c, e.target, e.secrets, BuildMSSQLDropDDL(e.cfg.SessionName)); err != nil {
		e.mu.Lock()
		e.lastErr = err
		e.mu.Unlock()
		return err
	}
	return nil
}

// Poll 拉取一批新事件（自动去重）。
func (e *MSSQLEngine) Poll(ctx context.Context) ([]TraceEvent, error) {
	e.mu.Lock()
	running, mode := e.running, e.mode
	e.mu.Unlock()
	if !running {
		return nil, nil
	}
	var events []TraceEvent
	var err error
	if mode == ModeDMV {
		events, err = e.pollDMV(ctx)
	} else {
		events, err = e.pollXEvents(ctx)
	}
	if err != nil {
		e.mu.Lock()
		e.lastErr = err
		e.mu.Unlock()
		return nil, err
	}
	return e.dedup(events), nil
}

func (e *MSSQLEngine) pollXEvents(ctx context.Context) ([]TraceEvent, error) {
	var raw string
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildMSSQLRingQuery(e.cfg.SessionName),
		func(cols []string, row []string) error {
			if len(row) > 0 {
				raw = row[0]
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	events := ParseRingBuffer(raw, e.cfg)
	// 死锁额外从 system_health 补一份（覆盖无自建会话权限的情形）。
	if len(events) == 0 {
		var health string
		_, _ = e.runner.StreamQuery(ctx, e.target, e.secrets, BuildMSSQLDeadlockHealthQuery,
			func(cols []string, row []string) error {
				if len(row) > 0 {
					health = row[0]
				}
				return nil
			})
		if strings.TrimSpace(health) != "" {
			for _, ev := range ParseRingBuffer(health, e.cfg) {
				if ev.Kind == KindDeadlock {
					events = append(events, ev)
				}
			}
		}
	}
	return events, nil
}

func (e *MSSQLEngine) pollDMV(ctx context.Context) ([]TraceEvent, error) {
	var out []TraceEvent
	now := time.Now()
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildMSSQLDMVQuery(e.cfg),
		func(cols []string, row []string) error {
			if len(row) < 18 {
				return nil
			}
			spid := parseI(row[0])
			ev := TraceEvent{
				Engine:        EngineMSSQL,
				Kind:          KindSQL,
				At:            parseMSSQLTime(row[1], now),
				DurationMS:    float64(parseI(row[5])), // total_elapsed_time 已是毫秒
				CPUMS:         float64(parseI(row[4])),
				LogicalReads:  parseI(row[6]),
				PhysicalReads: parseI(row[7]),
				Writes:        parseI(row[8]),
				RowCount:      parseI(row[9]),
				WaitType:      cleanField(row[10]),
				SPID:          spid,
				SessionID:     strconv.FormatInt(spid, 10),
				Database:      cleanField(row[12]),
				ClientHost:    cleanField(row[13]),
				AppName:       cleanField(row[14]),
				Login:         cleanField(row[15]),
				SQL:           strings.TrimSpace(row[16]),
			}
			if blocker := parseI(row[11]); blocker > 0 {
				ev.Blocker = "SPID " + strconv.FormatInt(blocker, 10)
				ev.Kind = KindLock
			}
			ev.Slow = ev.DurationMS >= e.cfg.SlowMS
			ev.Fingerprint = Fingerprint(ev)
			out = append(out, ev)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func parseMSSQLTime(v string, fallback time.Time) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05.9999999", "2006-01-02T15:04:05.9999999", time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, strings.TrimSpace(v)); err == nil {
			return t
		}
	}
	return fallback
}

// dedup 用「时间戳+事件名+SPID+语句+消息」复合键去重，FIFO 淘汰防无限增长。
func (e *MSSQLEngine) dedup(events []TraceEvent) []TraceEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]TraceEvent, 0, len(events))
	for _, ev := range events {
		if strings.EqualFold(ev.AppName, e.cfg.AppName) {
			continue // 自身回环
		}
		key := ev.At.UTC().Format(time.RFC3339Nano) + "|" + string(ev.Kind) + "|" +
			strconv.FormatInt(ev.SPID, 10) + "|" + ev.SQL + "|" + ev.WaitType
		if _, ok := e.seen[key]; ok {
			continue
		}
		e.seen[key] = struct{}{}
		e.seenSeq = append(e.seenSeq, key)
		if len(e.seenSeq) > 40000 {
			for _, old := range e.seenSeq[:20000] {
				delete(e.seen, old)
			}
			e.seenSeq = append([]string(nil), e.seenSeq[20000:]...)
		}
		e.seq++
		ev.ID = "ms:" + itoa(e.seq)
		out = append(out, ev)
	}
	return out
}

// isPermissionError 识别权限被拒（SQL Server 错误号 + 文本兜底）。
func isPermissionError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"permission", "denied", "alter any event session", "view server state",
		"control server", "not have permission", "权限",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	for _, code := range []string{"15247", "229", "230", "262", "297", "300"} {
		if strings.Contains(msg, "mssql: "+code+" ") || strings.Contains(msg, "error "+code+")") {
			return true
		}
	}
	return false
}
