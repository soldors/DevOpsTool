package core

import (
	"context"
	"time"
)

// ServerInfo 汇总一次成功连接测试得到的服务端信息。
type ServerInfo struct {
	Version    string          `json:"version"`      // 服务器版本描述
	Elapsed    time.Duration   `json:"elapsedNanos"` // 连接与校验总耗时
	Permission PermissionState `json:"permission"`   // 会话实际生效权限
	Database   string          `json:"database"`     // 实际连接的库
	ServerHost string          `json:"serverHost"`   // 服务器报告的主机名（可选）
	TLSUsed    bool            `json:"tlsUsed"`      // 是否启用了 TLS
}

// TestOutcome 是一次连接测试的完整结果，归属 TestID。
type TestOutcome struct {
	TestID  TestID        `json:"testId"`
	State   TestState     `json:"state"`
	Info    *ServerInfo   `json:"info,omitempty"` // 成功时非空
	Err     *Error        `json:"err,omitempty"`  // 失败时非空
	Elapsed time.Duration `json:"elapsedNanos"`
}

// Dialer 是协议适配器提供的最小连接探针（G04/G05 实现）。
// 实现必须：遵守 ctx 取消与超时；失败返回 *Error 分类错误；
// 不把 Secrets 写入任何错误文案。
type Dialer interface {
	Ping(ctx context.Context, t Target, s Secrets) (ServerInfo, error)
}

// CredentialResolver 由凭据服务实现（G03）。返回的 Secrets 由调用方
// 保证仅用于本次连接并在连接结束后丢弃。
type CredentialResolver interface {
	Resolve(ctx context.Context, ref CredentialRef) (Secrets, error)
}

// QueryRunner 是协议适配器提供的执行接口（G05/G08 实现）。
// 语义：执行一条已冻结目标的语句并取回完整快照；
// 只读由账号与会话共同保证；返回错误必须是分类错误。
type QueryRunner interface {
	RunQuery(ctx context.Context, t Target, s Secrets, sql string, limit int) (*ResultSnapshot, error)
}

// CatalogReader 是对象树元数据接口（G06 实现）。所有请求都归属
// 一次浏览任务（BrowseID/Generation 由调用方在事件中回显）。
// 分页参数 Limit<=0 表示由实现决定默认值。
type CatalogReader interface {
	Databases(ctx context.Context, t Target, s Secrets, page Paging) ([]DatabaseInfo, Paging, error)
	Schemas(ctx context.Context, t Target, s Secrets, database string, page Paging) ([]SchemaInfo, Paging, error)
	Relations(ctx context.Context, t Target, s Secrets, database, schema string, page Paging) ([]RelationInfo, Paging, error)
	Columns(ctx context.Context, t Target, s Secrets, database, schema, relation string, page Paging) ([]ColumnInfo, Paging, error)
}

// Paging 描述按需分页请求；Total<0 表示实现未统计总数。
type Paging struct {
	Offset int   `json:"offset"`
	Limit  int   `json:"limit"`
	Total  int64 `json:"total,omitempty"` // 返回值中携带总数
}

type DatabaseInfo struct {
	Name    string `json:"name"`
	Owner   string `json:"owner,omitempty"`
	Comment string `json:"comment,omitempty"`
}

type SchemaInfo struct {
	Name    string `json:"name"`
	Owner   string `json:"owner,omitempty"`
	Comment string `json:"comment,omitempty"`
}

type RelationKind string

const (
	RelationTable RelationKind = "table"
	RelationView  RelationKind = "view"
)

type RelationInfo struct {
	Schema  string       `json:"schema"`
	Name    string       `json:"name"`
	Kind    RelationKind `json:"kind"`
	Comment string       `json:"comment,omitempty"`
}

type ColumnInfo struct {
	Schema   string `json:"schema"`
	Table    string `json:"table"`
	Name     string `json:"name"`
	TypeName string `json:"typeName"`
	Nullable bool   `json:"nullable"`
	Default  string `json:"default,omitempty"`
	Comment  string `json:"comment,omitempty"`
	Position int    `json:"position"`
}

// Service 是后端总入口：UI 持有它并按需使用子服务。
// 各子服务在对应轮次交付具体实现；此接口冻结接线形态。
type Service struct {
	Events *Dispatcher
	// Credentials CredentialService  (G03)
	// Assets      AssetStore          (G02)
	// Connect     ConnectionTestService (G04)
	// Execution   ExecutionService      (G09)
}
