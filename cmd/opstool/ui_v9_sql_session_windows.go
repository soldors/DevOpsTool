package main

// ui_v9_sql_session_windows.go · V903 SQL 会话/只读执行可靠性的可测判定补充。
//
// v8 已有 closeSession(运行中确认 -> closeAfterRun + cancelRun -> 终态 removeQuerySession)、
// browseAsset(仅改 browse 不改 assetID)、activateSession/saveSessionView(草稿/光标/首行恢复)。
// 本文件把其中关键判定提成可独立单测的纯逻辑，供共享代码复用与回归（不改生产行为）：
//   - activeAfterRemove：删除某下标后新的活动下标（相邻焦点恢复 D769）。
//   - shouldConfirmCloseRunning：运行中关标签是否需确认、确认后是否延迟关闭（D781-D784）。
//   - lateEventBelongsTo：迟到终态事件是否属于目标会话（避免误关其他标签 D785）。

// activeAfterRemove 计算从 sessions 删除 removeIdx 后的新活动下标。
// oldActive 为删除前活动下标；newLen 为删除后会话数。
func activeAfterRemove(oldActive, removeIdx, newLen int) int {
	if newLen <= 0 {
		return -1
	}
	a := oldActive
	if a > removeIdx {
		a--
	}
	if a < 0 {
		a = 0
	}
	if a >= newLen {
		a = newLen - 1
	}
	return a
}

// closeRunningDecision 表示关标签时对“运行中”标签的处置。
type closeRunningDecision int

const (
	closeImmediate    closeRunningDecision = iota // 无运行：立即移除
	closeAfterConfirm                             // 运行中且用户确认：设 closeAfterRun 并取消，终态再移除
	closeCanceled                                 // 运行中且用户放弃：保持不动
)

// decideCloseRunning 根据是否运行、用户是否确认给出处置（D781-D784）。
func decideCloseRunning(running bool, userConfirmed bool) closeRunningDecision {
	if !running {
		return closeImmediate
	}
	if userConfirmed {
		return closeAfterConfirm
	}
	return closeCanceled
}

// lateEventBelongsTo 判定一次迟到终态事件是否属于目标会话：
// 事件携带 sessionID 与 runID，必须同时匹配当前会话 id 与其 runID 才生效（D785/D790）。
func lateEventBelongsTo(eventSessionID int, eventRunID string, currentSessionID int, currentRunID string) bool {
	if eventSessionID != currentSessionID {
		return false
	}
	return eventRunID == currentRunID
}
