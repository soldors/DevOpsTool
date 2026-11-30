package main

// popup_transition_windows.go · 关闭 DWM 对弹出菜单附加的首帧过渡动画。

import (
	"syscall"
	"unsafe"
)

const dwmwaTransitionsForceDisabled = 3

var dwmSetWindowAttributeTransition = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

// disableWindowTransitions 在创建 HWND 后调用；DWM 不可用、精简 Win7 或
// 属性不受支持时静默跳过，绝不 panic。
func disableWindowTransitions(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if err := dwmSetWindowAttributeTransition.Find(); err != nil {
		return
	}
	disabled := int32(1)
	dwmSetWindowAttributeTransition.Call(hwnd, dwmwaTransitionsForceDisabled,
		uintptr(unsafe.Pointer(&disabled)), 4)
}
