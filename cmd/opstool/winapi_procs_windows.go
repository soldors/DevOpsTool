package main

// Shared Win32 procedures used across multiple UI modules. Keeping one lazy
// declaration per procedure avoids duplicate NewProc lookups and drift in
// module-local aliases.
var (
	// user32.dll
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procEnableWindow        = user32.NewProc("EnableWindow")
	procSetTimer            = user32.NewProc("SetTimer")
	procKillTimer           = user32.NewProc("KillTimer")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procRedrawWindow        = user32.NewProc("RedrawWindow")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
	procGetCaretBlinkTime   = user32.NewProc("GetCaretBlinkTime")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procTrackMouseEvent     = user32.NewProc("TrackMouseEvent")
	procSetCapture          = user32.NewProc("SetCapture")
	procReleaseCapture      = user32.NewProc("ReleaseCapture")
	procSetCursor           = user32.NewProc("SetCursor")
	procBeginDeferWindowPos = user32.NewProc("BeginDeferWindowPos")
	procDeferWindowPos      = user32.NewProc("DeferWindowPos")
	procEndDeferWindowPos   = user32.NewProc("EndDeferWindowPos")
	procSetWindowRgn        = user32.NewProc("SetWindowRgn")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procScreenToClient      = user32.NewProc("ScreenToClient")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procSendMessageW        = user32.NewProc("SendMessageW")

	// gdi32.dll
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procBitBlt             = gdi32.NewProc("BitBlt")
)
