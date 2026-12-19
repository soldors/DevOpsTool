package audit

import (
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

// 事件来源标记；本地历史固定为 local，服务端追踪接入后使用其他值。
const (
	SourceLocal  = "local"
	SourceServer = "server"
)

// Filter 是审计/历史查询条件（G14）。空切片表示不过滤该维度。
type Filter struct {
	// Additional restricts local queries to the same immutable UI criteria as exports.
	Additional   func(Record) bool  `json:"-"`
	Modules      []Module           `json:"modules,omitempty"`
	AssetIDs     []core.AssetID     `json:"assetIds,omitempty"`
	Environments []core.Environment `json:"environments,omitempty"`
	States       []string           `json:"states,omitempty"`
	ErrorKinds   []core.ErrorKind   `json:"errorKinds,omitempty"`
	Sources      []string           `json:"sources,omitempty"`
	CorrIDs      []string           `json:"corrIds,omitempty"`  // G79：逻辑身份对账（重试链全部尝试）
	TimeFrom     time.Time          `json:"timeFrom,omitempty"` // 按 StartedAt（零值时回退 FinishedAt）
	TimeTo       time.Time          `json:"timeTo,omitempty"`
	MinDuration  time.Duration      `json:"minDuration,omitempty"`
	MaxDuration  time.Duration      `json:"maxDuration,omitempty"`
	FreeText     string             `json:"freeText,omitempty"` // 匹配 Target/Message/SQLPreview
	NewestFirst  bool               `json:"newestFirst"`
}

// QueryPage 描述分页；Limit<=0 表示取全部。
type QueryPage struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

// Query 按条件过滤并分页，返回当前页与匹配总数。
func (s *Store) Query(f Filter, page QueryPage) ([]Record, int, error) {
	all, _, err := s.ReadAll()
	if err != nil {
		return nil, 0, err
	}
	matched := make([]Record, 0, len(all))
	for _, rec := range all {
		if rec.matches(f) {
			matched = append(matched, rec)
		}
	}
	if f.NewestFirst {
		for i, j := 0, len(matched)-1; i < j; i, j = i+1, j-1 {
			matched[i], matched[j] = matched[j], matched[i]
		}
	}
	if page.Offset < 0 {
		page.Offset = 0
	}
	if page.Offset >= len(matched) || page.Limit <= 0 {
		return nil, len(matched), nil
	}
	end := page.Offset + page.Limit
	if end > len(matched) {
		end = len(matched)
	}
	return matched[page.Offset:end], len(matched), nil
}

// Get 按 ID 返回单条详情。
func (s *Store) Get(id string) (Record, bool, error) {
	all, _, err := s.ReadAll()
	if err != nil {
		return Record{}, false, err
	}
	for _, rec := range all {
		if rec.ID == id {
			return rec, true, nil
		}
	}
	return Record{}, false, nil
}

func containsModule(list []Module, m Module) bool {
	if len(list) == 0 {
		return true
	}
	for _, item := range list {
		if item == m {
			return true
		}
	}
	return false
}

func containsString[T ~string](list []T, v T) bool {
	if len(list) == 0 {
		return true
	}
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func (rec Record) matches(f Filter) bool {
	if !containsModule(f.Modules, rec.Module) ||
		!containsString(f.AssetIDs, rec.AssetID) ||
		!containsString(f.Environments, rec.Environment) ||
		!containsString(f.States, rec.State) ||
		!containsString(f.ErrorKinds, rec.ErrorKind) ||
		!containsString(f.Sources, rec.Source) {
		return false
	}
	if !containsString(f.CorrIDs, rec.CorrID) {
		return false
	}
	// 时间窗按记录归属时间判定：缺少开始时间时回退到完成时间（与桌面 UI 同口径）。
	at := rec.StartedAt
	if at.IsZero() {
		at = rec.FinishedAt
	}
	if !f.TimeFrom.IsZero() && at.Before(f.TimeFrom) {
		return false
	}
	if !f.TimeTo.IsZero() && at.After(f.TimeTo) {
		return false
	}
	if f.MinDuration > 0 && rec.Duration < f.MinDuration {
		return false
	}
	if f.MaxDuration > 0 && rec.Duration > f.MaxDuration {
		return false
	}
	if text := strings.TrimSpace(f.FreeText); text != "" {
		lower := strings.ToLower(text)
		hay := strings.ToLower(rec.Target + " " + rec.Message + " " + rec.SQLPreview)
		if !strings.Contains(hay, lower) {
			return false
		}
	}
	return f.Additional == nil || f.Additional(rec)
}

// RecordForRun 把执行事件映射为审计记录（接线示例，供 UI/Codex 复用）。
// target 与 sqlPreview 必须已脱敏；Source 固定 local。
func RecordForRun(ev core.Event, target string, sqlPreview string, started time.Time) (Record, bool) {
	state := ev.State
	switch core.RunState(state) {
	case core.RunSucceeded, core.RunFailed, core.RunCanceled, core.RunTimedOut:
	default:
		return Record{}, false // 非终态不记录
	}
	rec := Record{
		ID:         core.NewID("audit"),
		Module:     ModuleSQL,
		Action:     "run-query",
		RefID:      ev.ID,
		SessionID:  ev.SessionID,
		Target:     target,
		State:      state,
		Source:     SourceLocal,
		StartedAt:  started,
		FinishedAt: time.Now(),
	}
	if ev.Err != nil {
		rec.ErrorKind = ev.Err.Kind
		rec.Message = ev.Err.Message
	}
	if result, ok := ev.Payload.(*exec.Result); ok && result != nil && result.Snapshot != nil {
		snap := result.Snapshot
		rec.Counts = map[string]int64{
			"rows":      int64(snap.ReadRows),
			"truncated": boolToInt(snap.Truncated),
		}
		if snap.Elapsed > 0 {
			rec.Duration = snap.Elapsed
		}
		rec.FinishedAt = snap.CompletedAt
	}
	if !rec.FinishedAt.IsZero() && !rec.StartedAt.IsZero() && rec.Duration == 0 {
		rec.Duration = rec.FinishedAt.Sub(rec.StartedAt)
	}
	return rec, true
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
