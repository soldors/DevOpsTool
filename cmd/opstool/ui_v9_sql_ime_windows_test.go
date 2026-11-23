package main

// V901 · 自绘输入 + 中文 IME 可测判定回归。

import "testing"

func TestV901EmptyCommitKeepsDraft(t *testing.T) {
	// 提交结果串为空 → 不覆盖草稿（D726）。
	if imeShouldAppend("") {
		t.Fatal("empty commit should not replace draft")
	}
	if !imeShouldAppend("订单") {
		t.Fatal("non-empty commit should append")
	}
}

func TestV901ConsecutiveCommitsNoSwallow(t *testing.T) {
	// 连续两次提交都非空 → 两次各生效（不吞第二词，D727）。
	f, s := imeConsumeTwice("你好", "世界")
	if !f || !s {
		t.Fatalf("first=%v second=%v want both true", f, s)
	}
}

func TestV901RepeatedKeyIndependent(t *testing.T) {
	// 用户两次独立按键（非系统重复）都生效。
	if !repeatedKeyIndependent(false) {
		t.Fatal("independent repeated key should be kept")
	}
	// 系统长按重复由调用方另处理（此处 false 表示不是独立点击）。
	if repeatedKeyIndependent(true) {
		t.Fatal("system repeat should not be treated as independent")
	}
}

func TestV901SurrogatePair(t *testing.T) {
	// 合法代理对合并为扩展 rune（如 emoji U+1F600）。
	r, ok := surrogatePairToRune(0xD83D, 0xDE00)
	if !ok || r != 0x1F600 {
		t.Fatalf("pair=%U ok=%v want U+1F600", r, ok)
	}
	// 未配对高代理 → 非法。
	if _, ok := surrogatePairToRune(0xD83D, 'a'); ok {
		t.Fatal("unpaired high surrogate should be invalid")
	}
	// 未配对低代理 → 非法。
	if _, ok := surrogatePairToRune('a', 0xDE00); ok {
		t.Fatal("unpaired low surrogate should be invalid")
	}
}

func TestV901MixedInputClass(t *testing.T) {
	// 中英数字全角混合分类（D732）。
	c := classifyInputRunes("订单12ＡＢc")
	if c.cjk != 2 {
		t.Fatalf("cjk=%d want 2", c.cjk)
	}
	if c.digit != 2 {
		t.Fatalf("digit=%d want 2", c.digit)
	}
	if c.fullwidth != 2 { // ＡＢ 全角
		t.Fatalf("fullwidth=%d want 2", c.fullwidth)
	}
}

func TestV901WellFormedText(t *testing.T) {
	if !utf16WellFormed("订单状态 ORDER-1") {
		t.Fatal("normal text should be well-formed")
	}
	// 含替换字符（未配对代理在 Go 侧表现）→ 视为非法。
	if utf16WellFormed("坏\uFFFD字") {
		t.Fatal("replacement char should mark malformed")
	}
}
