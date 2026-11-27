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
