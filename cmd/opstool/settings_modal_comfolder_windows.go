package main

// settings_modal_comfolder_windows.go · Win7+ IFileDialog 目录选择。
//
// 优先 COM IFileDialog + FOS_PICKFOLDERS；创建/调用失败时由调用方降级
// SHBrowseForFolderW。所有接口指针显式 Release，避免 COM 引用泄漏。

import (
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidFileOpenDialog = comGUID{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileDialog      = comGUID{0x42F85136, 0xDB7E, 0x439C, [8]byte{0x85, 0xF1, 0xE4, 0x07, 0x5D, 0x13, 0x5F, 0xC8}}
)

func comCall(obj unsafe.Pointer, index int, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(index)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, uintptr(obj))
	callArgs = append(callArgs, args...)
	r, _, _ := syscall.SyscallN(fn, callArgs...)
	return r
}

func comRelease(obj unsafe.Pointer) {
	if obj != nil {
		comCall(obj, 2) // IUnknown::Release
	}
}

// pickSettingsFolderCOM 返回 (dir, ok, handled)。handled=false 表示 COM 不可用，
// 调用方应降级；用户取消时 handled=true、ok=false，不能再弹第二个对话框。
func pickSettingsFolderCOM(owner uintptr) (string, bool, bool) {
	if err := wapi.CoInitializeEx(0, wapi.COINIT_APARTMENTTHREADED); err == 0 {
		defer coUninitialize.Call()
	}
	obj, err := wapi.CoCreateInstance(unsafe.Pointer(&clsidFileOpenDialog), nil, 1,
		unsafe.Pointer(&iidIFileDialog))
	if err != 0 || obj == nil {
		return "", false, false
	}
	defer comRelease(obj)

	const (
		fosPickFolders     = 0x00000020
		fosForceFileSystem = 0x00000040
		fosPathMustExist   = 0x00000800
		sigdnFileSysPath   = 0x80058000
		hresultCancelled   = 0x800704C7
	)
	if hr := int32(comCall(obj, 9, fosPickFolders|fosForceFileSystem|fosPathMustExist)); hr < 0 {
		return "", false, false
	}
	title, _ := windows.UTF16PtrFromString("选择 SFTP 下载目录")
	if title != nil {
		comCall(obj, 17, uintptr(unsafe.Pointer(title)))
	}
	hr := int32(comCall(obj, 3, owner))
	if hr < 0 {
		if uint32(hr) == hresultCancelled {
			return "", false, true
		}
		return "", false, false
	}
	var item unsafe.Pointer
	hr = int32(comCall(obj, 20, uintptr(unsafe.Pointer(&item))))
	if hr < 0 || item == nil {
		return "", false, false
	}
	defer comRelease(item)
	var path *uint16
	hr = int32(comCall(item, 5, sigdnFileSysPath, uintptr(unsafe.Pointer(&path))))
	if hr < 0 || path == nil {
		return "", false, false
	}
	defer wapi.CoTaskMemFree(unsafe.Pointer(path))
	dir := windows.UTF16PtrToString(path)
	return dir, dir != "", true
}
