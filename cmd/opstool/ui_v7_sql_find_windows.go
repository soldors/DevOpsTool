package main

// ui_v7_sql_find_windows.go · V705 查找选区/键盘/IME 支持（可独立测试的纯逻辑）。
//
// 参考 DevTools R05（beginTabRun/releaseTimedOutRun 的标签与任务归属）；查找/UTF-8 选区/
// IME 以 OpsTool Scintilla 桥接与 v6 联审为依据。此文件提供：
//   - selectionAfterFindClose：关闭查找后是否恢复用户显式选区（V705 D476/D479）；
//   - runUsesUserSelection：确认执行使用用户选区而非查找高亮（D475/D478/D491）。

// selectionAfterFindClose 决定关闭查找后的选区恢复：
// 打开查找前有用户显式选区 → 恢复它；否则不恢复（返回 ok=false，保留当前光标）。
func selectionAfterFindClose(hadUserSel bool, saved [2]int) ([2]int, bool) {
	if !hadUserSel || saved[1] <= saved[0] {
		return [2]int{}, false
	}
	return saved, true
}

// runUsesUserSelection 报告一次执行应依据的选区：查找高亮不算用户选区。
// 返回 (start, end, ok)；ok=false 表示无用户选区（按光标/整句执行）。
func runUsesUserSelection(findActive bool, findSel [2]int, userSel [2]int) (int, int, bool) {
	// 无论查找是否激活，执行只看用户真实选区；findSel 永不作为执行片段。
	if userSel[1] > userSel[0] {
		return userSel[0], userSel[1], true
	}
	return 0, 0, false
}

// utf8RangeValid 校验字节区间落在文档边界内且为合法 UTF-8 切片边界（保守：仅范围检查）。
func utf8RangeValid(text string, start, end int) bool {
	return start >= 0 && end >= start && end <= len(text)
}
