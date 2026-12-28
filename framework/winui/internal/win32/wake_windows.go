package win32

var (
	setTimer  = user.NewProc("SetTimer")
	killTimer = user.NewProc("KillTimer")
)

const WakeID = 1

func StartWake(h, ms uintptr) bool {
	id, _, _ := setTimer.Call(h, WakeID, ms, 0)
	return id != 0
}

func StopWake(h uintptr) { killTimer.Call(h, WakeID) }
