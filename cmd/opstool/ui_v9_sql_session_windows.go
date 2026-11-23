package main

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

// lateEventBelongsTo checks the two identifiers carried by query callbacks.
func lateEventBelongsTo(eventSessionID int, eventRunID string, currentSessionID int, currentRunID string) bool {
	return currentRunID != "" && eventSessionID == currentSessionID && eventRunID == currentRunID
}
