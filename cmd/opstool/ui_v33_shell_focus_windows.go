package main

// ui_v33_shell_focus_windows.go · v33 D33-01 会话稳定的焦点回访
//
// 背景：activateSession / switchModule 会把 focusAfterPaint 清空，切标签或重排后
// 键盘焦点落在命中表的第 0 项（通常是侧栏搜索框或顶栏），用户"当前操作位置"丢失。
//
// 本文件按**稳定会话身份**（session id + 窗口 hwnd）记忆每会话最后一次解析出的键盘焦点，
// 并在以下时机自动回访：
//   - 活动会话切换后（tab 切换 / tab 关闭后回落到相邻会话）；
//   - 同会话重排后原焦点项消失（窄窗 compact、详情开关、分栏变化）。
//
// 实现只在 paintFrame 的既有焦点解析阶段接入，不改共享输入路由与窗口过程。

// v33FocusKey 以窗口 + 会话身份定位，避免多窗口/多会话互相串用记忆。
type v33FocusKey struct {
	hwnd    uintptr
	module  module
	session int
}

var (
	v33FocusMemo    = map[v33FocusKey]action{}
	v33LastSession  = map[uintptr]int{}
	v33LastModule   = map[uintptr]module{}
	v33FocusMemoMax = 64
)

// v33ModuleSwitched 报告自上次绘制后活动模块是否变化，并记录当前模块。
func v33ModuleSwitched(d *nativeWindow) bool {
	prev, seen := v33LastModule[d.hwnd]
	v33LastModule[d.hwnd] = d.app.module
	return seen && prev != d.app.module
}

// v33SessionSwitched 报告自上次绘制后活动会话是否变化，并记录当前会话。
func v33SessionSwitched(d *nativeWindow) bool {
	cur := d.sessionID()
	if cur == 0 {
		return false
	}
	prev, seen := v33LastSession[d.hwnd]
	v33LastSession[d.hwnd] = cur
	return seen && prev != cur && prev != 0
}

// v33RememberFocus 记录当前会话解析出的键盘焦点动作。
func v33RememberFocus(d *nativeWindow, a action) {
	if a.kind == "" {
		return
	}
	if len(v33FocusMemo) > v33FocusMemoMax {
		clear(v33FocusMemo)
	}
	v33FocusMemo[v33FocusKey{d.hwnd, d.app.module, d.sessionID()}] = a
}

// v33RecalledFocus 返回该会话记忆的焦点动作（无记忆或会话不一致时为空）。
func v33RecalledFocus(d *nativeWindow) action {
	return v33FocusMemo[v33FocusKey{d.hwnd, d.app.module, d.sessionID()}]
}

// v33ResolveFocus 在绘制完成后按优先级解析焦点索引：
//  1. 显式 target（原有 focusAfterPaint 语义，含 object 特例）；
//  2. 同动作种类（重排后同控件换了位置/参数）；
//  3. 会话记忆的焦点动作；
//  4. 首个可聚焦项（保证键盘不落空）。
//
// 返回最终动作；无法解析时返回空 action。
func (d *nativeWindow) v33ResolveFocus(target action) action {
	exact := -1
	sameKind := -1
	recalled := -1
	searchFallback := -1
	memo := v33RecalledFocus(d)
	for i := 0; i < d.hits.focusCount(); i++ {
		r, ok := d.hits.focusRect(i)
		if !ok {
			continue
		}
		if target.kind != "" && exact < 0 {
			if r.action == target || (target.kind == "object" &&
				r.action.kind == "catalog-item" && r.action.catalog.isRelation() &&
				r.action.a == target.a && r.action.b == target.b) {
				exact = i
			}
		}
		if target.kind == "object" && searchFallback < 0 && r.action.kind == "sql-obj-search" {
			searchFallback = i
		}
		if target.kind != "" && sameKind < 0 && r.action.kind == target.kind {
			sameKind = i
		}
		if memo.kind != "" && recalled < 0 && r.action == memo {
			recalled = i
		}
	}
	for _, pick := range []int{exact, sameKind, recalled, searchFallback} {
		if pick >= 0 {
			d.focusIndex = pick
			r, _ := d.hits.focusRect(pick)
			return r.action
		}
	}
	// 兜底：仅当存在显式/推导目标时回落到首个可聚焦项，避免无目标时抢焦点。
	if target.kind != "" && d.hits.focusCount() > 0 {
		d.focusIndex = 0
		if r, ok := d.hits.focusRect(0); ok {
			return r.action
		}
	}
	return action{}
}




