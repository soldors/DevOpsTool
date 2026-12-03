package browse

import (
	"context"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

type CompletionList string

const (
	CompletionRelations  CompletionList = "relations"
	CompletionFunctions  CompletionList = "functions"
	CompletionProcedures CompletionList = "procedures"
	CompletionColumns    CompletionList = "columns"
)

type CompletionRequest struct {
	List   CompletionList `json:"list"`
	Schema string         `json:"schema,omitempty"`
	Table  string         `json:"table,omitempty"`
	Prefix string         `json:"prefix,omitempty"`
}

type CompletionCatalogReader interface {
	Complete(context.Context, core.Target, core.Secrets, CompletionRequest) ([]sqltext.CompletionItem, error)
}

// CompletionAnalysis 将冻结目标与方言上下文绑定，供同步和后台分析共用。
type CompletionAnalysis struct {
	Target core.Target
	Site   sqltext.CompletionContext
}

// AnalyzeCompletion 按目标驱动分析 SQL；未知驱动返回 false，不回退到 PostgreSQL。
func AnalyzeCompletion(target core.Target, text string, caret int) (CompletionAnalysis, bool) {
	var dialect sqltext.Dialect
	switch target.Driver {
	case core.DriverPostgres:
		dialect = sqltext.DialectPostgres
	case core.DriverMSSQL:
		dialect = sqltext.DialectTSQL
	case core.DriverMySQL:
		dialect = sqltext.DialectMySQL
	case core.DriverOracle:
		dialect = sqltext.DialectOracle
	default:
		return CompletionAnalysis{}, false
	}
	site, ok := sqltext.CompletionAtDialect(text, caret, dialect)
	if !ok {
		return CompletionAnalysis{}, false
	}
	return CompletionAnalysis{Target: target, Site: site}, true
}

// CatalogRequest 从同一方言上下文选择目录范围；列补全遇到本地或歧义来源时返回 false。
func (a CompletionAnalysis) CatalogRequest(list CompletionList) (CompletionRequest, bool) {
	request := CompletionRequest{List: list, Prefix: a.Site.Prefix}
	if list == CompletionColumns {
		sources := a.Site.CompletionSources()
		if len(sources) != 1 || sources[0].Local || sources[0].Table == "" {
			return CompletionRequest{}, false
		}
		request.Schema, request.Table = sources[0].Schema, sources[0].Table
		return request, true
	}
	if len(a.Site.Qualifiers) != 0 {
		request.Schema = a.Site.Qualifiers[len(a.Site.Qualifiers)-1]
	}
	return request, true
}
