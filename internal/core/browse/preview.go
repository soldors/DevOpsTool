package browse

import (
	"context"

	"opstool/internal/core"
)

const DefaultObjectPreviewLimit = 100

// ObjectPreviewRequest 是冻结目标下的受限对象读取请求，不包含 SQL 文本。
type ObjectPreviewRequest struct {
	Object ObjectRef `json:"object"`
	Limit  int       `json:"limit"`
}

// ObjectPreviewRunner 只允许实现生成并执行受限的对象 SELECT。
type ObjectPreviewRunner interface {
	RunObjectPreview(context.Context, core.Target, core.Secrets, ObjectPreviewRequest) (*core.ResultSnapshot, error)
}
