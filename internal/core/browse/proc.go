package browse

import (
	"context"

	"opstool/internal/core"
)

// ProcParamDirection 描述存储过程参数方向。
type ProcParamDirection string

const (
	ProcParamIn    ProcParamDirection = "IN"
	ProcParamOut   ProcParamDirection = "OUT"
	ProcParamInOut ProcParamDirection = "INOUT"
)

// ProcSummary 是存储过程精简条目。Package 供 Oracle 包内过程展示为 PKG.PROC。
type ProcSummary struct {
	Schema  string `json:"schema"`
	Package string `json:"package,omitempty"`
	Name    string `json:"name"`
}

// Display 返回 “PKG.PROC” 或 “PROC”。
func (p ProcSummary) Display() string {
	if p.Package != "" {
		return p.Package + "." + p.Name
	}
	return p.Name
}

// ProcParam 是存储过程参数元数据。
type ProcParam struct {
	Name         string             `json:"name"`
	Position     int                `json:"position"`
	Direction    ProcParamDirection `json:"direction"`
	DataType     string             `json:"dataType"`
	IsNullable   bool               `json:"isNullable"`
	HasDefault   bool               `json:"hasDefault"`
	DefaultValue string             `json:"defaultValue,omitempty"`
}

// ProcRequest 描述一次过程清单/参数查询；Schema 为空表示当前默认。
type ProcRequest struct {
	Database string `json:"database,omitempty"`
	Schema   string `json:"schema,omitempty"`
	Package  string `json:"package,omitempty"`
	Name     string `json:"name,omitempty"`
}

// ProcCatalogReader 由各方言适配器实现：按目标列出过程与解析参数。
type ProcCatalogReader interface {
	ListProcedures(context.Context, core.Target, core.Secrets, ProcRequest) ([]ProcSummary, error)
	ProcedureParams(context.Context, core.Target, core.Secrets, ProcRequest) ([]ProcParam, error)
}

// ProcCatalogWithParams 可以在读取清单时一并返回部分过程的参数。
// 参数 map 缺键表示仍需查询，存在且为空表示过程没有参数。
type ProcCatalogWithParams interface {
	ListProceduresWithParams(context.Context, core.Target, core.Secrets, ProcRequest) ([]ProcSummary, map[ProcSummary][]ProcParam, error)
}
