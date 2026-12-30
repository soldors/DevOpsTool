package win32

// ReclaimID is a private HWND timer independent of WakeID. A window may use
// both a view wake-up deadline and an idle resource reclaim deadline.
const ReclaimID = 2

func StartReclaim(h, ms uintptr) bool {
	id, _, _ := setTimer.Call(h, ReclaimID, ms, 0)
	return id != 0
}

func StopReclaim(h uintptr) { killTimer.Call(h, ReclaimID) }
