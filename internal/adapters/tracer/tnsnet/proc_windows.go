//go:build windows

package tnsnet

import (
	"encoding/binary"
	"net"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	tcpTableOwnerPIDAll = 5
	mibTCPRowOwnerPID   = 24
)

var (
	procGetExtendedTcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	procNameCache           sync.Map // map[procCacheKey]string
)

type procCacheKey struct {
	pid     uint32
	created uint64
}

// lookupProcess maps an exact client TCP four-tuple to (PID, exe name).
// Proxy attribution looks up the client-side row (127.0.0.1:clientPort ->
// 127.0.0.1:listenPort); sniffer attribution looks up the captured packet's
// src:srcPort -> dst:dstPort row.
func lookupProcess(localIP string, localPort uint16, remoteIP string, remotePort uint16) (uint32, string) {
	local := net.ParseIP(localIP).To4()
	remote := net.ParseIP(remoteIP).To4()
	if local == nil || remote == nil {
		return 0, ""
	}
	table := extendedTCPTable()
	if len(table) < 4 {
		return 0, ""
	}
	count := binary.LittleEndian.Uint32(table[:4])
	for i := uint32(0); i < count; i++ {
		off := 4 + int(i)*mibTCPRowOwnerPID
		if off+mibTCPRowOwnerPID > len(table) {
			break
		}
		row := table[off : off+mibTCPRowOwnerPID]
		// MIB_TCPROW_OWNER_PID: state, local addr/port, remote addr/port, pid.
		if !net.IPv4(row[4], row[5], row[6], row[7]).Equal(local) {
			continue
		}
		if uint16(row[8])<<8|uint16(row[9]) != localPort {
			continue
		}
		if !net.IPv4(row[12], row[13], row[14], row[15]).Equal(remote) {
			continue
		}
		if uint16(row[16])<<8|uint16(row[17]) != remotePort {
			continue
		}
		pid := binary.LittleEndian.Uint32(row[20:24])
		return resolveProcess(pid)
	}
	return 0, ""
}

func extendedTCPTable() []byte {
	var size uint32
	r1, _, _ := procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0,
		uintptr(windows.AF_INET), tcpTableOwnerPIDAll, 0)
	// ERROR_INSUFFICIENT_BUFFER (122) is expected on the sizing call.
	if size == 0 || r1 == 0 {
		return nil
	}
	buf := make([]byte, size)
	r1, _, _ = procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)), 0, uintptr(windows.AF_INET), tcpTableOwnerPIDAll, 0)
	if r1 != 0 {
		return nil
	}
	return buf[:size]
}

func filetimeKey(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

// resolveProcess validates the process's creation time on every lookup and
// includes it in the cache key, so a reused PID cannot inherit another
// program's image name.
func resolveProcess(pid uint32) (uint32, string) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, ""
	}
	defer windows.CloseHandle(h)
	var created, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exit, &kernel, &user); err != nil {
		return 0, ""
	}
	key := procCacheKey{pid: pid, created: filetimeKey(created)}
	if cached, ok := procNameCache.Load(key); ok {
		name, _ := cached.(string)
		return pid, name
	}
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	name := ""
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err == nil && size > 0 {
		name = filepath.Base(windows.UTF16ToString(buf[:size]))
	}
	if name == "" {
		return 0, ""
	}
	procNameCache.Store(key, name)
	return pid, name
}
