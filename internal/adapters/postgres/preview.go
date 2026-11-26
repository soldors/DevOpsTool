package postgres

import (
	"sort"
	"strconv"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type Preview struct {
	Object            browse.ObjectRef `json:"object"`
	SQL               string           `json:"sql"`
	Columns           []string         `json:"columns"`
	Limit             int              `json:"limit"`
	SourceColumnCount int              `json:"sourceColumnCount"`
	ReadOnly          bool             `json:"readOnly"`
}

func BuildPreview(ref browse.ObjectRef, details []browse.ColumnDetail, selected []string, limit int) (*Preview, *core.Error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = core.PreviewRowLimit
	}
	if limit > core.PreviewRowLimit {
		return nil, core.NewError(core.ErrInvalid, "postgres.preview", "预览行数上限超出允许范围", nil)
	}
	ordered := append([]browse.ColumnDetail(nil), details...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Position < ordered[j].Position })
	byName := make(map[string]browse.ColumnDetail, len(ordered))
	for _, column := range ordered {
		if column.Object != ref {
			return nil, core.NewError(core.ErrState, "postgres.preview", "列详情属于其他对象", nil)
		}
		if _, exists := byName[column.Name]; exists {
			return nil, core.NewError(core.ErrState, "postgres.preview", "列详情包含重复列名", nil)
		}
		byName[column.Name] = column
	}
	columns := selected
	if columns == nil {
		columns = make([]string, 0, len(ordered))
		for _, column := range ordered {
			columns = append(columns, column.Name)
		}
	}
	if len(columns) == 0 {
		return nil, core.NewError(core.ErrInvalid, "postgres.preview", "预览至少需要一列", nil)
	}
	quoted := make([]string, 0, len(columns))
	seen := make(map[string]bool, len(columns))
	for _, name := range columns {
		if _, ok := byName[name]; !ok {
			return nil, core.NewError(core.ErrInvalid, "postgres.preview", "所选列不存在或当前账号不可见", nil)
		}
		if seen[name] {
			return nil, core.NewError(core.ErrInvalid, "postgres.preview", "所选列重复", nil)
		}
		if strings.IndexByte(name, 0) >= 0 {
			return nil, core.NewError(core.ErrInvalid, "postgres.preview", "列名包含非法字符", nil)
		}
		seen[name] = true
		quoted = append(quoted, QuoteIdentifier(name))
	}
	sql := "SELECT " + strings.Join(quoted, ", ") + " FROM " + QuoteQualified(ref.Schema, ref.Relation) + " LIMIT " + strconv.Itoa(limit)
	return &Preview{Object: ref, SQL: sql, Columns: append([]string(nil), columns...), Limit: limit, SourceColumnCount: len(ordered), ReadOnly: true}, nil
}
