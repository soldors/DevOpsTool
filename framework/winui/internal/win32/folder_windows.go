package win32

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	folderShell             = windows.NewLazySystemDLL("shell32.dll")
	browseFolder            = folderShell.NewProc("SHBrowseForFolderW")
	folderPath              = folderShell.NewProc("SHGetPathFromIDListW")
	ole32Folder             = windows.NewLazySystemDLL("ole32.dll")
	createFolderDialog      = ole32Folder.NewProc("CoCreateInstance")
	freeFolder              = ole32Folder.NewProc("CoTaskMemFree")
	errFolderCOMUnavailable = errors.New("winui: folder dialog unavailable")
)

type browseInfo struct {
	owner, root     uintptr
	display, title  *uint16
	flags           uint32
	callback, param uintptr
	image           int32
}

const (
	pickFolderOptions = 0x20 | 0x40 | 0x800 // PICKFOLDERS, FORCEFILESYSTEM, PATHMUSTEXIST
	fileSystemPath    = 0x8005<<16 | 0x8000 // SIGDN_FILESYSPATH
	folderCancelled   = 1<<31 | 7<<16 | uint32(windows.ERROR_CANCELLED)
	fsDirs            = 1           // BIF_RETURNONLYFSDIRS
	newUI             = 0x10 | 0x40 // BIF_EDITBOX | BIF_NEWDIALOGSTYLE
)

// ChooseFolder keeps COM initialization, Show, release and uninitialization
// on the same thread, including when called by an external Win32 host.
func ChooseFolder(owner uintptr, title string) (string, bool, error) {
	if err := CheckDialog(); err != nil {
		return "", false, err
	}
	label, err := windows.UTF16FromString(title)
	if err != nil {
		return "", false, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer runtime.KeepAlive(label)
	err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	sta := err == nil || err == syscall.Errno(1) // S_OK and S_FALSE must both be balanced.
	if sta {
		defer windows.CoUninitialize()
	}
	return selectFolder(owner, &label[0], sta, dialogFolder, browseForFolder)
}

// Only unavailable COM or a failed activation may select a different UI.
// In an STA a null PIDL is cancellation. Outside an STA the new shell UI
// can fail before appearing (notably RPC_E_CHANGED_MODE on an MTA thread).
func selectFolder(owner uintptr, label *uint16, sta bool,
	dialog func(uintptr, *uint16) (string, bool, error),
	browse func(uintptr, *uint16, uint32) (string, bool, error)) (string, bool, error) {
	if sta {
		path, ok, err := dialog(owner, label)
		if !errors.Is(err, errFolderCOMUnavailable) {
			return path, ok, err
		}
	}
	path, ok, err := browse(owner, label, fsDirs|newUI)
	if !sta && !ok && err == nil {
		return browse(owner, label, fsDirs)
	}
	return path, ok, err
}

type fileDialogCOM struct{ vtbl *[27]uintptr }
type shellItemCOM struct{ vtbl *[8]uintptr }

func folderShowResult(hr uintptr) (bool, error) {
	if uint32(hr) == folderCancelled {
		return false, nil
	}
	if int32(hr) < 0 {
		return false, fmt.Errorf("winui: IFileDialog.Show failed (%#x)", uint32(hr))
	}
	return true, nil
}

func dialogFolder(owner uintptr, label *uint16) (string, bool, error) {
	clsid, err := windows.GUIDFromString("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}")
	if err != nil {
		return "", false, err
	}
	iid, err := windows.GUIDFromString("{42F85136-DB7E-439C-85F1-E4075D135FC8}")
	if err != nil {
		return "", false, err
	}
	var dlg *fileDialogCOM
	hr, _, _ := createFolderDialog.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&dlg)))
	runtime.KeepAlive(&clsid)
	runtime.KeepAlive(&iid)
	if int32(hr) < 0 || dlg == nil {
		return "", false, errFolderCOMUnavailable
	}
	defer syscall.SyscallN(dlg.vtbl[2], uintptr(unsafe.Pointer(dlg))) // IUnknown.Release
	hr, _, _ = syscall.SyscallN(dlg.vtbl[9], uintptr(unsafe.Pointer(dlg)), pickFolderOptions)
	if int32(hr) < 0 {
		return "", false, fmt.Errorf("winui: IFileDialog.SetOptions failed (%#x)", uint32(hr))
	}
	if label != nil && *label != 0 {
		hr, _, _ = syscall.SyscallN(dlg.vtbl[17], uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(label)))
		runtime.KeepAlive(label)
		if int32(hr) < 0 {
			return "", false, fmt.Errorf("winui: IFileDialog.SetTitle failed (%#x)", uint32(hr))
		}
	}
	hr, _, _ = syscall.SyscallN(dlg.vtbl[3], uintptr(unsafe.Pointer(dlg)), owner)
	if ok, err := folderShowResult(hr); !ok {
		return "", false, err
	}
	var item *shellItemCOM
	hr, _, _ = syscall.SyscallN(dlg.vtbl[20], uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(&item)))
	runtime.KeepAlive(dlg)
	if int32(hr) < 0 || item == nil {
		return "", false, fmt.Errorf("winui: IFileDialog.GetResult failed (%#x)", uint32(hr))
	}
	defer syscall.SyscallN(item.vtbl[2], uintptr(unsafe.Pointer(item))) // IUnknown.Release
	var path *uint16
	hr, _, _ = syscall.SyscallN(item.vtbl[5], uintptr(unsafe.Pointer(item)), fileSystemPath, uintptr(unsafe.Pointer(&path)))
	runtime.KeepAlive(item)
	if int32(hr) < 0 || path == nil {
		return "", false, fmt.Errorf("winui: IShellItem.GetDisplayName failed (%#x)", uint32(hr))
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), true, nil
}

func browseForFolder(owner uintptr, label *uint16, flags uint32) (string, bool, error) {
	var buf [windows.MAX_PATH]uint16
	info := browseInfo{owner: owner, display: &buf[0], title: label, flags: flags}
	item, _, _ := browseFolder.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(&info)
	runtime.KeepAlive(label)
	runtime.KeepAlive(&buf)
	if item == 0 {
		return "", false, nil
	}
	defer freeFolder.Call(item)
	ok, _, _ := folderPath.Call(item, uintptr(unsafe.Pointer(&buf[0])))
	runtime.KeepAlive(&buf)
	if ok == 0 {
		return "", false, errors.New("winui: cannot resolve selected folder path")
	}
	return windows.UTF16ToString(buf[:]), true, nil
}
