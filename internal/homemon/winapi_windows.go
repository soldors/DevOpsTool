package homemon

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	iphlpapi = windows.NewLazySystemDLL("iphlpapi.dll")

	procGetSystemTimes          = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx    = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetIfTable2             = iphlpapi.NewProc("GetIfTable2")
	procK32GetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
)

type fileTime struct {
	low  uint32
	high uint32
}

func fileTimeValue(ft fileTime) uint64 {
	return uint64(ft.low) | uint64(ft.high)<<32
}

func systemTimes() (idle, kernel, user uint64, ok bool) {
	if err := procGetSystemTimes.Find(); err != nil {
		return 0, 0, 0, false
	}
	var idleTime, kernelTime, userTime fileTime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idleTime)),
		uintptr(unsafe.Pointer(&kernelTime)),
		uintptr(unsafe.Pointer(&userTime)),
	)
	if r1 == 0 {
		return 0, 0, 0, false
	}
	return fileTimeValue(idleTime), fileTimeValue(kernelTime), fileTimeValue(userTime), true
}

type memoryStatusEx struct {
	length               uint32
	memoryLoad           uint32
	totalPhys            uint64
	availPhys            uint64
	totalPageFile        uint64
	availPageFile        uint64
	totalVirtual         uint64
	availVirtual         uint64
	availExtendedVirtual uint64
}

func memoryUsage() (percent, usedGB, totalGB float64, ok bool) {
	if err := procGlobalMemoryStatusEx.Find(); err != nil {
		return 0, 0, 0, false
	}
	var status memoryStatusEx
	status.length = uint32(unsafe.Sizeof(status))
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status)))
	if r1 == 0 || status.totalPhys == 0 || status.availPhys > status.totalPhys {
		return 0, 0, 0, false
	}
	used := status.totalPhys - status.availPhys
	const gib = 1024 * 1024 * 1024
	return float64(used) / float64(status.totalPhys) * 100,
		float64(used) / gib, float64(status.totalPhys) / gib, true
}

func diskUsage() (percent, freeGB, totalGB float64, drive string, ok bool) {
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return 0, 0, 0, "", false
	}
	if len(dir) >= 2 && dir[1] == ':' {
		drive = strings.ToUpper(dir[:2])
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, 0, drive, false
	}
	var freeAvailableToCaller, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(path, &freeAvailableToCaller, &total, &free); err != nil {
		return 0, 0, 0, drive, false
	}
	if total == 0 || free > total {
		return 0, 0, 0, drive, false
	}
	const gib = 1024 * 1024 * 1024
	return float64(total-free) / float64(total) * 100,
		float64(freeAvailableToCaller) / gib, float64(total) / gib, drive, true
}

// mibIfRow2 mirrors the native MIB_IF_ROW2 layout. Windows lays out this
// structure and MIB_IF_TABLE2 with 8-byte alignment on both 386 and amd64.
// Go aligns uint64 to 4 bytes on 386, so the explicit padding keeps the
// offsets identical to the native structure on both architectures.
type mibIfRow2 struct {
	interfaceLuid               uint64
	interfaceIndex              uint32
	interfaceGUID               [16]byte
	alias                       [windows.IF_MAX_STRING_SIZE + 1]uint16
	description                 [windows.IF_MAX_STRING_SIZE + 1]uint16
	physicalAddressLength       uint32
	physicalAddress             [windows.IF_MAX_PHYS_ADDRESS_LENGTH]byte
	permanentPhysicalAddress    [windows.IF_MAX_PHYS_ADDRESS_LENGTH]byte
	mtu                         uint32
	ifType                      uint32
	tunnelType                  uint32
	mediaType                   uint32
	physicalMediumType          uint32
	accessType                  uint32
	directionType               uint32
	interfaceAndOperStatusFlags uint8
	_                           [3]byte
	operStatus                  uint32
	adminStatus                 uint32
	mediaConnectState           uint32
	networkGUID                 [16]byte
	connectionType              uint32
	_                           [4]byte
	transmitLinkSpeed           uint64
	receiveLinkSpeed            uint64
	inOctets                    uint64
	inUcastPkts                 uint64
	inNUcastPkts                uint64
	inDiscards                  uint64
	inErrors                    uint64
	inUnknownProtos             uint64
	inUcastOctets               uint64
	inMulticastOctets           uint64
	inBroadcastOctets           uint64
	outOctets                   uint64
	outUcastPkts                uint64
	outNUcastPkts               uint64
	outDiscards                 uint64
	outErrors                   uint64
	outUcastOctets              uint64
	outMulticastOctets          uint64
	outBroadcastOctets          uint64
	outQLen                     uint64
}

type mibIfTable2 struct {
	numEntries uint32
	_          uint32
	table      [1]mibIfRow2
}

func networkBytes() (rx, tx uint64, ok bool) {
	if err := procGetIfTable2.Find(); err != nil {
		return 0, 0, false
	}
	var table *mibIfTable2
	r1, _, _ := procGetIfTable2.Call(uintptr(unsafe.Pointer(&table)))
	if r1 != 0 || table == nil {
		return 0, 0, false
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))

	rowSize := unsafe.Sizeof(mibIfRow2{})
	base := unsafe.Add(unsafe.Pointer(table), unsafe.Offsetof(mibIfTable2{}.table))
	for i := uint32(0); i < table.numEntries; i++ {
		row := (*mibIfRow2)(unsafe.Add(base, uintptr(i)*rowSize))
		if row.operStatus != windows.IfOperStatusUp ||
			row.ifType == windows.IF_TYPE_SOFTWARE_LOOPBACK ||
			row.ifType == windows.IF_TYPE_TUNNEL ||
			row.tunnelType != 0 {
			continue
		}
		rx += row.inOctets
		tx += row.outOctets
	}
	return rx, tx, true
}
