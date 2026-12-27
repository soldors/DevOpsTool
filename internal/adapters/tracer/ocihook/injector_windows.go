//go:build windows

package ocihook

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	injKernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procVirtualAllocEx     = injKernel32.NewProc("VirtualAllocEx")
	procVirtualFreeEx      = injKernel32.NewProc("VirtualFreeEx")
	procCreateRemoteThread = injKernel32.NewProc("CreateRemoteThread")
	procGetExitCodeThread  = injKernel32.NewProc("GetExitCodeThread")
	procLoadLibraryW       = injKernel32.NewProc("LoadLibraryW")
)

func processIsWow64(pid uint32) (bool, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	var wow bool
	if err := windows.IsWow64Process(h, &wow); err != nil {
		return false, err
	}
	return wow, nil
}

type targetArch uint32

const (
	archAMD64 targetArch = 0
	arch386   targetArch = 1
)

func detectTargetArch(pid uint32) (targetArch, error) {
	wow, err := processIsWow64(pid)
	if err != nil {
		return archAMD64, fmt.Errorf("无法读取目标进程架构（PID %d，权限不足或进程已退出）: %w", pid, err)
	}
	return targetArchFor(runtime.GOARCH, wow, selfIsWow64()), nil
}

func selfIsWow64() bool {
	var wow bool
	return windows.IsWow64Process(windows.CurrentProcess(), &wow) == nil && wow
}

// targetArchFor separates the two meanings of IsWow64Process=false on a 386
// build: on 32-bit Windows every process is native 386, while on 64-bit
// Windows a non-WOW64 target is a native amd64 process that a 386 OpsTool
// cannot inject. Returning archAMD64 lets injectHook surface its explicit
// "please use 64-bit OpsTool" error instead of attempting a wrong-arch hook.
func targetArchFor(goarch string, targetWow, hostWow64 bool) targetArch {
	if goarch == "386" {
		if targetWow || !hostWow64 {
			return arch386
		}
		return archAMD64
	}
	if targetWow {
		return arch386
	}
	return archAMD64
}

func hookBaseName(a targetArch) string {
	if a == arch386 {
		return "opstool_ocihook_386.dll"
	}
	return "opstool_ocihook_amd64.dll"
}

func moduleSnapshot(pid uint32, match func(string) bool) (bool, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE|windows.TH32CS_SNAPMODULE32, pid)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snap)
	var m windows.ModuleEntry32
	m.Size = uint32(unsafe.Sizeof(m))
	for err = windows.Module32First(snap, &m); err == nil; err = windows.Module32Next(snap, &m) {
		if match(windows.UTF16ToString(m.Module[:])) {
			return true, nil
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return false, nil
	}
	return false, err
}

func hasOCIModule(pid uint32) (bool, error) {
	return moduleSnapshot(pid, func(name string) bool { return strings.EqualFold(filepath.Base(name), "oci.dll") })
}

func isHookLoaded(pid uint32, a targetArch) (bool, error) {
	want := hookBaseName(a)
	return moduleSnapshot(pid, func(name string) bool { return strings.EqualFold(filepath.Base(name), want) })
}

func waitForModule(pid uint32, want func(string) bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		ok, err := moduleSnapshot(pid, want)
		if err == nil && ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func injectSameArch(pid uint32, hookPath string, a targetArch) error {
	proc, err := windows.OpenProcess(windows.PROCESS_CREATE_THREAD|windows.PROCESS_QUERY_INFORMATION|
		windows.PROCESS_VM_OPERATION|windows.PROCESS_VM_WRITE|windows.PROCESS_VM_READ|windows.SYNCHRONIZE,
		false, pid)
	if err != nil {
		return fmt.Errorf("无法打开目标进程（PID %d）：权限不足、受保护进程或安全软件拦截 (%v)", pid, err)
	}
	defer windows.CloseHandle(proc)
	path16, err := windows.UTF16FromString(hookPath)
	if err != nil {
		return err
	}
	size := uintptr(len(path16) * 2)
	remote, _, callErr := procVirtualAllocEx.Call(uintptr(proc), 0, size, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if remote == 0 {
		return fmt.Errorf("目标进程内分配内存失败: %v", callErr)
	}
	defer procVirtualFreeEx.Call(uintptr(proc), remote, 0, windows.MEM_RELEASE)
	var written uintptr
	if err := windows.WriteProcessMemory(proc, remote, (*byte)(unsafe.Pointer(&path16[0])), size, &written); err != nil {
		return fmt.Errorf("写入目标进程内存失败: %w", err)
	}
	thread, _, callErr := procCreateRemoteThread.Call(uintptr(proc), 0, 0, procLoadLibraryW.Addr(), remote, 0, 0)
	if thread == 0 {
		return fmt.Errorf("创建远程线程失败（权限不足、受保护进程或安全软件拦截）: %v", callErr)
	}
	defer windows.CloseHandle(windows.Handle(thread))
	ev, err := windows.WaitForSingleObject(windows.Handle(thread), 15_000)
	if err != nil {
		return fmt.Errorf("等待注入线程失败: %w", err)
	}
	if ev != windows.WAIT_OBJECT_0 {
		return errors.New("注入 Hook DLL 超时：目标进程未响应或被安全软件拦截")
	}
	var code uint32
	r, _, callErr := procGetExitCodeThread.Call(thread, uintptr(unsafe.Pointer(&code)))
	if r == 0 {
		return fmt.Errorf("读取注入结果失败: %v", callErr)
	}
	if code == 0 {
		return fmt.Errorf("目标进程加载 Hook DLL 失败（%s）：可能是跨架构、权限不足或安全软件拦截", hookBaseName(a))
	}
	return nil
}

func injectViaHelper(pid uint32, injectorPath, hook386Path string) error {
	if injectorPath == "" || hook386Path == "" {
		return errors.New("缺少 32 位注入助手或 32 位 Hook DLL")
	}
	cmd := exec.Command(injectorPath, strconv.FormatUint(uint64(pid), 10), hook386Path)
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	var ee *exec.ExitError
	code := -1
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	}
	reason := map[int]string{
		2: "无法打开目标进程（权限不足、受保护进程或安全软件拦截）",
		3: "目标进程内分配内存失败",
		4: "写入目标进程内存失败",
		5: "创建 32 位远程线程失败",
		6: "等待 32 位注入线程超时",
		7: "目标进程加载 32 位 Hook DLL 失败（可能被安全软件拦截）",
	}[code]
	if reason == "" {
		reason = fmt.Sprintf("32 位注入助手失败（exit %d）", code)
	}
	if len(out) > 0 {
		reason += "：" + strings.TrimSpace(string(out))
	}
	return errors.New(reason)
}

// injectHook loads the hook DLL once into the target. If the DLL is already
// present, injection is deliberately skipped so a stopped PID can be tracked
// again by only creating a new boot mapping and pipe.
func injectHook(pid uint32, cfg Config) error {
	a, err := detectTargetArch(pid)
	if err != nil {
		return err
	}
	hookPath, hook386, injector, err := extractedPaths()
	if err != nil {
		return err
	}
	if cfg.HookPath != "" {
		hookPath = cfg.HookPath
	}
	if cfg.HookPath386 != "" {
		hook386 = cfg.HookPath386
	}
	if cfg.InjectorPath != "" {
		injector = cfg.InjectorPath
	}
	if a == arch386 && cfg.HookPath != "" {
		// When a test supplies a custom 386 hook path, use it for both paths.
		hook386 = cfg.HookPath
	}
	if cfg.SkipInject {
		return nil
	}
	if ok, _ := isHookLoaded(pid, a); ok {
		return nil
	}
	// oci.dll must be loaded before hooks can be placed.
	if ok := waitForModule(pid, func(n string) bool { return strings.EqualFold(filepath.Base(n), "oci.dll") }, 5*time.Second); !ok {
		return errors.New("目标进程未加载 oci.dll，无法挂载本机 OCI Hook")
	}
	if a == arch386 {
		if runtime.GOARCH == "amd64" {
			err = injectViaHelper(pid, injector, hook386)
		} else {
			err = injectSameArch(pid, hookPath, a)
		}
	} else {
		if runtime.GOARCH != "amd64" {
			return errors.New("32 位 OpsTool 无法注入 64 位目标进程，请使用 64 位 OpsTool")
		}
		err = injectSameArch(pid, hookPath, a)
	}
	if err != nil {
		return err
	}
	name := hookBaseName(a)
	if !waitForModule(pid, func(n string) bool { return strings.EqualFold(filepath.Base(n), name) }, 3*time.Second) {
		return errors.New("注入命令已返回，但目标进程未出现 Hook 模块")
	}
	return nil
}
