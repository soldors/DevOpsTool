package main

// ssh_key_picker_windows.go · SSH 私钥文件选择（comdlg32!GetOpenFileNameW）。
//
// 仅用系统自带 comdlg32，无第三方依赖；默认定位 %USERPROFILE%\.ssh（存在时），
// 过滤器同时涵盖常见私钥文件名与「所有文件」。测试通过 sshHostFilePicker seam
// 注入，避免弹起真实对话框阻塞自动化。

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

var (
	comdlg32             = syscall.NewLazyDLL("comdlg32.dll")
	getOpenFileNameW     = comdlg32.NewProc("GetOpenFileNameW")
	commDlgExtendedError = comdlg32.NewProc("CommDlgExtendedError")
)

// openFileNameW 对应 Win32 OPENFILENAMEW（仅本文件使用的字段顺序）。
type openFileNameW struct {
	structSize      uint32
	owner           uintptr
	instance        uintptr
	filter          *uint16
	customFilter    *uint16
	maxCustomFilter uint32
	filterIndex     uint32
	file            *uint16
	maxFile         uint32
	fileTitle       *uint16
	maxFileTitle    uint32
	initialDir      *uint16
	title           *uint16
	flags           uint32
	fileOffset      uint16
	fileExtension   uint16
	defExt          *uint16
	custData        uintptr
	fnHook          uintptr
	templateName    *uint16
	pvReserved      uintptr
	dwReserved      uint32
	flagsEx         uint32
}

const (
	ofnFileMustExist = 0x00001000
	ofnPathMustExist = 0x00000800
	ofnNoChangeDir   = 0x00000008
	ofnHideReadOnly  = 0x00000004
	ofnExplorer      = 0x00080000
)

// sshHostFilePicker 是可注入的「选择私钥文件」入口：返回 selected 与是否确认。
// 生产实现为系统文件对话框；测试可替换为固定返回值。
var sshHostFilePicker func(initialDir string) (string, bool)

// sshConfigFilePicker 是「选择 SSH Config 文件」的可注入入口。
var sshConfigFilePicker func(initialDir string) (string, bool)

// sshKeyInitialDir 返回默认起始目录：%USERPROFILE%\.ssh（存在时）否则用户目录。
func sshKeyInitialDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	sshDir := filepath.Join(home, ".ssh")
	if st, err := os.Stat(sshDir); err == nil && st.IsDir() {
		return sshDir
	}
	return home
}

// sshKeyFilter 构造 OPENFILENAMEW 需要双 NUL 结尾的过滤器串。
func sshKeyFilter() *uint16 {
	// 「私钥文件」含常见命名；第二项为所有文件。
	filter := "私钥文件 (*.pem;*.key;id_rsa;id_ed25519;id_ecdsa;*.ppk)\x00" +
		"*.pem;*.key;id_rsa;id_ed25519;id_ecdsa;*.ppk\x00" +
		"所有文件 (*.*)\x00*.*\x00\x00"
	return mustUTF16(filter)
}

// fileDialogOwner returns the active modal window when present, otherwise the
// main window, so system file dialogs stay owned and never sink behind the app.
func (d *nativeWindow) fileDialogOwner() uintptr {
	if d == nil {
		return 0
	}
	if d.modal.hwnd != 0 {
		return d.modal.hwnd
	}
	return d.hwnd
}

// pickSSHKeyFile 弹出系统文件选择框，返回所选路径。
func pickSSHKeyFile(owner uintptr, initialDir string) (string, bool) {
	if sshHostFilePicker != nil {
		return sshHostFilePicker(initialDir)
	}
	return pickSSHOpenFile(owner, initialDir, "选择私钥文件", sshKeyFilter())
}

// sshConfigFilter 构造 SSH Config 文件选择器的过滤器串。
func sshConfigFilter() *uint16 {
	filter := "SSH 配置文件 (config;*.conf)\x00config;*.conf\x00" +
		"所有文件 (*.*)\x00*.*\x00\x00"
	return mustUTF16(filter)
}

// pickSSHConfigFile 弹出系统文件选择框选择 OpenSSH 客户端配置。
func pickSSHConfigFile(owner uintptr, initialDir string) (string, bool) {
	if sshConfigFilePicker != nil {
		return sshConfigFilePicker(initialDir)
	}
	return pickSSHOpenFile(owner, initialDir, "选择 SSH Config 文件", sshConfigFilter())
}

// pickSSHOpenFile 是 SSH 相关文件选择框的共用实现（comdlg32!GetOpenFileNameW）。
func pickSSHOpenFile(owner uintptr, initialDir, title string, filter *uint16) (string, bool) {
	return pickOwnedOpenFile(owner, initialDir, title, filter)
}
func pickOwnedOpenFile(owner uintptr, initialDir, title string, filter *uint16) (string, bool) {
	buf := make([]uint16, 1024)
	titlePtr := mustUTF16(title)
	var dirPtr *uint16
	if initialDir != "" {
		dirPtr = mustUTF16(initialDir)
	}
	ofn := openFileNameW{
		owner:       owner,
		filter:      filter,
		filterIndex: 1,
		file:        &buf[0],
		maxFile:     uint32(len(buf)),
		initialDir:  dirPtr,
		title:       titlePtr,
		flags:       ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly | ofnExplorer,
	}
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	ofn.instance = wapi.GetModuleHandleW("")
	ret, _, _ := getOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		// 用户取消（或出错）：不改变现有路径。
		return "", false
	}
	path := utf16PtrToString(&buf[0])
	if path == "" {
		return "", false
	}
	return path, true
}

// utf16PtrToString 读取 NUL 结尾的 UTF-16 缓冲。
func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var runes []uint16
	for i := 0; i < 32768; i++ {
		c := *(*uint16)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + uintptr(i)*2))
		if c == 0 {
			break
		}
		runes = append(runes, c)
	}
	return syscall.UTF16ToString(runes)
}
