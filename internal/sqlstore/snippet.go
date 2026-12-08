package sqlstore

// snippet.go · 「SQL 快捷输入」触发短语校验、冲突检测、精确匹配与模板展开。
//
// 纯逻辑：不触碰文件、UI 与数据库，便于单元测试。

import (
	"fmt"
	"strings"
	"time"
)

// MaxSnippetCount 是本机片段容量上限。
const MaxSnippetCount = 500

// SnippetDialectAny 表示不限方言。
const SnippetDialectAny = "any"

// ValidateSnippetTrigger 校验触发短语：非空、1–32 字符、仅字母/数字/下划线/短横线。
func ValidateSnippetTrigger(trigger string) error {
	if trigger == "" {
		return fmt.Errorf("触发词不能为空")
	}
	if len(trigger) > 32 {
		return fmt.Errorf("短语最长 32 个字符")
	}
	for _, r := range trigger {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return fmt.Errorf("短语只能包含字母、数字、下划线或短横线")
		}
	}
	return nil
}

// normalizeDialectScope 把方言归一化为小写；空值视为 any。
func normalizeDialectScope(dialect string) string {
	d := strings.ToLower(strings.TrimSpace(dialect))
	if d == "" {
		return SnippetDialectAny
	}
	return d
}

// snippetScopeConflicts 判断两个方言作用域是否可能同时命中同一次输入：
// 相同方言、或任一方为 any（全局片段与具体方言会互相遮蔽）。
func snippetScopeConflicts(a, b string) bool {
	a, b = normalizeDialectScope(a), normalizeDialectScope(b)
	return a == b || a == SnippetDialectAny || b == SnippetDialectAny
}

// FindSnippetTriggerConflict 返回与 (trigger, dialect) 冲突的已有片段（大小写不敏感）。
// excludeID 用于编辑自身时排除。
func (s *FavoritesStore) FindSnippetTriggerConflict(trigger, dialect, excludeID string) (FavoriteItem, bool) {
	if s == nil {
		return FavoriteItem{}, false
	}
	want := strings.ToLower(strings.TrimSpace(trigger))
	if want == "" {
		return FavoriteItem{}, false
	}
	for _, item := range s.Items() {
		if item.Kind != FavoriteKindSnippet || item.ID == excludeID {
			continue
		}
		if strings.ToLower(strings.TrimSpace(item.Trigger)) != want {
			continue
		}
		if snippetScopeConflicts(item.Dialect, dialect) {
			return item, true
		}
	}
	return FavoriteItem{}, false
}

// MatchSnippetByTrigger 按方言兼容规则做大小写不敏感精确匹配。
// 命中具体方言优先，其次回退 any。
func MatchSnippetByTrigger(store *FavoritesStore, driver, word string) (FavoriteItem, bool) {
	if store == nil {
		return FavoriteItem{}, false
	}
	want := strings.ToLower(strings.TrimSpace(word))
	if want == "" {
		return FavoriteItem{}, false
	}
	scope := strings.ToLower(strings.TrimSpace(driver))
	var anyMatch FavoriteItem
	hasAny := false
	for _, item := range store.Items() {
		if item.Kind != FavoriteKindSnippet || item.SQL == "" {
			continue
		}
		if strings.ToLower(strings.TrimSpace(item.Trigger)) != want {
			continue
		}
		dialect := normalizeDialectScope(item.Dialect)
		switch {
		case scope != "" && dialect == scope:
			return item, true
		case dialect == SnippetDialectAny:
			if !hasAny || item.UpdatedAt.After(anyMatch.UpdatedAt) {
				anyMatch, hasAny = item, true
			}
		}
	}
	return anyMatch, hasAny
}

// ExpandSnippetTemplate 展开 $CURSOR/$0/$DATE，返回展开 SQL 与光标字节偏移。
// 光标偏移基于"移除所有光标占位符之后"的文本，UTF-8 字节安全（不切割多字节字符）。
func ExpandSnippetTemplate(template string, now time.Time) (string, int) {
	date := now.Format("2006-01-02")
	// 先定位光标（最左侧的光标占位符），再统一移除标记。
	cursorIdx := -1
	for _, marker := range []string{"$CURSOR", "$0"} {
		if idx := strings.Index(template, marker); idx >= 0 && (cursorIdx < 0 || idx < cursorIdx) {
			cursorIdx = idx
		}
	}
	work := template
	if cursorIdx >= 0 {
		// 计算光标在展开文本中的位置：$DATE 可能出现在光标之前，需按实际替换后的长度折算。
		prefix := work[:cursorIdx]
		prefix = strings.ReplaceAll(prefix, "$DATE", date)
		prefix = strings.ReplaceAll(prefix, "$CURSOR", "")
		prefix = strings.ReplaceAll(prefix, "$0", "")
		work = prefix + work[cursorIdx:]
		cursorIdx = len(prefix)
	}
	work = strings.ReplaceAll(work, "$DATE", date)
	work = strings.ReplaceAll(work, "$CURSOR", "")
	work = strings.ReplaceAll(work, "$0", "")
	if cursorIdx < 0 || cursorIdx > len(work) {
		cursorIdx = len(work)
	}
	return work, cursorIdx
}
