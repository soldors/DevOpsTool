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
	// MaxEventSizeKB 是单事件最大字节数（>0 时写入 MAX_EVENT_SIZE）。
	MaxEventSizeKB int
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
// error_reported / xml_deadlock_report，全部带 client_app_name 防回环谓词。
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
		"sqlserver.session_id, sqlserver.username, sqlserver.sql_text, package0.event_sequence)"
	extraWith := ""
	if cfg.MaxEventSizeKB > 0 {
		extraWith = fmt.Sprintf(", MAX_EVENT_SIZE = %d KB", cfg.MaxEventSizeKB)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `IF EXISTS (SELECT 1 FROM sys.server_event_sessions WHERE name = N'%s')
BEGIN
    RAISERROR ('OpsTool session already exists',16,1);
    RETURN;
END;
BEGIN TRY
CREATE EVENT SESSION %s ON SERVER
ADD EVENT sqlserver.sql_batch_completed(SET collect_batch_text = (1) %s WHERE %s),
ADD EVENT sqlserver.rpc_completed(SET collect_statement = (1) %s WHERE %s),
ADD EVENT sqlserver.attention(%s WHERE %s),
ADD EVENT sqlserver.blocked_process_report(%s WHERE %s),
ADD EVENT sqlserver.error_reported(%s WHERE %s AND [severity] >= 11),
ADD EVENT sqlserver.xml_deadlock_report
ADD TARGET package0.ring_buffer(SET max_memory = %d, max_events_limit = %d)
WITH (MAX_MEMORY = %d KB%s, EVENT_RETENTION_MODE = ALLOW_SINGLE_EVENT_LOSS,
      MAX_DISPATCH_LATENCY = %d SECONDS, TRACK_CAUSALITY = ON, STARTUP_STATE = OFF);
END TRY
BEGIN CATCH
    DECLARE @creationError nvarchar(2048) = ERROR_MESSAGE();
    RAISERROR (N'%%s',16,1,@creationError);
    RETURN;
END CATCH;
BEGIN TRY
    ALTER EVENT SESSION %s ON SERVER STATE = START;
END TRY
BEGIN CATCH
    DECLARE @startError nvarchar(2048) = ERROR_MESSAGE();
    DROP EVENT SESSION %s ON SERVER;
    RAISERROR (N'%%s',16,1,@startError);
END CATCH;
`,
		rawName, name,
		actions, pred, actions, pred, actions, pred, actions, pred, actions, pred,
		cfg.RingMaxMemoryKB, cfg.RingMaxEvents, cfg.RingMaxMemoryKB, extraWith, latency, name, name)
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
       IS_SRVROLEMEMBER('sysadmin') AS is_sa,
       (SELECT COUNT(*) FROM sys.server_event_sessions WHERE name LIKE N'OpsTool[_]Trace[_]%') AS existing_ops`

// BuildMSSQLDMVQuery 构造降级模式（活跃会话）查询。
func BuildMSSQLDMVQuery(cfg MSSQLConfig) string {
	return buildMSSQLDMVQuery(cfg, true)
}

// BuildMSSQLDeadlockHealthQuery 在 SQL Server 侧用 .nodes(...) 只取
// system_health 中的 xml_deadlock_report 节点，避免把整份 ring_buffer 拉回客户端。
const BuildMSSQLDeadlockHealthQuery = `SELECT CAST(x.event_data AS nvarchar(max)) AS target_data
FROM sys.dm_xe_session_targets AS t
JOIN sys.dm_xe_sessions AS s ON s.address = t.event_session_address
CROSS APPLY (SELECT CAST(t.target_data AS xml) AS data) AS rb
CROSS APPLY rb.data.nodes('/RingBufferTarget/event[@name="xml_deadlock_report"]') AS x(event_data)
WHERE s.name = N'system_health' AND t.target_name = N'ring_buffer'`

// ---------- XEvent XML 解析 ----------

const (
	maxRingBufferSegmentBytes = 32 << 20 // 单次解析 XML 段上限（32 MiB）
	maxRingBufferEvents       = 100000   // 单批最多解析事件数，防微型事件海量堆积 OOM
	maxNestedReportBytes      = 8 << 20  // 内嵌死锁/阻塞 XML 字段上限（8 MiB）
	maxDeadlockEntities       = 1024     // 死锁进程/持有者/等待者列表上限
	maxDeadlockLinks          = 8192     // 死锁关系链边数上限（消除 owners×waiters 笛卡尔积放大）
)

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

func xeEventSequence(item xeEvent) int64 {
	for _, f := range item.Actions {
		if f.Name == "event_sequence" || strings.EqualFold(f.Name, "package0.event_sequence") {
			return parseI(xeFieldText(f))
		}
	}
	for _, f := range item.Data {
		if f.Name == "event_sequence" || strings.EqualFold(f.Name, "package0.event_sequence") {
			return parseI(xeFieldText(f))
		}
	}
	return 0
}

// ParseRingBuffer 流式解析 ring_buffer XML 为统一事件：只逐个解码 <event>，
// 不再整包复制 []byte 或构造包含全部事件的巨型 XML 结构树。
func ParseRingBuffer(raw string, cfg MSSQLConfig) []TraceEvent {
	events, _ := parseRingBufferAfter(raw, cfg, 0)
	return events
}

// parseRingBufferAfter 只解析 event_sequence 大于 minSeq 的事件，并返回本批最大序号。
// minSeq=0 等价于全量 ParseRingBuffer；无 event_sequence 的旧 XML 仍全部解析。
func parseRingBufferAfter(raw string, cfg MSSQLConfig, minSeq int64) (events []TraceEvent, maxSeq int64) {
	cfg = cfg.withDefaults()
	idx := strings.Index(raw, "<RingBufferTarget")
	if idx < 0 {
		return nil, 0
	}
	segment := raw[idx:]
	// 畸形载荷边界：截断超长段并限制单批事件数，XML 解码器在截断处安全返回已解析前缀。
	if len(segment) > maxRingBufferSegmentBytes {
		segment = segment[:maxRingBufferSegmentBytes]
	}
	dec := xml.NewDecoder(strings.NewReader(segment))
	for decoded := 0; ; {
		if decoded >= maxRingBufferEvents {
			break
		}
		tok, err := dec.Token()
		if err != nil {
			break
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "event" {
			continue
		}
		var item xeEvent
		if err := dec.DecodeElement(&item, &start); err != nil {
			break
		}
		decoded++
		seq := xeEventSequence(item)
		if seq > maxSeq {
			maxSeq = seq
		}
		if minSeq > 0 && seq > 0 && seq <= minSeq {
			continue
		}
		if ev, ok := parseXEvent(item, cfg); ok {
			events = append(events, ev)
		}
	}
	return events, maxSeq
}

func parseXEvent(item xeEvent, cfg MSSQLConfig) (TraceEvent, bool) {
	fields := make(map[string]string, len(item.Data)+len(item.Actions))
	for _, f := range item.Data {
		fields[f.Name] = xeFieldText(f)
	}
	for _, f := range item.Actions {
		fields[f.Name] = xeFieldText(f)
	}
	if seq := xeEventSequence(item); seq > 0 && fields["event_sequence"] == "" {
		fields["event_sequence"] = strconv.FormatInt(seq, 10)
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
		ClientIP:      parseXEventClientIP(fields),
		AppName:       cleanField(fields["client_app_name"]),
		Login:         cleanField(fields["username"]),
		SQL:           strings.TrimSpace(statement),
		Raw:           fields,
	}
	ev.SessionID = strconv.FormatInt(ev.SPID, 10)
	ev.Kind = kindOfXEvent(item.Name)
	if item.Name == "rpc_completed" && len(ev.Params) == 0 {
		if _, ps, ok := ParseMSSQLSpExecutesql(ev.SQL); ok && len(ps) > 0 {
			ev.Params = ps
		}
	}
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
	if len(report) > maxNestedReportBytes {
		return nil
	}
	var dx deadlockXML
	if err := xml.NewDecoder(strings.NewReader(report[start:])).Decode(&dx); err != nil {
		return nil
	}
	processes := dx.ProcessList.Processes
	if len(processes) > maxDeadlockEntities {
		processes = processes[:maxDeadlockEntities]
	}
	victims := make(map[string]bool, len(dx.VictimList.Victims))
	for _, v := range dx.VictimList.Victims {
		victims[v.ID] = true
	}
	byID := make(map[string]DeadlockVictim, len(processes))
	for _, p := range processes {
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
resourcesLoop:
	for _, res := range dx.ResourceList.Resources {
		if res.ObjectName != "" && chain.Resource == "" {
			chain.Resource = res.ObjectName
			if res.IndexName != "" {
				chain.Resource += " (" + res.IndexName + ")"
			}
		}
		owners, waiters := res.OwnerList.Owners, res.WaiterList.Waiters
		if len(owners) > maxDeadlockEntities {
			owners = owners[:maxDeadlockEntities]
		}
		if len(waiters) > maxDeadlockEntities {
			waiters = waiters[:maxDeadlockEntities]
		}
		for _, owner := range owners {
			for _, waiter := range waiters {
				if len(chain.Cycle) >= maxDeadlockLinks {
					break resourcesLoop
				}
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
	if len(chain.Cycle) == 0 && len(processes) > 0 {
		for _, p := range processes {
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
	if len(report) > maxNestedReportBytes {
		return "", ""
	}
	var bx blockedProcessXML
	if err := xml.NewDecoder(strings.NewReader(report[start:])).Decode(&bx); err != nil {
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

	mu             sync.Mutex
	running        bool
	cleanupPending bool
	stopMu         sync.Mutex
	mode           Mode
	notice         string
	lastErr        error
	seen           map[string]struct{}
	seenSeq        []string
	seq            int64
	firstPoll      bool
	lastEventSeq   int64

	// SQL Server 客户端 IP 补全状态（避免每次轮询重复探测/查询）。
	dmvClientIPDisabledUntil    time.Time
	clientIPEnrichDisabledUntil time.Time
}

// NewMSSQLEngine 创建 SQL Server 追踪引擎。
func NewMSSQLEngine(runner Runner, target core.Target, secrets core.Secrets, cfg MSSQLConfig) *MSSQLEngine {
	cfg = cfg.withDefaults()
	if cfg.SessionName == "" {
		cfg.SessionName = core.NewID("OpsTool_Trace_")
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
		e.resetEventCursorLocked()
		e.mu.Unlock()
		return nil
	}
	if err := e.runner.Exec(ctx, e.target, e.secrets, BuildMSSQLSessionDDL(e.cfg)); err != nil {
		if isPermissionError(err) {
			// 仅 DDL 内部清理本次已成功创建的会话，避免误删其他实例。
			e.mu.Lock()
			e.mode = ModeDMV
			e.notice = "无权创建 Extended Events 会话（需要 ALTER ANY EVENT SESSION），已降级为活跃会话(DMV)模式。"
			e.running = true
			e.firstPoll = true
			e.mu.Unlock()
			return nil
		}
		return fmt.Errorf("XEvents %s 启动失败，请核对服务端会话状态：%w", e.cfg.SessionName, err)
	}
	e.mu.Lock()
	e.running = true
	e.firstPoll = true
	e.resetEventCursorLocked()
	e.mu.Unlock()
	if ctx.Err() != nil {
		if err := e.Stop(context.Background()); err != nil {
			return err
		}
		return ctx.Err()
	}
	return nil
}

// precheck 读取权限并决定模式。
func (e *MSSQLEngine) precheck(ctx context.Context) error {
	var canSession, canView string
	var existing int64
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, BuildMSSQLPermissionProbe,
		func(cols []string, row []string) error {
			if len(row) >= 3 {
				canSession, canView = row[0], row[1]
				if len(row) > 3 {
					existing = parseI(row[3])
				}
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
	if existing > 0 {
		e.notice = fmt.Sprintf("发现 %d 个已有 OpsTool_Trace_ 会话，可能仍在使用。异常退出后请 DBA 核对 sys.server_event_sessions，仅停止并删除已确认的残留。", existing)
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

// Stop 停止采集并清理服务端会话（幂等）。
func (e *MSSQLEngine) Stop(ctx context.Context) error {
	e.stopMu.Lock()
	defer e.stopMu.Unlock()
	e.mu.Lock()
	needDrop := e.mode != ModeDMV && (e.running || e.cleanupPending)
	e.running = false
	e.mu.Unlock()
	if !needDrop {
		return nil
	}
	if ctx.Err() != nil {
		ctx = context.Background()
	}
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	err := e.runner.Exec(c, e.target, e.secrets, BuildMSSQLDropDDL(e.cfg.SessionName))
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cleanupPending = err != nil
	if err != nil {
		e.lastErr = err
		e.notice = fmt.Sprintf("XEvents %s 停止未确认，请 DBA 核对 sys.server_event_sessions，确认归属后停止并删除", e.cfg.SessionName)
		return fmt.Errorf("%s：%w", e.notice, err)
	}
	if strings.Contains(e.notice, "停止未确认") {
		e.notice = ""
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
	out := e.dedup(events)
	if mode == ModeXEvents {
		e.enrichMSSQLClientIPs(ctx, out)
	}
	return out, nil
}

// Sequence values are local to one server-side XEvent session.
func (e *MSSQLEngine) resetEventCursorLocked() {
	e.lastEventSeq = 0
	clear(e.seen)
	e.seenSeq = nil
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
	// XEvents 模式的自建会话已订阅 sqlserver.xml_deadlock_report；空闲轮询
	// 不再拉取 system_health 的整份 ring_buffer，避免多标签并发时内存暴涨。
	e.mu.Lock()
	minSeq := e.lastEventSeq
	e.mu.Unlock()
	events, maxSeq := parseRingBufferAfter(raw, e.cfg, minSeq)
	if maxSeq > 0 {
		e.mu.Lock()
		if maxSeq < e.lastEventSeq {
			// 服务端会话疑似被重建：序号回退，清空游标后全量重扫一次。
			e.resetEventCursorLocked()
			e.mu.Unlock()
			events, _ = parseRingBufferAfter(raw, e.cfg, 0)
			e.mu.Lock()
			e.lastEventSeq = maxSeq
		} else if maxSeq > e.lastEventSeq {
			e.lastEventSeq = maxSeq
		}
		e.mu.Unlock()
	}
	return events, nil
}

func (e *MSSQLEngine) pollDMV(ctx context.Context) ([]TraceEvent, error) {
	return e.pollMSSQLDMV(ctx)
}

func parseMSSQLTime(v string, fallback time.Time) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05.9999999", "2006-01-02T15:04:05.9999999", time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, strings.TrimSpace(v)); err == nil {
			return t
		}
	}
	return fallback
}

// dedup 优先用 package0.event_sequence 去重；无序号时退回时间戳+事件名+SPID+
// 耗时+语句+等待类型的复合键，FIFO 淘汰防无限增长。
func (e *MSSQLEngine) dedup(events []TraceEvent) []TraceEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]TraceEvent, 0, len(events))
	for _, ev := range events {
		if strings.EqualFold(ev.AppName, e.cfg.AppName) {
			continue // 自身回环
		}
		key := ""
		if seq := strings.TrimSpace(ev.Raw["event_sequence"]); seq != "" {
			key = "seq:" + seq + "|" + string(ev.Kind) + "|" + strconv.FormatInt(ev.SPID, 10)
		} else {
			key = ev.At.UTC().Format(time.RFC3339Nano) + "|" + string(ev.Kind) + "|" +
				strconv.FormatInt(ev.SPID, 10) + "|" + strconv.FormatFloat(ev.DurationMS, 'f', -1, 64) + "|" +
				ev.SQL + "|" + ev.WaitType
		}
		if _, ok := e.seen[key]; ok {
			continue
		}
		e.seen[key] = struct{}{}
		e.seenSeq = append(e.seenSeq, key)
		if len(e.seenSeq) > 40000 {
			for _, old := range e.seenSeq[:20000] {
				delete(e.seen, old)
			}
			copy(e.seenSeq, e.seenSeq[20000:])
			clear(e.seenSeq[len(e.seenSeq)-20000:])
			e.seenSeq = e.seenSeq[:len(e.seenSeq)-20000]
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
