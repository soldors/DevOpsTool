package core

import "time"

// 环境标识。生产连接在 UI 用琥珀色侧线标识（界面规范）。
type Environment string

const (
	EnvProduction  Environment = "production"
	EnvTesting     Environment = "testing"
	EnvDevelopment Environment = "development"
	EnvCustom      Environment = "custom"
)

// Driver 标识资产使用的协议驱动。首期交付 postgres；
// http/ssh/sftp 为 G15–G19 预留。
type Driver string

const (
	DriverPostgres Driver = "postgres"
	DriverMSSQL    Driver = "mssql"
	DriverMySQL    Driver = "mysql"
	DriverOracle   Driver = "oracle"
	DriverHTTP     Driver = "http"
	DriverSSH      Driver = "ssh"
	DriverSFTP     Driver = "sftp"
)

// CredentialRef 指向受保护凭据存储中的条目，不含秘密本体。
type CredentialRef string

// Target 是发起执行、浏览或测试时冻结的目标快照。
// 运行期间 UI 不得修改；切换目标必须发起新请求。
type Target struct {
	AssetID           AssetID       `json:"assetId"`
	AssetName         string        `json:"assetName"`
	Environment       Environment   `json:"environment"`
	Driver            Driver        `json:"driver"`
	Host              string        `json:"host"`
	Port              int           `json:"port"`
	Database          string        `json:"database"`
	CredentialRef     CredentialRef `json:"credentialRef"`
	ReadOnly          bool          `json:"readOnly"`    // 资产声明的只读意图
	TLSMode           string        `json:"tlsMode"`     // disable/prefer/require/verify-full；空串 = prefer
	ConnectUser       string        `json:"connectUser"` // 显式用户名；为空时使用凭据中的 username 字段
	OracleConnectMode string        `json:"oracleConnectMode,omitempty"`
	OracleRole        string        `json:"oracleRole,omitempty"`
	Schema            string        `json:"schema,omitempty"`          // Oracle 当前 Schema / 浏览作用域
	SSHTunnelHostID   string        `json:"sshTunnelHostId,omitempty"` // 可选：经此 SSH 主机隧道拨号
}

// TLS 模式常量（G05 冻结取值；空串等价 TLSPrefer）。
const (
	TLSDisable    = "disable"
	TLSPrefer     = "prefer"
	TLSRequire    = "require"
	TLSVerifyFull = "verify-full"
)

// NormalTLSMode 返回规范化后的 TLS 模式。
func NormalTLSMode(mode string) string {
	switch mode {
	case TLSDisable, TLSRequire, TLSVerifyFull:
		return mode
	default:
		return TLSPrefer
	}
}

// Secrets 是凭据服务解析出的秘密集合（如 {"password": "..."}）。
// 只在后端流转，禁止写入日志、事件与错误文案。
type Secrets map[string]string

// 全局执行契约常量（开发文档冻结值）。
const (
	DefaultQueryTimeout = 30 * time.Second // 查询默认超时
	PreviewRowLimit     = 10_000           // 交互预览默认上限
	PreviewByteLimit    = 1 << 20          // 结构化预览/响应正文的预览字节上限
	TextQueryByteLimit  = 1 << 20          // 任意文本查询快照的列名、显示文本与二进制保留前缀总字节上限
)

// Column 描述结果列；TypeName 使用数据库报告的类型名。
type Column struct {
	Name     string `json:"name"`
	TypeName string `json:"typeName"`
}

// Cell 是一个结果单元。Value 为驱动返回的原生类型
// （nil=SQL NULL；string/int64/float64/bool/time.Time/[]byte），
// Text 为显示与导出的字符串形式，NULL 的 Text 为空串。
type Cell struct {
	Value any    `json:"value"`
	Text  string `json:"text"`
}

// Row 是一行结果。
type Row = []Cell

// ResultSet 是第 2 个及之后结果集的快照载荷，字段与主集保持同一语义。
type ResultSet struct {
	Columns   []Column `json:"columns"`
	Rows      []Row    `json:"rows"`
	ReadRows  int      `json:"readRows"`
	Truncated bool     `json:"truncated,omitempty"`
	Notice    string   `json:"notice,omitempty"`
}

// ResultSnapshot 是一次执行的不可变结果快照（RES 契约）。
// 来源、列、行、读取行数、耗时、截断标记与完成时间一一对应；
// 导出与筛选排序都基于同一快照，不重跑 SQL。
type ResultSnapshot struct {
	RunID       RunID           `json:"runId"`
	Target      Target          `json:"target"`
	Permission  PermissionState `json:"permission"` // 执行会话的真实生效权限
	SQL         string          `json:"sql"`
	Columns     []Column        `json:"columns"`
	Rows        []Row           `json:"rows"`
	ReadRows    int             `json:"readRows"`  // 实际读取的行数（含截断前全部）
	Truncated   bool            `json:"truncated"` // 是否达到预览上限被截断
	Elapsed     time.Duration   `json:"elapsedNanos"`
	CompletedAt time.Time       `json:"completedAt"`
	Notice      string          `json:"notice,omitempty"` // 附加消息（如截断说明）
	// AdditionalSets 仅承载第 2 个及之后的结果集；主集仍使用上方原有字段。
	AdditionalSets []ResultSet `json:"additionalSets,omitempty"`
	// Messages 承载 PRINT / 服务器信息消息（已脱敏）。
	Messages []string `json:"messages,omitempty"`
}
