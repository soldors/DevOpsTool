// Package host provides Windows lifecycle helpers for application diagnostics.
package host

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	desktopPrefix = "WinUICheck_"
	marker        = "WINUI_CHECK_DESKTOP"
)

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	createStation = user32.NewProc("CreateWindowStationW")
	getStation    = user32.NewProc("GetProcessWindowStation")
	setStation    = user32.NewProc("SetProcessWindowStation")
	closeStation  = user32.NewProc("CloseWindowStation")
	createDesktop = user32.NewProc("CreateDesktopW")
	getDesktop    = user32.NewProc("GetThreadDesktop")
	closeDesktop  = user32.NewProc("CloseDesktop")
	objectInfo    = user32.NewProc("GetUserObjectInformationW")
	inJob         = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")
)

// RunChecks runs the same binary and arguments on a unique, non-input
// desktop. Call once before creating any windows. Desktop isolation does
// not isolate the clipboard: use an in-memory clipboard in the callback.
// A zero timeout leaves timing to the Go test harness.
func RunChecks(timeout time.Duration, run func() int) int {
	return runChecks(false, timeout, run)
}

// RunClipboardChecks is for explicit native clipboard checks only. The
// noninteractive window station has its own clipboard but no display surface.
func RunClipboardChecks(timeout time.Duration, run func() int) int {
	return runChecks(true, timeout, run)
}

func runChecks(nativeClipboard bool, timeout time.Duration, run func() int) int {
	if _, child := os.LookupEnv(marker); child {
		if err := CheckDesktop(nativeClipboard); err != nil {
			fmt.Fprintln(os.Stderr, "UI isolation failed:", err)
			return 1
		}
		// Automated activation can wait for IME services on each WM_ACTIVATE.
		// Avoid waiting on the user's IME during test window activation.
		disableIME := windows.NewLazySystemDLL("imm32.dll").NewProc("ImmDisableIME")
		if !nativeClipboard && disableIME.Find() == nil {
			disableIME.Call(uintptr(^uint32(0)))
		}
		return run()
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		fmt.Fprintln(os.Stderr, "UI isolation failed:", err)
		return 1
	}
	code, err := runCopy(desktopPrefix+hex.EncodeToString(id[:]), nativeClipboard, timeout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "UI isolation failed:", err)
		return 1
	}
	return int(code)
}

// CheckDesktop validates the calling thread against the check controller,
// including the window station when native clipboard access is requested.
func CheckDesktop(nativeClipboard bool) error {
	return verifyDesktop(os.Getenv(marker), nativeClipboard)
}

func nameOf(h uintptr) (string, error) {
	var buf [128]uint16
	var n uint32
	ok, _, err := objectInfo.Call(h, 2, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n))) // UOI_NAME
	if ok == 0 {
		return "", fmt.Errorf("station/desktop name: %w", err)
	}
	return windows.UTF16ToString(buf[:]), nil
}

func nonInteractiveStation(h uintptr) error {
	var flags struct{ inherit, reserved, flags uint32 }
	var n uint32
	ok, _, err := objectInfo.Call(h, 1, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags), uintptr(unsafe.Pointer(&n))) // UOI_FLAGS
	if ok == 0 {
		return fmt.Errorf("window station flags: %w", err)
	}
	if flags.flags&1 != 0 { // WSF_VISIBLE
		return errors.New("refusing to use a visible window station")
	}
	return nil
}

func verifyDesktop(expected string, nativeClipboard bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !strings.HasPrefix(expected, desktopPrefix) || len(expected) != len(desktopPrefix)+32 {
		return errors.New("invalid test desktop marker")
	}
	if nativeClipboard {
		h, _, _ := getStation.Call()
		if err := nonInteractiveStation(h); err != nil {
			return err
		}
		name, err := nameOf(h)
		if err != nil {
			return err
		}
		if strings.EqualFold(name, "WinSta0") {
			return fmt.Errorf("unexpected test station %q", name)
		}
	}
	desk, _, _ := getDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	actual, err := nameOf(desk)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("unexpected test desktop %q", actual)
	}
	var input, n uint32
	ok, _, err := objectInfo.Call(desk, 6, uintptr(unsafe.Pointer(&input)), unsafe.Sizeof(input), uintptr(unsafe.Pointer(&n))) // UOI_IO
	if ok == 0 {
		return fmt.Errorf("check input desktop: %w", err)
	}
	if input != 0 {
		return errors.New("refusing to run on the input desktop")
	}
	var assigned int32
	ok, _, _ = inJob.Call(uintptr(windows.CurrentProcess()), 0, uintptr(unsafe.Pointer(&assigned)))
	if ok == 0 || assigned == 0 {
		return errors.New("missing test job")
	}
	return nil
}

// CreateDesktop acts on the process station. Only the controller changes
// its station, before running any GUI or application workers.
func newDesktop(station uintptr, deskName string) (uintptr, error) {
	original, _, err := getStation.Call()
	if original == 0 {
		return 0, fmt.Errorf("get original station: %w", err)
	}
	if station != original {
		if ok, _, err := setStation.Call(station); ok == 0 {
			return 0, fmt.Errorf("select test station: %w", err)
		}
	}
	desktop, _ := windows.UTF16PtrFromString(deskName)
	h, _, createErr := createDesktop.Call(uintptr(unsafe.Pointer(desktop)), 0, 0, 0, windows.GENERIC_ALL, 0)
	if station != original {
		if ok, _, err := setStation.Call(original); ok == 0 {
			if h != 0 {
				closeDesktop.Call(h)
			}
			return 0, fmt.Errorf("restore original station: %w", err)
		}
	}
	if h == 0 {
		return 0, fmt.Errorf("create test desktop: %w", createErr)
	}
	return h, nil
}

func runCopy(name string, nativeClipboard bool, timeout time.Duration) (uint32, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	station, _, err := getStation.Call()
	if station == 0 {
		return 0, fmt.Errorf("get station: %w", err)
	}
	if nativeClipboard {
		station, _, err = createStation.Call(0, 0, windows.GENERIC_ALL, 0)
		if station == 0 {
			return 0, fmt.Errorf("create test station: %w", err)
		}
		defer closeStation.Call(station)
		if err := nonInteractiveStation(station); err != nil {
			return 0, err
		}
	}
	stationName, err := nameOf(station)
	if err != nil {
		return 0, err
	}
	desk, err := newDesktop(station, name)
	if err != nil {
		return 0, err
	}
	defer closeDesktop.Call(desk)
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job: %w", err)
	}
	defer windows.CloseHandle(job)
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return 0, fmt.Errorf("set job limits: %w", err)
	}
	child, err := startSelf(stationName, name, job)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(child)
	wait := uint32(windows.INFINITE)
	if timeout > 0 {
		wait = uint32(min(max(timeout.Milliseconds(), 1), int64(windows.INFINITE)-1))
	}
	status, err := windows.WaitForSingleObject(child, wait)
	if err != nil {
		return 0, fmt.Errorf("wait for UI checks: %w", err)
	}
	if status != windows.WAIT_OBJECT_0 {
		return 0, errors.Join(fmt.Errorf("UI checks timed out after %s", timeout), stopJob(job))
	}
	var code uint32
	if err := windows.GetExitCodeProcess(child, &code); err != nil {
		return 0, err
	}
	return code, stopJob(job)
}

// Close any leftover descendants and wait for the job to drain before
// releasing the desktop. Kill-on-close also covers an interrupted controller.
func stopJob(job windows.Handle) error {
	var info struct {
		times                             [4]int64
		faults, total, active, terminated uint32
	}
	for i := 0; i <= 250; i++ {
		if err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
			return err
		}
		if info.active == 0 {
			return nil
		}
		if i == 0 {
			if err := windows.TerminateJobObject(job, 1); err != nil {
				return err
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("UI process tree did not drain")
}

// Only relay this process's own arguments and standard streams. Do not
// inherit unrelated handles (especially any desktop or job handles).
func startSelf(stationName, name string, job windows.Handle) (windows.Handle, error) {
	path, err := os.Executable()
	if err != nil {
		return 0, err
	}
	app, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(os.Args))
	if err != nil {
		return 0, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop, err = windows.UTF16PtrFromString(stationName + `\` + name)
	if err != nil {
		return 0, err
	}
	si.Flags = windows.STARTF_USESTDHANDLES
	var handles []windows.Handle
	defer func() {
		for _, h := range handles {
			windows.CloseHandle(h)
		}
	}()
	self := windows.CurrentProcess()
	for i, stream := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		dest := []*windows.Handle{&si.StdInput, &si.StdOutput, &si.StdErr}[i]
		source := windows.Handle(stream.Fd())
		if source == 0 || source == windows.InvalidHandle {
			continue
		}
		if err := windows.DuplicateHandle(self, source, self, dest, 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return 0, fmt.Errorf("copy stream %d: %w", i, err)
		}
		handles = append(handles, *dest)
	}
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT)
	if len(handles) > 0 {
		attrs, err := windows.NewProcThreadAttributeList(1)
		if err != nil {
			return 0, err
		}
		defer attrs.Delete()
		if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
			return 0, err
		}
		si.ProcThreadAttributeList = attrs.List()
		flags |= windows.EXTENDED_STARTUPINFO_PRESENT
	} else {
		si.Cb = uint32(unsafe.Sizeof(si.StartupInfo))
	}
	var env []uint16
	for _, kv := range append(os.Environ(), marker+"="+name) {
		pair, err := windows.UTF16FromString(kv)
		if err != nil {
			return 0, err
		}
		env = append(env, pair...)
	}
	env = append(env, 0)
	var pi windows.ProcessInformation
	err = windows.CreateProcess(app, line, nil, nil, len(handles) > 0, flags, &env[0], nil, &si.StartupInfo, &pi)
	runtime.KeepAlive(handles)
	if err != nil {
		return 0, fmt.Errorf("create UI check process: %w", err)
	}
	defer windows.CloseHandle(pi.Thread)
	// No application code or grandchildren before containment.
	if err = windows.AssignProcessToJobObject(job, pi.Process); err == nil {
		if _, err = windows.ResumeThread(pi.Thread); err == nil {
			return pi.Process, nil
		}
	}
	windows.TerminateProcess(pi.Process, 1)
	windows.WaitForSingleObject(pi.Process, 5000)
	windows.CloseHandle(pi.Process)
	return 0, fmt.Errorf("bind/start UI job: %w", err)
}
