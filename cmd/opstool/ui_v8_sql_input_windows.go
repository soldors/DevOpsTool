package main

// ui_v8_sql_input_windows.go · V805 自绘输入（查找/对象搜索/结果筛选）组合态收尾。
//
// 参考 v7 R05（标签与任务归属）；IME 复用 Codex 的 ime_windows.go 的 imeCompose 纯逻辑。
// 本文件提供可独立测试的组合态宿主逻辑：
//   - composeTarget：组合开始时的稳定目标身份（控件动作 kind），提交只追加到发起控件一次。
//   - shouldCancelComposition：失焦/切模块/关查找/切标签时取消未提交文本。
//   - dedupWMChar：抑制真假 WM_CHAR 重复投递（同一 rune 在紧邻重复时只处理一次）。
//
// 提交动作本身经共享 applyTextToFocus（Codex）；本文件只判定“提交一次 + 归属目标”。

// composeTarget 表示一次组合所属的目标控件（动作 kind + 会话/标签身份）。
type composeTarget struct {
	kind      string // "sql-obj-search" / "sql-find-input" / "filter"
	sessionID int
	valid     bool
}

// beginCompose 记录组合开始时的目标身份（在 IMESTARTCOMPOSITION 时调用）。
func beginCompose(kind string, sessionID int) composeTarget {
	return composeTarget{kind: kind, sessionID: sessionID, valid: kind != ""}
}

// commitCompose 决定提交是否应写入：仅当目标仍有效且当前焦点仍是同一目标时允许一次追加。
// 返回 (追加到的目标 kind, 是否允许)。避免提交落到已切换的控件。
func commitCompose(target composeTarget, currentFocusKind string) (string, bool) {
	if !target.valid || target.kind == "" {
		return "", false
	}
	if currentFocusKind != target.kind {
		// 焦点已切换到别的控件：丢弃，避免误写。
		return "", false
	}
	return target.kind, true
}

// shouldCancelComposition 报告某上下文变化是否应取消未提交的组合串。
// 触发：失焦、切模块、关闭查找、切标签（均不应把半成品写入）。
func shouldCancelComposition(reason string) bool {
	switch reason {
	case "blur", "module-switch", "find-close", "tab-switch", "window-close":
		return true
	}
	return false
}

// dedupWMChar 对同一次按键产生的重复 WM_CHAR 去重：若本 rune 与上一处理 rune 相同且
// 间隔视为同一次按键（repeat=false），则丢弃。用于真假 WM_CHAR 重复投递的确定性回归。
func dedupWMChar(prev, cur rune, isRepeat bool) (emit bool, last rune) {
	if isRepeat {
		return true, cur // 系统重复按键（长按）应生效
	}
	if cur == prev {
		return false, prev // 同 rune 非重复=重复投递，丢弃
	}
	return true, cur
}

// runIgnoresFindHighlightInExec：执行片段永不取查找高亮（与 v7 runUsesUserSelection 一致），
// 保持查找高亮与主动选择独立。findSel 仅用于展示。
func runIgnoresFindHighlightInExec(findActive bool, findSel, userSel [2]int) (int, int, bool) {
	if userSel[1] > userSel[0] {
		return userSel[0], userSel[1], true
	}
	return 0, 0, false
}
