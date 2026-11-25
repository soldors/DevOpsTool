package editor

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	editorOle32          = windows.NewLazySystemDLL("ole32.dll")
	editorCoInitialize   = editorOle32.NewProc("CoInitializeEx")
	editorCoUninitialize = editorOle32.NewProc("CoUninitialize")
	editorCoCreate       = editorOle32.NewProc("CoCreateInstance")
	accServicesClass     = windows.GUID{Data1: 0xb5f8350b, Data2: 0x0548, Data3: 0x48b1, Data4: [8]byte{0xa6, 0xee, 0x88, 0xbd, 0x00, 0xb4, 0xa5, 0xe7}}
	accServicesInterface = windows.GUID{Data1: 0x6e26e776, Data2: 0x04f0, Data3: 0x495d, Data4: [8]byte{0x80, 0xe4, 0x33, 0x30, 0x35, 0x2e, 0x31, 0x69}}
	editorUIAName        = windows.GUID{Data1: 0xc3a6921b, Data2: 0x4a99, Data3: 0x44f1, Data4: [8]byte{0xbc, 0xa6, 0x61, 0x18, 0x70, 0x52, 0xc4, 0x31}}
	editorMSAAName       = windows.GUID{Data1: 0x608d3df8, Data2: 0x8128, Data3: 0x4aa7, Data4: [8]byte{0xa4, 0x28, 0xf5, 0x5e, 0x49, 0x26, 0x72, 0x91}}
)

type accPropServices struct {
	vtable *struct {
		queryInterface, addRef, release         uintptr
		setPropValue, setPropServer, clearProps uintptr
		setHwndProp, setHwndPropStr             uintptr
	}
}

// nameEditor sets the proxy's accessible name without changing Scintilla's text APIs.
func nameEditor(hwnd uintptr) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := editorCoInitialize.Call(0, 2)
	if int32(hr) >= 0 {
		defer editorCoUninitialize.Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE: use the existing apartment.
		return
	}

	var services *accPropServices
	hr, _, _ = editorCoCreate.Call(
		uintptr(unsafe.Pointer(&accServicesClass)), 0, 1,
		uintptr(unsafe.Pointer(&accServicesInterface)), uintptr(unsafe.Pointer(&services)),
	)
	if int32(hr) < 0 || services == nil {
		return
	}

	this := uintptr(unsafe.Pointer(services))
	defer syscall.SyscallN(services.vtable.release, this)
	name := windows.StringToUTF16Ptr("SQL 编辑器")
	const client = 0xfffffffc
	for _, property := range []windows.GUID{editorUIAName, editorMSAAName} {
		// SetHwndPropStr takes the 16-byte property GUID by value.
		if unsafe.Sizeof(uintptr(0)) == 4 {
			words := *(*[4]uint32)(unsafe.Pointer(&property))
			syscall.SyscallN(services.vtable.setHwndPropStr, this, hwnd, client, 0,
				uintptr(words[0]), uintptr(words[1]), uintptr(words[2]), uintptr(words[3]), uintptr(unsafe.Pointer(name)))
		} else {
			syscall.SyscallN(services.vtable.setHwndPropStr, this, hwnd, client, 0,
				uintptr(unsafe.Pointer(&property)), uintptr(unsafe.Pointer(name)))
		}
	}
	runtime.KeepAlive(name)
	runtime.KeepAlive(services)
}
