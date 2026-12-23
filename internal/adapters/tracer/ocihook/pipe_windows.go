//go:build windows

package ocihook

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	advapi32DLL           = windows.NewLazySystemDLL("advapi32.dll")
	procConvertSDDLToSD   = advapi32DLL.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procConvertSDToString = advapi32DLL.NewProc("ConvertSecurityDescriptorToStringSecurityDescriptorW")
	kernel32DLL           = windows.NewLazySystemDLL("kernel32.dll")
	procLocalFree         = kernel32DLL.NewProc("LocalFree")
)

const bootRegionSize = 4096

var errBootMappingExists = errors.New("ocihook: guide mapping already exists")

func currentUserSID() (string, error) {
	tok, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer tok.Close()
	user, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// currentUserOnlySDDL grants the current user full access and attaches a
// medium-integrity mandatory label with NWNR (no-write-up and no-read-up), so
// low-integrity processes owned by the same user cannot read or write the object.
func currentUserOnlySDDL() (string, error) {
	sid, err := currentUserSID()
	if err != nil {
		return "", err
	}
	return "D:P(A;;GA;;;" + sid + ")S:(ML;;NWNR;;;ME)", nil
}

func makeSecurityDescriptor() (*windows.SECURITY_DESCRIPTOR, error) {
	sddl, err := currentUserOnlySDDL()
	if err != nil {
		return nil, err
	}
	ptr, err := windows.UTF16PtrFromString(sddl)
	if err != nil {
		return nil, err
	}
	var sd *windows.SECURITY_DESCRIPTOR
	ok, _, callErr := procConvertSDDLToSD.Call(uintptr(unsafe.Pointer(ptr)), 1, uintptr(unsafe.Pointer(&sd)), 0)
	if ok == 0 {
		if callErr == windows.ERROR_SUCCESS {
			callErr = errors.New("ConvertStringSecurityDescriptorToSecurityDescriptorW failed")
		}
		return nil, callErr
	}
	return sd, nil
}

// securityAttributesForCurrentUser returns the attributes plus a cleanup that
// releases the LocalAlloc-backed SECURITY_DESCRIPTOR; callers must invoke it.
func securityAttributesForCurrentUser() (windows.SecurityAttributes, func(), error) {
	sd, err := makeSecurityDescriptor()
	if err != nil {
		return windows.SecurityAttributes{}, func() {}, err
	}
	cleanup := func() {
		if sd != nil {
			procLocalFree.Call(uintptr(unsafe.Pointer(sd)))
		}
	}
	return windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}, cleanup, nil
}

func randomGeneration() (uint64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint64(b[:])
	if v == 0 {
		v = 1
	}
	return v, nil
}

func randomToken16() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", b[:]), nil
}

func pipeNameFor(opsPID int, targetPID uint32, token string) string {
	return fmt.Sprintf(`\\.\pipe\OpsTool.OCITrace.%d.%d.%s`, opsPID, targetPID, token)
}

// controlPipeNameFor returns the reverse-direction pipe name for a trace pipe.
// The native side derives "pipeName + .ctl"; keep both sides in sync.
func controlPipeNameFor(pipeName string) string { return pipeName + ".ctl" }

type bootRegion struct {
	mu         sync.Mutex
	name       string
	generation uint64
	mapping    windows.Handle
	view       uintptr
}

func createBootRegion(targetPID uint32, pipeName string) (*bootRegion, error) {
	name := fmt.Sprintf(`Local\OpsTool.OCIBoot.%d`, targetPID)
	return createBootRegionNamed(name, targetPID, pipeName)
}

func createBootRegionNamed(name string, targetPID uint32, pipeName string) (*bootRegion, error) {
	sa, freeSD, err := securityAttributesForCurrentUser()
	if err != nil {
		return nil, err
	}
	defer freeSD()
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFileMapping(windows.InvalidHandle, &sa, windows.PAGE_READWRITE, 0, bootRegionSize, namePtr)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return nil, fmt.Errorf("%w: %s（可能已有其他追踪会话使用该目标）", errBootMappingExists, name)
	}
	if err != nil {
		return nil, err
	}
	if h == 0 {
		return nil, fmt.Errorf("ocihook: CreateFileMapping(%s) failed: %w", name, err)
	}
	view, err := windows.MapViewOfFile(h, windows.FILE_MAP_READ|windows.FILE_MAP_WRITE, 0, 0, bootRegionSize)
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	gen, err := randomGeneration()
	if err != nil {
		_ = windows.UnmapViewOfFile(view)
		windows.CloseHandle(h)
		return nil, err
	}
	chars, err := windows.UTF16FromString(pipeName)
	if err != nil {
		_ = windows.UnmapViewOfFile(view)
		windows.CloseHandle(h)
		return nil, err
	}
	if len(chars) == 0 || len(chars)+len(".ctl") > 256 {
		_ = windows.UnmapViewOfFile(view)
		windows.CloseHandle(h)
		return nil, fmt.Errorf("ocihook: pipe name too long (%d UTF-16 chars)", len(chars))
	}
	// OcitBoot layout (packed): magic u32@0, version u32@4, generation u64@8,
	// protocol u32@16, flags u32@20, pipeNameChars u32@24, wchar_t[256]@28.
	viewPtr := *(*unsafe.Pointer)(unsafe.Pointer(&view))
	mem := unsafe.Slice((*byte)(viewPtr), bootRegionSize)
	for i := range mem {
		mem[i] = 0
	}
	binary.LittleEndian.PutUint32(mem[0:4], 0x4F434942)
	binary.LittleEndian.PutUint32(mem[4:8], 1)
	binary.LittleEndian.PutUint64(mem[8:16], gen)
	binary.LittleEndian.PutUint32(mem[16:20], uint32(Version))
	binary.LittleEndian.PutUint32(mem[20:24], 0)
	binary.LittleEndian.PutUint32(mem[24:28], uint32(len(chars)))
	for i, c := range chars {
		binary.LittleEndian.PutUint16(mem[28+i*2:], c)
	}
	_ = targetPID
	return &bootRegion{name: name, generation: gen, mapping: h, view: view}, nil
}

func (b *bootRegion) close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.view != 0 {
		_ = windows.UnmapViewOfFile(b.view)
		b.view = 0
	}
	if b.mapping != 0 {
		_ = windows.CloseHandle(b.mapping)
		b.mapping = 0
	}
}

type pipeEndpoint struct {
	mu     sync.Mutex
	name   string
	handle windows.Handle
	file   *os.File
}

func createPipeEndpointWithAccess(pipeName string, access uint32) (*pipeEndpoint, error) {
	sa, freeSD, err := securityAttributesForCurrentUser()
	if err != nil {
		return nil, err
	}
	defer freeSD()
	namePtr, err := windows.UTF16PtrFromString(pipeName)
	if err != nil {
		return nil, err
	}
	access |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	const mode = windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS
	h, err := windows.CreateNamedPipe(namePtr, access, mode, 1, 256<<10, 256<<10, 0, &sa)
	if err != nil {
		return nil, err
	}
	if h == windows.InvalidHandle {
		return nil, errors.New("ocihook: CreateNamedPipe returned invalid handle")
	}
	f := os.NewFile(uintptr(h), "ocihook-pipe")
	return &pipeEndpoint{name: pipeName, handle: h, file: f}, nil
}

// createPipeEndpoint creates the DLL -> OpsTool event pipe. It is inbound only
// on the Go side: the DLL owns the write end and Go only reads from it.
func createPipeEndpoint(pipeName string) (*pipeEndpoint, error) {
	return createPipeEndpointWithAccess(pipeName, windows.PIPE_ACCESS_INBOUND)
}

// createControlPipeEndpoint creates the OpsTool -> DLL command pipe. It is
// outbound only on the Go side: Go only writes commands and the DLL only reads.
// Keeping the directions on separate synchronous handles avoids a duplex
// handle being blocked in ReadFile while another thread tries WriteFile.
func createControlPipeEndpoint(pipeName string) (*pipeEndpoint, error) {
	return createPipeEndpointWithAccess(pipeName, windows.PIPE_ACCESS_OUTBOUND)
}

func (p *pipeEndpoint) close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.file != nil {
		_ = p.file.Close()
		p.handle = 0
	} else if p.handle != 0 && p.handle != windows.InvalidHandle {
		_ = windows.CloseHandle(p.handle)
		p.handle = 0
	}
}

// objectSDDL returns the DACL / label / owner SDDL of a kernel object handle.
// It is used by tests to prove the pipe and mapping are current-user only.
func objectSDDL(h windows.Handle) (string, error) {
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.LABEL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	info := uint32(windows.DACL_SECURITY_INFORMATION | windows.LABEL_SECURITY_INFORMATION | windows.OWNER_SECURITY_INFORMATION)
	var out *uint16
	r, _, callErr := procConvertSDToString.Call(uintptr(unsafe.Pointer(sd)), 1,
		uintptr(info), uintptr(unsafe.Pointer(&out)), 0)
	if r == 0 {
		if callErr == windows.ERROR_SUCCESS {
			callErr = errors.New("ConvertSecurityDescriptorToStringSecurityDescriptorW failed")
		}
		return "", callErr
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out)))
	return windows.UTF16PtrToString(out), nil
}

func sddlHasCurrentUserOnly(sddl string) bool {
	sid, err := currentUserSID()
	if err != nil {
		return false
	}
	upper := strings.ToUpper(sddl)
	if !strings.Contains(upper, strings.ToUpper(sid)) {
		return false
	}
	// Must not grant Everyone, Authenticated Users, or low integrity subjects.
	for _, bad := range []string{";WD)", ";AU)", ";BU)", ";BA)", ";AN)", ";LW)"} {
		if strings.Contains(upper, bad) {
			return false
		}
	}
	return strings.Contains(upper, ";ME)") && strings.Contains(upper, ";NWNR;")
}
