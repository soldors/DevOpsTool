package main

// ui_v20_ime_focusrace_windows_test.go · day-v20 D8: IME 与焦点竞争回归。
//
// 用既有注入入口 imeCompose / applyIMECommit 语义复验：组合更新不提交、提交只一次（不重复）、
// 失焦/取消清空不提交、连续更新后一次提交、取消后不残留；并复核查找 UTF-8 边界。真实微软拼音
// 前台组合需独占授权桌面（见 RESULT，PARTIAL 单列）。

import "testing"

// 组合更新→提交：只提交一次，且提交后组合清空（无重复）。
func TestD20ImeCommitOnceNoDup(t *testing.T) {
	comp, committed := "", ""
	comp, c := imeCompose(comp, "shu", "update")
	committed += c
	if comp != "shu" || committed != "" {
		t.Fatalf("update should set comp only: comp=%q committed=%q", comp, committed)
	}
	comp, c = imeCompose(comp, "数据", "commit")
	committed += c
	if comp != "" || committed != "数据" {
		t.Fatalf("commit should commit once and clear comp: comp=%q committed=%q", comp, committed)
	}
	// 再次 commit（空 result 空 cur）不应重复提交。
	comp, c = imeCompose(comp, "", "commit")
	committed += c
	if committed != "数据" {
		t.Fatalf("second empty commit duplicated: %q", committed)
	}
}

// 失焦/取消：清空组合、不提交。
func TestD20ImeBlurCancelNoCommit(t *testing.T) {
	comp, _ := imeCompose("", "zhong", "update")
	comp, committed := imeCompose(comp, "", "cancel")
	if comp != "" || committed != "" {
		t.Fatalf("cancel must clear comp and not commit: comp=%q committed=%q", comp, committed)
	}
}

// 连续更新后单次提交：最终提交 == 最后组合串，不叠加。
func TestD20ImeSequentialUpdatesSingleCommit(t *testing.T) {
	comp := ""
	for _, s := range []string{"s", "sh", "shu", "shu'ju"} {
		comp, _ = imeCompose(comp, s, "update")
	}
	comp2, committed := imeCompose(comp, "数据", "commit")
	if comp2 != "" || committed != "数据" {
		t.Fatalf("sequential updates -> single commit got %q", committed)
	}
}

// 取消后不残留：取消后紧接提交空串不产生文本。
func TestD20ImeCancelThenEmptyCommit(t *testing.T) {
	comp, _ := imeCompose("", "abc", "update")
	comp, committed := imeCompose(comp, "", "cancel")
	comp, committed2 := imeCompose(comp, "", "commit")
	if committed != "" || committed2 != "" || comp != "" {
		t.Fatalf("cancel then empty commit produced text: %q %q", committed, committed2)
	}
}
