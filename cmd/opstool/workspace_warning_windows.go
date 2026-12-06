package main

import (
	"os"
	"runtime"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

func showWorkspaceInUse(e *workspaceInUseError) {
	const heading = "已有 OpsTool 正在使用此工作区"
	message := "关闭已打开的 OpsTool 后，再启动此程序。\n\n" +
		"需要同时使用多个实例时，请在已打开的窗口进入「设置 → 常规与存储」，开启「允许多开」后再启动。新实例将使用独立工作区。\n\n" +
		"当前工作区：\n" + e.dir
	if !showWorkspaceTaskDialog(heading, message) {
		wapi.MessageBoxW(0, message, heading, wapi.MB_IconWarning|wapi.MB_SetForeground)
	}
}

var (
	dialogKernel32      = windows.NewLazySystemDLL("kernel32.dll")
	dialogCreateActCtx  = dialogKernel32.NewProc("CreateActCtxW")
	dialogActivateCtx   = dialogKernel32.NewProc("ActivateActCtx")
	dialogDeactivateCtx = dialogKernel32.NewProc("DeactivateActCtx")
	dialogReleaseCtx    = dialogKernel32.NewProc("ReleaseActCtx")
	workspaceTaskDialog = windows.NewLazySystemDLL("comctl32.dll").NewProc("TaskDialog")
)

const workspaceDialogManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="OpsTool.StartupDialog" version="1.0.0.0" processorArchitecture="*"/>
  <dependency><dependentAssembly>
    <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
  </dependentAssembly></dependency>
</assembly>`

type dialogActCtx struct {
	size, flags                        uint32
	source                             *uint16
	processorArchitecture, languageID  uint16
	assemblyDir, resource, application *uint16
	module                             uintptr
}

func showWorkspaceTaskDialog(heading, message string) bool {
	// TaskDialog requires version 6 controls. Limit the activation context to
	// this thread and dialog so the workbench keeps its established GDI setup.
	file, err := os.CreateTemp("", "opstool-dialog-*.manifest")
	if err != nil {
		return false
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(workspaceDialogManifest)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		return false
	}
	source, err := windows.UTF16PtrFromString(file.Name())
	if err != nil {
		return false
	}
	ctx := dialogActCtx{size: uint32(unsafe.Sizeof(dialogActCtx{})), source: source}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	handle, _, _ := dialogCreateActCtx.Call(uintptr(unsafe.Pointer(&ctx)))
	runtime.KeepAlive(source)
	if handle == uintptr(windows.InvalidHandle) {
		return false
	}
	defer dialogReleaseCtx.Call(handle)
	var cookie uintptr
	ok, _, _ := dialogActivateCtx.Call(handle, uintptr(unsafe.Pointer(&cookie)))
	if ok == 0 {
		return false
	}
	defer dialogDeactivateCtx.Call(0, cookie)
	if workspaceTaskDialog.Find() != nil {
		return false
	}
	title := windows.StringToUTF16Ptr(windowTitle)
	instruction := windows.StringToUTF16Ptr(heading)
	content := windows.StringToUTF16Ptr(message)
	const taskDialogOK = 1
	const taskDialogWarning = 0xffff // TD_WARNING_ICON
	hr, _, _ := workspaceTaskDialog.Call(0, 0, uintptr(unsafe.Pointer(title)), uintptr(unsafe.Pointer(instruction)),
		uintptr(unsafe.Pointer(content)), taskDialogOK, taskDialogWarning, 0)
	runtime.KeepAlive(title)
	runtime.KeepAlive(instruction)
	runtime.KeepAlive(content)
	return int32(hr) >= 0
}
