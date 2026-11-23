package main

// V805 · 自绘输入组合态与中文 IME 宿主回归。

import "testing"

func TestV805CommitAppendsOnceToOrigin(t *testing.T) {
	// 组合开始于对象搜索。
	tg := beginCompose("sql-obj-search", 0)
	// 提交时焦点仍是同一控件 → 允许写入该控件一次。
	kind, ok := commitCompose(tg, "sql-obj-search")
	if !ok || kind != "sql-obj-search" {
		t.Fatalf("commit kind=%q ok=%v", kind, ok)
	}
	// 提交时焦点切到筛选 → 丢弃（避免误写）。
	if _, ok := commitCompose(tg, "filter"); ok {
		t.Fatal("commit should be dropped when focus moved to filter")
	}
	// 无效目标 → 丢弃。
	if _, ok := commitCompose(composeTarget{}, "sql-obj-search"); ok {
		t.Fatal("invalid target should not commit")
	}
}

func TestV805CancelCompositionOnContextChange(t *testing.T) {
	for _, r := range []string{"blur", "module-switch", "find-close", "tab-switch", "window-close"} {
		if !shouldCancelComposition(r) {
			t.Fatalf("reason %q should cancel", r)
		}
	}
	// 无关注释/更新不取消。
	if shouldCancelComposition("update") || shouldCancelComposition("") {
		t.Fatal("update/empty should not cancel")
	}
}

func TestV805DedupWMChar(t *testing.T) {
	// 重复投递同 rune（非重复标志）被丢弃。
	if emit, _ := dedupWMChar('a', 'a', false); emit {
		t.Fatal("duplicate non-repeat rune should be dropped")
	}
	// 新 rune 通过。
	if emit, last := dedupWMChar('a', 'b', false); !emit || last != 'b' {
		t.Fatal("new rune should emit")
	}
	// 长按重复应生效。
	if emit, _ := dedupWMChar('a', 'a', true); !emit {
		t.Fatal("repeat key should emit")
	}
}

func TestV805ImeComposeCore(t *testing.T) {
	// 组合更新：替换临时串，不提交。
	if c, com := imeCompose("ni", "nihao", "update"); c != "nihao" || com != "" {
		t.Fatalf("update comp=%q committed=%q", c, com)
	}
	// 提交：写入 result，清临时串。
	if c, com := imeCompose("nihao", "你好", "commit"); c != "" || com != "你好" {
		t.Fatalf("commit comp=%q committed=%q", c, com)
	}
	// 提交时 result 为空：回退到临时串。
	if _, com := imeCompose("nihao", "", "commit"); com != "nihao" {
		t.Fatalf("fallback committed=%q", com)
	}
	// 取消：清空不写入。
	if c, com := imeCompose("nihao", "", "cancel"); c != "" || com != "" {
		t.Fatalf("cancel comp=%q committed=%q", c, com)
	}
}

func TestV805RunIgnoresFindHighlight(t *testing.T) {
	// 查找高亮存在但无用户选区 → 不作为执行片段。
	if _, _, ok := runIgnoresFindHighlightInExec(true, [2]int{10, 20}, [2]int{0, 0}); ok {
		t.Fatal("find highlight must not be exec fragment")
	}
	// 有用户选区 → 用之。
	s, e, ok := runIgnoresFindHighlightInExec(true, [2]int{10, 20}, [2]int{30, 42})
	if !ok || s != 30 || e != 42 {
		t.Fatalf("user sel %d-%d ok=%v", s, e, ok)
	}
}
