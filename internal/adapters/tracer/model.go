// Package tracer 提供 SQL Server 与 Oracle 的实时 SQL 追踪统一抽象。
//
// 设计要点：
//   - 统一事件模型 TraceEvent，两个引擎产出同一结构，UI 只按 Engine 切换列定义；
//   - FilterSpec 分离「服务端下推过滤」与「前端快筛」，前者下推为 SQL/XEvent 谓词，
//     后者在本地内存上做毫秒级筛选，不中断采集；
//   - Ring 为固定上限环形缓冲，超限淘汰最旧记录，长跑不 OOM；
//   - 采集引擎只依赖窄接口 Runner（StreamQuery + Exec），便于用假实现单测。
package tracer

import (
	"strings"
	"time"
)

// Engine 标识数据库引擎。
type Engine string

const (
	EngineMSSQL    Engine = "mssql"
	EngineOracle   Engine = "oracle"
	EngineMySQL    Engine = "mysql"
	EnginePostgres Engine = "postgres"
)

// Label 返回引擎的展示名。
func (e Engine) Label() string {
	switch e {
	case EngineMSSQL:
		return "SQL Server"
	case EngineOracle:
		return "Oracle"
	case EngineMySQL:
		return "MySQL"
	case EnginePostgres:
		return "PostgreSQL"
	}
	return string(e)
}

// Badge 返回 24×24 徽标文案。
func (e Engine) Badge() string {
	switch e {
	case EngineMSSQL:
		return "MS"
	case EngineOracle:
		return "OR"
	case EngineMySQL:
		return "MY"
	case EnginePostgres:
		return "PG"
	}
	return "DB"
}

// EventKind 是事件类型（对应表格语义胶囊）。
type EventKind string

const (
	KindRPC      EventKind = "RPC"
	KindBatch    EventKind = "BATCH"
	KindSQL      EventKind = "SQL"
	KindError    EventKind = "ERROR"
	KindLock     EventKind = "LOCK"
	KindDeadlock EventKind = "DEADLOCK"
)

// Param 是一个绑定参数/过程参数。
type Param struct {
	Name       string
	Type       string
	Value      string
	CapturedAt string `json:"capturedAt,omitempty"`
}

// DeadlockVictim 描述死锁中的一个参与者。
type DeadlockVictim struct {
	SessionID string
	SPID      int64
	Login     string
	App       string
	Host      string
	Query     string
	LockMode  string
	WaitRes   string
}

// DeadlockChain 是死锁报告的结构化结果。
type DeadlockChain struct {
	Victim   DeadlockVictim
	Partners []DeadlockVictim
	Resource string
	Cycle    []string
}

// TraceEvent 是统一追踪事件。
type TraceEvent struct {
	ID     string    `json:"id"`
	Engine Engine    `json:"engine"`
	Kind   EventKind `json:"kind"`
	At     time.Time `json:"at"`

	Executions    int64   `json:"executions,omitempty"`
	AvgDurationMS float64 `json:"avgDurationMs,omitempty"`
	InstanceID    int64   `json:"instanceId,omitempty"`
	ChildNumber   int64   `json:"childNumber,omitempty"`
	OracleSample  string  `json:"oracleSample,omitempty"`
	DurationMS    float64 `json:"durationMs"`
	CPUMS         float64 `json:"cpuMs"`

	LogicalReads  int64 `json:"logicalReads"`
	BufferGets    int64 `json:"bufferGets"`
	PhysicalReads int64 `json:"physicalReads"`
	DiskReads     int64 `json:"diskReads"`
	Writes        int64 `json:"writes"`
	RowCount      int64 `json:"rowCount"`

	Database string `json:"database"`
	Schema   string `json:"schema"`

	SPID      int64  `json:"spid"`
	SessionID string `json:"sessionId"`

	ClientPID  int    `json:"clientPid,omitempty"`
	ClientHost string `json:"clientHost"`
	ClientIP   string `json:"clientIP,omitempty"`
	AppName    string `json:"appName"`
	Module     string `json:"module"`
	Login      string `json:"login"`

	SQL         string `json:"sql"`
	SQLID       string `json:"sqlId"`
	Fingerprint string `json:"fingerprint"`

	Params []Param `json:"params,omitempty"`

	WaitType string `json:"waitType,omitempty"`
	Blocker  string `json:"blocker,omitempty"`

	Raw map[string]string `json:"raw,omitempty"`

	Error    bool           `json:"error"`
	Slow     bool           `json:"slow"`
	Deadlock *DeadlockChain `json:"deadlock,omitempty"`
}

// ComparisonMS uses the average for multi-execution intervals, keeping the total for aggregation.
func (e TraceEvent) ComparisonMS() float64 {
	if e.Engine == EngineOracle && e.Executions > 0 {
		return e.DurationMS / float64(e.Executions)
	}
	return e.DurationMS
}

// Summary 返回表格里显示的单行 SQL 摘要（压平空白、截断到 n 个字符）。
func (e TraceEvent) Summary(n int) string {
	return Summarize(e.SQL, n)
}

// Summarize 压平空白并按 rune 截断。
func Summarize(sql string, n int) string {
	flat := strings.Join(strings.Fields(sql), " ")
	if n <= 0 || len([]rune(flat)) <= n {
		return flat
	}
	r := []rune(flat)
	return string(r[:n]) + "…"
}

// FilterSpec 同时描述服务端下推条件与前端快筛条件。
type FilterSpec struct {
	ProceduresOnly bool `json:"proceduresOnly,omitempty"`
	LocksOnly      bool `json:"locksOnly,omitempty"`
	// 服务端下推（构造到 SQL / XEvent 谓词里）。
	Databases     []string `json:"databases,omitempty"` // 包含库（空=全部）
	ExcludeDBs    []string `json:"excludeDatabases,omitempty"`
	Schema        string   `json:"schema,omitempty"`
	AppName       string   `json:"appName,omitempty"`
	ClientHost    string   `json:"clientHost,omitempty"`
	ClientIP      string   `json:"clientIP,omitempty"`
	Login         string   `json:"login,omitempty"`
	SQLID         string   `json:"sqlId,omitempty"`
	MinDurationMS float64  `json:"minDurationMs,omitempty"`

	// 前端快筛（不重下发）。
	Keyword       string  `json:"keyword,omitempty"`
	Fingerprint   string  `json:"fingerprint,omitempty"`
	ExcludeSystem bool    `json:"excludeSystem,omitempty"`
	SlowOnly      bool    `json:"slowOnly,omitempty"`
	ErrorOnly     bool    `json:"errorOnly,omitempty"`
	HideNoise     bool    `json:"hideNoise,omitempty"`
	SlowMS        float64 `json:"slowMs,omitempty"` // 慢查询阈值，默认 500
}

// SlowThreshold 返回慢查询阈值（默认 500ms）。
func (f FilterSpec) SlowThreshold() float64 {
	if f.SlowMS > 0 {
		return f.SlowMS
	}
	return 500
}

// HasServerFilter 报告是否存在需要下推的服务端条件。
func (f FilterSpec) HasServerFilter() bool {
	return len(f.Databases) > 0 || len(f.ExcludeDBs) > 0 || f.Schema != "" ||
		f.AppName != "" || f.ClientHost != "" || f.Login != "" || f.SQLID != "" || f.MinDurationMS > 0
}

// Mode 是引擎采集模式。
type Mode string

const (
	// SQL Server
	ModeXEvents Mode = "xevents" // 首选：Extended Events ring_buffer
	ModeDMV     Mode = "dmv"     // 降级：sys.dm_exec_requests 活跃会话

	// Oracle
	ModeLocalOracle Mode = "oracle-opstool"
	ModeLocalOCI    Mode = "oracle-oci"   // 本机 OCI Hook（客户端进程内拦截）
	ModeOracleSniff Mode = "oracle-sniff" // 网卡嗅探（管理员，SIO_RCVALL）
	ModeOracleProxy Mode = "oracle-proxy" // 本机 TNS 转发代理（普通权限）
	ModeTraceFile   Mode = "oracle-trc"
	ModeSQLV        Mode = "vsql"     // V$SQL 增量统计
	ModeSessionV    Mode = "vsession" // V$SESSION 活跃实时

	// MySQL / PostgreSQL 轻量只读
	ModeProcessList Mode = "processlist"
	ModePGActivity  Mode = "pg_stat_activity"
)

// ModeLabel 返回模式的展示名。
func ModeLabel(e Engine, m Mode) string {
	switch e {
	case EngineMSSQL:
		if m == ModeDMV {
			return "活跃会话(DMV)"
		}
		return "XEvents"
	case EngineOracle:
		if m == ModeLocalOracle {
			return "OpsTool 本机"
		}
		if m == ModeLocalOCI {
			return "本机 OCI"
		}
		if m == ModeOracleSniff {
			return "网络嗅探"
		}
		if m == ModeOracleProxy {
			return "TNS 代理"
		}
		if m == ModeTraceFile {
			return "SQL Trace 文件"
		}
		if m == ModeSessionV {
			return "活跃会话"
		}
		return "V$SQL 增量"
	case EngineMySQL:
		return "进程列表"
	case EnginePostgres:
		return "pg_stat_activity"
	}
	return string(m)
}

// Modes 返回该引擎支持的模式（顺序即下拉顺序）。
func Modes(e Engine) []Mode {
	if e == EngineMSSQL {
		return []Mode{ModeXEvents, ModeDMV}
	}
	switch e {
	case EngineMySQL:
		return []Mode{ModeProcessList}
	case EnginePostgres:
		return []Mode{ModePGActivity}
	}
	return []Mode{ModeSQLV, ModeSessionV}
}
