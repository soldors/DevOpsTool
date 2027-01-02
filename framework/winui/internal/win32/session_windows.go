package win32

import "golang.org/x/sys/windows"

var (
	wtsSessionAPI = windows.NewLazySystemDLL("wtsapi32.dll")
	wtsWatch      = wtsSessionAPI.NewProc("WTSRegisterSessionNotification")
	wtsUnwatch    = wtsSessionAPI.NewProc("WTSUnRegisterSessionNotification")
)

// WatchSession requests notifications for this session only. The service
// can be unavailable at logon and on minimal Windows installations.
func WatchSession(hwnd uintptr) bool {
	if hwnd == 0 || wtsWatch.Find() != nil || wtsUnwatch.Find() != nil {
		return false
	}
	ok, _, _ := wtsWatch.Call(hwnd, 0)
	return ok != 0
}

// UnwatchSession balances a successful WatchSession before HWND teardown.
func UnwatchSession(hwnd uintptr) { wtsUnwatch.Call(hwnd) }
